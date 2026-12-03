package push

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type staticTokenSource string

func (s staticTokenSource) Token(context.Context) (string, error) { return string(s), nil }

func TestFCMSenderPostsNotificationAndReturnsProviderRef(t *testing.T) {
	var authorization, contentType string
	var body map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authorization = r.Header.Get("authorization")
		contentType = r.Header.Get("content-type")
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = w.Write([]byte(`{"name":"projects/demo/messages/42"}`))
	}))
	defer server.Close()
	sender, err := NewFCMSender("demo", server.URL, server.Client(), staticTokenSource("token-abc"))
	if err != nil {
		t.Fatal(err)
	}
	ref, err := sender.Send(context.Background(), "device-token", Notification{
		Title: "Transaksi baru tercatat", Body: "Buka Finance Mobile untuk melihat detail",
		Data: map[string]string{"type": "DELTA", "eventId": "ntf_1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if ref != "projects/demo/messages/42" {
		t.Fatalf("provider ref = %q", ref)
	}
	if authorization != "Bearer token-abc" || contentType != "application/json" {
		t.Fatalf("headers = %q %q", authorization, contentType)
	}
	message := body["message"].(map[string]any)
	if message["token"] != "device-token" {
		t.Fatalf("message = %#v", message)
	}
	notification := message["notification"].(map[string]any)
	if notification["body"] != "Buka Finance Mobile untuk melihat detail" {
		t.Fatalf("notification = %#v", notification)
	}
	android := message["android"].(map[string]any)
	androidNotification := android["notification"].(map[string]any)
	if androidNotification["channel_id"] != "pam_transaction_new" ||
		androidNotification["click_action"] != "com.pam.recap.action.OPEN_TRANSACTIONS" {
		t.Fatalf("android notification = %#v", androidNotification)
	}
}

func TestFCMSenderClassifiesPermanentTokenFailures(t *testing.T) {
	tests := []struct {
		name       string
		statusCode int
		body       string
		permanent  bool
	}{
		{
			name:       "unregistered token",
			statusCode: http.StatusNotFound,
			body:       `{"error":{"code":404,"status":"NOT_FOUND","details":[{"@type":"type.googleapis.com/google.firebase.fcm.v1.FcmError","errorCode":"UNREGISTERED"}]}}`,
			permanent:  true,
		},
		{
			name:       "invalid token",
			statusCode: http.StatusBadRequest,
			body:       `{"error":{"code":400,"status":"INVALID_ARGUMENT","details":[{"@type":"type.googleapis.com/google.firebase.fcm.v1.FcmError","errorCode":"INVALID_ARGUMENT"}]}}`,
			permanent:  true,
		},
		{
			name:       "sender mismatch",
			statusCode: http.StatusForbidden,
			body:       `{"error":{"code":403,"status":"PERMISSION_DENIED","details":[{"@type":"type.googleapis.com/google.firebase.fcm.v1.FcmError","errorCode":"SENDER_ID_MISMATCH"}]}}`,
			permanent:  true,
		},
		{
			name:       "invalid message payload",
			statusCode: http.StatusBadRequest,
			body:       `{"error":{"code":400,"status":"INVALID_ARGUMENT","details":[{"@type":"type.googleapis.com/google.rpc.BadRequest","fieldViolations":[{"field":"message.data"}]}]}}`,
		},
		{
			name:       "generic permission failure",
			statusCode: http.StatusForbidden,
			body:       `{"error":{"code":403,"status":"PERMISSION_DENIED"}}`,
		},
		{
			name:       "generic not found",
			statusCode: http.StatusNotFound,
			body:       `{"error":{"code":404,"status":"NOT_FOUND"}}`,
		},
		{
			name:       "provider unavailable",
			statusCode: http.StatusServiceUnavailable,
			body:       `{"error":{"code":503,"status":"UNAVAILABLE"}}`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(test.statusCode)
				_, _ = w.Write([]byte(test.body))
			}))
			defer server.Close()
			sender, err := NewFCMSender("demo", server.URL, server.Client(), staticTokenSource("t"))
			if err != nil {
				t.Fatal(err)
			}
			_, err = sender.Send(context.Background(), "bad-token", Notification{})
			if err == nil || IsPermanent(err) != test.permanent {
				t.Fatalf("send error = %v, want permanent=%v", err, test.permanent)
			}
		})
	}
}

func TestServiceAccountTokenSourceExchangesAndCachesAssertion(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	pemKey := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		if r.Form.Get("grant_type") != "urn:ietf:params:oauth:grant-type:jwt-bearer" {
			t.Fatalf("grant type = %q", r.Form.Get("grant_type"))
		}
		assertion := r.Form.Get("assertion")
		if strings.Count(assertion, ".") != 2 {
			t.Fatalf("assertion is not a JWT: %q", assertion)
		}
		_, _ = w.Write([]byte(`{"access_token":"access-1","expires_in":3600}`))
	}))
	defer server.Close()
	raw, _ := json.Marshal(map[string]string{
		"client_email": "push@demo.iam.gserviceaccount.com",
		"private_key":  string(pemKey),
		"token_uri":    server.URL,
	})
	source, err := NewServiceAccountTokenSource(string(raw), server.Client())
	if err != nil {
		t.Fatal(err)
	}
	source.now = func() time.Time { return time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC) }
	for i := 0; i < 2; i++ {
		token, err := source.Token(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if token != "access-1" {
			t.Fatalf("token = %q", token)
		}
	}
	if calls != 1 {
		t.Fatalf("token endpoint calls = %d, want one cached call", calls)
	}
}

func TestServiceAccountTokenSourceRejectsMalformedCredentials(t *testing.T) {
	if _, err := NewServiceAccountTokenSource("{", nil); err == nil {
		t.Fatal("invalid JSON accepted")
	}
	if _, err := NewServiceAccountTokenSource(`{"client_email":"a","private_key":"b"}`, nil); err == nil {
		t.Fatal("non-PEM key accepted")
	}
}

func TestStaticTokenSourceReturnsConfiguredToken(t *testing.T) {
	if _, err := NewStaticTokenSource("  "); err == nil {
		t.Fatal("empty access token accepted")
	}
	source, err := NewStaticTokenSource("  uat-token  ")
	if err != nil {
		t.Fatal(err)
	}
	token, err := source.Token(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if token != "uat-token" {
		t.Fatalf("token = %q", token)
	}
}
