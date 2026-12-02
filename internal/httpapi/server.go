// Package httpapi exposes the PAM REST surface. Handlers never take an owner id from the body:
// the authenticated session supplies it.
package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/pam/recap/backend-go/internal/auth"
	"github.com/pam/recap/backend-go/internal/categoryllm"
	"github.com/pam/recap/backend-go/internal/config"
	"github.com/pam/recap/backend-go/internal/gmail"
	"github.com/pam/recap/backend-go/internal/llm"
	"github.com/pam/recap/backend-go/internal/store"
)

type contextKey string

const authContextKey contextKey = "pam.auth"

type authInfo struct {
	OwnerID   string
	SessionID string
	Role      string
	Scope     string
}

type Server struct {
	Store              *store.Store
	Config             *config.Config
	Issuer             *auth.Issuer
	Log                *slog.Logger
	Now                func() time.Time
	Provider           llm.Provider
	CategoryClassifier categoryllm.Classifier
	// Gmail is nil unless the Gmail API integration is configured; handlers then answer 503.
	Gmail             *gmail.Service
	GmailPushVerifier gmail.PushVerifier
	// GoogleSSO is the ID-token verifier; nil (or Config.GoogleSSO.Enabled=false) answers 503.
	GoogleSSO *auth.GoogleVerifier
	// providerSlots caps concurrent provider calls (inline requests and the recovery worker
	// together) at 2: provider concurrency must never exceed the configured maximum.
	providerSlots chan struct{}
	// drainLocks is the per-owner single-flight for category drain windows; it is not tied to a
	// session so HTTP polls, the recovery worker and the Gmail import trigger share it.
	drainLocks sync.Map
}

// MaxCategoryProviderConcurrency is the enforced ceiling on simultaneous provider calls.
const MaxCategoryProviderConcurrency = 2

func New(s *store.Store, cfg *config.Config, issuer *auth.Issuer, logger *slog.Logger,
	provider llm.Provider) *Server {
	server := &Server{Store: s, Config: cfg, Issuer: issuer, Log: logger, Now: time.Now,
		Provider: provider, providerSlots: make(chan struct{}, MaxCategoryProviderConcurrency)}
	if cfg.GoogleSSO.Enabled {
		server.GoogleSSO = auth.NewGoogleVerifier(cfg.GoogleSSO.ClientID, cfg.GoogleSSO.JWKSURL, nil,
			nil)
	}
	return server
}

// SetGmail enables the Gmail API endpoints. It is called once during startup; a nil service keeps
// the feature disabled without changing the rest of the route table.
func (s *Server) SetGmail(service *gmail.Service, verifier gmail.PushVerifier) {
	s.Gmail = service
	s.GmailPushVerifier = verifier
}

// Handler builds the route table and middleware chain.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.health)
	mux.HandleFunc("GET /readyz", s.ready)
	// The contract is generated from this route table and served next to a Swagger UI. Both are
	// public because they contain synthetic documentation only; every data route still enforces
	// authentication and onboarding scope.
	mux.HandleFunc("GET /openapi.json", s.openAPIDocument)
	mux.HandleFunc("GET /docs", s.swaggerUI)
	mux.HandleFunc("POST /v1/accounts", s.register)
	mux.HandleFunc("POST /v1/sessions", s.login)
	mux.HandleFunc("GET /v1/auth/google/nonce", s.googleNonce)
	mux.HandleFunc("POST /v1/auth/google", s.googleLogin)
	mux.Handle("POST /v1/auth/google/link", s.authedInactiveAware(s.googleLink))
	mux.HandleFunc("POST /v1/sessions/refresh", s.refresh)
	mux.Handle("DELETE /v1/sessions", s.authed(s.logout))
	mux.Handle("GET /v1/me", s.authed(s.me))
	mux.Handle("GET /v1/fingerprint-key", s.authed(s.fingerprintKey))
	// Onboarding-safe routes: a Google registration session may finish Daftar here but cannot
	// reach finance, Gmail, AI or deletion routes until the session is upgraded to full.
	mux.Handle("GET /v1/banks/catalog", s.authed(s.listBankCatalog))
	mux.Handle("GET /v1/me/banks", s.authed(s.listUserBanks))
	mux.Handle("POST /v1/me/banks", s.authed(s.addUserBank))
	mux.Handle("PATCH /v1/me/banks/{bankId}", s.authed(s.updateUserBank))
	mux.Handle("GET /v1/me/notification-preferences", s.authedFull(s.getNotificationPreferences))
	mux.Handle("PUT /v1/me/notification-preferences", s.authedFull(s.putNotificationPreferences))
	mux.Handle("GET /v1/me/devices", s.authedFull(s.listDevices))
	mux.Handle("POST /v1/me/devices", s.authedFull(s.registerDevice))
	mux.Handle("DELETE /v1/me/devices/{deviceId}", s.authedFull(s.revokeDevice))
	mux.Handle("GET /v1/onboarding/status", s.authed(s.onboardingStatus))
	mux.Handle("POST /v1/onboarding/complete", s.authed(s.completeOnboarding))
	mux.Handle("GET /v1/consents", s.authedFull(s.listConsents))
	mux.Handle("POST /v1/consents", s.authedFull(s.appendConsent))
	mux.Handle("GET /v1/categories", s.authedFull(s.listCategories))
	mux.Handle("POST /v1/categories", s.authedFull(s.createCategory))
	mux.Handle("GET /v1/categories/{id}", s.authedFull(s.getCategory))
	mux.Handle("PATCH /v1/categories/{id}", s.authedFull(s.updateCategory))
	mux.Handle("DELETE /v1/categories/{id}", s.authedFull(s.deleteCategory))
	mux.Handle("GET /v1/transactions", s.authedFull(s.listTransactions))
	mux.Handle("POST /v1/transactions", s.authedFull(s.createTransaction))
	mux.Handle("GET /v1/transactions/{id}", s.authedFull(s.getTransaction))
	mux.Handle("PATCH /v1/transactions/{id}", s.authedFull(s.updateTransaction))
	mux.Handle("DELETE /v1/transactions/{id}", s.authedFull(s.deleteTransaction))
	mux.Handle("PUT /v1/summaries/{monthID}", s.authedFull(s.putSummary))
	mux.Handle("GET /v1/summaries/{monthID}", s.authedFull(s.getSummary))
	mux.Handle("POST /v1/import-jobs", s.authedFull(s.createImportJob))
	mux.Handle("GET /v1/import-jobs/{id}", s.authedFull(s.getImportJob))
	mux.Handle("POST /v1/import-jobs/{id}/batches", s.authedFull(s.importBatch))
	mux.Handle("PATCH /v1/import-jobs/{id}", s.authedFull(s.finalizeImportJob))
	mux.Handle("POST /v1/category-jobs", s.authedFull(s.createCategoryJobs))
	mux.Handle("GET /v1/category-jobs/{id}", s.authedFull(s.getCategoryJob))
	// Automatic category queue: enqueue is provider-free, drain owns the 2-hour target and the
	// per-request limit, so a client poll can never become an unbounded Azure call.
	mux.Handle("POST /v1/category-jobs/enqueue", s.authedFull(s.enqueueCategoryJobs))
	mux.Handle("POST /v1/category-jobs/drain", s.authedFull(s.drainCategoryQueue))
	mux.Handle("POST /v1/analyses", s.authedFull(s.createAnalysis))
	mux.Handle("GET /v1/analyses/{monthID}", s.authedFull(s.getAnalysis))
	mux.Handle("POST /v1/deletion-requests", s.authedFull(s.createDeletion))
	mux.Handle("GET /v1/deletion-requests/{id}", s.authedFull(s.getDeletion))
	mux.HandleFunc("GET /v1/deletion-receipts/{token}", s.getDeletionReceipt)
	mux.Handle("POST /v1/gmail/connect/start", s.authedFull(s.gmailConnectStart))
	mux.HandleFunc("GET /v1/gmail/connect/callback", s.gmailConnectCallback)
	// Development fixture consent pages are always registered but answer 404 unless the fake
	// provider is active, so production cannot reach them.
	mux.HandleFunc("GET /v1/gmail/connect/dev/authorize", s.gmailDevAuthorize)
	mux.HandleFunc("GET /v1/gmail/connect/dev/approve", s.gmailDevApprove)
	mux.Handle("GET /v1/gmail/dev/stats", s.authedFull(s.gmailDevStats))
	mux.Handle("GET /v1/gmail/status", s.authedFull(s.gmailStatus))
	mux.Handle("POST /v1/gmail/sync", s.authedFull(s.gmailSync))
	mux.Handle("POST /v1/gmail/disconnect", s.authedFull(s.gmailDisconnect))
	// The push route exists in the table but answers 404 when no verifier is configured (polling
	// mode or disabled Gmail), so the contract's "route absent" assertion holds without depending
	// on startup ordering.
	mux.HandleFunc("POST /v1/internal/gmail/push", s.gmailPush)
	mux.HandleFunc("POST /v1/internal/sweep", s.internalSweep)
	// Retention surface (CR-005): the public GET lets clients clamp their period picker; the
	// internal sweep is token-gated and report-only unless deletion is explicitly enabled.
	mux.Handle("GET /v1/retention", s.authedFull(s.retentionInfo))
	mux.HandleFunc("POST /v1/internal/retention-sweep", s.internalRetentionSweep)
	return s.middleware(mux)
}

func (s *Server) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		correlation := store.NewID("req")
		w.Header().Set("X-Correlation-Id", correlation)
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		started := time.Now()
		sw := &statusWriter{ResponseWriter: w}
		defer func() {
			if recovered := recover(); recovered != nil {
				// Never log the recovered value: it can contain request data or a path secret.
				s.Log.Error("panic", "correlationId", correlation)
				writeError(sw, http.StatusInternalServerError, "internal_error", "Unexpected error", correlation)
			}
			s.Log.Info("request", "correlationId", correlation, "method", r.Method,
				"route", sanitizedRoute(r.URL.Path), "status", sw.status,
				"ms", time.Since(started).Milliseconds())
		}()
		r.Body = http.MaxBytesReader(sw, r.Body, 256*1024)
		next.ServeHTTP(sw, r.WithContext(context.WithValue(ctx, correlationKey, correlation)))
	})
}

const correlationKey contextKey = "pam.correlation"

// sanitizedRoute is a closed route label. Dynamic ids are replaced, and receipt tokens are never
// logged; unknown paths are not echoed because they may contain a bearer secret.
func sanitizedRoute(path string) string {
	switch {
	case path == "/healthz" || path == "/readyz" || path == "/openapi.json" || path == "/docs":
		return path
	case path == "/v1/deletion-receipts" || strings.HasPrefix(path, "/v1/deletion-receipts/"):
		return "/v1/deletion-receipts/{token}"
	case path == "/v1/internal/sweep" || path == "/v1/internal/gmail/push":
		return path
	case path == "/v1/gmail/connect/start" || path == "/v1/gmail/connect/callback" ||
		path == "/v1/gmail/connect/dev/authorize" || path == "/v1/gmail/connect/dev/approve" ||
		path == "/v1/gmail/status" || path == "/v1/gmail/sync" ||
		path == "/v1/gmail/dev/stats" || path == "/v1/gmail/disconnect":
		return path
	case path == "/v1/internal/retention-sweep":
		return path
	case path == "/v1/retention":
		return path
	case strings.HasPrefix(path, "/v1/me/banks/"):
		return "/v1/me/banks/{bankId}"
	case path == "/v1/banks/catalog" || path == "/v1/me/banks" ||
		path == "/v1/onboarding/status" || path == "/v1/onboarding/complete":
		return path
	case strings.HasPrefix(path, "/v1/transactions/"):
		return "/v1/transactions/{id}"
	case strings.HasPrefix(path, "/v1/attachments/"):
		return "/v1/attachments/{id}"
	case strings.HasPrefix(path, "/v1/categories/"):
		return "/v1/categories/{id}"
	case strings.HasPrefix(path, "/v1/import-jobs/"):
		if strings.HasSuffix(path, "/batches") {
			return "/v1/import-jobs/{id}/batches"
		}
		return "/v1/import-jobs/{id}"
	case path == "/v1/category-jobs/enqueue" || path == "/v1/category-jobs/drain" ||
		path == "/v1/category-jobs/":
		// Queue endpoints have no id; folding them into {id} made automatic runs invisible.
		return strings.TrimSuffix(path, "/")
	case strings.HasPrefix(path, "/v1/category-jobs/"):
		return "/v1/category-jobs/{id}"
	case strings.HasPrefix(path, "/v1/analyses/"):
		return "/v1/analyses/{monthId}"
	case path == "/v1/budget-plans":
		return path
	case strings.HasPrefix(path, "/v1/budget-plans/"):
		return "/v1/budget-plans/{monthId}"
	case strings.HasPrefix(path, "/v1/summaries/"):
		return "/v1/summaries/{monthId}"
	case strings.HasPrefix(path, "/v1/deletion-requests/"):
		return "/v1/deletion-requests/{id}"
	case strings.HasPrefix(path, "/v1/admin/"):
		return "/v1/admin/{route}"
	}
	switch path {
	case "/v1/accounts", "/v1/sessions", "/v1/sessions/refresh", "/v1/consents",
		"/v1/me", "/v1/me/fingerprint-key", "/v1/transactions", "/v1/categories",
		"/v1/import-jobs", "/v1/category-jobs", "/v1/category-jobs/enqueue",
		"/v1/category-jobs/drain", "/v1/analyses", "/v1/deletion-requests":
		return path
	}
	return "{unknown}"
}

func correlationOf(r *http.Request) string {
	if v, ok := r.Context().Value(correlationKey).(string); ok {
		return v
	}
	return store.NewID("req")
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = 200
	}
	return w.ResponseWriter.Write(b)
}

func (s *Server) authed(next http.HandlerFunc) http.Handler {
	return s.authenticate(next, false)
}

// authedFull requires a completed-onboarding session. A valid onboarding token gets a stable 403
// with a safe message instead of being treated as unauthenticated, so the client can resume Daftar.
func (s *Server) authedFull(next http.HandlerFunc) http.Handler {
	return s.authed(func(w http.ResponseWriter, r *http.Request) {
		info, _ := authFrom(r)
		if info.Scope != auth.ScopeFull {
			writeError(w, http.StatusForbidden, "onboarding_required",
				"Finish bank onboarding before using this feature", correlationOf(r))
			return
		}
		next(w, r)
	})
}

// authedInactiveAware authenticates without collapsing an inactive account into session_stale, so
// endpoints that must answer 403 account_inactive (Google link) can do so from the handler.
func (s *Server) authedInactiveAware(next http.HandlerFunc) http.Handler {
	return s.authenticate(next, true)
}

func (s *Server) authenticate(next http.HandlerFunc, allowInactive bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := bearerToken(r)
		if token == "" {
			writeError(w, http.StatusUnauthorized, "unauthorized", "Missing or invalid access token", correlationOf(r))
			return
		}
		claims, err := s.Issuer.Parse(token, s.Now())
		if err != nil {
			writeError(w, http.StatusUnauthorized, "unauthorized", "Missing or invalid access token", correlationOf(r))
			return
		}
		state, err := s.Store.SessionState(r.Context(), claims.SID, claims.Subject)
		if err != nil || state.RevokedAt != nil {
			writeError(w, http.StatusUnauthorized, "session_stale", "Session is no longer active", correlationOf(r))
			return
		}
		if state.Status != "ACTIVE" {
			if allowInactive {
				writeError(w, http.StatusForbidden, "account_inactive", "Account is not active", correlationOf(r))
				return
			}
			writeError(w, http.StatusUnauthorized, "session_stale", "Session is no longer active", correlationOf(r))
			return
		}
		if state.AuthVersion != claims.Ver || claims.ExpiresAt == nil ||
			!claims.ExpiresAt.Time.After(s.Now()) || state.ExpiresAt.Before(s.Now()) {
			writeError(w, http.StatusUnauthorized, "session_stale", "Session is no longer active", correlationOf(r))
			return
		}
		if claims.Role != state.Role {
			writeError(w, http.StatusUnauthorized, "session_stale", "Session role changed", correlationOf(r))
			return
		}
		if claims.Scope != state.Scope {
			writeError(w, http.StatusUnauthorized, "session_stale", "Session scope changed", correlationOf(r))
			return
		}
		info := authInfo{OwnerID: claims.Subject, SessionID: claims.SID, Role: state.Role,
			Scope: state.Scope}
		next(w, r.WithContext(context.WithValue(r.Context(), authContextKey, info)))
	})
}

func authFrom(r *http.Request) (authInfo, bool) {
	value := r.Context().Value(authContextKey)
	info, ok := value.(authInfo)
	return info, ok
}

func bearerToken(r *http.Request) string {
	header := strings.TrimSpace(r.Header.Get("Authorization"))
	if header == "" {
		return ""
	}
	parts := strings.Fields(header)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return ""
	}
	return parts[1]
}

type apiError struct {
	Code          string `json:"code"`
	Message       string `json:"message"`
	Retryable     bool   `json:"retryable"`
	CorrelationID string `json:"correlationId"`
}

func writeError(w http.ResponseWriter, status int, code, message, correlation string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(apiError{Code: code, Message: message,
		Retryable: retryable(code), CorrelationID: correlation})
}

func retryable(code string) bool {
	switch code {
	case "rate_limited", "daily_ceiling_reached", "provider_unavailable", "database_unavailable", "internal_error":
		return true
	}
	return false
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func decodeJSON(w http.ResponseWriter, r *http.Request, target any) bool {
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "Request body is not valid JSON", correlationOf(r))
		return false
	}
	return true
}

func isDatabaseUnavailable(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, sql.ErrConnDone) {
		return true
	}
	text := strings.ToLower(err.Error())
	return strings.Contains(text, "connection refused") || strings.Contains(text, "no such host") ||
		strings.Contains(text, "timeout") || strings.Contains(text, "unavailable")
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "uptimeSeconds": 0})
}

func (s *Server) ready(w http.ResponseWriter, r *http.Request) {
	if err := s.Store.DB.PingContext(r.Context()); err != nil {
		writeError(w, http.StatusServiceUnavailable, "database_unavailable", "Database is unavailable", correlationOf(r))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ready"})
}

func clientAddress(r *http.Request) string {
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
