package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/pam/recap/backend-go/internal/config"
)

// Migration 035 exists because the legacy BACKFILL index allowed only one job per owner/month.
// A bank activated after that month completed needs its own resumable row without reopening the
// all-bank scan or overwriting the other banks' coverage.
func TestBankBackfillScopeIsUniqueAndCoverageDriven(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, config.Database{URL: "file:" + filepath.Join(t.TempDir(), "pam.db")})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := New(db, []byte("0123456789abcdef0123456789abcdef"), 1)
	now := time.Date(2026, 12, 4, 6, 0, 0, 0, time.UTC)
	account := newOnboardingAccount(t, s, ctx, "bank-scope@example.test")
	mandiri, _, err := s.AddUserBank(ctx, account.OwnerID, BankSelection{CatalogID: "bank_mandiri"})
	if err != nil {
		t.Fatal(err)
	}
	jago, _, err := s.AddUserBank(ctx, account.OwnerID, BankSelection{CatalogID: "bank_jago"})
	if err != nil {
		t.Fatal(err)
	}
	const month = "2026-11"
	start, end, err := ParseMonth(month)
	if err != nil {
		t.Fatal(err)
	}
	normal, err := s.EnsureGmailBackfillJob(ctx, account.OwnerID, month, start, end, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.FinishGmailSyncJob(ctx, account.OwnerID, normal.ID, "COMPLETE", "", now); err != nil {
		t.Fatal(err)
	}
	first, err := s.EnsureGmailBankBackfillJob(ctx, account.OwnerID, month, jago.BankID, start, end, now)
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.EnsureGmailBankBackfillJob(ctx, account.OwnerID, month, jago.BankID, start, end,
		now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if first.ID != second.ID || second.BankID != jago.BankID {
		t.Fatalf("bank job not reused: first=%s/%s second=%s/%s", first.ID, first.BankID,
			second.ID, second.BankID)
	}
	var scopedJobs int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM gmail_sync_jobs
		WHERE owner_id = ? AND kind = 'BACKFILL' AND month_id = ? AND bank_id = ?`,
		account.OwnerID, month, jago.BankID).Scan(&scopedJobs); err != nil {
		t.Fatal(err)
	}
	if scopedJobs != 1 {
		t.Fatalf("bank jobs for one owner/bank/month = %d, want 1", scopedJobs)
	}

	targets, err := s.MissingBankBackfillMonths(ctx, account.OwnerID, []string{month})
	if err != nil {
		t.Fatal(err)
	}
	if len(targets) != 2 {
		t.Fatalf("initial targets = %#v, want both selected banks", targets)
	}
	insertBankCoverage(t, s, ctx, account.OwnerID, month, mandiri.BankID, "COMPLETE", now)
	insertBankCoverage(t, s, ctx, account.OwnerID, month, jago.BankID, "PARTIAL", now)
	targets, err = s.MissingBankBackfillMonths(ctx, account.OwnerID, []string{month})
	if err != nil {
		t.Fatal(err)
	}
	if len(targets) != 1 || targets[0].BankID != jago.BankID || targets[0].MonthID != month {
		t.Fatalf("targets after Mandiri terminal + Jago partial = %#v, want Jago only", targets)
	}
	insertBankCoverage(t, s, ctx, account.OwnerID, month, jago.BankID, "EMPTY", now.Add(time.Minute))
	targets, err = s.MissingBankBackfillMonths(ctx, account.OwnerID, []string{month})
	if err != nil {
		t.Fatal(err)
	}
	if len(targets) != 0 {
		t.Fatalf("targets after terminal bank coverage = %#v, want none", targets)
	}

	// The bank row must not change the legacy month completion used by the initial backfill.
	completed, err := s.CompletedGmailBackfillMonths(ctx, account.OwnerID, start)
	if err != nil {
		t.Fatal(err)
	}
	if !completed[month] {
		t.Fatalf("legacy month completion lost after bank job: %#v", completed)
	}
	assertNoForeignKeyViolations(t, db)
}

// An installed 034 database has legacy all-bank BACKFILL rows with no bank scope. Migration 035
// must keep those rows as the all-bank scope, allow one bank-scoped row for the same month, and
// still reject a second row for the same scope after a restart.
func TestUpgradeFrom034PreservesLegacyBackfillAndAddsBankScope(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "pam.db")
	raw, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	applyMigrationsThrough(t, raw, 34)
	now := time.Date(2026, 12, 4, 6, 0, 0, 0, time.UTC)
	const ownerID = "u_bankscope034"
	if _, err := raw.ExecContext(ctx, `INSERT INTO users
		(owner_id, email, display_name, salt, password_hash, kdf, created_at, last_seen_at,
		 updated_at)
		VALUES (?, 'bankscope034@example.test', 'Bank Scope', x'01', x'02',
		        'scrypt:N=32768,r=8,p=1', ?, ?, ?)`,
		ownerID, nowString(now), nowString(now), nowString(now)); err != nil {
		t.Fatal(err)
	}
	start, end, err := ParseMonth("2026-11")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, `INSERT INTO gmail_sync_jobs
		(id, owner_id, kind, month_id, state, period_start, period_end, created_at, updated_at,
		 finished_at)
		VALUES ('gsj_legacy_034', ?, 'BACKFILL', '2026-11', 'COMPLETE', ?, ?, ?, ?, ?)`,
		ownerID, nowString(start), nowString(end), nowString(now), nowString(now),
		nowString(now)); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	db, err := Open(ctx, config.Database{URL: "file:" + path})
	if err != nil {
		t.Fatalf("upgrade from 034 failed: %v", err)
	}
	defer db.Close()
	var migrations int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations`).Scan(&migrations); err != nil {
		t.Fatal(err)
	}
	if migrations != 35 {
		t.Fatalf("upgraded migrations = %d, want 35", migrations)
	}
	var legacyBank sql.NullString
	if err := db.QueryRowContext(ctx, `SELECT bank_id FROM gmail_sync_jobs
		WHERE id = 'gsj_legacy_034'`).Scan(&legacyBank); err != nil {
		t.Fatal(err)
	}
	if legacyBank.Valid {
		t.Fatalf("legacy backfill gained bank scope %q", legacyBank.String)
	}
	insertScoped := func(id, bankID string) error {
		_, err := db.ExecContext(ctx, `INSERT INTO gmail_sync_jobs
			(id, owner_id, kind, month_id, bank_id, state, period_start, period_end, created_at,
			 updated_at)
			VALUES (?, ?, 'BACKFILL', '2026-11', ?, 'CREATED', ?, ?, ?, ?)`,
			id, ownerID, bankID, nowString(start), nowString(end), nowString(now), nowString(now))
		return err
	}
	if err := insertScoped("gsj_bank_034", "ub_jago_034"); err != nil {
		t.Fatalf("bank-scoped backfill after upgrade: %v", err)
	}
	if err := insertScoped("gsj_bank_034_dup", "ub_jago_034"); err == nil {
		t.Fatal("duplicate bank-scoped backfill was accepted")
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO gmail_sync_jobs
		(id, owner_id, kind, month_id, state, period_start, period_end, created_at, updated_at)
		VALUES ('gsj_legacy_034_dup', ?, 'BACKFILL', '2026-11', 'CREATED', ?, ?, ?, ?)`,
		ownerID, nowString(start), nowString(end), nowString(now), nowString(now)); err == nil {
		t.Fatal("duplicate all-bank backfill was accepted")
	}
	var indexCount int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master
		WHERE type = 'index' AND name = 'idx_gmail_sync_jobs_backfill_scope'`).
		Scan(&indexCount); err != nil {
		t.Fatal(err)
	}
	if indexCount != 1 {
		t.Fatalf("bank scope index count = %d, want 1", indexCount)
	}
	db.Close()

	reopened, err := Open(ctx, config.Database{URL: "file:" + path})
	if err != nil {
		t.Fatalf("second boot failed: %v", err)
	}
	defer reopened.Close()
	var after int
	if err := reopened.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations`).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if after != 35 {
		t.Fatalf("second boot migrations = %d, want 35", after)
	}
}

func insertBankCoverage(t *testing.T, s *Store, ctx context.Context, ownerID, monthID, bankID,
	state string, now time.Time) {
	t.Helper()
	jobID := "job_scope_" + bankID + "_" + monthID + "_" + state
	if _, err := s.DB.ExecContext(ctx, `INSERT INTO import_jobs
		(id, owner_id, month_id, state, template_version, started_at)
		VALUES (?, ?, ?, ?, 'gmail-multi-source-v1', ?)
		ON CONFLICT(id) DO NOTHING`,
		jobID, ownerID, monthID, state, nowString(now)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.ExecContext(ctx, `INSERT INTO import_job_banks
		(owner_id, job_id, bank_id, state, updated_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(owner_id, job_id, bank_id) DO UPDATE SET state = excluded.state`,
		ownerID, jobID, bankID, state, nowString(now)); err != nil {
		t.Fatal(err)
	}
}
