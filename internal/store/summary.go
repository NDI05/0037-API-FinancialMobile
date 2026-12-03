package store

import (
	"context"
	"database/sql"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/pam/recap/backend-go/internal/crypto"
	"github.com/pam/recap/backend-go/internal/finance"
	"github.com/pam/recap/backend-go/internal/retention"
)

type Summary struct {
	MonthID                string                  `json:"monthId"`
	BankID                 string                  `json:"bankId,omitempty"`
	InputRevision          int                     `json:"inputRevision"`
	Coverage               string                  `json:"coverage"`
	GrossInflowMinor       int64                   `json:"grossInflowMinor"`
	GrossOutflowMinor      int64                   `json:"grossOutflowMinor"`
	NetMinor               int64                   `json:"netMinor"`
	ClassifiedIncomeMinor  int64                   `json:"classifiedIncomeMinor"`
	ClassifiedExpenseMinor int64                   `json:"classifiedExpenseMinor"`
	TransactionCount       int                     `json:"transactionCount"`
	ManualEntryCount       int                     `json:"manualEntryCount"`
	UncategorizedCount     int                     `json:"uncategorizedCount"`
	CategorizedCount       int                     `json:"categorizedCount"`
	RefundMinor            int64                   `json:"refundMinor"`
	RefundCount            int                     `json:"refundCount"`
	TransferInMinor        int64                   `json:"transferInMinor"`
	TransferOutMinor       int64                   `json:"transferOutMinor"`
	TransferCount          int                     `json:"transferCount"`
	CategoryTotals         []finance.CategoryTotal `json:"categoryTotals"`
	GeneratedAt            time.Time               `json:"generatedAt"`
	EmailDerived           bool                    `json:"emailDerived"`
}

type StoredSummary struct {
	MonthID       string
	BankID        string
	InputRevision int
	Coverage      string
	Payload       map[string]any
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// ComputeSummary reads only active rows for one owner/month and applies the deterministic rules.
// For the boundary month it aggregates only the retained part of the month, so a clipped period
// never reports aggregates over data the retention policy has already expired.
func (s *Store) ComputeSummary(ctx context.Context, ownerID, monthID string, now time.Time) (Summary, error) {
	return s.ComputeSummaryForBank(ctx, ownerID, monthID, "", now)
}

// ComputeSummaryForBank restricts the same deterministic aggregate to one owner-selected bank.
// An empty bankID keeps the legacy all-banks behavior. A bank id that is not one of the owner's
// selections is rejected before any row is read.
func (s *Store) ComputeSummaryForBank(ctx context.Context, ownerID, monthID, bankID string,
	now time.Time) (Summary, error) {
	bankID = strings.TrimSpace(bankID)
	if bankID != "" {
		if err := s.ensureOwnerBank(ctx, ownerID, bankID); err != nil {
			return Summary{}, err
		}
	}
	start, end, err := ParseMonth(monthID)
	if err != nil {
		return Summary{}, err
	}
	window := retention.NewWindow(now)
	if err := window.ValidateMonth(start, end); err != nil {
		return Summary{}, err
	}
	start = window.ClampMonthStart(start)
	query := `SELECT t.id, COALESCE(t.category_id, ''),
		COALESCE(c.code, ''), COALESCE(c.kind, 'UNCATEGORIZED'), t.direction, t.source,
		t.amount_minor, t.is_internal_transfer, COALESCE(t.linked_refund_of, '')
		FROM transactions t LEFT JOIN categories c
		  ON c.owner_id = t.owner_id AND c.id = t.category_id
		WHERE t.owner_id = ? AND t.deleted_at IS NULL
		  AND t.event_at_ms >= ? AND t.event_at_ms < ?`
	args := []any{ownerID, start.UnixMilli(), end.UnixMilli()}
	if bankID != "" {
		query += ` AND t.bank_id = ?`
		args = append(args, bankID)
	}
	query += ` ORDER BY t.event_at_ms ASC, t.id ASC`
	rows, err := s.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return Summary{}, err
	}
	defer rows.Close()
	var entries []finance.Entry
	for rows.Next() {
		var entry finance.Entry
		var internal int
		var categoryID string
		if err := rows.Scan(&entry.ID, &categoryID, &entry.CategoryCode,
			&entry.CategoryKind, &entry.Direction, &entry.Source, &entry.AmountMinor,
			&internal, &entry.LinkedRefundOf); err != nil {
			return Summary{}, err
		}
		entry.IsInternalTransfer = internal == 1
		entries = append(entries, entry)
	}
	if err := rows.Err(); err != nil {
		return Summary{}, err
	}
	totals := finance.Compute(entries)
	categoryTotals := make([]finance.CategoryTotal, 0, len(totals.CategoryTotals))
	// Labels come from the category table; decrypt them only for the categories that appear.
	labels, err := s.categoryLabels(ctx, ownerID)
	if err != nil {
		return Summary{}, err
	}
	for code, amount := range totals.CategoryTotals {
		categoryTotals = append(categoryTotals, finance.CategoryTotal{
			CategoryCode: code, Label: labels[code], AmountMinor: amount,
			Count: totals.CategoryCounts[code],
		})
	}
	sort.Slice(categoryTotals, func(i, j int) bool {
		if categoryTotals[i].AmountMinor == categoryTotals[j].AmountMinor {
			return categoryTotals[i].CategoryCode < categoryTotals[j].CategoryCode
		}
		return categoryTotals[i].AmountMinor > categoryTotals[j].AmountMinor
	})
	revision, err := s.MonthRevision(ctx, ownerID, monthID)
	if err != nil {
		return Summary{}, err
	}
	coverage, err := s.coverage(ctx, ownerID, monthID, bankID, totals.TransactionCount)
	if err != nil {
		return Summary{}, err
	}
	return Summary{
		MonthID: monthID, BankID: bankID, InputRevision: revision, Coverage: coverage,
		GrossInflowMinor: totals.GrossInflowMinor, GrossOutflowMinor: totals.GrossOutflowMinor,
		NetMinor: totals.NetMinor, ClassifiedIncomeMinor: totals.ClassifiedIncomeMinor,
		ClassifiedExpenseMinor: totals.ClassifiedExpenseMinor,
		TransactionCount:       totals.TransactionCount, ManualEntryCount: totals.ManualCount,
		UncategorizedCount: totals.UncategorizedCount, CategorizedCount: totals.CategorizedCount,
		RefundMinor: totals.RefundMinor, RefundCount: totals.RefundCount,
		TransferInMinor: totals.TransferInMinor, TransferOutMinor: totals.TransferOutMinor,
		TransferCount: totals.TransferCount, CategoryTotals: categoryTotals,
		GeneratedAt: now.UTC(), EmailDerived: true,
	}, nil
}

// PreviousMonthID returns the calendar month before monthID in Asia/Jakarta. Invalid input is
// returned unchanged so callers can surface the original parse error.
func PreviousMonthID(monthID string) string {
	start, _, err := ParseMonth(monthID)
	if err != nil {
		return monthID
	}
	loc, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		loc = time.FixedZone("Asia/Jakarta", 7*60*60)
	}
	return start.In(loc).AddDate(0, -1, 0).Format("2006-01")
}

func (s *Store) MonthRevision(ctx context.Context, ownerID, monthID string) (int, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT revision FROM month_revisions
		WHERE owner_id = ? AND month_id = ?`, ownerID, monthID)
	var revision int
	if err := row.Scan(&revision); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, nil
		}
		return 0, err
	}
	return revision, nil
}

// coverage reports the source coverage for one summary scope. The legacy all-banks scope keeps the
// owner/month import state. A per-bank scope is bank-aware: a manual-only bank (no selected catalog
// or no active import source) can never claim email completeness, so it reports PARTIAL when it has
// rows and EMPTY otherwise.
//
// A bank with an active source reads only its own import_job_banks row for the latest job that
// actually recorded that bank. A multi-source job can therefore end COMPLETE for Mandiri and EMPTY
// for BRI in the same owner/month. Jobs written before per-bank accounting existed have no row and
// fall back to manual coverage; they must never lend another bank's aggregate COMPLETE state.
func (s *Store) coverage(ctx context.Context, ownerID, monthID, bankID string,
	transactionCount int) (string, error) {
	if bankID == "" {
		return s.importCoverage(ctx, ownerID, monthID, transactionCount)
	}
	var catalogID sql.NullString
	if err := s.DB.QueryRowContext(ctx, `SELECT catalog_id FROM user_banks
		WHERE owner_id = ? AND bank_id = ?`, ownerID, bankID).Scan(&catalogID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", ErrInvalidBankSelection
		}
		return "", err
	}
	if !catalogID.Valid {
		return manualCoverage(transactionCount), nil
	}
	var activeSources int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM bank_import_sources
		WHERE catalog_id = ? AND active = 1`, catalogID.String).Scan(&activeSources); err != nil {
		return "", err
	}
	if activeSources == 0 {
		return manualCoverage(transactionCount), nil
	}
	return s.bankImportCoverage(ctx, ownerID, monthID, bankID, transactionCount)
}

// bankImportCoverage uses the latest job that recorded a per-bank outcome for this owner, bank and
// month. Ordering by the parent job's start time keeps a later scan authoritative even when the
// per-bank row was updated earlier. No row means "not proven scanned" and falls back to manual.
func (s *Store) bankImportCoverage(ctx context.Context, ownerID, monthID, bankID string,
	transactionCount int) (string, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT ijb.state
		FROM import_job_banks ijb
		JOIN import_jobs ij ON ij.owner_id = ijb.owner_id AND ij.id = ijb.job_id
		WHERE ijb.owner_id = ? AND ijb.bank_id = ? AND ij.month_id = ?
		ORDER BY ij.started_at DESC, ij.rowid DESC LIMIT 1`,
		ownerID, bankID, monthID)
	var state string
	if err := row.Scan(&state); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return manualCoverage(transactionCount), nil
		}
		return "", err
	}
	return importStateCoverage(state, transactionCount), nil
}

func manualCoverage(transactionCount int) string {
	if transactionCount > 0 {
		return "PARTIAL"
	}
	return "EMPTY"
}

func (s *Store) importCoverage(ctx context.Context, ownerID, monthID string,
	transactionCount int) (string, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT state FROM import_jobs
		WHERE owner_id = ? AND month_id = ? ORDER BY started_at DESC, rowid DESC LIMIT 1`,
		ownerID, monthID)
	var state string
	if err := row.Scan(&state); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return manualCoverage(transactionCount), nil
		}
		return "", err
	}
	return importStateCoverage(state, transactionCount), nil
}

// importStateCoverage maps one import state to the summary vocabulary. A completed job with no row
// for this scope is EMPTY; a failure with already-imported rows is PARTIAL, otherwise FAILED.
func importStateCoverage(state string, transactionCount int) string {
	switch state {
	case "COMPLETE":
		if transactionCount > 0 {
			return "COMPLETE"
		}
		return "EMPTY"
	case "EMPTY":
		return "EMPTY"
	case "FAILED", "PERMISSION_REQUIRED":
		if transactionCount > 0 {
			return "PARTIAL"
		}
		return "FAILED"
	default:
		return "PARTIAL"
	}
}

func (s *Store) categoryLabels(ctx context.Context, ownerID string) (map[string]string, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT code, label_ciphertext, label_iv, label_tag, key_version
		FROM categories WHERE owner_id = ? AND deleted_at IS NULL`, ownerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	labels := map[string]string{}
	for rows.Next() {
		var code string
		var ciphertext, iv, tagBytes []byte
		var keyVersion int
		if err := rows.Scan(&code, &ciphertext, &iv, &tagBytes, &keyVersion); err != nil {
			return nil, err
		}
		var label string
		if err := crypto.OpenJSON(crypto.Sealed{Ciphertext: ciphertext, IV: iv, Tag: tagBytes,
			KeyVersion: keyVersion}, s.DataKey, ownerID, "category_label", &label); err != nil {
			return nil, err
		}
		labels[code] = label
	}
	return labels, rows.Err()
}

// UpsertSummary stores the client-supplied aggregate used by the v0.3 Android sync. bankID empty
// keeps the legacy all-banks row; a bank id stores the per-bank aggregate alongside it.
func (s *Store) UpsertSummary(ctx context.Context, ownerID, monthID, bankID string, inputRevision int, payload map[string]any, now time.Time) (StoredSummary, error) {
	bankID = strings.TrimSpace(bankID)
	if bankID != "" {
		if err := s.ensureOwnerBank(ctx, ownerID, bankID); err != nil {
			return StoredSummary{}, err
		}
	}
	sealed, err := crypto.SealJSON(payload, s.DataKey, s.KeyVersion, ownerID, "summary")
	if err != nil {
		return StoredSummary{}, err
	}
	coverage, _ := payload["coverage"].(string)
	if coverage == "" {
		coverage = "PARTIAL"
	}
	_, err = s.DB.ExecContext(ctx, `INSERT INTO summaries
		(id, owner_id, month_id, bank_id, input_revision, coverage, ciphertext, iv, tag, key_version, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(owner_id, COALESCE(bank_id, ''), month_id) DO UPDATE SET
			input_revision = excluded.input_revision,
			coverage = excluded.coverage, ciphertext = excluded.ciphertext, iv = excluded.iv,
			tag = excluded.tag, key_version = excluded.key_version, updated_at = excluded.updated_at`,
		NewID("sum"), ownerID, monthID, nullableString(bankID), inputRevision, coverage,
		sealed.Ciphertext, sealed.IV, sealed.Tag, s.KeyVersion, nowString(now), nowString(now))
	if err != nil {
		return StoredSummary{}, err
	}
	return s.GetStoredSummary(ctx, ownerID, monthID, bankID)
}

func (s *Store) GetStoredSummary(ctx context.Context, ownerID, monthID, bankID string) (StoredSummary, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT COALESCE(bank_id, ''), input_revision, coverage, ciphertext, iv, tag,
		key_version, created_at, updated_at FROM summaries
		WHERE owner_id = ? AND month_id = ? AND COALESCE(bank_id, '') = ?`,
		ownerID, monthID, bankID)
	var stored StoredSummary
	var ciphertext, iv, tag []byte
	var keyVersion int
	var created, updated string
	if err := row.Scan(&stored.BankID, &stored.InputRevision, &stored.Coverage, &ciphertext, &iv, &tag,
		&keyVersion, &created, &updated); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return StoredSummary{}, ErrNotFound
		}
		return StoredSummary{}, err
	}
	stored.MonthID = monthID
	stored.CreatedAt, stored.UpdatedAt = parseTime(created), parseTime(updated)
	if err := crypto.OpenJSON(crypto.Sealed{Ciphertext: ciphertext, IV: iv, Tag: tag,
		KeyVersion: keyVersion}, s.DataKey, ownerID, "summary", &stored.Payload); err != nil {
		return StoredSummary{}, err
	}
	return stored, nil
}
