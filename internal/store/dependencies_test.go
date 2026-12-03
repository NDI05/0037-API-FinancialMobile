package store

import (
	"testing"
	"time"
)

// The analysis cache identity must differ per bank even when the owner/month revisions are equal,
// and a legacy budget row must not influence it after the v0.3 budget retirement.
func TestSnapshotDependenciesAreBankScopedAndBudgetFree(t *testing.T) {
	s, ctx := newSSOStore(t)
	account, err := s.CreateAccount(ctx, "bank-cache@example.test", "Bank Cache", testBankDigest(),
		time.Now().UTC())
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
	now := time.Now().UTC()
	monthID := monthIDFor(now)

	mandiriDeps, err := s.SnapshotDependencies(ctx, account.OwnerID, monthID, mandiri.BankID)
	if err != nil {
		t.Fatal(err)
	}
	briDeps, err := s.SnapshotDependencies(ctx, account.OwnerID, monthID, bri.BankID)
	if err != nil {
		t.Fatal(err)
	}
	if mandiriDeps.Hash == briDeps.Hash || mandiriDeps.CoverageHash == briDeps.CoverageHash {
		t.Fatalf("bank scopes share a dependency hash: %+v %+v", mandiriDeps, briDeps)
	}
	allDeps, err := s.SnapshotDependencies(ctx, account.OwnerID, monthID, "")
	if err != nil {
		t.Fatal(err)
	}
	if allDeps.Hash == mandiriDeps.Hash {
		t.Fatalf("all-bank scope equals a single bank scope")
	}

	if _, err := s.DB.ExecContext(ctx, `INSERT INTO budget_plans
		(id, owner_id, month_id, ciphertext, iv, tag, key_version, created_at, updated_at,
		 revision, expected_income_minor, planned_savings_minor)
		VALUES ('plan_legacy', ?, ?, x'00', x'00', x'00', 1, ?, ?, 3, 900000000, 100000000)`,
		account.OwnerID, monthID, now.Format(time.RFC3339), now.Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
	afterBudget, err := s.SnapshotDependencies(ctx, account.OwnerID, monthID, mandiri.BankID)
	if err != nil {
		t.Fatal(err)
	}
	if afterBudget.Hash != mandiriDeps.Hash {
		t.Fatalf("legacy budget changed the dependency hash: %s -> %s", mandiriDeps.Hash,
			afterBudget.Hash)
	}
}

func TestPerBankCoverageDistinguishesManualOnlyBanks(t *testing.T) {
	s, ctx := newSSOStore(t)
	account, err := s.CreateAccount(ctx, "coverage@example.test", "Coverage", testBankDigest(),
		time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	mandiri, _, err := s.AddUserBank(ctx, account.OwnerID, BankSelection{CatalogID: "bank_mandiri"})
	if err != nil {
		t.Fatal(err)
	}
	custom, _, err := s.AddUserBank(ctx, account.OwnerID,
		BankSelection{CustomName: "Koperasi Manual"})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	monthID := monthIDFor(now)
	if _, err := s.CreateTransaction(ctx, account.OwnerID, TransactionInput{
		Direction: "DEBIT", Source: "MANUAL", BankID: custom.BankID, AmountMinor: 5_000_000,
		EventAt: now, Description: "Belanja manual",
	}, now); err != nil {
		t.Fatal(err)
	}
	customSummary, err := s.ComputeSummaryForBank(ctx, account.OwnerID, monthID, custom.BankID, now)
	if err != nil {
		t.Fatal(err)
	}
	if customSummary.Coverage != "PARTIAL" {
		t.Fatalf("manual-only bank coverage = %s, want PARTIAL", customSummary.Coverage)
	}
	mandiriSummary, err := s.ComputeSummaryForBank(ctx, account.OwnerID, monthID, mandiri.BankID, now)
	if err != nil {
		t.Fatal(err)
	}
	if mandiriSummary.Coverage != "EMPTY" {
		t.Fatalf("empty bank coverage = %s, want EMPTY", mandiriSummary.Coverage)
	}

	if _, err := s.CreateTransaction(ctx, account.OwnerID, TransactionInput{
		Direction: "DEBIT", Source: "MANUAL", BankID: mandiri.BankID, AmountMinor: 7_000_000,
		EventAt: now, Description: "Belanja Mandiri",
	}, now); err != nil {
		t.Fatal(err)
	}
	// A multi-source job records its own per-bank rows. Only the Mandiri snapshot exists here
	// because the custom "Bank Lain" selection has no import source.
	job, err := s.CreateImportJob(ctx, account.OwnerID, monthID,
		GmailMultiSourceTemplateVersion, now)
	if err != nil {
		t.Fatal(err)
	}
	candidate := importBankCandidate(t, s, now)
	candidate.BankID = mandiri.BankID
	candidate.MethodCode = MethodQRIS
	candidate.ParserVersion = GmailMultiSourceTemplateVersion
	if _, _, _, err := s.ImportBatch(ctx, account.OwnerID, job.ID, "coverage-page", "hash",
		0, []ImportCandidate{candidate}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FinalizeImportJob(ctx, account.OwnerID, job.ID, "COMPLETE", "", now); err != nil {
		t.Fatal(err)
	}
	completed, err := s.ComputeSummaryForBank(ctx, account.OwnerID, monthID, mandiri.BankID, now)
	if err != nil {
		t.Fatal(err)
	}
	if completed.Coverage != "COMPLETE" {
		t.Fatalf("completed import coverage = %s, want COMPLETE", completed.Coverage)
	}
	customAfter, err := s.ComputeSummaryForBank(ctx, account.OwnerID, monthID, custom.BankID, now)
	if err != nil {
		t.Fatal(err)
	}
	if customAfter.Coverage != "PARTIAL" {
		t.Fatalf("manual-only bank inherited email coverage: %s", customAfter.Coverage)
	}
}
