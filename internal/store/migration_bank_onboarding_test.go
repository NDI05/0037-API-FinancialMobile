package store

import (
	"context"
	"database/sql"
	"encoding/hex"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pam/recap/backend-go/internal/config"
)

func TestFreshDatabaseReachesOnboardingSchema(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, config.Database{URL: "file:" + filepath.Join(t.TempDir(), "pam.db")})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	var count int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	embedded, err := LoadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	if count != len(embedded) {
		t.Fatalf("migration count = %d, embedded = %d", count, len(embedded))
	}
	for version := 23; version <= len(embedded); version++ {
		var exists int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations WHERE version = ?`,
			version).Scan(&exists); err != nil || exists != 1 {
			t.Fatalf("migration %d present=%d err=%v", version, exists, err)
		}
	}

	var catalogs int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM bank_catalog WHERE active = 1`).
		Scan(&catalogs); err != nil {
		t.Fatal(err)
	}
	if catalogs != 34 {
		t.Fatalf("active catalog entries = %d, want 34", catalogs)
	}
	var sources int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM bank_import_sources WHERE active = 1`).
		Scan(&sources); err != nil {
		t.Fatal(err)
	}
	if sources != 6 {
		t.Fatalf("active import sources = %d, want 6 (Mandiri QRIS/BI_FAST + BRI QRIS/TRANSFER/BI_FAST + Jago TRANSFER)",
			sources)
	}
	var jagoDomains string
	if err := db.QueryRowContext(ctx, `SELECT sender_domains FROM bank_import_sources
		WHERE catalog_id = 'bank_jago' LIMIT 1`).Scan(&jagoDomains); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(jagoDomains, ".example") || !strings.Contains(jagoDomains, "jago.com") {
		t.Fatalf("jago seed domains = %s", jagoDomains)
	}
	var jagoTransferActive, jagoQRISActive int
	var jagoEvidence string
	if err := db.QueryRowContext(ctx, `SELECT active, evidence_ref FROM bank_import_sources
		WHERE id = 'src_jago_transfer'`).Scan(&jagoTransferActive, &jagoEvidence); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT active FROM bank_import_sources
		WHERE id = 'src_jago_qris'`).Scan(&jagoQRISActive); err != nil {
		t.Fatal(err)
	}
	if jagoTransferActive != 1 || jagoQRISActive != 0 ||
		!strings.Contains(jagoEvidence, "jago-transfer") {
		t.Fatalf("jago transfer active=%d qris=%d evidence=%q", jagoTransferActive,
			jagoQRISActive, jagoEvidence)
	}

	for _, column := range []struct {
		table, name string
	}{
		{"users", "registration_completed_at"},
		{"auth_sessions", "scope"},
		{"transactions", "bank_id"},
		{"transactions", "method_code"},
		{"summaries", "bank_id"},
		{"analyses", "bank_id"},
		{"import_skipped", "bank_id"},
	} {
		if !columnExists(t, db, column.table, column.name) {
			t.Fatalf("%s.%s missing", column.table, column.name)
		}
	}
	for _, table := range []string{"bank_catalog", "user_banks", "bank_import_sources",
		"notification_preferences", "device_registrations", "notification_events",
		"notification_event_transactions", "notification_deliveries", "import_job_banks"} {
		var exists int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master
			WHERE type = 'table' AND name = ?`, table).Scan(&exists); err != nil || exists != 1 {
			t.Fatalf("table %s present=%d err=%v", table, exists, err)
		}
	}
	assertNoForeignKeyViolations(t, db)
	t.Logf("fresh: migrations=%d catalogActive=%d importSourcesActive=%d foreignKeys=clean",
		count, catalogs, sources)
}

// The bank dimension replaced UNIQUE(owner_id, month_id) with an expression unique index. The
// legacy summary upsert targets those columns, so it must still resolve to a unique constraint
// after migration 025.
func TestSummaryUpsertSurvivesBankDimensionMigration(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, config.Database{URL: "file:" + filepath.Join(t.TempDir(), "pam.db")})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := New(db, make([]byte, 32), 1)
	account, err := s.CreateAccount(ctx, "summary-bank@example.test", "Summary",
		testBankDigest(), time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if _, err := s.UpsertSummary(ctx, account.OwnerID, "2026-11", "", 1,
		map[string]any{"coverage": "PARTIAL"}, now); err != nil {
		t.Fatalf("first upsert: %v", err)
	}
	stored, err := s.UpsertSummary(ctx, account.OwnerID, "2026-11", "", 2,
		map[string]any{"coverage": "FULL"}, now.Add(time.Minute))
	if err != nil {
		t.Fatalf("second upsert: %v", err)
	}
	if stored.InputRevision != 2 || stored.Coverage != "FULL" {
		t.Fatalf("upsert did not replace the legacy row: %#v", stored)
	}
	var count int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM summaries WHERE owner_id = ? AND month_id = ?`,
		account.OwnerID, "2026-11").Scan(&count); err != nil || count != 1 {
		t.Fatalf("summary rows = %d err=%v, want 1", count, err)
	}
}

func TestUpgradeFrom022PreservesLegacyDataAndLeavesBanksNull(t *testing.T) {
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
	const userSQL = `INSERT INTO users
		(owner_id, email, display_name, salt, password_hash, kdf, created_at, last_seen_at,
		 role, status, auth_version, revision, updated_at)
		VALUES (?, ?, 'Legacy', x'01', x'02', 'scrypt:N=32768,r=8,p=1', ?, ?, 'USER', 'ACTIVE',
		        0, 0, ?)`
	passwordOwner := OwnerIDForEmail("legacy-password@example.test")
	googleOwner := OwnerIDForEmail("legacy-google@example.test")
	for _, owner := range []struct{ id, email string }{
		{passwordOwner, "legacy-password@example.test"},
		{googleOwner, "legacy-google@example.test"},
	} {
		if _, err := raw.ExecContext(ctx, userSQL, owner.id, owner.email, nowString(now),
			nowString(now), nowString(now)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := raw.ExecContext(ctx, `INSERT INTO google_identities
		(issuer, subject, owner_id, email, created_at, last_login_at)
		VALUES ('https://accounts.google.com', 'legacy-sub', ?, ?, ?, ?)`,
		googleOwner, "legacy-google@example.test", nowString(now), nowString(now)); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, `INSERT INTO auth_sessions
		(id, owner_id, family_id, created_at, last_seen_at, expires_at)
		VALUES ('sess_legacy', ?, 'fam_legacy', ?, ?, ?)`,
		passwordOwner, nowString(now), nowString(now), nowString(now.Add(time.Hour))); err != nil {
		t.Fatal(err)
	}
	const txSQL = `INSERT INTO transactions
		(id, owner_id, direction, source, amount_minor, currency, event_at_ms, month_id,
		 fingerprint, category_origin, sensitive_ciphertext, sensitive_iv, sensitive_tag,
		 key_version, created_at, updated_at)
		VALUES (?, ?, 'DEBIT', ?, ?, 'IDR', ?, ?, ?, ?, x'01', x'02', x'03', 1, ?, ?)`
	transactions := []struct {
		id, source, fingerprint string
		amount                  int64
	}{
		{"tx_legacy_email", "EMAIL", strings.Repeat("a", 32), 1234},
		{"tx_legacy_manual", "MANUAL", strings.Repeat("b", 32), 5678},
	}
	for _, tx := range transactions {
		if _, err := raw.ExecContext(ctx, txSQL, tx.id, passwordOwner, tx.source, tx.amount,
			now.UnixMilli(), "2026-11", tx.fingerprint, "IMPORTED",
			nowString(now), nowString(now)); err != nil {
			t.Fatal(err)
		}
	}
	summaryCipher := []byte("legacy-summary-ciphertext")
	if _, err := raw.ExecContext(ctx, `INSERT INTO summaries
		(id, owner_id, month_id, input_revision, coverage, ciphertext, iv, tag, key_version,
		 created_at, updated_at)
		VALUES ('sum_legacy', ?, '2026-11', 7, 'FULL', ?, x'02', x'03', 1, ?, ?)`,
		passwordOwner, summaryCipher, nowString(now), nowString(now)); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	db, err := Open(ctx, config.Database{URL: "file:" + path})
	if err != nil {
		t.Fatalf("upgrade from 022 failed: %v", err)
	}
	defer db.Close()

	var count int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	embedded, err := LoadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	if count != len(embedded) {
		t.Fatalf("upgraded migrations = %d, embedded = %d", count, len(embedded))
	}
	var txCount int
	var total int64
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(amount_minor), 0)
		FROM transactions`).Scan(&txCount, &total); err != nil {
		t.Fatal(err)
	}
	if txCount != 2 || total != 6912 {
		t.Fatalf("transactions = %d total=%d, want 2/6912", txCount, total)
	}
	var banked, methoded, manual int
	if err := db.QueryRowContext(ctx, `SELECT
		COALESCE(SUM(CASE WHEN bank_id IS NOT NULL THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN method_code IS NOT NULL THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN source = 'MANUAL' THEN 1 ELSE 0 END), 0)
		FROM transactions`).Scan(&banked, &methoded, &manual); err != nil {
		t.Fatal(err)
	}
	if banked != 0 || methoded != 0 || manual != 1 {
		t.Fatalf("legacy banked=%d methoded=%d manual=%d, want 0/0/1", banked, methoded, manual)
	}
	var summaryCount int
	var storedCipher []byte
	var summaryBank sql.NullString
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*), MAX(ciphertext), MAX(bank_id)
		FROM summaries`).Scan(&summaryCount, &storedCipher, &summaryBank); err != nil {
		t.Fatal(err)
	}
	if summaryCount != 1 || hex.EncodeToString(storedCipher) != hex.EncodeToString(summaryCipher) ||
		summaryBank.Valid {
		t.Fatalf("summary count=%d cipher=%x bank=%v", summaryCount, storedCipher, summaryBank)
	}
	var bankRows int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM user_banks`).Scan(&bankRows); err != nil {
		t.Fatal(err)
	}
	if bankRows != 0 {
		t.Fatalf("upgrade guessed %d banks", bankRows)
	}
	var passwordCompleted, googleCompleted sql.NullString
	if err := db.QueryRowContext(ctx, `SELECT registration_completed_at FROM users
		WHERE owner_id = ?`, passwordOwner).Scan(&passwordCompleted); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT registration_completed_at FROM users
		WHERE owner_id = ?`, googleOwner).Scan(&googleCompleted); err != nil {
		t.Fatal(err)
	}
	if !passwordCompleted.Valid {
		t.Fatal("legacy password account was not marked registration-complete")
	}
	if googleCompleted.Valid {
		t.Fatal("legacy Google-linked account must stay onboarding-incomplete")
	}
	var legacyScope string
	if err := db.QueryRowContext(ctx, `SELECT scope FROM auth_sessions WHERE id = 'sess_legacy'`).
		Scan(&legacyScope); err != nil {
		t.Fatal(err)
	}
	if legacyScope != "full" {
		t.Fatalf("legacy session scope = %q, want full", legacyScope)
	}
	s := New(db, make([]byte, 32), 1)
	legacy, err := s.CountLegacyAccountsWithoutBanks(ctx)
	if err != nil || legacy != 2 {
		t.Fatalf("legacy accounts without banks = %d err=%v, want 2", legacy, err)
	}
	if err := insertManualTransaction(ctx, s, passwordOwner, "", "tx_after_upgrade",
		now); err == nil || !strings.Contains(err.Error(), "manual_bank_required") {
		t.Fatalf("post-upgrade manual trigger err = %v", err)
	}
	assertNoForeignKeyViolations(t, db)
	t.Logf("upgrade: migrations=%d transactions=%d amountMinor=%d banked=%d methoded=%d "+
		"summaries=%d userBanks=%d legacyAccountsWithoutBanks=%d foreignKeys=clean",
		count, txCount, total, banked, methoded, summaryCount, bankRows, legacy)

	// A second open must be a no-op.
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db2, err := Open(ctx, config.Database{URL: "file:" + path})
	if err != nil {
		t.Fatalf("second boot failed: %v", err)
	}
	defer db2.Close()
	var after int
	if err := db2.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations`).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if after != len(embedded) {
		t.Fatalf("second boot migrations = %d, embedded = %d", after, len(embedded))
	}
}

func columnExists(t *testing.T, db *sql.DB, table, column string) bool {
	t.Helper()
	rows, err := db.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, kind string
		var notNull, pk int
		var defaultValue any
		if err := rows.Scan(&cid, &name, &kind, &notNull, &defaultValue, &pk); err != nil {
			t.Fatal(err)
		}
		if name == column {
			return true
		}
	}
	return false
}

func assertNoForeignKeyViolations(t *testing.T, db *sql.DB) {
	t.Helper()
	rows, err := db.Query(`PRAGMA foreign_key_check`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	if rows.Next() {
		var table, parent string
		var rowid int
		var fk int
		if err := rows.Scan(&table, &rowid, &parent, &fk); err != nil {
			t.Fatal(err)
		}
		t.Fatalf("foreign key violation: table=%s rowid=%d parent=%s fk=%d", table, rowid, parent, fk)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
}
