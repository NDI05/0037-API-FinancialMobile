package store

import (
	"strings"
	"testing"
	"time"
)

// PM follow-up finding 3: two active banks in the same owner/month must not inherit each other's
// import-job state. One scan tracks both banks; Mandiri has a matched row, BRI has none.
func TestPerBankCoverageUsesJobBankOutcome(t *testing.T) {
	s, ctx := newSSOStore(t)
	now := time.Now().UTC()
	account, err := s.CreateAccount(ctx, "coverage-banks@example.test", "Coverage", testBankDigest(), now)
	if err != nil {
		t.Fatal(err)
	}
	mandiri, _, err := s.AddUserBank(ctx, account.OwnerID, BankSelection{CatalogID: "bank_mandiri"})
	if err != nil {
		t.Fatal(err)
	}
	bri, _, err := s.AddUserBank(ctx, account.OwnerID, BankSelection{CatalogID: "bank_bri"})
	if err != nil {
		t.Fatal(err)
	}
	month := monthIDFor(now)
	job, err := s.CreateImportJob(ctx, account.OwnerID, month, "gmail-multi-source-v1", now)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.TrackImportJobBanks(ctx, account.OwnerID, job.ID,
		[]string{mandiri.BankID, bri.BankID}, now); err != nil {
		t.Fatal(err)
	}
	candidates := []ImportCandidate{{
		Fingerprint: strings.Repeat("a", 32), Status: "PARSED", Direction: "DEBIT",
		AmountMinor: 1_500_000, EventAt: now, BankID: mandiri.BankID,
		MethodCode: MethodQRIS, ParserVersion: "gmail-livin-v3", Description: "synthetic coverage row",
	}}
	if _, _, _, err := s.ImportBatch(ctx, account.OwnerID, job.ID, "coverage-p0",
		"coverage-hash", 0, candidates, now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FinalizeImportJob(ctx, account.OwnerID, job.ID, "COMPLETE", "", now); err != nil {
		t.Fatal(err)
	}

	mandiriSummary, err := s.ComputeSummaryForBank(ctx, account.OwnerID, month, mandiri.BankID, now)
	if err != nil {
		t.Fatal(err)
	}
	if mandiriSummary.Coverage != "COMPLETE" || mandiriSummary.TransactionCount != 1 {
		t.Fatalf("mandiri coverage = %s count=%d, want COMPLETE/1",
			mandiriSummary.Coverage, mandiriSummary.TransactionCount)
	}
	briSummary, err := s.ComputeSummaryForBank(ctx, account.OwnerID, month, bri.BankID, now)
	if err != nil {
		t.Fatal(err)
	}
	if briSummary.Coverage != "EMPTY" {
		t.Fatalf("bri coverage = %s, want EMPTY from its own job-bank row", briSummary.Coverage)
	}

	// A Bank Lain profile has no import source: its coverage stays manual, never email-complete.
	custom, _, err := s.AddUserBank(ctx, account.OwnerID, BankSelection{CustomName: "Koperasi Contoh"})
	if err != nil {
		t.Fatal(err)
	}
	customSummary, err := s.ComputeSummaryForBank(ctx, account.OwnerID, month, custom.BankID, now)
	if err != nil {
		t.Fatal(err)
	}
	if customSummary.Coverage != "EMPTY" {
		t.Fatalf("manual-only coverage = %s, want EMPTY", customSummary.Coverage)
	}
	if _, err := s.CreateTransaction(ctx, account.OwnerID, TransactionInput{
		Direction: "DEBIT", Source: "MANUAL", BankID: custom.BankID, AmountMinor: 4_500_000,
		EventAt: now, Description: "manual koperasi",
	}, now); err != nil {
		t.Fatal(err)
	}
	customSummary, err = s.ComputeSummaryForBank(ctx, account.OwnerID, month, custom.BankID, now)
	if err != nil {
		t.Fatal(err)
	}
	if customSummary.Coverage != "PARTIAL" {
		t.Fatalf("manual-only coverage with rows = %s, want PARTIAL", customSummary.Coverage)
	}

	// Tenant isolation: the same catalog bank for another owner must not inherit owner one's
	// import-job outcome.
	other, err := s.CreateAccount(ctx, "coverage-other@example.test", "Other", testBankDigest(), now)
	if err != nil {
		t.Fatal(err)
	}
	otherMandiri, _, err := s.AddUserBank(ctx, other.OwnerID, BankSelection{CatalogID: "bank_mandiri"})
	if err != nil {
		t.Fatal(err)
	}
	otherSummary, err := s.ComputeSummaryForBank(ctx, other.OwnerID, month, otherMandiri.BankID, now)
	if err != nil {
		t.Fatal(err)
	}
	if otherSummary.Coverage != "EMPTY" || otherSummary.TransactionCount != 0 {
		t.Fatalf("other owner coverage = %s count=%d, want manual EMPTY/0",
			otherSummary.Coverage, otherSummary.TransactionCount)
	}
}

// Migration 031 activates only the audited Jago transfer variant; QRIS remains held.
func TestJagoActivationIsTransferOnly(t *testing.T) {
	s, ctx := newSSOStore(t)
	rows, err := s.DB.QueryContext(ctx, `SELECT id, active, COALESCE(evidence_ref, '')
		FROM bank_import_sources WHERE catalog_id = 'bank_jago' ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	active := map[string]bool{}
	evidence := map[string]string{}
	for rows.Next() {
		var id, ref string
		var on int
		if err := rows.Scan(&id, &on, &ref); err != nil {
			t.Fatal(err)
		}
		active[id] = on == 1
		evidence[id] = ref
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if !active["src_jago_transfer"] {
		t.Fatal("jago TRANSFER was not activated")
	}
	if active["src_jago_qris"] {
		t.Fatal("jago QRIS must stay inactive until a positive marker is proven")
	}
	if !strings.Contains(evidence["src_jago_transfer"], "GMAIL_JAGO_FOLLOWUP") {
		t.Fatalf("transfer evidence ref = %q", evidence["src_jago_transfer"])
	}
}
