package store

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pam/recap/backend-go/internal/config"
)

// TestUpgradeFrom029AddsFollowupSchemaWithoutGuessingBanks applies migrations 030/031 to an
// isolated 029 snapshot. The snapshot deliberately contains a legacy COMPLETE import job, a
// bankless EMAIL row and a banked MANUAL row: the upgrade must add per-bank accounting and Jago
// transfer activation without inventing a bank for any legacy row or per-bank claim.
func TestUpgradeFrom029AddsFollowupSchemaWithoutGuessingBanks(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "pam.db")
	raw, err := sql.Open("sqlite", "file:"+path+"?_pragma=foreign_keys(1)")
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
	now := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	ownerID := OwnerIDForEmail("upgrade-029@example.test")
	if _, err := raw.ExecContext(ctx, `INSERT INTO users
		(owner_id, email, display_name, salt, password_hash, kdf, created_at, last_seen_at,
		 role, status, auth_version, revision, updated_at)
		VALUES (?, 'upgrade-029@example.test', 'Legacy', x'01', x'02', 'scrypt:N=32768,r=8,p=1',
		        ?, ?, 'USER', 'ACTIVE', 0, 0, ?)`,
		ownerID, nowString(now), nowString(now), nowString(now)); err != nil {
		t.Fatal(err)
	}
	for _, bank := range []struct {
		id, catalog, custom, label string
	}{
		{"ub_mandiri", "bank_mandiri", "", "Bank Mandiri"},
		{"ub_custom", "", "Koperasi Manual", "Koperasi Manual"},
	} {
		if _, err := raw.ExecContext(ctx, `INSERT INTO user_banks
			(owner_id, bank_id, catalog_id, custom_name, label_snapshot, selected_at, updated_at,
			 archived_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, NULL)`,
			ownerID, bank.id, nullString(bank.catalog), nullString(bank.custom), bank.label,
			nowString(now), nowString(now)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := raw.ExecContext(ctx, `INSERT INTO import_jobs
		(id, owner_id, month_id, state, template_version, pages_processed, matched_count,
		 imported_count, duplicate_count, skipped_count, unresolved_count, started_at,
		 finished_at, error_code)
		VALUES ('job_legacy_029', ?, '2026-11', 'COMPLETE', 'livin-v1', 1, 1, 1, 0, 0, 0, ?, ?, NULL)`,
		ownerID, nowString(now), nowString(now)); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, `INSERT INTO import_skipped
		(id, owner_id, job_id, reason_code, page_ordinal, candidate_ordinal, created_at)
		VALUES ('skip_legacy_029', ?, 'job_legacy_029', 'template_unknown', 0, 0, ?)`,
		ownerID, nowString(now)); err != nil {
		t.Fatal(err)
	}
	const txSQL = `INSERT INTO transactions
		(id, owner_id, direction, source, bank_id, amount_minor, currency, event_at_ms, month_id,
		 fingerprint, parser_version, category_origin, sensitive_ciphertext, sensitive_iv,
		 sensitive_tag, key_version, created_at, updated_at)
		VALUES (?, ?, 'DEBIT', ?, ?, ?, 'IDR', ?, '2026-11', ?, ?, 'IMPORTED', x'01', x'02',
		        x'03', 1, ?, ?)`
	transactions := []struct {
		id, source, fingerprint string
		bankID                  any
		amount                  int64
	}{
		{"tx_legacy_email_029", "EMAIL", strings.Repeat("a", 32), nil, 1234},
		{"tx_manual_bank_029", "MANUAL", strings.Repeat("b", 32), "ub_custom", 5678},
	}
	for _, tx := range transactions {
		if _, err := raw.ExecContext(ctx, txSQL, tx.id, ownerID, tx.source, tx.bankID, tx.amount,
			now.UnixMilli(), tx.fingerprint, nullString("gmail-livin-v2"), nowString(now),
			nowString(now)); err != nil {
			t.Fatal(err)
		}
	}
	raw.Close()

	db, err := Open(ctx, config.Database{URL: "file:" + path})
	if err != nil {
		t.Fatalf("upgrade from 029 failed: %v", err)
	}
	defer db.Close()
	var applied int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations`).Scan(&applied); err != nil {
		t.Fatal(err)
	}
	if applied != len(migrations) {
		t.Fatalf("upgraded migrations = %d, embedded = %d", applied, len(migrations))
	}
	if !columnExists(t, db, "import_skipped", "bank_id") {
		t.Fatal("import_skipped.bank_id missing after upgrade")
	}
	var perBankRows int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM import_job_banks
		WHERE owner_id = ? AND job_id = 'job_legacy_029'`, ownerID).Scan(&perBankRows); err != nil {
		t.Fatal(err)
	}
	if perBankRows != 0 {
		t.Fatalf("legacy job gained %d per-bank claims", perBankRows)
	}
	var legacySkipBank sql.NullString
	if err := db.QueryRowContext(ctx, `SELECT bank_id FROM import_skipped
		WHERE id = 'skip_legacy_029'`).Scan(&legacySkipBank); err != nil {
		t.Fatal(err)
	}
	if legacySkipBank.Valid {
		t.Fatalf("legacy skip gained bank %q", legacySkipBank.String)
	}
	var txCount int
	var total int64
	var banked, methoded int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(amount_minor), 0),
		COALESCE(SUM(CASE WHEN bank_id IS NOT NULL THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN method_code IS NOT NULL THEN 1 ELSE 0 END), 0)
		FROM transactions`).Scan(&txCount, &total, &banked, &methoded); err != nil {
		t.Fatal(err)
	}
	if txCount != 2 || total != 6912 || banked != 1 || methoded != 0 {
		t.Fatalf("transactions count=%d total=%d banked=%d methoded=%d, want 2/6912/1/0",
			txCount, total, banked, methoded)
	}
	var emailBank sql.NullString
	if err := db.QueryRowContext(ctx, `SELECT bank_id FROM transactions
		WHERE id = 'tx_legacy_email_029'`).Scan(&emailBank); err != nil {
		t.Fatal(err)
	}
	if emailBank.Valid {
		t.Fatalf("legacy EMAIL row gained bank %q", emailBank.String)
	}
	var bankRows int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM user_banks`).Scan(&bankRows); err != nil {
		t.Fatal(err)
	}
	if bankRows != 2 {
		t.Fatalf("user_banks = %d, want 2 (no guessed mappings)", bankRows)
	}
	var jagoActive, jagoTransfer, jagoQRIS int
	var evidence, method, template, domains string
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM bank_import_sources
		WHERE catalog_id = 'bank_jago' AND active = 1`).Scan(&jagoActive); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT active, evidence_ref, method_code, template_version,
		sender_domains FROM bank_import_sources WHERE id = 'src_jago_transfer'`).Scan(
		&jagoTransfer, &evidence, &method, &template, &domains); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT active FROM bank_import_sources
		WHERE id = 'src_jago_qris'`).Scan(&jagoQRIS); err != nil {
		t.Fatal(err)
	}
	if jagoActive != 1 || jagoTransfer != 1 || jagoQRIS != 0 {
		t.Fatalf("jago active=%d transfer=%d qris=%d, want 1/1/0", jagoActive, jagoTransfer, jagoQRIS)
	}
	if method != "TRANSFER" || template != "gmail-jago-v1" || domains != `["jago.com"]` ||
		!strings.Contains(evidence, "gmail-jago-transfer") {
		t.Fatalf("jago transfer method=%q template=%q domains=%q evidence=%q", method, template,
			domains, evidence)
	}
	assertNoForeignKeyViolations(t, db)
	t.Logf("upgrade029: migrations=%d transactions=%d amountMinor=%d banked=%d methoded=%d "+
		"userBanks=%d legacyJobPerBankRows=%d jagoActive=%d foreignKeys=clean",
		applied, txCount, total, banked, methoded, bankRows, perBankRows, jagoActive)

	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(ctx, config.Database{URL: "file:" + path})
	if err != nil {
		t.Fatalf("reopen after upgrade failed: %v", err)
	}
	defer reopened.Close()
	var after int
	if err := reopened.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations`).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if after != applied {
		t.Fatalf("second boot migrations = %d, want %d", after, applied)
	}
}

// TestUpgradeFrom022KeepsLegacyTransactionsBankless is the older-baseline companion proof: the same
// additive migrations run over a 022 snapshot without mutating legacy amounts or assigning banks.
func TestUpgradeFrom022KeepsLegacyTransactionsBankless(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "pam.db")
	raw, err := sql.Open("sqlite", "file:"+path+"?_pragma=foreign_keys(1)")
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
		if migration.Version > 22 {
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
	now := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	ownerID := OwnerIDForEmail("upgrade-022-followup@example.test")
	if _, err := raw.ExecContext(ctx, `INSERT INTO users
		(owner_id, email, display_name, salt, password_hash, kdf, created_at, last_seen_at,
		 role, status, auth_version, revision, updated_at)
		VALUES (?, 'upgrade-022-followup@example.test', 'Legacy', x'01', x'02',
		        'scrypt:N=32768,r=8,p=1', ?, ?, 'USER', 'ACTIVE', 0, 0, ?)`,
		ownerID, nowString(now), nowString(now), nowString(now)); err != nil {
		t.Fatal(err)
	}
	const txSQL = `INSERT INTO transactions
		(id, owner_id, direction, source, amount_minor, currency, event_at_ms, month_id,
		 fingerprint, category_origin, sensitive_ciphertext, sensitive_iv, sensitive_tag,
		 key_version, created_at, updated_at)
		VALUES (?, ?, 'DEBIT', ?, ?, 'IDR', ?, '2026-11', ?, 'IMPORTED', x'01', x'02', x'03',
		        1, ?, ?)`
	for index, tx := range []struct {
		id, source string
		amount     int64
	}{
		{"tx_022_email", "EMAIL", 2500},
		{"tx_022_manual", "MANUAL", 7500},
	} {
		if _, err := raw.ExecContext(ctx, txSQL, tx.id, ownerID, tx.source, tx.amount,
			now.UnixMilli(), fmt.Sprintf("%032d", index+1), nowString(now), nowString(now)); err != nil {
			t.Fatal(err)
		}
	}
	raw.Close()

	db, err := Open(ctx, config.Database{URL: "file:" + path})
	if err != nil {
		t.Fatalf("upgrade from 022 failed: %v", err)
	}
	defer db.Close()
	var applied, txCount, banked int
	var total int64
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations`).Scan(&applied); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(amount_minor), 0),
		COALESCE(SUM(CASE WHEN bank_id IS NOT NULL THEN 1 ELSE 0 END), 0)
		FROM transactions`).Scan(&txCount, &total, &banked); err != nil {
		t.Fatal(err)
	}
	if applied != len(migrations) || txCount != 2 || total != 10000 || banked != 0 {
		t.Fatalf("upgrade022 applied=%d/%d tx=%d total=%d banked=%d",
			applied, len(migrations), txCount, total, banked)
	}
	if !columnExists(t, db, "import_skipped", "bank_id") {
		t.Fatal("import_skipped.bank_id missing after 022 upgrade")
	}
	var jagoActive int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM bank_import_sources
		WHERE catalog_id = 'bank_jago' AND active = 1`).Scan(&jagoActive); err != nil {
		t.Fatal(err)
	}
	if jagoActive != 1 {
		t.Fatalf("active Jago sources = %d, want exactly transfer", jagoActive)
	}
	assertNoForeignKeyViolations(t, db)
	t.Logf("upgrade022: migrations=%d transactions=%d amountMinor=%d banked=%d jagoActive=%d "+
		"foreignKeys=clean", applied, txCount, total, banked, jagoActive)
}
