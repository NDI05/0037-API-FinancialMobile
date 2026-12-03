package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pam/recap/backend-go/internal/config"
	"github.com/pam/recap/backend-go/internal/store"
)

func TestClassifyAmountCases(t *testing.T) {
	cases := []struct {
		name      string
		amount    int64
		basis     string
		principal int64
		fee       int64
		total     int64
		decision  amountDecision
		reason    string
	}{
		{"principal candidate", 100_000, "PRINCIPAL", 100_000, 2_500, 102_500,
			decisionCandidate, ""},
		{"missing basis candidate", 100_000, "", 100_000, 2_500, 102_500,
			decisionCandidate, ""},
		{"already total", 102_500, "TOTAL", 100_000, 2_500, 102_500, decisionAlreadyTotal, ""},
		{"zero fee already total", 100_000, "PRINCIPAL", 100_000, 0, 100_000,
			decisionAlreadyTotal, ""},
		{"total mismatch", 100_000, "PRINCIPAL", 100_000, 2_500, 105_000,
			decisionExcluded, "inconsistent_evidence"},
		{"total basis still principal", 100_000, "TOTAL", 100_000, 2_500, 102_500,
			decisionExcluded, "inconsistent_evidence"},
		{"amount neither", 99_000, "PRINCIPAL", 100_000, 2_500, 102_500,
			decisionExcluded, "amount_mismatch"},
		{"unknown basis", 100_000, "FEE", 100_000, 2_500, 102_500,
			decisionExcluded, "unknown_amount_basis"},
		{"negative fee", 100_000, "PRINCIPAL", 100_000, -1, 99_999,
			decisionExcluded, "invalid_evidence"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			decision, reason := classifyAmount(test.amount, test.basis, test.principal, test.fee,
				test.total)
			if decision != test.decision || reason != test.reason {
				t.Fatalf("decision/reason = %v/%q, want %v/%q", decision, reason, test.decision,
					test.reason)
			}
		})
	}
}

func TestAuditIsReadOnlyAndIdempotent(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "pam.db")
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 1)
	}
	db, err := store.Open(ctx, config.Database{URL: "file:" + path})
	if err != nil {
		t.Fatal(err)
	}
	data := store.New(db, key, 1)
	now := time.Now().UTC().Add(-2 * time.Hour)
	account, err := data.CreateAccount(ctx, "audit@example.test", "Audit", testPasswordDigest(),
		now)
	if err != nil {
		t.Fatal(err)
	}
	bank, _, err := data.AddUserBank(ctx, account.OwnerID, store.BankSelection{CatalogID: "bank_mandiri"})
	if err != nil {
		t.Fatal(err)
	}
	create := func(amount int64, parser string, attrs map[string]any) store.Transaction {
		t.Helper()
		tx, err := data.CreateTransaction(ctx, account.OwnerID, store.TransactionInput{
			Direction: "DEBIT", Source: "EMAIL", AmountMinor: amount, EventAt: now,
			Description: "SECRET MERCHANT", MerchantLabel: "SECRET MERCHANT",
			ParserVersion: parser, Attributes: attrs,
		}, now)
		if err != nil {
			t.Fatal(err)
		}
		return tx
	}
	candidate1 := create(100_000, "gmail-livin-v2", map[string]any{
		"principalMinor": int64(100_000), "feeMinor": int64(2_500),
		"totalMinor": int64(102_500), "amountBasis": "PRINCIPAL",
	})
	create(50_000, "gmail-livin-v2", map[string]any{
		"principalMinor": int64(50_000), "feeMinor": int64(1_000),
		"totalMinor": int64(51_000),
	})
	create(102_500, "gmail-bri-v1", map[string]any{
		"principalMinor": int64(100_000), "feeMinor": int64(2_500),
		"totalMinor": int64(102_500), "amountBasis": "TOTAL",
	})
	create(100_000, "gmail-bri-v1", map[string]any{
		"principalMinor": int64(100_000), "feeMinor": int64(2_500),
		"totalMinor": int64(105_000), "amountBasis": "PRINCIPAL",
	})
	create(30_000, "gmail-livin-v1", map[string]any{"amountBasis": "PRINCIPAL"})
	create(99_000, "gmail-livin-v1", map[string]any{
		"principalMinor": int64(100_000), "feeMinor": int64(2_500),
		"totalMinor": int64(102_500), "amountBasis": "PRINCIPAL",
	})
	if _, err := data.CreateTransaction(ctx, account.OwnerID, store.TransactionInput{
		Direction: "DEBIT", Source: "EMAIL", BankID: bank.BankID, MethodCode: store.MethodQRIS,
		AmountMinor: 10_000, EventAt: now, Description: "BANKED SECRET",
		ParserVersion: "gmail-livin-v3",
	}, now); err != nil {
		t.Fatal(err)
	}
	monthID := candidate1.MonthID
	var revisionBefore int
	if err := db.QueryRowContext(ctx, `SELECT revision FROM month_revisions
		WHERE owner_id = ? AND month_id = ?`, account.OwnerID, monthID).Scan(&revisionBefore); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO analyses
		(id, owner_id, month_id, summary_id, input_revision, provider, model, prompt_version,
		 ciphertext, iv, tag, key_version, status, idempotency_key, request_hash, created_at)
		VALUES (?, ?, ?, 'sum_audit', ?, 'fake', 'fake', 'v1', x'01', x'02', x'03', 1,
		        'VALID', 'audit-idem', 'audit-hash', ?)`,
		store.NewID("ana"), account.OwnerID, monthID, revisionBefore, now.Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
	var txCountBefore int
	var amountBefore, revisionAfterSeed int64
	var analysesBefore int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(amount_minor), 0)
		FROM transactions`).Scan(&txCountBefore, &amountBefore); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT revision FROM month_revisions
		WHERE owner_id = ? AND month_id = ?`, account.OwnerID, monthID).
		Scan(&revisionAfterSeed); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM analyses`).Scan(&analysesBefore); err != nil {
		t.Fatal(err)
	}
	beforeHash := fileHash(t, path)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	readDB, err := OpenReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	defer readDB.Close()
	fixedNow := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	first, err := RunAudit(ctx, readDB, key, 1, fixedNow)
	if err != nil {
		t.Fatal(err)
	}
	second, err := RunAudit(ctx, readDB, key, 1, fixedNow)
	if err != nil {
		t.Fatal(err)
	}
	firstJSON, _ := json.Marshal(first)
	secondJSON, _ := json.Marshal(second)
	if string(firstJSON) != string(secondJSON) {
		t.Fatalf("audit proposals are not idempotent:\nfirst=%s\nsecond=%s", firstJSON, secondJSON)
	}

	if first.ScannedEmailTransactions != 7 {
		t.Fatalf("scanned email rows = %d, want 7", first.ScannedEmailTransactions)
	}
	if first.Candidates.Count != 2 || first.Candidates.AmountDeltaMinor != 3_500 {
		t.Fatalf("candidates = %+v", first.Candidates)
	}
	proposed := map[string]int64{}
	for _, proposal := range first.Candidates.Proposals {
		proposed[proposal.TransactionID] = proposal.ProposedAmountMinor
	}
	if proposed[candidate1.ID] != 102_500 {
		t.Fatalf("candidate proposal = %v", proposed)
	}
	if first.AlreadyAtTotal != 1 {
		t.Fatalf("already-at-total = %d, want 1", first.AlreadyAtTotal)
	}
	if first.Excluded.Count != 4 {
		t.Fatalf("excluded = %+v", first.Excluded)
	}
	reasons := map[string]int{}
	for _, reason := range first.Excluded.Reasons {
		reasons[reason.Reason] = reason.Count
	}
	if reasons["missing_evidence"] != 2 || reasons["inconsistent_evidence"] != 1 ||
		reasons["amount_mismatch"] != 1 {
		t.Fatalf("excluded reasons = %#v", reasons)
	}
	if first.LegacyNullBank.Count != 6 || len(first.LegacyNullBank.Groups) == 0 {
		t.Fatalf("null bank report = %+v", first.LegacyNullBank)
	}
	if len(first.Impact.Months) != 1 {
		t.Fatalf("impact months = %+v", first.Impact.Months)
	}
	impact := first.Impact.Months[0]
	if impact.CandidateCount != 2 || impact.AmountDeltaMinor != 3_500 ||
		impact.CurrentRevision != int(revisionAfterSeed) || impact.AnalysesAffected != 1 {
		t.Fatalf("impact = %+v", impact)
	}

	reportJSON := string(firstJSON)
	for _, forbidden := range []string{account.OwnerID, "SECRET MERCHANT", "BANKED SECRET",
		"audit@example.test"} {
		if strings.Contains(reportJSON, forbidden) {
			t.Fatalf("report leaks %q", forbidden)
		}
	}

	afterHash := fileHash(t, path)
	if beforeHash != afterHash {
		t.Fatalf("database file changed: before=%s after=%s", beforeHash, afterHash)
	}
	verify, err := store.Open(ctx, config.Database{URL: "file:" + path})
	if err != nil {
		t.Fatal(err)
	}
	defer verify.Close()
	var txCountAfter, analysesAfter int
	var amountAfter int64
	var revisionFinal int64
	if err := verify.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(amount_minor), 0)
		FROM transactions`).Scan(&txCountAfter, &amountAfter); err != nil {
		t.Fatal(err)
	}
	if err := verify.QueryRowContext(ctx, `SELECT COUNT(*) FROM analyses`).Scan(&analysesAfter); err != nil {
		t.Fatal(err)
	}
	if err := verify.QueryRowContext(ctx, `SELECT revision FROM month_revisions
		WHERE owner_id = ? AND month_id = ?`, account.OwnerID, monthID).Scan(&revisionFinal); err != nil {
		t.Fatal(err)
	}
	if txCountAfter != txCountBefore || amountAfter != amountBefore ||
		analysesAfter != analysesBefore || revisionFinal != revisionAfterSeed {
		t.Fatalf("audit mutated data: tx=%d/%d amount=%d/%d analyses=%d/%d revision=%d/%d",
			txCountAfter, txCountBefore, amountAfter, amountBefore, analysesAfter, analysesBefore,
			revisionFinal, revisionAfterSeed)
	}
	t.Logf("audit: scanned=%d candidates=%d excluded=%d alreadyTotal=%d nullBank=%d "+
		"monthDeltaMinor=%d analysesAffected=%d",
		first.ScannedEmailTransactions, first.Candidates.Count, first.Excluded.Count,
		first.AlreadyAtTotal, first.LegacyNullBank.Count, impact.AmountDeltaMinor,
		impact.AnalysesAffected)
}

func fileHash(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func testPasswordDigest() store.PasswordDigest {
	return store.PasswordDigest{Salt: []byte("salt"), Hash: []byte("hash"),
		KDF: "scrypt:N=32768,r=8,p=1"}
}
