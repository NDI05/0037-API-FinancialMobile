package store

import (
	"errors"
	"testing"
	"time"
)

func importBankCandidate(t *testing.T, s *Store, eventAt time.Time) ImportCandidate {
	t.Helper()
	return ImportCandidate{
		Fingerprint:   s.IngestFingerprint("", "TOKO CONTOH", "DEBIT", 2_500_000, eventAt),
		Status:        "PARSED",
		Direction:     "DEBIT",
		AmountMinor:   2_500_000,
		EventAt:       eventAt,
		ParserVersion: "gmail-bri-v1",
		Confidence:    1,
		Description:   "Pembelian QRIS Berhasil",
		MerchantLabel: "TOKO CONTOH",
	}
}

func TestImportBatchWritesOwnerBankAndMethod(t *testing.T) {
	s, ctx := newSSOStore(t)
	now := time.Date(2026, 11, 24, 6, 0, 0, 0, time.UTC)
	account, err := s.CreateAccount(ctx, "import-bank@example.test", "Import", testBankDigest(), now)
	if err != nil {
		t.Fatal(err)
	}
	bank, _, err := s.AddUserBank(ctx, account.OwnerID,
		BankSelection{CatalogID: "bank_bri"})
	if err != nil {
		t.Fatal(err)
	}
	job, err := s.CreateImportJob(ctx, account.OwnerID, "2026-11", "gmail-bri-v1", now)
	if err != nil {
		t.Fatal(err)
	}
	eventAt := time.Date(2026, 11, 12, 8, 1, 0, 0, time.UTC) // 15:01 WIB
	candidate := importBankCandidate(t, s, eventAt)
	candidate.BankID = bank.BankID
	candidate.MethodCode = MethodQRIS
	candidate.Attributes = map[string]any{"reference": "900000000002", "feeMinor": int64(0),
		"totalMinor": int64(2_500_000)}

	counts, importedIDs, replayed, err := s.ImportBatch(ctx, account.OwnerID, job.ID, "page-1",
		"hash-1", 0, []ImportCandidate{candidate}, false, now)
	if err != nil {
		t.Fatal(err)
	}
	if replayed || counts.Imported != 1 || len(importedIDs) != 1 {
		t.Fatalf("counts = %+v imported=%v replayed=%v", counts, importedIDs, replayed)
	}
	var bankID, methodCode string
	var amount int64
	if err := s.DB.QueryRowContext(ctx, `SELECT COALESCE(bank_id, ''), COALESCE(method_code, ''),
		amount_minor FROM transactions WHERE owner_id = ? AND id = ?`,
		account.OwnerID, importedIDs[0]).Scan(&bankID, &methodCode, &amount); err != nil {
		t.Fatal(err)
	}
	if bankID != bank.BankID || methodCode != MethodQRIS || amount != 2_500_000 {
		t.Fatalf("stored bank=%q method=%q amount=%d", bankID, methodCode, amount)
	}

	// A replayed batch returns the stored counts and never inserts a second row.
	replayCounts, replayIDs, replayed, err := s.ImportBatch(ctx, account.OwnerID, job.ID, "page-1",
		"hash-1", 0, []ImportCandidate{candidate}, false, now)
	if err != nil {
		t.Fatal(err)
	}
	if !replayed || replayCounts.Imported != 1 || len(replayIDs) != 0 {
		t.Fatalf("replay = %+v ids=%v replayed=%v", replayCounts, replayIDs, replayed)
	}
	var rows int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM transactions WHERE owner_id = ?`,
		account.OwnerID).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 1 {
		t.Fatalf("replay created %d rows", rows)
	}
}

func TestImportBatchRejectsCrossOwnerBankAndUnsourcedMethod(t *testing.T) {
	s, ctx := newSSOStore(t)
	now := time.Date(2026, 11, 24, 6, 0, 0, 0, time.UTC)
	ownerA, err := s.CreateAccount(ctx, "import-owner-a@example.test", "A", testBankDigest(), now)
	if err != nil {
		t.Fatal(err)
	}
	ownerB, err := s.CreateAccount(ctx, "import-owner-b@example.test", "B", testBankDigest(), now)
	if err != nil {
		t.Fatal(err)
	}
	bankA, _, err := s.AddUserBank(ctx, ownerA.OwnerID, BankSelection{CatalogID: "bank_mandiri"})
	if err != nil {
		t.Fatal(err)
	}
	job, err := s.CreateImportJob(ctx, ownerB.OwnerID, "2026-11", "gmail-bri-v1", now)
	if err != nil {
		t.Fatal(err)
	}
	eventAt := time.Date(2026, 11, 12, 8, 1, 0, 0, time.UTC)
	candidate := importBankCandidate(t, s, eventAt)
	candidate.BankID = bankA.BankID
	candidate.MethodCode = MethodQRIS
	if _, _, _, err := s.ImportBatch(ctx, ownerB.OwnerID, job.ID, "page-1", "hash-1", 0,
		[]ImportCandidate{candidate}, false, now); !errors.Is(err, ErrInvalidBankSelection) {
		t.Fatalf("cross-owner bank error = %v, want ErrInvalidBankSelection", err)
	}

	candidate.BankID = ""
	candidate.MethodCode = MethodQRIS
	if _, _, _, err := s.ImportBatch(ctx, ownerB.OwnerID, job.ID, "page-2", "hash-2", 0,
		[]ImportCandidate{candidate}, false, now); !errors.Is(err, ErrInvalidBankSelection) {
		t.Fatalf("method without bank error = %v, want ErrInvalidBankSelection", err)
	}

	candidate.BankID = ""
	candidate.MethodCode = "VA"
	if _, _, _, err := s.ImportBatch(ctx, ownerB.OwnerID, job.ID, "page-3", "hash-3", 0,
		[]ImportCandidate{candidate}, false, now); !errors.Is(err, ErrInvalidMethodCode) {
		t.Fatalf("invalid method error = %v, want ErrInvalidMethodCode", err)
	}
	var rows int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM transactions WHERE owner_id = ?`,
		ownerB.OwnerID).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 0 {
		t.Fatalf("rejected batches wrote %d rows", rows)
	}
}

func TestImportBatchKeepsLegacyCandidateWithoutBank(t *testing.T) {
	s, ctx := newSSOStore(t)
	now := time.Date(2026, 11, 24, 6, 0, 0, 0, time.UTC)
	account, err := s.CreateAccount(ctx, "import-legacy@example.test", "Legacy", testBankDigest(), now)
	if err != nil {
		t.Fatal(err)
	}
	job, err := s.CreateImportJob(ctx, account.OwnerID, "2026-11", "livin-v1", now)
	if err != nil {
		t.Fatal(err)
	}
	eventAt := time.Date(2026, 11, 12, 8, 1, 0, 0, time.UTC)
	candidate := importBankCandidate(t, s, eventAt)
	candidate.ParserVersion = "livin-v1"
	counts, importedIDs, _, err := s.ImportBatch(ctx, account.OwnerID, job.ID, "page-1",
		"hash-1", 0, []ImportCandidate{candidate}, false, now)
	if err != nil {
		t.Fatal(err)
	}
	if counts.Imported != 1 || len(importedIDs) != 1 {
		t.Fatalf("legacy import counts = %+v", counts)
	}
	var bankID, methodCode *string
	if err := s.DB.QueryRowContext(ctx, `SELECT bank_id, method_code FROM transactions
		WHERE owner_id = ?`, account.OwnerID).Scan(&bankID, &methodCode); err != nil {
		t.Fatal(err)
	}
	if bankID != nil || methodCode != nil {
		t.Fatalf("legacy row gained bank=%v method=%v", bankID, methodCode)
	}
}
