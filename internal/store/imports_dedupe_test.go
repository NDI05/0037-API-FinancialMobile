package store

import (
	"context"
	"testing"
	"time"
)

// dedupeFixture is an isolated synthetic owner/job used to audit import identity without touching
// any real database. Every case here proves one identity rule the 13 Nov duplicate investigation
// depends on.
type dedupeFixture struct {
	s     *Store
	ctx   context.Context
	owner string
	job   ImportJob
	now   time.Time
}

func newDedupeFixture(t *testing.T) dedupeFixture {
	t.Helper()
	s, ctx := newSSOStore(t)
	now := time.Date(2026, 11, 24, 6, 0, 0, 0, time.UTC)
	s.Now = func() time.Time { return now }
	account, err := s.CreateAccount(ctx, "dedupe@example.test", "Dedupe", testBankDigest(), now)
	if err != nil {
		t.Fatal(err)
	}
	job, err := s.CreateImportJob(ctx, account.OwnerID, "2026-11", "gmail-multi-source-v1", now)
	if err != nil {
		t.Fatal(err)
	}
	return dedupeFixture{s: s, ctx: ctx, owner: account.OwnerID, job: job, now: now}
}

var dedupeEventAt = time.Date(2026, 11, 13, 4, 10, 0, 0, time.UTC) // 13 Nov 11:10 WIB

func (f dedupeFixture) candidate(sourceRef, merchant string) ImportCandidate {
	return ImportCandidate{
		Fingerprint:   f.s.IngestFingerprint(sourceRef, merchant, "DEBIT", 333_333, dedupeEventAt),
		SourceRef:     sourceRef,
		Status:        "PARSED",
		Direction:     "DEBIT",
		AmountMinor:   333_333,
		EventAt:       dedupeEventAt,
		ParserVersion: "gmail-mandiri-v1",
		Confidence:    1,
		Description:   "QRIS",
		MerchantLabel: merchant,
	}
}

func (f dedupeFixture) importPage(t *testing.T, batchKey, hash string,
	candidate ImportCandidate) (ImportBatchCounts, bool) {
	t.Helper()
	counts, _, replayed, err := f.s.ImportBatch(f.ctx, f.owner, f.job.ID, batchKey, hash, 0,
		[]ImportCandidate{candidate}, false, f.now)
	if err != nil {
		t.Fatalf("import %s: %v", batchKey, err)
	}
	return counts, replayed
}

func (f dedupeFixture) rowCount(t *testing.T) int {
	t.Helper()
	var rows int
	if err := f.s.DB.QueryRowContext(f.ctx, `SELECT COUNT(*) FROM transactions WHERE owner_id = ?`,
		f.owner).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	return rows
}

// TestImportBatchDeduplicatesBySourceRefAcrossBatches proves the sealed source reference is the
// stable identity: a later page whose reparse changed the fingerprint still cannot insert a second
// row for the same notification.
func TestImportBatchDeduplicatesBySourceRefAcrossBatches(t *testing.T) {
	f := newDedupeFixture(t)
	const ref = "g:0123456789abcdef:message-1"
	first := f.candidate(ref, "TOKO UJI")
	counts, replayed := f.importPage(t, "page-1", "hash-1", first)
	if replayed || counts.Imported != 1 || counts.Duplicates != 0 {
		t.Fatalf("first page = %+v replayed=%v", counts, replayed)
	}

	// A parser/merchant repair changes the fingerprint; the source reference stays canonical.
	reparsed := f.candidate(ref, "TOKO UJI BARU")
	if reparsed.Fingerprint == first.Fingerprint {
		t.Fatal("fixture did not change the fingerprint")
	}
	counts, replayed = f.importPage(t, "page-2", "hash-2", reparsed)
	if replayed || counts.Imported != 0 || counts.Duplicates != 1 {
		t.Fatalf("reparse page = %+v replayed=%v", counts, replayed)
	}
	if rows := f.rowCount(t); rows != 1 {
		t.Fatalf("source-ref replay created %d rows", rows)
	}

	// A replay of the exact page returns the stored counts and never inserts.
	counts, replayed = f.importPage(t, "page-1", "hash-1", first)
	if !replayed || counts.Imported != 1 {
		t.Fatalf("batch replay = %+v replayed=%v", counts, replayed)
	}
	if rows := f.rowCount(t); rows != 1 {
		t.Fatalf("batch replay created %d rows", rows)
	}
}

// TestImportBatchDeduplicatesByFingerprint proves the second identity key still catches a replay
// that arrives with a fresh source reference but the same client fingerprint.
func TestImportBatchDeduplicatesByFingerprint(t *testing.T) {
	f := newDedupeFixture(t)
	first := f.candidate("g:0123456789abcdef:message-1", "TOKO UJI")
	if counts, _ := f.importPage(t, "page-1", "hash-1", first); counts.Imported != 1 {
		t.Fatalf("first page = %+v", counts)
	}

	second := first
	second.SourceRef = "g:0123456789abcdef:message-2"
	counts, _ := f.importPage(t, "page-2", "hash-2", second)
	if counts.Imported != 0 || counts.Duplicates != 1 {
		t.Fatalf("fingerprint replay = %+v", counts)
	}
	if rows := f.rowCount(t); rows != 1 {
		t.Fatalf("fingerprint replay created %d rows", rows)
	}
}

// TestImportBatchKeepsDistinctGmailMessagesWithSameNaturalFields guards the opposite failure: two
// different notifications with the same direction, amount and instant are two ledger movements,
// and the cross-source merge must not collapse them.
func TestImportBatchKeepsDistinctGmailMessagesWithSameNaturalFields(t *testing.T) {
	f := newDedupeFixture(t)
	first := f.candidate("g:0123456789abcdef:message-1", "TOKO UJI")
	second := f.candidate("g:0123456789abcdef:message-2", "TOKO UJI")
	if first.Fingerprint == second.Fingerprint {
		t.Fatal("distinct messages produced the same fixture fingerprint")
	}
	if counts, _ := f.importPage(t, "page-1", "hash-1", first); counts.Imported != 1 {
		t.Fatalf("first message = %+v", counts)
	}
	if counts, _ := f.importPage(t, "page-2", "hash-2", second); counts.Imported != 1 {
		t.Fatalf("second message = %+v", counts)
	}
	if rows := f.rowCount(t); rows != 2 {
		t.Fatalf("distinct Gmail messages collapsed into %d rows", rows)
	}
}

// TestImportBatchWithoutSourceRefReliesOnClientFingerprint documents the residual gap that the
// Android import path currently has when it omits sourceRef: an identical replay is caught by the
// fingerprint, but a reparse that changes the fingerprint imports a second row. This test
// characterises the gap so it is not mistaken for a backend dedupe guarantee; the fix is for the
// client to send sourceRef (or keep the fingerprint stable across reparses).
func TestImportBatchWithoutSourceRefReliesOnClientFingerprint(t *testing.T) {
	f := newDedupeFixture(t)
	first := f.candidate("", "TOKO UJI")
	if counts, _ := f.importPage(t, "page-1", "hash-1", first); counts.Imported != 1 {
		t.Fatalf("first page = %+v", counts)
	}
	if counts, _ := f.importPage(t, "page-2", "hash-2", first); counts.Imported != 0 ||
		counts.Duplicates != 1 {
		t.Fatalf("identical replay without sourceRef = %+v", counts)
	}

	reparsed := f.candidate("", "TOKO UJI BARU")
	if counts, _ := f.importPage(t, "page-3", "hash-3", reparsed); counts.Imported != 1 {
		t.Fatalf("changed fingerprint without sourceRef = %+v", counts)
	}
	if rows := f.rowCount(t); rows != 2 {
		t.Fatalf("expected the documented fingerprint gap to create 2 rows, got %d", rows)
	}
}
