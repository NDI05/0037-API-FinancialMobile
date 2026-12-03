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
		"coverage-hash", 0, candidates, false, now); err != nil {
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

	// DELTA and late-arrival jobs can add bank rows without having scanned the complete month.
	incrementalAt := now.Add(time.Second)
	incremental, err := s.CreateImportJob(ctx, account.OwnerID, month,
		GmailIncrementalImportTemplateVersion, incrementalAt)
	if err != nil {
		t.Fatal(err)
	}
	candidates[0].Fingerprint = strings.Repeat("b", 32)
	candidates[0].BankID = bri.BankID
	if _, _, _, err := s.ImportBatch(ctx, account.OwnerID, incremental.ID, "delta-p0",
		"delta-hash", 0, candidates, false, incrementalAt); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FinalizeImportJob(ctx, account.OwnerID, incremental.ID, "COMPLETE", "", incrementalAt); err != nil {
		t.Fatal(err)
	}
	briSummary, err = s.ComputeSummaryForBank(ctx, account.OwnerID, month, bri.BankID, incrementalAt)
	if err != nil {
		t.Fatal(err)
	}
	if briSummary.Coverage != "PARTIAL" || briSummary.TransactionCount != 1 {
		t.Fatalf("incremental import falsely changed BRI month coverage: %s count=%d",
			briSummary.Coverage, briSummary.TransactionCount)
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

// A delta job is an event window, not a complete month scan. The legacy all-bank summary must keep
// the coverage of the latest full job even when a newer delta job is COMPLETE; otherwise one tick
// silently promotes PARTIAL to COMPLETE (FR-33, FR-96, BR-05).
func TestAllBankCoverageIgnoresIncrementalDelta(t *testing.T) {
	s, ctx := newSSOStore(t)
	now := time.Now().UTC()
	account, err := s.CreateAccount(ctx, "coverage-delta@example.test", "Coverage Delta",
		testBankDigest(), now)
	if err != nil {
		t.Fatal(err)
	}
	mandiri, _, err := s.AddUserBank(ctx, account.OwnerID, BankSelection{CatalogID: "bank_mandiri"})
	if err != nil {
		t.Fatal(err)
	}
	month := monthIDFor(now)
	if _, err := s.CreateTransaction(ctx, account.OwnerID, TransactionInput{
		Direction: "DEBIT", Source: "MANUAL", BankID: mandiri.BankID, AmountMinor: 2_500_000,
		EventAt: now, Description: "synthetic manual row",
	}, now); err != nil {
		t.Fatal(err)
	}
	// The last full-month scan failed. With a transaction present the legacy summary is PARTIAL.
	failed, err := s.CreateImportJob(ctx, account.OwnerID, month, "gmail-multi-source-v1", now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.FinalizeImportJob(ctx, account.OwnerID, failed.ID, "FAILED", "synthetic", now); err != nil {
		t.Fatal(err)
	}
	before, err := s.ComputeSummary(ctx, account.OwnerID, month, now)
	if err != nil {
		t.Fatal(err)
	}
	if before.Coverage != "PARTIAL" {
		t.Fatalf("all-bank coverage before delta = %s, want PARTIAL", before.Coverage)
	}

	// A newer COMPLETE delta must not upgrade the legacy all-bank coverage.
	incrementalAt := now.Add(time.Second)
	delta, err := s.CreateImportJob(ctx, account.OwnerID, month,
		GmailIncrementalImportTemplateVersion, incrementalAt)
	if err != nil {
		t.Fatal(err)
	}
	candidates := []ImportCandidate{{
		Fingerprint: strings.Repeat("d", 32), Status: "PARSED", Direction: "DEBIT",
		AmountMinor: 1_000_000, EventAt: incrementalAt, BankID: mandiri.BankID,
		MethodCode: MethodQRIS, ParserVersion: "gmail-livin-v3", Description: "synthetic delta row",
	}}
	if _, _, _, err := s.ImportBatch(ctx, account.OwnerID, delta.ID, "delta-coverage-p0",
		"delta-coverage-hash", 0, candidates, false, incrementalAt); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FinalizeImportJob(ctx, account.OwnerID, delta.ID, "COMPLETE", "", incrementalAt); err != nil {
		t.Fatal(err)
	}
	after, err := s.ComputeSummary(ctx, account.OwnerID, month, incrementalAt)
	if err != nil {
		t.Fatal(err)
	}
	if after.Coverage != "PARTIAL" {
		t.Fatalf("incremental delta promoted all-bank coverage to %s, want PARTIAL", after.Coverage)
	}
	if after.TransactionCount != 2 {
		t.Fatalf("all-bank transaction count = %d, want 2", after.TransactionCount)
	}
}

// Migration 032 holds both Jago sources after 031 briefly activated TRANSFER. A fresh install must
// never advertise Jago as import-capable until live OAuth/mailbox proof and owner authorization
// exist; QRIS stays held for the separate unproven-status reason.
func TestJagoSourcesAreHeldAfterMigration032(t *testing.T) {
	s, _ := newSSOStore(t)
	assertJagoSourcesHeld(t, s.DB)
}
