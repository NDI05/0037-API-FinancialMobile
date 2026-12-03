package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pam/recap/backend-go/internal/config"
)

// PM follow-up: migrations 030/031 must be additive on an installed 029 database. A legacy job has
// no per-bank rows, so coverage must fall back to manual instead of inheriting another bank's
// COMPLETE state; the Jago activation is transfer-only; legacy rows keep bank_id NULL.
func TestUpgradeFrom029KeepsLegacyCoverageSafeAndActivatesJagoTransfer(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "pam.db")
	raw, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, `CREATE TABLE schema_migrations (
		version INTEGER PRIMARY KEY, applied_at TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	migrations, err := LoadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	for _, migration := range migrations {
		if migration.Version > 29 {
			continue
		}
		for _, statement := range migration.Statements {
			if _, err := raw.ExecContext(ctx, statement); err != nil {
				t.Fatalf("migration %03d: %v", migration.Version, err)
			}
		}
		if _, err := raw.ExecContext(ctx,
			`INSERT INTO schema_migrations (version, applied_at) VALUES (?, ?)`,
			migration.Version, nowString(time.Now())); err != nil {
			t.Fatal(err)
		}
	}

	now := time.Date(2026, 12, 3, 5, 0, 0, 0, time.UTC)
	const ownerID = "u_legacycoverage"
	if _, err := raw.ExecContext(ctx, `INSERT INTO users
		(owner_id, email, display_name, salt, password_hash, kdf, created_at, last_seen_at,
		 updated_at)
		VALUES (?, 'coverage@example.test', 'Coverage', x'01', x'02',
		        'scrypt:N=32768,r=8,p=1', ?, ?, ?)`,
		ownerID, nowString(now), nowString(now), nowString(now)); err != nil {
		t.Fatal(err)
	}
	const bankSQL = `INSERT INTO user_banks
		(owner_id, bank_id, catalog_id, custom_name, label_snapshot, selected_at, updated_at)
		VALUES (?, ?, ?, NULL, ?, ?, ?)`
	for _, bank := range []struct{ id, catalog, label string }{
		{"ub_legacy_mandiri", "bank_mandiri", "Mandiri"},
		{"ub_legacy_bri", "bank_bri", "BRI"},
	} {
		if _, err := raw.ExecContext(ctx, bankSQL, ownerID, bank.id, bank.catalog, bank.label,
			nowString(now), nowString(now)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := raw.ExecContext(ctx, `INSERT INTO import_jobs
		(id, owner_id, month_id, state, template_version, pages_processed, pages_expected,
		 matched_count, imported_count, duplicate_count, skipped_count, unresolved_count,
		 counters_json, started_at, finished_at, error_code)
		VALUES ('job_legacy_complete', ?, '2026-11', 'COMPLETE', 'gmail-multi-source-v1',
		 1, 1, 1, 1, 0, 0, 0, '{}', ?, ?, NULL)`,
		ownerID, nowString(now), nowString(now)); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, `INSERT INTO transactions
		(id, owner_id, direction, source, amount_minor, currency, event_at_ms, month_id,
		 fingerprint, category_origin, sensitive_ciphertext, sensitive_iv, sensitive_tag,
		 key_version, created_at, updated_at)
		VALUES ('tx_legacy_029', ?, 'DEBIT', 'EMAIL', 12345, 'IDR', ?, '2026-11', ?, 'IMPORTED',
		 x'01', x'02', x'03', 1, ?, ?)`,
		ownerID, now.UnixMilli(), strings.Repeat("c", 32), nowString(now),
		nowString(now)); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	db, err := Open(ctx, config.Database{URL: "file:" + path})
	if err != nil {
		t.Fatalf("upgrade from 029 failed: %v", err)
	}
	defer db.Close()
	var count int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 31 {
		t.Fatalf("upgraded migrations = %d, want 31", count)
	}
	var jobBankRows int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM import_job_banks
		WHERE owner_id = ?`, ownerID).Scan(&jobBankRows); err != nil {
		t.Fatal(err)
	}
	if jobBankRows != 0 {
		t.Fatalf("legacy job gained %d per-bank rows", jobBankRows)
	}
	var bankID, methodCode, parserVersion sql.NullString
	var amount int64
	if err := db.QueryRowContext(ctx, `SELECT bank_id, method_code, amount_minor,
		COALESCE(parser_version, '') FROM transactions WHERE id = 'tx_legacy_029'`).
		Scan(&bankID, &methodCode, &amount, &parserVersion); err != nil {
		t.Fatal(err)
	}
	if bankID.Valid || methodCode.Valid || amount != 12345 {
		t.Fatalf("legacy transaction changed: bank=%v method=%v amount=%d",
			bankID, methodCode, amount)
	}

	var jagoTransfer, jagoQRIS int
	if err := db.QueryRowContext(ctx, `SELECT
		COALESCE(MAX(CASE WHEN id = 'src_jago_transfer' AND active = 1 THEN 1 ELSE 0 END), 0),
		COALESCE(MAX(CASE WHEN id = 'src_jago_qris' AND active = 1 THEN 1 ELSE 0 END), 0)
		FROM bank_import_sources WHERE catalog_id = 'bank_jago'`).
		Scan(&jagoTransfer, &jagoQRIS); err != nil {
		t.Fatal(err)
	}
	if jagoTransfer != 1 || jagoQRIS != 0 {
		t.Fatalf("jago activation transfer=%d qris=%d, want 1/0", jagoTransfer, jagoQRIS)
	}

	data := New(db, make([]byte, 32), 1)
	// The legacy COMPLETE job has no per-bank row: both banks must report manual coverage rather
	// than inheriting a completeness claim from an unrelated scan.
	coverage, err := data.coverage(ctx, ownerID, "2026-11", "ub_legacy_mandiri", 0)
	if err != nil {
		t.Fatal(err)
	}
	if coverage != "EMPTY" {
		t.Fatalf("legacy mandiri coverage = %s, want manual EMPTY", coverage)
	}
	coverage, err = data.coverage(ctx, ownerID, "2026-11", "ub_legacy_bri", 0)
	if err != nil {
		t.Fatal(err)
	}
	if coverage != "EMPTY" {
		t.Fatalf("legacy bri coverage = %s, want manual EMPTY", coverage)
	}
	assertNoForeignKeyViolations(t, db)
	t.Logf("upgrade 029->031: migrations=%d importJobBanks=%d jagoTransfer=%d jagoQRIS=%d "+
		"legacyBankNull=true coverage=manual foreignKeys=clean",
		count, jobBankRows, jagoTransfer, jagoQRIS)
}
