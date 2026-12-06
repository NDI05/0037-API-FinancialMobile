package httpapi

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/pam/recap/backend-go/internal/auth"
	"github.com/pam/recap/backend-go/internal/retention"
	"github.com/pam/recap/backend-go/internal/store"
)

type consentRequest struct {
	Purpose       string `json:"purpose"`
	Decision      string `json:"decision"`
	NoticeVersion string `json:"noticeVersion"`
}

func (s *Server) appendConsent(w http.ResponseWriter, r *http.Request) {
	var body consentRequest
	if !decodeJSON(w, r, &body) {
		return
	}
	if body.Purpose != "GMAIL_READ" && body.Purpose != "AI_PROCESSING" && body.Purpose != "AI_CATEGORIZATION" {
		writeError(w, http.StatusBadRequest, "invalid_request", "purpose is invalid", correlationOf(r))
		return
	}
	if body.Decision != "GRANTED" && body.Decision != "DECLINED" && body.Decision != "WITHDRAWN" {
		writeError(w, http.StatusBadRequest, "invalid_request", "decision is invalid", correlationOf(r))
		return
	}
	if body.NoticeVersion == "" || len(body.NoticeVersion) > 32 {
		writeError(w, http.StatusBadRequest, "invalid_request", "noticeVersion is invalid", correlationOf(r))
		return
	}
	info, _ := authFrom(r)
	record, err := s.Store.AppendConsent(r.Context(), info.OwnerID, body.Purpose, body.Decision,
		body.NoticeVersion, s.Now())
	if err != nil {
		s.databaseOrInternal(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"id": record.ID, "purpose": record.Purpose, "decision": record.Decision,
		"noticeVersion": record.NoticeVersion, "decidedAt": record.CreatedAt,
	})
}

func (s *Server) listConsents(w http.ResponseWriter, r *http.Request) {
	info, _ := authFrom(r)
	consents, err := s.Store.ListConsents(r.Context(), info.OwnerID, 100)
	if err != nil {
		s.databaseOrInternal(w, r, err)
		return
	}
	items := make([]map[string]any, 0, len(consents))
	for _, consent := range consents {
		items = append(items, map[string]any{
			"id": consent.ID, "purpose": consent.Purpose, "decision": consent.Decision,
			"noticeVersion": consent.NoticeVersion, "decidedAt": consent.CreatedAt,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"consents": items})
}

// --- categories -----------------------------------------------------------------------------

type categoryCreate struct {
	Code       string         `json:"code"`
	Label      string         `json:"label"`
	Kind       string         `json:"kind"`
	Color      string         `json:"color"`
	Attributes map[string]any `json:"attributes"`
}

type categoryPatch struct {
	Label      *string         `json:"label"`
	Kind       *string         `json:"kind"`
	Color      *string         `json:"color"`
	Attributes *map[string]any `json:"attributes"`
	Revision   int             `json:"revision"`
}

func (s *Server) listCategories(w http.ResponseWriter, r *http.Request) {
	info, _ := authFrom(r)
	query := r.URL.Query()
	limit, _ := strconv.Atoi(query.Get("limit"))
	kind := strings.ToUpper(strings.TrimSpace(query.Get("kind")))
	if kind != "" && !validCategoryKind(kind) {
		writeError(w, http.StatusBadRequest, "invalid_request",
			"kind must be one of INCOME, EXPENSE, TRANSFER, UNCATEGORIZED", correlationOf(r))
		return
	}
	// limit<=0 means the store default (50); >100 is clamped to 100.
	page, err := s.Store.ListCategories(r.Context(), info.OwnerID, query.Get("q"), kind, limit,
		query.Get("cursor"))
	if err != nil {
		if errors.Is(err, store.ErrInvalidCursor) {
			writeError(w, http.StatusBadRequest, "invalid_cursor",
				"cursor was issued for a different query; restart from the first page", correlationOf(r))
			return
		}
		s.databaseOrInternal(w, r, err)
		return
	}
	response := map[string]any{
		"categories": categoriesJSON(page.Items),
		"search":     map[string]any{"scanned": page.Scanned, "truncated": false},
	}
	if page.NextCursor != "" {
		response["nextCursor"] = page.NextCursor
	}
	writeJSON(w, http.StatusOK, response)
}

func validCategoryKind(kind string) bool {
	switch kind {
	case "INCOME", "EXPENSE", "TRANSFER", "UNCATEGORIZED":
		return true
	}
	return false
}

func (s *Server) createCategory(w http.ResponseWriter, r *http.Request) {
	var body categoryCreate
	if !decodeJSON(w, r, &body) {
		return
	}
	info, _ := authFrom(r)
	category, err := s.Store.CreateCategory(r.Context(), info.OwnerID, store.CategoryInput{
		Code: body.Code, Label: body.Label, Kind: body.Kind, Color: body.Color,
		Attributes: body.Attributes,
	}, s.Now())
	if err != nil {
		s.mapWriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, categoryJSON(category))
}

func (s *Server) getCategory(w http.ResponseWriter, r *http.Request) {
	info, _ := authFrom(r)
	category, err := s.Store.GetCategory(r.Context(), info.OwnerID, r.PathValue("id"))
	if err != nil {
		s.mapWriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, categoryJSON(category))
}

func (s *Server) updateCategory(w http.ResponseWriter, r *http.Request) {
	var body categoryPatch
	if !decodeJSON(w, r, &body) {
		return
	}
	if body.Revision == 0 {
		body.Revision = revisionHeader(r)
	}
	info, _ := authFrom(r)
	category, err := s.Store.UpdateCategory(r.Context(), info.OwnerID, r.PathValue("id"),
		store.CategoryPatch{Label: body.Label, Kind: body.Kind, Color: body.Color,
			Attributes: body.Attributes, Revision: body.Revision}, s.Now())
	if err != nil {
		s.mapWriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, categoryJSON(category))
}

func (s *Server) deleteCategory(w http.ResponseWriter, r *http.Request) {
	info, _ := authFrom(r)
	err := s.Store.DeleteCategory(r.Context(), info.OwnerID, r.PathValue("id"),
		r.URL.Query().Get("reassignTo"), s.Now())
	if err != nil {
		s.mapWriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func categoriesJSON(categories []store.Category) []map[string]any {
	out := make([]map[string]any, 0, len(categories))
	for _, category := range categories {
		out = append(out, categoryJSON(category))
	}
	return out
}

func categoryJSON(category store.Category) map[string]any {
	return map[string]any{
		"id": category.ID, "code": category.Code, "label": category.Label,
		"kind": category.Kind, "color": category.Color, "isBuiltin": category.IsBuiltin,
		"attributes": category.Attributes, "revision": category.Revision,
		"createdAt": category.CreatedAt, "updatedAt": category.UpdatedAt,
	}
}

// --- transactions ---------------------------------------------------------------------------

type transactionCreate struct {
	CategoryID         string         `json:"categoryId"`
	Direction          string         `json:"direction"`
	Source             string         `json:"source"`
	BankID             string         `json:"bankId"`
	MethodCode         string         `json:"methodCode"`
	AmountMinor        int64          `json:"amountMinor"`
	Currency           string         `json:"currency"`
	EventAt            string         `json:"eventAt"`
	Fingerprint        string         `json:"fingerprint"`
	ParserVersion      string         `json:"parserVersion"`
	ParserConfidence   float64        `json:"parserConfidence"`
	CategoryOrigin     string         `json:"categoryOrigin"`
	Description        string         `json:"description"`
	MerchantLabel      string         `json:"merchantLabel"`
	Note               string         `json:"note"`
	Attributes         map[string]any `json:"attributes"`
	IsInternalTransfer bool           `json:"isInternalTransfer"`
	LinkedRefundOf     string         `json:"linkedRefundOf"`
}

type transactionPatch struct {
	CategoryID          *string         `json:"categoryId"`
	BankID              *string         `json:"bankId"`
	MethodCode          *string         `json:"methodCode"`
	Description         *string         `json:"description"`
	MerchantLabel       *string         `json:"merchantLabel"`
	ExpectedFingerprint *string         `json:"expectedFingerprint"`
	SourceRef           *string         `json:"sourceRef"`
	Note                *string         `json:"note"`
	Attributes          *map[string]any `json:"attributes"`
	IsInternalTransfer  *bool           `json:"isInternalTransfer"`
	LinkedRefundOf      *string         `json:"linkedRefundOf"`
	Revision            int             `json:"revision"`
}

func (s *Server) createTransaction(w http.ResponseWriter, r *http.Request) {
	var body transactionCreate
	if !decodeJSON(w, r, &body) {
		return
	}
	idempotencyKey := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if !validIdempotencyKey(idempotencyKey) {
		writeError(w, http.StatusBadRequest, "invalid_request", "Idempotency-Key is required (1..200 printable characters)", correlationOf(r))
		return
	}
	eventAt, err := time.Parse(time.RFC3339, body.EventAt)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "eventAt must be RFC3339", correlationOf(r))
		return
	}
	// Reject expired requests before replay lookup. The idempotent store checks the full
	// window for new writes while preserving exact retries of already committed records.
	if !s.retainNotExpired(w, r, eventAt) {
		return
	}
	if body.Currency == "" {
		body.Currency = "IDR"
	}
	if body.Source == "" {
		body.Source = "MANUAL"
	}
	if body.CategoryOrigin == "" {
		body.CategoryOrigin = "USER"
	}
	body.EventAt = eventAt.UTC().Format(time.RFC3339)
	// Hash the normalized request, not the raw bytes: whitespace/field order must not change identity.
	requestHash := hashTransactionRequest(body)
	info, _ := authFrom(r)
	result, err := s.Store.CreateTransactionIdempotent(r.Context(), info.OwnerID, idempotencyKey,
		requestHash, store.TransactionInput{
			CategoryID: body.CategoryID, Direction: body.Direction, Source: body.Source,
			BankID: body.BankID, MethodCode: body.MethodCode,
			AmountMinor: body.AmountMinor, Currency: body.Currency, EventAt: eventAt,
			Fingerprint: body.Fingerprint, ParserVersion: body.ParserVersion,
			ParserConfidence: body.ParserConfidence, CategoryOrigin: body.CategoryOrigin,
			Description: body.Description, MerchantLabel: body.MerchantLabel, Note: body.Note,
			Attributes: body.Attributes, IsInternalTransfer: body.IsInternalTransfer,
			LinkedRefundOf: body.LinkedRefundOf,
		}, s.Now())
	if err != nil {
		s.mapWriteError(w, r, err)
		return
	}
	w.Header().Set("Idempotency-Replayed", strconv.FormatBool(result.Replayed))
	status := http.StatusCreated
	if result.Replayed {
		status = http.StatusOK
	}
	writeJSON(w, status, transactionJSON(result.Transaction))
}

func validIdempotencyKey(key string) bool {
	if len(key) == 0 || len(key) > 200 {
		return false
	}
	for _, r := range key {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

func hashTransactionRequest(body transactionCreate) string {
	// An exact retry from a client that predates the bank dimension must keep its old hash, or an
	// already-recorded Idempotency-Key would turn into a false 409 after deployment.
	var raw []byte
	if body.BankID == "" && body.MethodCode == "" {
		legacy := struct {
			CategoryID         string         `json:"categoryId"`
			Direction          string         `json:"direction"`
			Source             string         `json:"source"`
			AmountMinor        int64          `json:"amountMinor"`
			Currency           string         `json:"currency"`
			EventAt            string         `json:"eventAt"`
			Fingerprint        string         `json:"fingerprint"`
			ParserVersion      string         `json:"parserVersion"`
			ParserConfidence   float64        `json:"parserConfidence"`
			CategoryOrigin     string         `json:"categoryOrigin"`
			Description        string         `json:"description"`
			MerchantLabel      string         `json:"merchantLabel"`
			Note               string         `json:"note"`
			Attributes         map[string]any `json:"attributes"`
			IsInternalTransfer bool           `json:"isInternalTransfer"`
			LinkedRefundOf     string         `json:"linkedRefundOf"`
		}{body.CategoryID, body.Direction, body.Source, body.AmountMinor, body.Currency,
			body.EventAt, body.Fingerprint, body.ParserVersion, body.ParserConfidence,
			body.CategoryOrigin, body.Description, body.MerchantLabel, body.Note, body.Attributes,
			body.IsInternalTransfer, body.LinkedRefundOf}
		raw, _ = json.Marshal(legacy)
	} else {
		raw, _ = json.Marshal(body)
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func (s *Server) listTransactions(w http.ResponseWriter, r *http.Request) {
	info, _ := authFrom(r)
	query := r.URL.Query()
	monthID := query.Get("month")
	if !s.retainMonth(w, r, monthID) {
		return
	}
	day := query.Get("day")
	if day != "" && !s.retainDay(w, r, monthID, day) {
		return
	}
	limit, _ := strconv.Atoi(query.Get("limit"))
	page, err := s.Store.ListTransactions(r.Context(), info.OwnerID, monthID, day,
		query.Get("categoryId"), query.Get("direction"), query.Get("source"), query.Get("bankId"),
		query.Get("q"), limit, query.Get("cursor"))
	if err != nil {
		s.mapWriteError(w, r, err)
		return
	}
	items := make([]map[string]any, 0, len(page.Items))
	for _, transaction := range page.Items {
		items = append(items, transactionJSON(transaction))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": items, "nextCursor": nullString(page.NextCursor),
		"search": map[string]any{"scanned": page.Scanned, "truncated": page.Truncated},
	})
}

func (s *Server) getTransaction(w http.ResponseWriter, r *http.Request) {
	info, _ := authFrom(r)
	transaction, err := s.Store.GetTransaction(r.Context(), info.OwnerID, r.PathValue("id"))
	if err != nil {
		s.mapWriteError(w, r, err)
		return
	}
	// Expired rows are only reachable by direct id until the next cleanup run; keep them out of
	// the API surface in the meantime so the policy holds at every read.
	if !s.retainNotExpired(w, r, transaction.EventAt) {
		return
	}
	writeJSON(w, http.StatusOK, transactionJSON(transaction))
}

func (s *Server) updateTransaction(w http.ResponseWriter, r *http.Request) {
	var body transactionPatch
	if !decodeJSON(w, r, &body) {
		return
	}
	if body.Revision == 0 {
		body.Revision = revisionHeader(r)
	}
	info, _ := authFrom(r)
	current, err := s.Store.GetTransaction(r.Context(), info.OwnerID, r.PathValue("id"))
	if err != nil {
		s.mapWriteError(w, r, err)
		return
	}
	if !s.retainNotExpired(w, r, current.EventAt) {
		return
	}
	transaction, err := s.Store.UpdateTransaction(r.Context(), info.OwnerID, r.PathValue("id"),
		store.TransactionPatch{CategoryID: body.CategoryID, BankID: body.BankID,
			MethodCode: body.MethodCode, Description: body.Description,
			MerchantLabel: body.MerchantLabel, ExpectedFingerprint: body.ExpectedFingerprint,
			SourceRef: body.SourceRef, Note: body.Note, Attributes: body.Attributes,
			IsInternalTransfer: body.IsInternalTransfer, LinkedRefundOf: body.LinkedRefundOf,
			Revision: body.Revision}, s.Now())
	if err != nil {
		s.mapWriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, transactionJSON(transaction))
}

func (s *Server) deleteTransaction(w http.ResponseWriter, r *http.Request) {
	info, _ := authFrom(r)
	current, err := s.Store.GetTransaction(r.Context(), info.OwnerID, r.PathValue("id"))
	if err != nil {
		s.mapWriteError(w, r, err)
		return
	}
	if !s.retainNotExpired(w, r, current.EventAt) {
		return
	}
	// Optional compare-and-swap: ?revision=N or If-Match: "N". Without either the historical
	// unconditional delete still works for older clients; a value of 0 is a real guard.
	expected := -1
	if r.Header.Get("If-Match") != "" {
		expected = revisionHeader(r)
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("revision")); raw != "" {
		expected, _ = strconv.Atoi(raw)
	}
	if err := s.Store.DeleteTransaction(r.Context(), info.OwnerID, r.PathValue("id"),
		expected, s.Now()); err != nil {
		s.mapWriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func transactionJSON(t store.Transaction) map[string]any {
	return map[string]any{
		"id": t.ID, "categoryId": nullString(t.CategoryID), "categoryCode": t.CategoryCode,
		"categoryKind": t.CategoryKind, "direction": t.Direction, "source": t.Source,
		"bankId": nullString(t.BankID), "methodCode": nullString(t.MethodCode),
		"amountMinor": t.AmountMinor, "currency": t.Currency, "eventAt": t.EventAt,
		"monthId": t.MonthID, "fingerprint": t.Fingerprint, "parserVersion": t.ParserVersion,
		"parserConfidence": t.ParserConfidence, "categoryOrigin": func() string {
			if t.ClassifierOrigin != "" {
				return t.ClassifierOrigin
			}
			return t.CategoryOrigin
		}(), "categoryConfidence": t.CategoryConfidence,
		"categoryRuleVersion": t.CategoryRuleVersion, "categoryReason": t.CategoryReason,
		"categoryTaxonomyVersion": t.CategoryTaxonomyVersion,
		"description":             t.Sensitive.Description, "merchantLabel": t.Sensitive.MerchantLabel,
		"note": t.Sensitive.Note, "attributes": t.Sensitive.Attributes,
		"isInternalTransfer": t.IsInternalTransfer, "linkedRefundOf": nullString(t.LinkedRefundOf),
		"revision": t.Revision, "createdAt": t.CreatedAt, "updatedAt": t.UpdatedAt,
		"deletedAt": t.DeletedAt,
	}
}

// --- summaries ------------------------------------------------------------------------------

type putSummaryRequest struct {
	InputRevision int            `json:"inputRevision"`
	Payload       map[string]any `json:"payload"`
}

func (s *Server) putSummary(w http.ResponseWriter, r *http.Request) {
	var body putSummaryRequest
	if !decodeJSON(w, r, &body) {
		return
	}
	monthID := r.PathValue("monthID")
	if !s.retainMonth(w, r, monthID) {
		return
	}
	info, _ := authFrom(r)
	bankID, ok := s.ownerBankParam(w, r, info.OwnerID, r.URL.Query().Get("bankId"))
	if !ok {
		return
	}
	if payloadBank, _ := body.Payload["bankId"].(string); payloadBank != "" && payloadBank != bankID {
		writeError(w, http.StatusBadRequest, "invalid_request", "payload.bankId must match the query", correlationOf(r))
		return
	}
	if payloadMonth, _ := body.Payload["monthId"].(string); payloadMonth != "" && payloadMonth != monthID {
		writeError(w, http.StatusBadRequest, "invalid_request", "payload.monthId must match the path", correlationOf(r))
		return
	}
	if pending, err := s.Store.HasPendingDeletion(r.Context(), info.OwnerID); err == nil && pending {
		writeError(w, http.StatusConflict, "deletion_in_progress", "A deletion request is in progress", correlationOf(r))
		return
	}
	stored, err := s.Store.UpsertSummary(r.Context(), info.OwnerID, monthID, bankID, body.InputRevision,
		body.Payload, s.Now())
	if err != nil {
		s.mapWriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"monthId": stored.MonthID, "bankId": nullString(stored.BankID),
		"inputRevision": stored.InputRevision,
		"coverage":      stored.Coverage, "updatedAt": stored.UpdatedAt,
	})
}

func (s *Server) getSummary(w http.ResponseWriter, r *http.Request) {
	monthID := r.PathValue("monthID")
	if !s.retainMonth(w, r, monthID) {
		return
	}
	info, _ := authFrom(r)
	bankID, ok := s.ownerBankParam(w, r, info.OwnerID, r.URL.Query().Get("bankId"))
	if !ok {
		return
	}
	computed, err := s.Store.ComputeSummaryForBank(r.Context(), info.OwnerID, monthID, bankID, s.Now())
	if err != nil {
		s.mapWriteError(w, r, err)
		return
	}
	// freshness describes the relationship between the live aggregate and the last client-uploaded
	// summary (PUT /v1/summaries/{monthID}):
	//   CURRENT    - no stored payload, or the stored payload has the current month revision;
	//   STALE      - a stored payload is behind the live rows and should be refreshed;
	//   HISTORICAL - the stored payload is ahead of the server rows (for example a restored or
	//                client-side historical snapshot); it must not be treated as current.
	freshness := "CURRENT"
	response := map[string]any{
		"monthId": computed.MonthID, "bankId": nullString(computed.BankID),
		"inputRevision":   computed.InputRevision,
		"currentRevision": computed.InputRevision,
		"coverage":        computed.Coverage, "freshness": freshness,
		"grossInflowMinor":  computed.GrossInflowMinor,
		"grossOutflowMinor": computed.GrossOutflowMinor, "netMinor": computed.NetMinor,
		"classifiedIncomeMinor":  computed.ClassifiedIncomeMinor,
		"classifiedExpenseMinor": computed.ClassifiedExpenseMinor,
		"transactionCount":       computed.TransactionCount, "manualEntryCount": computed.ManualEntryCount,
		"uncategorizedCount": computed.UncategorizedCount,
		"categorizedCount":   computed.CategorizedCount,
		"refundMinor":        computed.RefundMinor, "refundCount": computed.RefundCount,
		"transferInMinor": computed.TransferInMinor, "transferOutMinor": computed.TransferOutMinor,
		"transferCount": computed.TransferCount, "categoryTotals": computed.CategoryTotals,
		"generatedAt": computed.GeneratedAt, "emailDerived": true,
	}
	previousID := store.PreviousMonthID(monthID)
	previous, previousErr := s.Store.ComputeSummaryForBank(r.Context(), info.OwnerID, previousID,
		bankID, s.Now())
	switch {
	case previousErr == nil:
		response["previousMonth"] = map[string]any{
			"monthId": previous.MonthID, "netMinor": previous.NetMinor,
			"classifiedIncomeMinor":  previous.ClassifiedIncomeMinor,
			"classifiedExpenseMinor": previous.ClassifiedExpenseMinor,
			"transactionCount":       previous.TransactionCount,
		}
	case errors.Is(previousErr, retention.ErrOutsideRetention):
		response["previousMonth"] = nil
	default:
		s.databaseOrInternal(w, r, previousErr)
		return
	}
	stored, storedErr := s.Store.GetStoredSummary(r.Context(), info.OwnerID, monthID, bankID)
	switch {
	case storedErr == nil:
		switch {
		case stored.InputRevision < computed.InputRevision:
			freshness = "STALE"
		case stored.InputRevision > computed.InputRevision:
			freshness = "HISTORICAL"
		}
		response["freshness"] = freshness
		response["payload"] = stored.Payload
		response["storedInputRevision"] = stored.InputRevision
		response["storedCoverage"] = stored.Coverage
		response["storedUpdatedAt"] = stored.UpdatedAt
	case !errors.Is(storedErr, store.ErrNotFound):
		s.databaseOrInternal(w, r, storedErr)
		return
	}
	writeJSON(w, http.StatusOK, response)
}

// revisionHeader reads the optional optimistic-concurrency revision from If-Match.
func revisionHeader(r *http.Request) int {
	raw := strings.Trim(r.Header.Get("If-Match"), `"`)
	value, _ := strconv.Atoi(raw)
	return value
}

// ownerBankParam resolves an optional bankId filter. Empty keeps the legacy all-banks view; a bank
// id the owner does not own is rejected with the same response as an unknown selection.
func (s *Server) ownerBankParam(w http.ResponseWriter, r *http.Request, ownerID, raw string) (string, bool) {
	bankID := strings.TrimSpace(raw)
	if bankID == "" {
		return "", true
	}
	if _, err := s.Store.GetUserBank(r.Context(), ownerID, bankID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusBadRequest, "invalid_bank_selection",
				"Bank selection is invalid", correlationOf(r))
			return "", false
		}
		s.databaseOrInternal(w, r, err)
		return "", false
	}
	return bankID, true
}

func (s *Server) mapWriteError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, retention.ErrOutsideRetention) {
		// Store-level policy rejection: safe 400, never a 500.
		s.writeOutsideRetention(w, r)
		return
	}
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "Not found", correlationOf(r))
	case errors.Is(err, store.ErrConflict), errors.Is(err, store.ErrCategoryInUse):
		writeError(w, http.StatusConflict, "conflict", err.Error(), correlationOf(r))
	case errors.Is(err, store.ErrBuiltinCategory):
		writeError(w, http.StatusForbidden, "builtin_category", err.Error(), correlationOf(r))
	case errors.Is(err, store.ErrRevisionConflict):
		writeError(w, http.StatusConflict, "revision_conflict", "Revision changed", correlationOf(r))
	case errors.Is(err, store.ErrDeletionInProgress):
		writeError(w, http.StatusConflict, "deletion_in_progress", "A deletion request is in progress", correlationOf(r))
	case errors.Is(err, store.ErrIdempotencyConflict):
		writeError(w, http.StatusConflict, "idempotency_conflict", "This Idempotency-Key was already used with a different body", correlationOf(r))
	case errors.Is(err, store.ErrLastAdmin):
		writeError(w, http.StatusConflict, "last_admin", "The last active admin cannot be changed", correlationOf(r))
	case errors.Is(err, store.ErrSelfAdminChange):
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error(), correlationOf(r))
	case errors.Is(err, store.ErrInvitationUsed):
		writeError(w, http.StatusConflict, "invitation_used", "Invitation was already used", correlationOf(r))
	case errors.Is(err, store.ErrInvitationExpired):
		writeError(w, http.StatusGone, "invitation_expired", "Invitation expired", correlationOf(r))
	case errors.Is(err, store.ErrInvitationInvalid):
		writeError(w, http.StatusBadRequest, "invalid_invitation", "Invitation is invalid", correlationOf(r))
	case errors.Is(err, store.ErrFingerprintMismatch), errors.Is(err, store.ErrIdentityMismatch):
		writeError(w, http.StatusConflict, "identity_conflict", err.Error(), correlationOf(r))
	case errors.Is(err, store.ErrFingerprintRequired), errors.Is(err, store.ErrSourceRefRequired),
		errors.Is(err, store.ErrInvalidMerchantLabel):
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error(), correlationOf(r))
	case errors.Is(err, store.ErrInvalidCursor):
		writeError(w, http.StatusBadRequest, "invalid_cursor",
			"cursor was issued for a different query; restart from the first page", correlationOf(r))
	case errors.Is(err, store.ErrManualBankRequired):
		writeError(w, http.StatusBadRequest, "bank_required",
			"A bank is required for a manual transaction", correlationOf(r))
	case errors.Is(err, store.ErrInvalidBankSelection):
		writeError(w, http.StatusBadRequest, "invalid_bank_selection",
			"Bank selection is invalid", correlationOf(r))
	case errors.Is(err, store.ErrInvalidMethodCode):
		writeError(w, http.StatusBadRequest, "invalid_method_code",
			"methodCode must be QRIS, TRANSFER or BI_FAST", correlationOf(r))
	default:
		// Validation errors from the store are client errors, not 500s.
		message := err.Error()
		if strings.Contains(message, "must") || strings.Contains(message, "invalid") ||
			strings.Contains(message, "required") || strings.Contains(message, "exceed") ||
			strings.Contains(message, "only IDR") {
			writeError(w, http.StatusBadRequest, "invalid_request", message, correlationOf(r))
			return
		}
		s.databaseOrInternal(w, r, err)
	}
}

// --- deletion -------------------------------------------------------------------------------

type deletionCreateRequest struct {
	Password      string `json:"password"`
	GoogleIDToken string `json:"googleIdToken"`
	GoogleNonce   string `json:"googleNonce"`
	Confirmation  string `json:"confirmation"`
}

func (s *Server) createDeletion(w http.ResponseWriter, r *http.Request) {
	var body deletionCreateRequest
	if !decodeJSON(w, r, &body) {
		return
	}
	if body.Confirmation != "DELETE_WORKSPACE" {
		writeError(w, http.StatusBadRequest, "confirmation_required",
			"Explicit confirmation DELETE_WORKSPACE is required", correlationOf(r))
		return
	}
	info, _ := authFrom(r)
	user, err := s.Store.GetUser(r.Context(), info.OwnerID)
	if err != nil {
		s.databaseOrInternal(w, r, err)
		return
	}
	// A linked Google identity is the stronger reauthentication proof. Password fallback remains
	// only for legacy/password accounts (and for a linked account while SSO is not configured), so
	// a Google-only account can never be deleted with a password it does not have.
	identity, identityErr := s.Store.GetGoogleIdentityByOwner(r.Context(), info.OwnerID)
	if identityErr != nil && !errors.Is(identityErr, store.ErrGoogleIdentityNotLinked) {
		s.databaseOrInternal(w, r, identityErr)
		return
	}
	googleLinked := identityErr == nil
	googleConfigured := s.GoogleSSO != nil && s.Config.GoogleSSO.Enabled
	if googleLinked && googleConfigured {
		body.GoogleIDToken = strings.TrimSpace(body.GoogleIDToken)
		body.GoogleNonce = strings.TrimSpace(body.GoogleNonce)
		if body.GoogleIDToken == "" || body.GoogleNonce == "" ||
			len(body.GoogleIDToken) > googleTokenMax || len(body.GoogleNonce) > googleNonceMax {
			writeError(w, http.StatusBadRequest, "reauth_required",
				"Google reauthentication is required", correlationOf(r))
			return
		}
		if err := s.Store.ConsumeGoogleNonce(r.Context(), body.GoogleNonce, s.Now()); err != nil {
			writeError(w, http.StatusForbidden, "reauth_failed",
				"Google reauthentication failed", correlationOf(r))
			return
		}
		claims, err := s.GoogleSSO.Verify(r.Context(), body.GoogleIDToken, body.GoogleNonce)
		if err != nil || claims.Issuer != identity.Issuer || claims.Subject != identity.Subject {
			writeError(w, http.StatusForbidden, "reauth_failed",
				"Google reauthentication failed", correlationOf(r))
			return
		}
	} else {
		if body.Password == "" {
			writeError(w, http.StatusBadRequest, "reauth_required", "Password reauthentication is required", correlationOf(r))
			return
		}
		account, err := s.Store.FindAccountByEmail(r.Context(), user.Email)
		if err != nil {
			s.databaseOrInternal(w, r, err)
			return
		}
		ok, err := auth.VerifyPassword(body.Password, account.Salt, account.PasswordHash, account.KDF)
		if err != nil || !ok {
			writeError(w, http.StatusForbidden, "reauth_failed", "Password reauthentication failed", correlationOf(r))
			return
		}
	}
	receipt := store.NewID("receipt") + store.NewID("receipt")
	receiptHash := sha256.Sum256([]byte(receipt))
	record, err := s.Store.CreateOrGetDeletion(r.Context(), info.OwnerID,
		hex.EncodeToString(receiptHash[:]), s.Now())
	if err != nil {
		if errors.Is(err, store.ErrLastAdmin) {
			writeError(w, http.StatusConflict, "last_admin", "The last active admin cannot delete the workspace", correlationOf(r))
			return
		}
		s.databaseOrInternal(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{
		"id": record.ID, "state": record.State, "slaDays": record.SLADays,
		"receiptToken": receipt,
		"notice":       "Financial data is blocked immediately and removed within 7 days; backups follow the disclosed retention window.",
	})
}

func (s *Server) getDeletionReceipt(w http.ResponseWriter, r *http.Request) {
	record, err := s.Store.GetDeletionByReceipt(r.Context(), r.PathValue("token"))
	if err != nil {
		if errors.Is(err, store.ErrReceiptNotFound) {
			writeError(w, http.StatusNotFound, "not_found", "Deletion receipt not found", correlationOf(r))
			return
		}
		s.databaseOrInternal(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id": record.ID, "state": record.State, "slaDays": record.SLADays,
		"requestedAt": record.RequestedAt, "completedAt": record.CompletedAt,
		"aggregatesDeleted": record.AggregatesDeleted,
	})
}

func (s *Server) getDeletion(w http.ResponseWriter, r *http.Request) {
	info, _ := authFrom(r)
	record, err := s.Store.GetDeletion(r.Context(), info.OwnerID, r.PathValue("id"))
	if err != nil {
		s.mapWriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id": record.ID, "state": record.State, "slaDays": record.SLADays,
		"requestedAt": record.RequestedAt, "completedAt": record.CompletedAt,
		"aggregatesDeleted": record.AggregatesDeleted,
	})
}
