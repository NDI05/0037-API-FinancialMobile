package store

import (
	"testing"
	"time"
)

// importBankCandidateForCoverage builds a parsed debit candidate for one bank. The event instant is
// varied per call so the natural fingerprint stays unique across the test's rows.
func importBankCandidateForCoverage(t *testing.T, s *Store, bankID string, eventAt time.Time) ImportCandidate {
	t.Helper()
	candidate := importBankCandidate(t, s, eventAt)
	candidate.BankID = bankID
	candidate.MethodCode = MethodQRIS
	candidate.ParserVersion = GmailMultiSourceTemplateVersion
	return candidate
}

func perBankJobState(t *testing.T, s *Store, ownerID, jobID, bankID string) string {
	t.Helper()
	var state string
	if err := s.DB.QueryRow(`SELECT state FROM import_job_banks
		WHERE owner_id = ? AND job_id = ? AND bank_id = ?`,
		ownerID, jobID, bankID).Scan(&state); err != nil {
		t.Fatalf("per-bank row for %s: %v", bankID, err)
	}
	return state
}

// TestPerBankCoverageSeparatesTwoActiveSourceBanks is the PM finding 3 regression: one multi-source
// job in the same owner/month must be able to read COMPLETE for the bank with rows and EMPTY for the
// bank that produced no rows, instead of copying the aggregate state to both.
func TestPerBankCoverageSeparatesTwoActiveSourceBanks(t *testing.T) {
	s, ctx := newSSOStore(t)
	now := time.Now().UTC()
	account, err := s.CreateAccount(ctx, "coverage-two@example.test", "Two", testBankDigest(), now)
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
	monthID := monthIDFor(now)
	job, err := s.CreateImportJob(ctx, account.OwnerID, monthID, GmailMultiSourceTemplateVersion, now)
	if err != nil {
		t.Fatal(err)
	}
	// Both active-source banks are snapshotted before any candidate is seen.
	if got := perBankJobState(t, s, account.OwnerID, job.ID, mandiri.BankID); got != "PENDING" {
		t.Fatalf("snapshot Mandiri state = %s, want PENDING", got)
	}
	if got := perBankJobState(t, s, account.OwnerID, job.ID, bri.BankID); got != "PENDING" {
		t.Fatalf("snapshot BRI state = %s, want PENDING", got)
	}
	candidate := importBankCandidateForCoverage(t, s, mandiri.BankID, now)
	if _, _, _, err := s.ImportBatch(ctx, account.OwnerID, job.ID, "two-page", "two-hash",
		0, []ImportCandidate{candidate}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FinalizeImportJob(ctx, account.OwnerID, job.ID, "COMPLETE", "", now); err != nil {
		t.Fatal(err)
	}
	if got := perBankJobState(t, s, account.OwnerID, job.ID, mandiri.BankID); got != "COMPLETE" {
		t.Fatalf("Mandiri state = %s, want COMPLETE", got)
	}
	if got := perBankJobState(t, s, account.OwnerID, job.ID, bri.BankID); got != "EMPTY" {
		t.Fatalf("BRI state = %s, want EMPTY", got)
	}
	mandiriSummary, err := s.ComputeSummaryForBank(ctx, account.OwnerID, monthID, mandiri.BankID, now)
	if err != nil {
		t.Fatal(err)
	}
	briSummary, err := s.ComputeSummaryForBank(ctx, account.OwnerID, monthID, bri.BankID, now)
	if err != nil {
		t.Fatal(err)
	}
	if mandiriSummary.Coverage != "COMPLETE" || briSummary.Coverage != "EMPTY" {
		t.Fatalf("coverage Mandiri/BRI = %s/%s, want COMPLETE/EMPTY",
			mandiriSummary.Coverage, briSummary.Coverage)
	}
}

// A failed job must not flatten every bank to FAILED or COMPLETE. The bank that already contributed
// rows is PARTIAL; the bank that produced nothing is FAILED.
func TestPerBankCoverageFailedJobIsPerBank(t *testing.T) {
	s, ctx := newSSOStore(t)
	now := time.Now().UTC()
	eventAt := now.AddDate(0, -1, 0)
	monthID := monthIDFor(eventAt)
	account, err := s.CreateAccount(ctx, "coverage-failed@example.test", "Failed", testBankDigest(), now)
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
	job, err := s.CreateImportJob(ctx, account.OwnerID, monthID, GmailMultiSourceTemplateVersion, now)
	if err != nil {
		t.Fatal(err)
	}
	candidate := importBankCandidateForCoverage(t, s, mandiri.BankID, eventAt)
	if _, _, _, err := s.ImportBatch(ctx, account.OwnerID, job.ID, "failed-page", "failed-hash",
		0, []ImportCandidate{candidate}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FinalizeImportJob(ctx, account.OwnerID, job.ID, "FAILED", "provider_error", now); err != nil {
		t.Fatal(err)
	}
	if got := perBankJobState(t, s, account.OwnerID, job.ID, mandiri.BankID); got != "PARTIAL" {
		t.Fatalf("contributing Mandiri state = %s, want PARTIAL", got)
	}
	if got := perBankJobState(t, s, account.OwnerID, job.ID, bri.BankID); got != "FAILED" {
		t.Fatalf("empty BRI state = %s, want FAILED", got)
	}
	mandiriSummary, err := s.ComputeSummaryForBank(ctx, account.OwnerID, monthID, mandiri.BankID, now)
	if err != nil {
		t.Fatal(err)
	}
	briSummary, err := s.ComputeSummaryForBank(ctx, account.OwnerID, monthID, bri.BankID, now)
	if err != nil {
		t.Fatal(err)
	}
	if mandiriSummary.Coverage != "PARTIAL" || briSummary.Coverage != "FAILED" {
		t.Fatalf("coverage Mandiri/BRI = %s/%s, want PARTIAL/FAILED",
			mandiriSummary.Coverage, briSummary.Coverage)
	}
}

// Legacy/device jobs have no per-bank rows. They must not lend their aggregate COMPLETE state to a
// selected bank; the safe fallback is manual coverage (PARTIAL when rows exist).
func TestLegacyImportJobDoesNotClaimPerBankCompleteness(t *testing.T) {
	s, ctx := newSSOStore(t)
	now := time.Now().UTC()
	account, err := s.CreateAccount(ctx, "coverage-legacy@example.test", "Legacy", testBankDigest(), now)
	if err != nil {
		t.Fatal(err)
	}
	mandiri, _, err := s.AddUserBank(ctx, account.OwnerID, BankSelection{CatalogID: "bank_mandiri"})
	if err != nil {
		t.Fatal(err)
	}
	monthID := monthIDFor(now)
	if _, err := s.CreateTransaction(ctx, account.OwnerID, TransactionInput{
		Direction: "DEBIT", Source: "MANUAL", BankID: mandiri.BankID, AmountMinor: 1_000_000,
		EventAt: now, Description: "Manual Mandiri",
	}, now); err != nil {
		t.Fatal(err)
	}
	job, err := s.CreateImportJob(ctx, account.OwnerID, monthID, "livin-v1", now)
	if err != nil {
		t.Fatal(err)
	}
	// A legacy candidate carries no bank id, so ImportBatch must not create a per-bank claim.
	candidate := importBankCandidate(t, s, now)
	candidate.ParserVersion = "livin-v1"
	if _, _, _, err := s.ImportBatch(ctx, account.OwnerID, job.ID, "legacy-page", "legacy-hash",
		0, []ImportCandidate{candidate}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FinalizeImportJob(ctx, account.OwnerID, job.ID, "COMPLETE", "", now); err != nil {
		t.Fatal(err)
	}
	var perBank int
	if err := s.DB.QueryRow(`SELECT COUNT(*) FROM import_job_banks
		WHERE owner_id = ? AND job_id = ?`, account.OwnerID, job.ID).Scan(&perBank); err != nil {
		t.Fatal(err)
	}
	if perBank != 0 {
		t.Fatalf("legacy job created %d per-bank rows", perBank)
	}
	summary, err := s.ComputeSummaryForBank(ctx, account.OwnerID, monthID, mandiri.BankID, now)
	if err != nil {
		t.Fatal(err)
	}
	if summary.Coverage != "PARTIAL" {
		t.Fatalf("legacy job claimed coverage %s, want manual PARTIAL", summary.Coverage)
	}
	if summary.TransactionCount != 1 {
		t.Fatalf("legacy imported rows = %d, want 1", summary.TransactionCount)
	}
}

// An archived bank keeps its historical per-bank outcome; it must not inherit the active neighbor's
// state and its history stays resolvable.
func TestArchivedBankKeepsItsOwnCoverage(t *testing.T) {
	s, ctx := newSSOStore(t)
	now := time.Now().UTC()
	account, err := s.CreateAccount(ctx, "coverage-archive@example.test", "Archive", testBankDigest(), now)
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
	monthID := monthIDFor(now)
	job, err := s.CreateImportJob(ctx, account.OwnerID, monthID, GmailMultiSourceTemplateVersion, now)
	if err != nil {
		t.Fatal(err)
	}
	candidate := importBankCandidateForCoverage(t, s, mandiri.BankID, now)
	if _, _, _, err := s.ImportBatch(ctx, account.OwnerID, job.ID, "archive-page", "archive-hash",
		0, []ImportCandidate{candidate}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FinalizeImportJob(ctx, account.OwnerID, job.ID, "COMPLETE", "", now); err != nil {
		t.Fatal(err)
	}
	archived := true
	if _, err := s.UpdateUserBank(ctx, account.OwnerID, mandiri.BankID, nil, &archived); err != nil {
		t.Fatal(err)
	}
	mandiriSummary, err := s.ComputeSummaryForBank(ctx, account.OwnerID, monthID, mandiri.BankID, now)
	if err != nil {
		t.Fatal(err)
	}
	briSummary, err := s.ComputeSummaryForBank(ctx, account.OwnerID, monthID, bri.BankID, now)
	if err != nil {
		t.Fatal(err)
	}
	if mandiriSummary.Coverage != "COMPLETE" || mandiriSummary.TransactionCount != 1 {
		t.Fatalf("archived Mandiri coverage = %s count=%d, want COMPLETE/1",
			mandiriSummary.Coverage, mandiriSummary.TransactionCount)
	}
	if briSummary.Coverage != "EMPTY" {
		t.Fatalf("active BRI inherited archived Mandiri state: %s", briSummary.Coverage)
	}
}

// Per-bank rows are owner-scoped: one owner's COMPLETE scan cannot raise another owner's coverage in
// the same month, even when both selected the same catalog bank.
func TestPerBankCoverageIsOwnerScoped(t *testing.T) {
	s, ctx := newSSOStore(t)
	now := time.Now().UTC()
	ownerA, err := s.CreateAccount(ctx, "coverage-owner-a@example.test", "A", testBankDigest(), now)
	if err != nil {
		t.Fatal(err)
	}
	ownerB, err := s.CreateAccount(ctx, "coverage-owner-b@example.test", "B", testBankDigest(), now)
	if err != nil {
		t.Fatal(err)
	}
	mandiriA, _, err := s.AddUserBank(ctx, ownerA.OwnerID, BankSelection{CatalogID: "bank_mandiri"})
	if err != nil {
		t.Fatal(err)
	}
	mandiriB, _, err := s.AddUserBank(ctx, ownerB.OwnerID, BankSelection{CatalogID: "bank_mandiri"})
	if err != nil {
		t.Fatal(err)
	}
	monthID := monthIDFor(now)
	job, err := s.CreateImportJob(ctx, ownerA.OwnerID, monthID, GmailMultiSourceTemplateVersion, now)
	if err != nil {
		t.Fatal(err)
	}
	candidate := importBankCandidateForCoverage(t, s, mandiriA.BankID, now)
	if _, _, _, err := s.ImportBatch(ctx, ownerA.OwnerID, job.ID, "owner-a-page", "owner-a-hash",
		0, []ImportCandidate{candidate}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FinalizeImportJob(ctx, ownerA.OwnerID, job.ID, "COMPLETE", "", now); err != nil {
		t.Fatal(err)
	}
	summaryA, err := s.ComputeSummaryForBank(ctx, ownerA.OwnerID, monthID, mandiriA.BankID, now)
	if err != nil {
		t.Fatal(err)
	}
	summaryB, err := s.ComputeSummaryForBank(ctx, ownerB.OwnerID, monthID, mandiriB.BankID, now)
	if err != nil {
		t.Fatal(err)
	}
	if summaryA.Coverage != "COMPLETE" || summaryA.TransactionCount != 1 {
		t.Fatalf("owner A coverage = %s count=%d", summaryA.Coverage, summaryA.TransactionCount)
	}
	if summaryB.Coverage != "EMPTY" || summaryB.TransactionCount != 0 {
		t.Fatalf("owner B inherited owner A state: %s count=%d",
			summaryB.Coverage, summaryB.TransactionCount)
	}
}
