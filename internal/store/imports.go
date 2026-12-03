package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/pam/recap/backend-go/internal/crypto"
	"github.com/pam/recap/backend-go/internal/retention"
)

type ImportJob struct {
	ID              string
	MonthID         string
	State           string
	TemplateVersion string
	PagesProcessed  int
	Matched         int
	Imported        int
	Duplicates      int
	Skipped         int
	Unresolved      int
	StartedAt       time.Time
	FinishedAt      *time.Time
	ErrorCode       string
}

type ImportCandidate struct {
	Fingerprint string
	// SourceRef is the opaque device reference `UIDVALIDITY:UID` of the notification. It is
	// optional for older clients, sealed at rest, and is the repair identity for this row.
	SourceRef   string
	Status      string
	Reason      string
	Direction   string
	AmountMinor int64
	EventAt     time.Time
	CategoryID  string
	// BankID is the owner's selected user_banks id (ub_...). It is optional for legacy import
	// clients; the Gmail source gate always sets it from the verified bank_import_sources row.
	BankID string
	// MethodCode is the proven QRIS/TRANSFER/BI_FAST method. A method is only accepted together
	// with an owner-scoped BankID so a legacy client cannot attach an unsourced method.
	MethodCode    string
	ParserVersion string
	Confidence    float64
	Description   string
	MerchantLabel string
	Attributes    map[string]any
}

type ImportBatchCounts struct {
	Matched    int `json:"matched"`
	Imported   int `json:"imported"`
	Duplicates int `json:"duplicates"`
	Skipped    int `json:"skipped"`
	Unresolved int `json:"unresolved"`
}

// GmailMultiSourceTemplateVersion labels the one Gmail scan lane that may cover several selected
// banks in a single job. Only that lane seeds the per-bank snapshot used by summary coverage;
// legacy/device import jobs must stay manual-completeness neutral.
const GmailMultiSourceTemplateVersion = "gmail-multi-source-v1"

// crossSourceDuplicateTx reports whether a Gmail-API notification is already in the ledger from the
// legacy IMAP/device path. Each source has its own identity form (device "UIDVALIDITY:UID", server
// "g:<mailbox>:<message id>"), so the fallback match uses the transaction's natural identity:
// direction, amount and the exact transaction instant. Rows that are themselves Gmail references
// are excluded, so two genuinely identical Gmail transactions in the same minute still import as
// two rows; only the cross-source case is merged.
func (s *Store) crossSourceDuplicateTx(ctx context.Context, tx *sql.Tx, ownerID string,
	candidate ImportCandidate) (bool, error) {
	rows, err := tx.QueryContext(ctx, `SELECT source_ref_ciphertext, source_ref_iv,
		source_ref_tag, source_ref_key_version FROM transactions
		WHERE owner_id = ? AND direction = ? AND amount_minor = ? AND event_at_ms = ?
		AND source_ref_hash IS NOT NULL AND deleted_at IS NULL`,
		ownerID, candidate.Direction, candidate.AmountMinor, candidate.EventAt.UnixMilli())
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var ciphertext, iv, tag []byte
		var version sql.NullInt64
		if err := rows.Scan(&ciphertext, &iv, &tag, &version); err != nil {
			return false, err
		}
		if !version.Valid {
			continue
		}
		plain, err := crypto.Open(crypto.Sealed{Ciphertext: ciphertext, IV: iv, Tag: tag,
			KeyVersion: int(version.Int64)}, s.DataKey, ownerID, "source_ref")
		if err != nil {
			continue
		}
		if !strings.HasPrefix(string(plain), "g:") {
			return true, nil
		}
	}
	return false, rows.Err()
}

// CreateImportJob creates the job and, for the multi-source Gmail lane, snapshots the selected
// banks that currently have an active source. The snapshot is written in the same transaction as
// the job so coverage can never observe a job that claims a scan scope it never recorded.
func (s *Store) CreateImportJob(ctx context.Context, ownerID, monthID, templateVersion string, now time.Time) (ImportJob, error) {
	monthStart, monthEnd, err := ParseMonth(monthID)
	if err != nil {
		return ImportJob{}, err
	}
	// Import is the backfill path, so it is bounded on both sides of the rolling window: no
	// importing a month older than the retention policy and no importing a future month.
	if err := retention.NewWindow(now).ValidateMonth(monthStart, monthEnd); err != nil {
		return ImportJob{}, err
	}
	if templateVersion == "" {
		return ImportJob{}, fmt.Errorf("templateVersion is required")
	}
	if err := s.ensureNoDeletion(ctx, ownerID); err != nil {
		return ImportJob{}, err
	}
	id := NewID("job")
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return ImportJob{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := ensureNoDeletionTx(ctx, tx, ownerID); err != nil {
		return ImportJob{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO import_jobs
		(id, owner_id, month_id, state, template_version, started_at)
		VALUES (?, ?, ?, 'CREATED', ?, ?)`,
		id, ownerID, monthID, templateVersion, nowString(now)); err != nil {
		return ImportJob{}, err
	}
	if templateVersion == GmailMultiSourceTemplateVersion {
		// One row per selected bank with at least one active source. The bank's own outcome is
		// finalized later: no candidate means EMPTY, imported candidates mean COMPLETE, and a
		// failed/partial scan is recorded per bank instead of being copied from another bank.
		if _, err := tx.ExecContext(ctx, `INSERT INTO import_job_banks
			(owner_id, job_id, bank_id, catalog_id, state, created_at, updated_at)
			SELECT ub.owner_id, ?, ub.bank_id, ub.catalog_id, 'PENDING', ?, ?
			FROM user_banks ub
			WHERE ub.owner_id = ? AND ub.archived_at IS NULL AND ub.catalog_id IS NOT NULL
			  AND EXISTS (SELECT 1 FROM bank_import_sources bis
			    WHERE bis.catalog_id = ub.catalog_id AND bis.active = 1)
			ON CONFLICT DO NOTHING`,
			id, nowString(now), nowString(now), ownerID); err != nil {
			return ImportJob{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return ImportJob{}, err
	}
	return s.GetImportJob(ctx, ownerID, id)
}

func (s *Store) GetImportJob(ctx context.Context, ownerID, id string) (ImportJob, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT id, month_id, state, template_version, pages_processed,
		matched_count, imported_count, duplicate_count, skipped_count, unresolved_count,
		started_at, finished_at, COALESCE(error_code, '')
		FROM import_jobs WHERE owner_id = ? AND id = ?`, ownerID, id)
	return scanImportJob(row)
}

// ImportBatch stores one import page idempotently. It returns the counts, the ids of transactions
// newly inserted by this page (so callers can enqueue follow-up work without re-reading rows) and
// whether an identical page was replayed.
func (s *Store) ImportBatch(ctx context.Context, ownerID, jobID, batchKey, requestHash string,
	pageOrdinal int, candidates []ImportCandidate, now time.Time) (ImportBatchCounts, []string, bool, error) {
	if batchKey == "" || len(batchKey) > 200 {
		return ImportBatchCounts{}, nil, false, fmt.Errorf("batchKey is required")
	}
	if pageOrdinal < 0 || len(candidates) > 100 {
		return ImportBatchCounts{}, nil, false, fmt.Errorf("batch size is invalid")
	}
	if len(candidates) == 0 {
		return ImportBatchCounts{}, nil, false, fmt.Errorf("candidates are empty")
	}
	if err := s.ensureNoDeletion(ctx, ownerID); err != nil {
		return ImportBatchCounts{}, nil, false, err
	}
	// Resolve the job month before validation so an event outside the job month rejects the whole
	// page. The job is re-read inside the write transaction after validation.
	var jobMonth, initialJobState string
	if err := s.DB.QueryRowContext(ctx, `SELECT month_id, state FROM import_jobs
		WHERE owner_id = ? AND id = ?`, ownerID, jobID).Scan(&jobMonth, &initialJobState); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ImportBatchCounts{}, nil, false, ErrNotFound
		}
		return ImportBatchCounts{}, nil, false, err
	}
	// Validate everything before opening a write transaction: an invalid candidate rejects the
	// entire batch instead of leaving a half-imported page.
	window := retention.NewWindow(now)
	jobStart, jobEnd, err := ParseMonth(jobMonth)
	if err != nil {
		return ImportBatchCounts{}, nil, false, err
	}
	if err := window.ValidateMonth(jobStart, jobEnd); err != nil {
		return ImportBatchCounts{}, nil, false, err
	}
	bankSeen := map[string]bool{}
	for _, candidate := range candidates {
		if err := validateImportCandidate(candidate); err != nil {
			return ImportBatchCounts{}, nil, false, err
		}
		if err := validateAttributes(candidate.Attributes); err != nil {
			return ImportBatchCounts{}, nil, false, err
		}
		if candidate.MethodCode != "" && candidate.BankID == "" {
			return ImportBatchCounts{}, nil, false, ErrInvalidBankSelection
		}
		if candidate.BankID != "" && !bankSeen[candidate.BankID] {
			var found int
			if err := s.DB.QueryRowContext(ctx, `SELECT 1 FROM user_banks
				WHERE owner_id = ? AND bank_id = ?`, ownerID, candidate.BankID).Scan(&found); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return ImportBatchCounts{}, nil, false, ErrInvalidBankSelection
				}
				return ImportBatchCounts{}, nil, false, err
			}
			bankSeen[candidate.BankID] = true
		}
		if candidate.Status == "PARSED" && monthIDFor(candidate.EventAt) != jobMonth {
			return ImportBatchCounts{}, nil, false, fmt.Errorf("invalid candidate eventAt: outside the import month %s", jobMonth)
		}
		if candidate.Status == "PARSED" {
			if err := window.ValidateEventAt(candidate.EventAt); err != nil {
				return ImportBatchCounts{}, nil, false, err
			}
		}
		if candidate.SourceRef != "" && !validSourceRef(candidate.SourceRef) {
			return ImportBatchCounts{}, nil, false, fmt.Errorf("sourceRef has an unsupported form")
		}
		if candidate.CategoryID != "" {
			if err := s.ensureCategory(ctx, ownerID, candidate.CategoryID); err != nil {
				return ImportBatchCounts{}, nil, false, err
			}
		}
	}

	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return ImportBatchCounts{}, nil, false, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := ensureNoDeletionTx(ctx, tx, ownerID); err != nil {
		return ImportBatchCounts{}, nil, false, err
	}
	var monthID, state string
	if err := tx.QueryRowContext(ctx, `SELECT month_id, state FROM import_jobs
		WHERE owner_id = ? AND id = ?`, ownerID, jobID).Scan(&monthID, &state); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ImportBatchCounts{}, nil, false, ErrNotFound
		}
		return ImportBatchCounts{}, nil, false, err
	}
	var existingHash string
	var existingCounts string
	err = tx.QueryRowContext(ctx, `SELECT request_hash, counts_json FROM import_batches
		WHERE owner_id = ? AND job_id = ? AND batch_key = ?`, ownerID, jobID, batchKey).Scan(
		&existingHash, &existingCounts)
	if err == nil {
		if existingHash != requestHash {
			return ImportBatchCounts{}, nil, false, ErrIdempotencyConflict
		}
		var counts ImportBatchCounts
		_ = json.Unmarshal([]byte(existingCounts), &counts)
		return counts, nil, true, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return ImportBatchCounts{}, nil, false, err
	}
	if state != "CREATED" && state != "RUNNING" {
		return ImportBatchCounts{}, nil, false, fmt.Errorf("import job is already finished")
	}

	counts := ImportBatchCounts{Matched: len(candidates)}
	bankCounts := map[string]*importBankCounts{}
	bankCount := func(bankID string) *importBankCounts {
		if bankID == "" {
			return nil
		}
		entry := bankCounts[bankID]
		if entry == nil {
			entry = &importBankCounts{}
			bankCounts[bankID] = entry
		}
		return entry
	}
	var importedIDs []string
	for _, candidate := range candidates {
		bank := bankCount(candidate.BankID)
		if bank != nil {
			bank.matched++
		}
		if candidate.Status == "UNRESOLVED" {
			if _, err := tx.ExecContext(ctx, `INSERT INTO import_skipped
				(id, owner_id, job_id, bank_id, reason_code, page_ordinal, candidate_ordinal, created_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
				NewID("skip"), ownerID, jobID, nullableString(candidate.BankID), candidate.Reason,
				pageOrdinal, counts.Skipped, nowString(now)); err != nil {
				return ImportBatchCounts{}, nil, false, err
			}
			counts.Skipped++
			if bank != nil {
				bank.skipped++
				bank.unresolved++
			}
			continue
		}
		if strings.HasPrefix(candidate.SourceRef, "g:") {
			merged, err := s.crossSourceDuplicateTx(ctx, tx, ownerID, candidate)
			if err != nil {
				return ImportBatchCounts{}, nil, false, err
			}
			if merged {
				// The transaction already exists from the legacy IMAP/device path. The Gmail
				// notification is the same ledger movement, so it becomes a duplicate instead of
				// a second row; the sealed IMAP identity stays canonical.
				counts.Duplicates++
				if bank != nil {
					bank.duplicates++
				}
				continue
			}
		}
		sealed, err := crypto.SealJSON(TransactionSensitive{
			Description: candidate.Description, MerchantLabel: candidate.MerchantLabel,
			Attributes: candidate.Attributes,
		}, s.DataKey, s.KeyVersion, ownerID, "transaction")
		if err != nil {
			return ImportBatchCounts{}, nil, false, err
		}
		var refCipher, refIV, refTag any
		var refVersion any
		var refHash any
		if candidate.SourceRef != "" {
			sealedRef, err := crypto.Seal([]byte(candidate.SourceRef), s.DataKey, s.KeyVersion,
				ownerID, "source_ref")
			if err != nil {
				return ImportBatchCounts{}, nil, false, err
			}
			refCipher, refIV, refTag = sealedRef.Ciphertext, sealedRef.IV, sealedRef.Tag
			refVersion = s.KeyVersion
			refHash = s.sourceRefHash(candidate.SourceRef)
		}
		// Two independent identity keys: the device fingerprint and the sealed source reference.
		// A reparsed notification changes the former (its merchant fields changed), so the latter
		// is what makes a post-repair re-import a duplicate instead of a new row.
		transactionID := NewID("tx")
		result, err := tx.ExecContext(ctx, `INSERT INTO transactions
			(id, owner_id, category_id, bank_id, method_code, direction, source, amount_minor,
			 currency, event_at_ms, month_id, fingerprint, parser_version, parser_confidence,
			 category_origin, sensitive_ciphertext, sensitive_iv, sensitive_tag, key_version,
			 source_ref_ciphertext, source_ref_iv, source_ref_tag, source_ref_key_version,
			 source_ref_hash, is_internal_transfer, linked_refund_of, revision, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, 'EMAIL', ?, 'IDR', ?, ?, ?, ?, ?, 'IMPORTED', ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, NULL, 0, ?, ?)
			ON CONFLICT DO NOTHING`,
			transactionID, ownerID, nullableString(candidate.CategoryID),
			nullableString(candidate.BankID), nullableString(candidate.MethodCode),
			candidate.Direction, candidate.AmountMinor, candidate.EventAt.UnixMilli(), monthID,
			candidate.Fingerprint, candidate.ParserVersion, candidate.Confidence,
			sealed.Ciphertext, sealed.IV, sealed.Tag, s.KeyVersion, refCipher, refIV, refTag,
			refVersion, refHash, nowString(now), nowString(now))
		if err != nil {
			switch {
			case strings.Contains(err.Error(), "transaction_bank_owner_mismatch"):
				return ImportBatchCounts{}, nil, false, ErrInvalidBankSelection
			case strings.Contains(err.Error(), "invalid_method_code"):
				return ImportBatchCounts{}, nil, false, ErrInvalidMethodCode
			}
			return ImportBatchCounts{}, nil, false, err
		}
		affected, _ := result.RowsAffected()
		if affected == 1 {
			counts.Imported++
			if bank != nil {
				bank.imported++
			}
			importedIDs = append(importedIDs, transactionID)
		} else {
			counts.Duplicates++
			if bank != nil {
				bank.duplicates++
			}
		}
	}
	countsJSON, _ := json.Marshal(counts)
	if _, err := tx.ExecContext(ctx, `INSERT INTO import_batches
		(id, owner_id, job_id, batch_key, request_hash, counts_json, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		NewID("batch"), ownerID, jobID, batchKey, requestHash, string(countsJSON), nowString(now)); err != nil {
		if isUnique(err.Error()) {
			// Concurrent writer won; roll back our attempted rows and return its stored counts.
			_ = tx.Rollback()
			var hash, stored string
			lookup := s.DB.QueryRowContext(ctx, `SELECT request_hash, counts_json FROM import_batches
				WHERE owner_id = ? AND job_id = ? AND batch_key = ?`, ownerID, jobID, batchKey)
			if lookupErr := lookup.Scan(&hash, &stored); lookupErr != nil {
				return ImportBatchCounts{}, nil, false, lookupErr
			}
			if hash != requestHash {
				return ImportBatchCounts{}, nil, false, ErrIdempotencyConflict
			}
			var existing ImportBatchCounts
			_ = json.Unmarshal([]byte(stored), &existing)
			return existing, nil, true, nil
		}
		return ImportBatchCounts{}, nil, false, err
	}
	if err := updateImportJobBanksTx(ctx, tx, ownerID, jobID, bankCounts, now); err != nil {
		return ImportBatchCounts{}, nil, false, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE import_jobs SET
		state = 'RUNNING',
		pages_processed = MAX(pages_processed, ?),
		matched_count = matched_count + ?,
		imported_count = imported_count + ?,
		duplicate_count = duplicate_count + ?,
		skipped_count = skipped_count + ?,
		unresolved_count = unresolved_count + ?
		WHERE owner_id = ? AND id = ?`,
		pageOrdinal+1, counts.Matched, counts.Imported, counts.Duplicates, counts.Skipped,
		counts.Unresolved, ownerID, jobID); err != nil {
		return ImportBatchCounts{}, nil, false, err
	}
	if counts.Imported > 0 {
		if err := bumpMonthRevision(ctx, tx, ownerID, monthID, now); err != nil {
			return ImportBatchCounts{}, nil, false, err
		}
	}
	if err := tx.Commit(); err != nil {
		return ImportBatchCounts{}, nil, false, err
	}
	return counts, importedIDs, false, nil
}

// importBankCounts is the per-bank slice of one import page. It is only accumulated for candidates
// whose bank was proven by the source gate; legacy clients that omit bankId stay in the aggregate
// job counters and never create a per-bank completeness claim.
type importBankCounts struct {
	matched    int
	imported   int
	duplicates int
	skipped    int
	unresolved int
}

func updateImportJobBanksTx(ctx context.Context, tx *sql.Tx, ownerID, jobID string,
	counts map[string]*importBankCounts, now time.Time) error {
	for bankID, entry := range counts {
		if entry == nil || bankID == "" {
			continue
		}
		// INSERT ... SELECT supplies catalog_id from the owner's selection and also enforces the
		// owner boundary: a bank that the owner does not have cannot create a per-bank row.
		result, err := tx.ExecContext(ctx, `INSERT INTO import_job_banks
			(owner_id, job_id, bank_id, catalog_id, state, matched_count, imported_count,
			 duplicate_count, skipped_count, unresolved_count, created_at, updated_at)
			SELECT ?, ?, ?, ub.catalog_id, 'RUNNING', ?, ?, ?, ?, ?, ?, ?
			FROM user_banks ub WHERE ub.owner_id = ? AND ub.bank_id = ?
			ON CONFLICT(owner_id, job_id, bank_id) DO UPDATE SET
				state = 'RUNNING',
				matched_count = import_job_banks.matched_count + excluded.matched_count,
				imported_count = import_job_banks.imported_count + excluded.imported_count,
				duplicate_count = import_job_banks.duplicate_count + excluded.duplicate_count,
				skipped_count = import_job_banks.skipped_count + excluded.skipped_count,
				unresolved_count = import_job_banks.unresolved_count + excluded.unresolved_count,
				updated_at = excluded.updated_at`,
			ownerID, jobID, bankID, entry.matched, entry.imported, entry.duplicates,
			entry.skipped, entry.unresolved, nowString(now), nowString(now), ownerID, bankID)
		if err != nil {
			return err
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if affected == 0 {
			// ImportBatch already validated this id before the write transaction. Zero rows here
			// means the selection disappeared concurrently, so fail closed instead of claiming a
			// bank scope that was not recorded.
			return ErrInvalidBankSelection
		}
	}
	return nil
}

func (s *Store) FinalizeImportJob(ctx context.Context, ownerID, jobID, finalState, errorCode string, now time.Time) (ImportJob, error) {
	if err := s.ensureNoDeletion(ctx, ownerID); err != nil {
		return ImportJob{}, err
	}
	switch finalState {
	case "COMPLETE", "PARTIAL", "FAILED", "EMPTY", "PERMISSION_REQUIRED":
	default:
		return ImportJob{}, fmt.Errorf("invalid final state")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return ImportJob{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := ensureNoDeletionTx(ctx, tx, ownerID); err != nil {
		return ImportJob{}, err
	}
	var state string
	var pages, matched, imported, duplicates, skipped int
	if err := tx.QueryRowContext(ctx, `SELECT state, pages_processed, matched_count, imported_count,
		duplicate_count, skipped_count FROM import_jobs WHERE owner_id = ? AND id = ?`,
		ownerID, jobID).Scan(&state, &pages, &matched, &imported, &duplicates, &skipped); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ImportJob{}, ErrNotFound
		}
		return ImportJob{}, err
	}
	if state == "COMPLETE" || state == "PARTIAL" || state == "FAILED" || state == "EMPTY" || state == "PERMISSION_REQUIRED" {
		if state == finalState {
			// A retry after a lost finalization response is recoverable and must not change counts.
			_ = tx.Rollback()
			return s.GetImportJob(ctx, ownerID, jobID)
		}
		return ImportJob{}, fmt.Errorf("import job is already finished with state %s", state)
	}
	if finalState == "COMPLETE" && (pages == 0 || imported+duplicates+skipped != matched) {
		return ImportJob{}, fmt.Errorf("COMPLETE does not match the recorded counts")
	}
	if finalState == "EMPTY" && (matched != 0 || imported != 0) {
		return ImportJob{}, fmt.Errorf("EMPTY cannot hide imported rows")
	}
	if finalState == "COMPLETE" && matched == 0 {
		return ImportJob{}, fmt.Errorf("a job with no matching rows must be EMPTY")
	}
	if _, err := tx.ExecContext(ctx, `UPDATE import_jobs SET state = ?, finished_at = ?,
		error_code = ? WHERE owner_id = ? AND id = ?`,
		finalState, nowString(now), nullString(errorCode), ownerID, jobID); err != nil {
		return ImportJob{}, err
	}
	// Finalize each bank from its own observed counters. A completed scan with no candidate for
	// this bank is EMPTY; a failed/partial scan is PARTIAL only for banks that already contributed
	// rows and FAILED for banks that produced nothing. This is the state coverage reads.
	if _, err := tx.ExecContext(ctx, `UPDATE import_job_banks SET
		state = CASE
			WHEN ? = 'COMPLETE' THEN CASE WHEN matched_count > 0 THEN 'COMPLETE' ELSE 'EMPTY' END
			WHEN ? = 'EMPTY' THEN 'EMPTY'
			WHEN ? IN ('FAILED', 'PERMISSION_REQUIRED')
				THEN CASE WHEN matched_count > 0 THEN 'PARTIAL' ELSE 'FAILED' END
			ELSE 'PARTIAL'
		END,
		updated_at = ?
		WHERE owner_id = ? AND job_id = ?`,
		finalState, finalState, finalState, nowString(now), ownerID, jobID); err != nil {
		return ImportJob{}, err
	}
	if err := tx.Commit(); err != nil {
		return ImportJob{}, err
	}
	return s.GetImportJob(ctx, ownerID, jobID)
}

func validateImportCandidate(candidate ImportCandidate) error {
	if len(candidate.Fingerprint) != 32 || strings.Trim(candidate.Fingerprint, "0123456789abcdef") != "" {
		return fmt.Errorf("candidate fingerprint must be 32 lowercase hex characters")
	}
	switch candidate.Status {
	case "UNRESOLVED":
		if candidate.Reason == "" || len(candidate.Reason) > 64 {
			return fmt.Errorf("unresolved candidate requires a reason code")
		}
		return nil
	case "PARSED":
	default:
		return fmt.Errorf("candidate status must be PARSED or UNRESOLVED")
	}
	if candidate.Direction != "CREDIT" && candidate.Direction != "DEBIT" {
		return fmt.Errorf("candidate direction is invalid")
	}
	if candidate.AmountMinor <= 0 || candidate.AmountMinor > 1_000_000_000_000_000 {
		return fmt.Errorf("candidate amountMinor is invalid")
	}
	if candidate.EventAt.IsZero() {
		return fmt.Errorf("candidate eventAt is required")
	}
	if candidate.ParserVersion == "" || len(candidate.ParserVersion) > 64 {
		return fmt.Errorf("candidate parserVersion is invalid")
	}
	if err := ValidateTransactionMethodCode(candidate.MethodCode); err != nil {
		return err
	}
	return nil
}

func scanImportJob(row *sql.Row) (ImportJob, error) {
	var job ImportJob
	var started string
	var finished sql.NullString
	var errorCode string
	if err := row.Scan(&job.ID, &job.MonthID, &job.State, &job.TemplateVersion,
		&job.PagesProcessed, &job.Matched, &job.Imported, &job.Duplicates, &job.Skipped,
		&job.Unresolved, &started, &finished, &errorCode); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ImportJob{}, ErrNotFound
		}
		return ImportJob{}, err
	}
	job.StartedAt = parseTime(started)
	job.ErrorCode = errorCode
	if finished.Valid {
		at := parseTime(finished.String)
		job.FinishedAt = &at
	}
	return job, nil
}

// HashImportBatch canonicalizes candidate data for the batch replay check.
func HashImportBatch(monthID, batchKey string, pageOrdinal int, candidates []ImportCandidate) string {
	raw, _ := json.Marshal(struct {
		MonthID     string            `json:"monthId"`
		BatchKey    string            `json:"batchKey"`
		PageOrdinal int               `json:"pageOrdinal"`
		Candidates  []ImportCandidate `json:"candidates"`
	}{monthID, batchKey, pageOrdinal, candidates})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
