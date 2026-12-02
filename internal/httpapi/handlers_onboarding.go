package httpapi

import (
	"errors"
	"net/http"
	"strings"

	"github.com/pam/recap/backend-go/internal/auth"
	"github.com/pam/recap/backend-go/internal/store"
)

type onboardingBankRequest struct {
	CatalogID  string `json:"catalogId"`
	CustomName string `json:"customName"`
}

type onboardingCompleteRequest struct {
	Banks       []onboardingBankRequest `json:"banks"`
	GmailChoice string                  `json:"gmailChoice"`
}

// completeOnboarding commits the bank selections and upgrades the current session in one store
// transaction, then mints a fresh full-scope access token for that same session. The refresh token
// is intentionally left untouched: completion never creates a second session family.
func (s *Server) completeOnboarding(w http.ResponseWriter, r *http.Request) {
	var body onboardingCompleteRequest
	if !decodeJSON(w, r, &body) {
		return
	}
	choice := strings.ToUpper(strings.TrimSpace(body.GmailChoice))
	if choice != "" && choice != "CONNECT" && choice != "SKIP" {
		writeError(w, http.StatusBadRequest, "invalid_request",
			"gmailChoice must be CONNECT or SKIP", correlationOf(r))
		return
	}
	info, _ := authFrom(r)
	selections := make([]store.BankSelection, 0, len(body.Banks))
	for _, selection := range body.Banks {
		selections = append(selections, store.BankSelection{
			CatalogID: selection.CatalogID, CustomName: selection.CustomName,
		})
	}
	result, err := s.Store.CompleteOnboarding(r.Context(), info.OwnerID, info.SessionID,
		selections, s.Now())
	if err != nil {
		switch {
		case errors.Is(err, store.ErrOnboardingBankRequired):
			writeError(w, http.StatusBadRequest, "onboarding_bank_required",
				"At least one bank is required", correlationOf(r))
		case errors.Is(err, store.ErrInvalidBankSelection):
			writeError(w, http.StatusBadRequest, "invalid_bank_selection",
				"Bank selection is invalid", correlationOf(r))
		case errors.Is(err, store.ErrNotFound):
			writeError(w, http.StatusNotFound, "not_found", "Session not found", correlationOf(r))
		case errors.Is(err, store.ErrDeletionInProgress):
			writeError(w, http.StatusConflict, "conflict", "Account deletion is in progress",
				correlationOf(r))
		default:
			s.databaseOrInternal(w, r, err)
		}
		return
	}
	user, err := s.Store.GetUser(r.Context(), info.OwnerID)
	if err != nil {
		s.databaseOrInternal(w, r, err)
		return
	}
	access, expires, err := s.Issuer.Issue(info.OwnerID, user.Role, user.AuthVersion,
		info.SessionID, auth.ScopeFull, s.Now())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Unexpected error",
			correlationOf(r))
		return
	}
	// gmailChoice is a UI hint only. It never writes GMAIL_READ or AI consent; the client must
	// still complete the separate Gmail connect/consent flow after entering Beranda.
	writeJSON(w, http.StatusOK, map[string]any{
		"registrationCompleted":   true,
		"registrationCompletedAt": result.CompletedAt,
		"sessionScope":            auth.ScopeFull,
		"accessToken":             access,
		"accessExpiresAt":         expires,
		"banks":                   userBanksJSON(result.Banks),
	})
}

func (s *Server) onboardingStatus(w http.ResponseWriter, r *http.Request) {
	info, _ := authFrom(r)
	status, err := s.Store.OnboardingStatus(r.Context(), info.OwnerID)
	if err != nil {
		s.databaseOrInternal(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"registrationRequired":    status.RegistrationRequired,
		"registrationCompletedAt": status.CompletedAt,
		"banks":                   userBanksJSON(status.Banks),
	})
}
