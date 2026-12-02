package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/pam/recap/backend-go/internal/auth"
	"github.com/pam/recap/backend-go/internal/store"
)

type bankImportSupportJSON struct {
	Manual   bool `json:"manual"`
	QRIS     bool `json:"qris"`
	Transfer bool `json:"transfer"`
	BIFast   bool `json:"biFast"`
}

type bankJSON struct {
	BankID        string                `json:"bankId"`
	CatalogID     *string               `json:"catalogId"`
	StableCode    *string               `json:"stableCode"`
	DisplayName   string                `json:"displayName"`
	CustomName    *string               `json:"customName"`
	LabelSnapshot string                `json:"labelSnapshot"`
	SelectedAt    time.Time             `json:"selectedAt"`
	ArchivedAt    *time.Time            `json:"archivedAt"`
	IsActive      bool                  `json:"isActive"`
	ImportSupport bankImportSupportJSON `json:"importSupport"`
}

type bankCatalogJSON struct {
	ID              string                `json:"id"`
	StableCode      string                `json:"stableCode"`
	DisplayName     string                `json:"displayName"`
	Aliases         []string              `json:"aliases"`
	CatalogRevision int                   `json:"catalogRevision"`
	Active          bool                  `json:"active"`
	ImportSupport   bankImportSupportJSON `json:"importSupport"`
}

func importSupportJSON(support store.BankImportSupport) bankImportSupportJSON {
	return bankImportSupportJSON{Manual: support.Manual, QRIS: support.QRIS,
		Transfer: support.Transfer, BIFast: support.BIFast}
}

func nullableValue(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

func bankJSONFromUserBank(bank store.UserBank) bankJSON {
	return bankJSON{
		BankID:        bank.BankID,
		CatalogID:     nullableValue(bank.CatalogID),
		StableCode:    nullableValue(bank.StableCode),
		DisplayName:   bank.DisplayName,
		CustomName:    nullableValue(bank.CustomName),
		LabelSnapshot: bank.LabelSnapshot,
		SelectedAt:    bank.SelectedAt,
		ArchivedAt:    bank.ArchivedAt,
		IsActive:      bank.IsActive(),
		ImportSupport: importSupportJSON(bank.ImportSupport),
	}
}

func userBanksJSON(banks []store.UserBank) []bankJSON {
	out := make([]bankJSON, 0, len(banks))
	for _, bank := range banks {
		out = append(out, bankJSONFromUserBank(bank))
	}
	return out
}

func bankCatalogJSONFromEntry(entry store.BankCatalogEntry) bankCatalogJSON {
	return bankCatalogJSON{
		ID:              entry.ID,
		StableCode:      entry.StableCode,
		DisplayName:     entry.DisplayName,
		Aliases:         entry.Aliases,
		CatalogRevision: entry.CatalogRevision,
		Active:          entry.Active,
		ImportSupport:   importSupportJSON(entry.ImportSupport),
	}
}

func (s *Server) listBankCatalog(w http.ResponseWriter, r *http.Request) {
	limit := 0
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 100 {
			writeError(w, http.StatusBadRequest, "invalid_request",
				"limit must be 1..100", correlationOf(r))
			return
		}
		limit = parsed
	}
	entries, next, err := s.Store.ListBankCatalog(r.Context(), r.URL.Query().Get("q"),
		limit, r.URL.Query().Get("cursor"))
	if err != nil {
		if errors.Is(err, store.ErrInvalidCursor) {
			writeError(w, http.StatusBadRequest, "invalid_request", "cursor is invalid",
				correlationOf(r))
			return
		}
		s.databaseOrInternal(w, r, err)
		return
	}
	items := make([]bankCatalogJSON, 0, len(entries))
	for _, entry := range entries {
		items = append(items, bankCatalogJSONFromEntry(entry))
	}
	var nextCursor any
	if next != "" {
		nextCursor = next
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "nextCursor": nextCursor})
}

func (s *Server) listUserBanks(w http.ResponseWriter, r *http.Request) {
	info, _ := authFrom(r)
	includeArchived := false
	switch strings.ToLower(strings.TrimSpace(r.URL.Query().Get("includeArchived"))) {
	case "", "false", "0":
	case "true", "1":
		includeArchived = true
	default:
		writeError(w, http.StatusBadRequest, "invalid_request",
			"includeArchived must be a boolean", correlationOf(r))
		return
	}
	banks, err := s.Store.ListUserBanks(r.Context(), info.OwnerID, includeArchived)
	if err != nil {
		s.databaseOrInternal(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": userBanksJSON(banks)})
}

type addBankRequest struct {
	CatalogID  string `json:"catalogId"`
	CustomName string `json:"customName"`
}

func (s *Server) addUserBank(w http.ResponseWriter, r *http.Request) {
	var body addBankRequest
	if !decodeJSON(w, r, &body) {
		return
	}
	info, _ := authFrom(r)
	bank, created, err := s.Store.AddUserBank(r.Context(), info.OwnerID,
		store.BankSelection{CatalogID: body.CatalogID, CustomName: body.CustomName})
	if err != nil {
		s.writeBankError(w, r, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeJSON(w, status, bankJSONFromUserBank(bank))
}

type updateBankRequest struct {
	CustomName *string `json:"customName"`
	Archived   *bool   `json:"archived"`
}

func (s *Server) updateUserBank(w http.ResponseWriter, r *http.Request) {
	var body updateBankRequest
	if !decodeJSON(w, r, &body) {
		return
	}
	info, _ := authFrom(r)
	if body.Archived != nil && *body.Archived && info.Scope != auth.ScopeFull {
		writeError(w, http.StatusForbidden, "onboarding_required",
			"Finish bank onboarding before archiving a bank", correlationOf(r))
		return
	}
	bank, err := s.Store.UpdateUserBank(r.Context(), info.OwnerID,
		r.PathValue("bankId"), body.CustomName, body.Archived)
	if err != nil {
		s.writeBankError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, bankJSONFromUserBank(bank))
}

func (s *Server) writeBankError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, store.ErrInvalidBankSelection):
		writeError(w, http.StatusBadRequest, "invalid_bank_selection",
			"Bank selection is invalid", correlationOf(r))
	case errors.Is(err, store.ErrLastActiveBank):
		writeError(w, http.StatusConflict, "last_active_bank",
			"Cannot archive the last active bank", correlationOf(r))
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "Bank not found", correlationOf(r))
	case errors.Is(err, store.ErrDeletionInProgress):
		writeError(w, http.StatusConflict, "conflict", "Account deletion is in progress",
			correlationOf(r))
	default:
		s.databaseOrInternal(w, r, err)
	}
}
