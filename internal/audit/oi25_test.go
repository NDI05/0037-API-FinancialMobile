package audit

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/pam/recap/backend-go/internal/config"
	"github.com/pam/recap/backend-go/internal/crypto"
	"github.com/pam/recap/backend-go/internal/store"
)

type seededRow struct {
	id            string
	source        string
	direction     string
	bankID        string
	amountMinor   int64
	parserVersion string
	attributes    map[string]any
}

// seedOI25Fixture creates an isolated database with pre-OI-25-shaped rows plus safe controls. The
// audit must classify them without changing a single amount.
func seedOI25Fixture(t *testing.T) (*store.Store, string, string) {
	t.Helper()
	ctx := context.Background()
	db, err := store.Open(ctx, config.Database{
		URL: "file:" + filepath.Join(t.TempDir(), "audit.db"),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	data := store.New(db, []byte("0123456789abcdef0123456789abcdef"), 1)
	now := time.Date(2026, 12, 3, 6, 0, 0, 0, time.UTC)
	account, err := data.CreateAccount(ctx, "audit@example.test", "Audit",
		store.PasswordDigest{Salt: []byte("salt"), Hash: []byte("hash"),
			KDF: "scrypt:N=32768,r=8,p=1"}, now)
	if err != nil {
		t.Fatal(err)
	}
	bank, _, err := data.AddUserBank(ctx, account.OwnerID, store.BankSelection{CatalogID: "bank_mandiri"})
	if err != nil {
		t.Fatal(err)
	}
	eventAt := time.Date(2026, 11, 10, 3, 0, 0, 0, time.UTC)
	month := "2026-11"
	rows := []seededRow{
		{id: "tx_candidate_1", source: "EMAIL", direction: "DEBIT", bankID: bank.BankID,
			amountMinor: 1_000_000, parserVersion: "gmail-livin-v3",
			attributes: map[string]any{"principalMinor": int64(1_000_000),
				"feeMinor": int64(6_500), "totalMinor": int64(1_006_500)}},
		{id: "tx_candidate_2", source: "EMAIL", direction: "DEBIT", bankID: bank.BankID,
			amountMinor: 2_000_000, parserVersion: "gmail-livin-v3",
			attributes: map[string]any{"principalMinor": int64(2_000_000),
				"feeMinor": int64(10_000), "totalMinor": int64(2_010_000),
				"amountBasis": "PRINCIPAL"}},
		{id: "tx_already_total", source: "EMAIL", direction: "DEBIT", bankID: bank.BankID,
			amountMinor: 3_006_500, parserVersion: "gmail-livin-v3",
			attributes: map[string]any{"principalMinor": int64(3_000_000),
				"feeMinor": int64(6_500), "totalMinor": int64(3_006_500),
				"amountBasis": "TOTAL"}},
		{id: "tx_inconsistent", source: "EMAIL", direction: "DEBIT", bankID: bank.BankID,
			amountMinor: 500_000, parserVersion: "gmail-livin-v3",
			attributes: map[string]any{"principalMinor": int64(500_000),
				"feeMinor": int64(10_000), "totalMinor": int64(600_000)}},
		{id: "tx_missing_fee", source: "EMAIL", direction: "DEBIT", bankID: bank.BankID,
			amountMinor: 300_000, parserVersion: "gmail-livin-v3",
			attributes: map[string]any{"principalMinor": int64(300_000)}},
		{id: "tx_basis_conflict", source: "EMAIL", direction: "DEBIT", bankID: bank.BankID,
			amountMinor: 700_000, parserVersion: "gmail-livin-v3",
			attributes: map[string]any{"principalMinor": int64(700_000),
				"feeMinor": int64(5_000), "totalMinor": int64(705_000),
				"amountBasis": "TOTAL"}},
		{id: "tx_legacy_no_evidence", source: "EMAIL", direction: "DEBIT",
			amountMinor: 900_000, parserVersion: "gmail-livin-v1"},
		{id: "tx_legacy_null_bank_credit", source: "EMAIL", direction: "CREDIT",
			amountMinor: 1_500_000, parserVersion: ""},
	}
	for _, row := range rows {
		sealed, err := crypto.SealJSON(store.TransactionSensitive{
			Description: "synthetic audit row", Attributes: row.attributes,
		}, data.DataKey, data.KeyVersion, account.OwnerID, "transaction")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO transactions
			(id, owner_id, category_id, direction, source, bank_id, method_code, amount_minor,
			 currency, event_at_ms, month_id, fingerprint, parser_version, parser_confidence,
			 category_origin, sensitive_ciphertext, sensitive_iv, sensitive_tag, key_version,
			 is_internal_transfer, linked_refund_of, revision, created_at, updated_at)
			VALUES (?, ?, NULL, ?, ?, ?, NULL, ?, 'IDR', ?, ?, ?, ?, 1, 'IMPORTED', ?, ?, ?, 1,
			 0, NULL, 0, ?, ?)`,
			row.id, account.OwnerID, row.direction, row.source, nullText(row.bankID),
			row.amountMinor, eventAt.UnixMilli(), month, fingerprintFor(row.id),
			nullText(row.parserVersion), sealed.Ciphertext, sealed.IV, sealed.Tag,
			"2026-12-03T00:00:00Z", "2026-12-03T00:00:00Z"); err != nil {
			t.Fatal(err)
		}
	}
	// One cached summary and one analysis for the affected owner/month prove the impact estimate.
	if _, err := db.ExecContext(ctx, `INSERT INTO summaries
		(id, owner_id, month_id, bank_id, input_revision, coverage, ciphertext, iv, tag,
		 key_version, created_at, updated_at)
		VALUES ('sum_legacy', ?, ?, ?, 4, 'PARTIAL', X'00', X'00', X'00', 1, ?, ?)`,
		account.OwnerID, month, bank.BankID, "2026-12-03T00:00:00Z",
		"2026-12-03T00:00:00Z"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO analyses
		(id, owner_id, month_id, summary_id, input_revision, consent_id, provider, model,
		 prompt_version, ciphertext, iv, tag, key_version, status, validation_issues,
		 regeneration_count, prompt_tokens, completion_tokens, idempotency_key, request_hash,
		 snapshot_hash, created_at)
		VALUES ('an_legacy', ?, ?, 'sum_legacy', 4, NULL, 'fake', 'fake', 'v1', X'00', X'00',
		 X'00', 1, 'READY', '[]', 0, NULL, NULL, 'idem-audit', 'hash-audit', '', ?)`,
		account.OwnerID, month, "2026-12-03T00:00:00Z"); err != nil {
		t.Fatal(err)
	}
	return data, account.OwnerID, month
}

func TestRunOI25IsReadOnlyAndIdempotent(t *testing.T) {
	data, _, _ := seedOI25Fixture(t)
	ctx := context.Background()
	first, err := RunOI25(ctx, data.DB, data.DataKey)
	if err != nil {
		t.Fatal(err)
	}
	if first.CandidateCount != 2 || first.ExcludedCount != 3 || first.NullBankCount != 2 {
		t.Fatalf("counts candidates=%d excluded=%d nullBank=%d report=%+v",
			first.CandidateCount, first.ExcludedCount, first.NullBankCount, first)
	}
	if first.Candidates[0].TransactionID != "tx_candidate_1" ||
		first.Candidates[0].ProposedAmountMinor != 1_006_500 {
		t.Fatalf("candidate 1 = %+v", first.Candidates[0])
	}
	if first.Candidates[1].ProposedAmountMinor != 2_010_000 {
		t.Fatalf("candidate 2 = %+v", first.Candidates[1])
	}
	if len(first.ImpactByMonth) != 1 || first.ImpactByMonth[0].DeltaMinor != 16_500 ||
		first.ImpactByMonth[0].AffectedSummaries != 1 ||
		first.ImpactByMonth[0].AffectedAnalyses != 1 {
		t.Fatalf("impact = %+v", first.ImpactByMonth)
	}
	excluded := map[string]string{}
	for _, row := range first.Excluded {
		excluded[row.TransactionID] = row.Reason
	}
	if excluded["tx_inconsistent"] != reasonInconsistentTotal ||
		excluded["tx_missing_fee"] != reasonMissingEvidence ||
		excluded["tx_basis_conflict"] != reasonAmountBasis {
		t.Fatalf("excluded = %#v", excluded)
	}
	t.Logf("oi25 audit: scanned=%d candidates=%d deltaMinor=%d excluded=%d nullBank=%d "+
		"summaries=%d analyses=%d", first.Scanned, first.CandidateCount,
		first.ImpactByMonth[0].DeltaMinor, first.ExcludedCount, first.NullBankCount,
		first.AffectedSummaries, first.AffectedAnalyses)

	// A second run must produce the same proposal set: no write happened in between.
	second, err := RunOI25(ctx, data.DB, data.DataKey)
	if err != nil {
		t.Fatal(err)
	}
	firstJSON, err := first.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	secondJSON, err := second.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if string(firstJSON) != string(secondJSON) {
		t.Fatal("audit output changed between two runs")
	}
	var amount int64
	if err := data.DB.QueryRowContext(ctx, `SELECT amount_minor FROM transactions
		WHERE id = 'tx_candidate_1'`).Scan(&amount); err != nil {
		t.Fatal(err)
	}
	if amount != 1_000_000 {
		t.Fatalf("audit mutated amount to %d", amount)
	}
	var count int
	if err := data.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM transactions`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 8 {
		t.Fatalf("transaction count changed to %d", count)
	}
}

func nullText(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func fingerprintFor(id string) string {
	if len(id) >= 32 {
		return id[:32]
	}
	padding := ""
	for len(id)+len(padding) < 32 {
		padding += "0"
	}
	return id + padding
}
