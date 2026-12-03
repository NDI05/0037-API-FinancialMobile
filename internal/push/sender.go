// Package push delivers persisted delta notifications to Android devices through FCM HTTP v1.
// Notification content is intentionally limited to the transaction count: no amount, merchant,
// email address, account number or description ever leaves the server in a push message (FR-104).
package push

import (
	"bytes"
	"context"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	fcmScope         = "https://www.googleapis.com/auth/firebase.messaging"
	firebaseTokenURI = "https://oauth2.googleapis.com/token"
	maxResponseBytes = 1 << 20
)

// Notification is the provider-neutral message shape. Data must not contain financial values.
type Notification struct {
	Title string
	Body  string
	Data  map[string]string
}

// Sender is the transport seam. Tests use a fake; production uses FCMSender.
type Sender interface {
	Send(ctx context.Context, token string, notification Notification) (providerRef string, err error)
}

// PermanentError marks a device token the provider rejected; retrying cannot succeed.
type PermanentError struct{ Err error }

func (e PermanentError) Error() string { return e.Err.Error() }
func (e PermanentError) Unwrap() error { return e.Err }

func IsPermanent(err error) bool {
	var permanent PermanentError
	return errors.As(err, &permanent)
}

// TokenSource supplies an OAuth2 bearer token for FCM.
type TokenSource interface {
	Token(ctx context.Context) (string, error)
}

// StaticTokenSource supplies a pre-issued OAuth2 access token. It exists for short-lived UAT runs
// where an operator mints a token outside the backend (for example from an existing Firebase CLI
// session). The token stays in memory: this type never logs, caches to disk or persists it.
type StaticTokenSource struct{ token string }

func NewStaticTokenSource(token string) (*StaticTokenSource, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, errors.New("fcm access token is empty")
	}
	return &StaticTokenSource{token: token}, nil
}

func (s *StaticTokenSource) Token(context.Context) (string, error) { return s.token, nil }

// ServiceAccountTokenSource exchanges a Google service-account key for an FCM access token. The
// private key and the cached token stay in memory; neither is logged or persisted.
type ServiceAccountTokenSource struct {
	email      string
	privateKey *rsa.PrivateKey
	tokenURI   string
	client     *http.Client
	now        func() time.Time

	mu          sync.Mutex
	cachedToken string
	expiresAt   time.Time
}

type serviceAccountKey struct {
	ClientEmail string `json:"client_email"`
	PrivateKey  string `json:"private_key"`
	TokenURI    string `json:"token_uri"`
}

func NewServiceAccountTokenSource(rawJSON string, client *http.Client) (*ServiceAccountTokenSource, error) {
	if client == nil {
		client = http.DefaultClient
	}
	var key serviceAccountKey
	if err := json.Unmarshal([]byte(rawJSON), &key); err != nil {
		return nil, fmt.Errorf("fcm credentials are not valid JSON: %w", err)
	}
	if strings.TrimSpace(key.ClientEmail) == "" || strings.TrimSpace(key.PrivateKey) == "" {
		return nil, errors.New("fcm credentials require client_email and private_key")
	}
	block, _ := pem.Decode([]byte(key.PrivateKey))
	if block == nil {
		return nil, errors.New("fcm private_key is not PEM")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("fcm private_key is not PKCS8: %w", err)
	}
	privateKey, ok := parsed.(*rsa.PrivateKey)
	if !ok {
		return nil, errors.New("fcm private_key is not RSA")
	}
	tokenURI := strings.TrimSpace(key.TokenURI)
	if tokenURI == "" {
		tokenURI = firebaseTokenURI
	}
	return &ServiceAccountTokenSource{email: key.ClientEmail, privateKey: privateKey,
		tokenURI: tokenURI, client: client, now: time.Now}, nil
}

func (s *ServiceAccountTokenSource) Token(ctx context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	if s.cachedToken != "" && now.Add(time.Minute).Before(s.expiresAt) {
		return s.cachedToken, nil
	}
	claims := jwt.MapClaims{
		"iss":   s.email,
		"scope": fcmScope,
		"aud":   s.tokenURI,
		"iat":   now.Unix(),
		"exp":   now.Add(time.Hour).Unix(),
	}
	assertion, err := jwt.NewWithClaims(jwt.SigningMethodRS256, claims).SignedString(s.privateKey)
	if err != nil {
		return "", fmt.Errorf("fcm assertion signing failed: %w", err)
	}
	form := url.Values{
		"grant_type": {"urn:ietf:params:oauth:grant-type:jwt-bearer"},
		"assertion":  {assertion},
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, s.tokenURI,
		strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	request.Header.Set("content-type", "application/x-www-form-urlencoded")
	response, err := s.client.Do(request)
	if err != nil {
		return "", fmt.Errorf("fcm token request failed: %w", err)
	}
	defer response.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes))
	if err != nil {
		return "", err
	}
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("fcm token endpoint returned %d", response.StatusCode)
	}
	var body struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
	}
	if err := json.Unmarshal(payload, &body); err != nil {
		return "", fmt.Errorf("fcm token response is invalid: %w", err)
	}
	if body.AccessToken == "" {
		return "", errors.New("fcm token response has no access_token")
	}
	ttl := time.Duration(body.ExpiresIn) * time.Second
	if ttl <= 0 {
		ttl = time.Hour
	}
	s.cachedToken = body.AccessToken
	s.expiresAt = now.Add(ttl)
	return s.cachedToken, nil
}

// FCMSender posts one message to the FCM HTTP v1 endpoint.
type FCMSender struct {
	projectID string
	endpoint  string
	client    *http.Client
	tokens    TokenSource
}

func NewFCMSender(projectID, endpoint string, client *http.Client, tokens TokenSource) (*FCMSender, error) {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil, errors.New("fcm project id is required")
	}
	if tokens == nil {
		return nil, errors.New("fcm token source is required")
	}
	if client == nil {
		client = http.DefaultClient
	}
	if strings.TrimSpace(endpoint) == "" {
		endpoint = "https://fcm.googleapis.com/v1/projects/" + url.PathEscape(projectID) +
			"/messages:send"
	}
	return &FCMSender{projectID: projectID, endpoint: endpoint, client: client, tokens: tokens}, nil
}

func (s *FCMSender) Send(ctx context.Context, token string,
	notification Notification) (string, error) {
	if strings.TrimSpace(token) == "" {
		return "", PermanentError{Err: errors.New("push token is empty")}
	}
	bearer, err := s.tokens.Token(ctx)
	if err != nil {
		return "", err
	}
	body := map[string]any{
		"message": map[string]any{
			"token": token,
			"notification": map[string]string{
				"title": notification.Title,
				"body":  notification.Body,
			},
			"data": notification.Data,
			"android": map[string]any{
				"priority": "normal",
				"notification": map[string]string{
					// Must match TransactionNotifications.CHANNEL_ID in the Android app;
					// otherwise a background notification has no channel to post to.
					"channel_id": "pam_transaction_new",
					// The system tray renders notification payloads while the app is backgrounded
					// or closed. This action is handled by MainActivity and routes to the safe
					// Transaksi list after the session/owner checks (FR-106).
					"click_action": "com.pam.recap.action.OPEN_TRANSACTIONS",
				},
			},
		},
	}
	encoded, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, s.endpoint,
		bytes.NewReader(encoded))
	if err != nil {
		return "", err
	}
	request.Header.Set("content-type", "application/json")
	request.Header.Set("authorization", "Bearer "+bearer)
	response, err := s.client.Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes))
	if err != nil {
		return "", err
	}
	if response.StatusCode == http.StatusOK {
		var result struct {
			Name string `json:"name"`
		}
		_ = json.Unmarshal(payload, &result)
		return result.Name, nil
	}
	providerErr := fmt.Errorf("fcm returned %d", response.StatusCode)
	switch response.StatusCode {
	case http.StatusBadRequest, http.StatusForbidden, http.StatusNotFound:
		var failure struct {
			Error struct {
				Details []struct {
					Type      string `json:"@type"`
					ErrorCode string `json:"errorCode"`
				} `json:"details"`
			} `json:"error"`
		}
		if json.Unmarshal(payload, &failure) == nil {
			for _, detail := range failure.Error.Details {
				// A generic INVALID_ARGUMENT may describe the payload. Only FCM-specific
				// error details distinguish a rejected registration token.
				if detail.Type != "type.googleapis.com/google.firebase.fcm.v1.FcmError" {
					continue
				}
				switch detail.ErrorCode {
				case "INVALID_ARGUMENT", "UNREGISTERED", "SENDER_ID_MISMATCH":
					return "", PermanentError{Err: providerErr}
				}
			}
		}
	}
	return "", providerErr
}
