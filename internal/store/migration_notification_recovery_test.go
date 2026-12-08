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

// columnDefinition returns PRAGMA table_info details for one column. found=false means the column
// is absent, which is how a partially applied migration would surface.
func columnDefinition(t *testing.T, db *sql.DB, table, column string) (notNull int,
	defaultValue sql.NullString, found bool) {
	t.Helper()
	rows, err := db.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var cid, pk int
		var name, dataType string
		var nn int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &dataType, &nn, &dflt, &pk); err != nil {
			t.Fatal(err)
		}
		if name == column {
			return nn, dflt, true
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return 0, sql.NullString{}, false
}

func recoveryIndexExists(t *testing.T, db *sql.DB, name string) bool {
	t.Helper()
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master
		WHERE type = 'index' AND name = ?`, name).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count == 1
}

// applyMigrationsThrough reproduces an installed database at an older schema version, so an
// upgrade test starts from the exact bytes a deployed instance would have before 033.
func applyMigrationsThrough(t *testing.T, db *sql.DB, maxVersion int) {
	t.Helper()
	if _, err := db.Exec(`CREATE TABLE schema_migrations (
		version INTEGER PRIMARY KEY, applied_at TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	migrations, err := LoadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	for _, migration := range migrations {
		if migration.Version > maxVersion {
			continue
		}
		for _, statement := range migration.Statements {
			if _, err := db.Exec(statement); err != nil {
				t.Fatalf("migration %03d: %v", migration.Version, err)
			}
		}
		if _, err := db.Exec(`INSERT INTO schema_migrations (version, applied_at)
			VALUES (?, ?)`, migration.Version, nowString(time.Now())); err != nil {
			t.Fatal(err)
		}
	}
}

func TestFreshNotificationRecoverySchemaDefaults(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, config.Database{URL: "file:" + filepath.Join(t.TempDir(), "fresh.db")})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	var migrations int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations`).Scan(&migrations); err != nil {
		t.Fatal(err)
	}
	if migrations != 36 {
		t.Fatalf("fresh migrations = %d, want 36", migrations)
	}
	notNull, defaultValue, found := columnDefinition(t, db, "transactions", "notification_eligible")
	if !found || notNull != 1 || !defaultValue.Valid || defaultValue.String != "0" {
		t.Fatalf("notification_eligible notNull=%d default=%v found=%v, want NOT NULL DEFAULT 0",
			notNull, defaultValue, found)
	}
	notNull, defaultValue, found = columnDefinition(t, db, "notification_deliveries", "claimed_until")
	if !found || notNull != 0 || defaultValue.Valid {
		t.Fatalf("claimed_until notNull=%d default=%v found=%v, want nullable without default",
			notNull, defaultValue, found)
	}
	for _, index := range []string{"idx_transactions_notification_backlog",
		"idx_notification_deliveries_active"} {
		if !recoveryIndexExists(t, db, index) {
			t.Fatalf("fresh index %s missing", index)
		}
	}

	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	if _, err := db.ExecContext(ctx, `INSERT INTO users
		(owner_id, email, display_name, salt, password_hash, kdf, created_at, last_seen_at,
		 updated_at)
		VALUES ('u_fresh_033', 'fresh-033@example.test', 'Fresh033', x'01', x'02',
		        'scrypt:N=32768,r=8,p=1', ?, ?, ?)`,
		nowString(now), nowString(now), nowString(now)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO transactions
		(id, owner_id, direction, source, amount_minor, currency, event_at_ms, month_id,
		 fingerprint, category_origin, sensitive_ciphertext, sensitive_iv, sensitive_tag,
		 key_version, created_at, updated_at)
		VALUES ('tx_fresh_default_033', 'u_fresh_033', 'DEBIT', 'EMAIL', 12345, 'IDR', ?,
		        '2026-12', ?, 'IMPORTED', x'01', x'02', x'03', 1, ?, ?)`,
		now.UnixMilli(), strings.Repeat("e", 32), nowString(now), nowString(now)); err != nil {
		t.Fatal(err)
	}
	var eligible int
	if err := db.QueryRowContext(ctx, `SELECT notification_eligible FROM transactions
		WHERE id = 'tx_fresh_default_033'`).Scan(&eligible); err != nil {
		t.Fatal(err)
	}
	if eligible != 0 {
		t.Fatalf("fresh legacy-style insert eligible = %d, want 0", eligible)
	}
	if _, err := db.ExecContext(ctx, `UPDATE transactions SET notification_eligible = 2
		WHERE id = 'tx_fresh_default_033'`); err == nil {
		t.Fatal("CHECK constraint accepted notification_eligible = 2")
	}
	var events int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM notification_events`).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if events != 0 {
		t.Fatalf("fresh database created %d events without an import", events)
	}
	assertNoForeignKeyViolations(t, db)
	t.Logf("fresh 033: migrations=%d eligibleDefault=0 claimedUntil=null indexes=2", migrations)
}

// Migration 033 is additive: an installed 032 database keeps its transactions, events and
// deliveries, gains only the new columns/indexes, and every pre-existing row stays ineligible, so
// reconciliation cannot produce a retroactive notification.
func TestUpgradeFrom032AddsNotificationRecoveryWithoutRetroactiveEvents(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "pam.db")
	raw, err := sql.Open("sqlite", "file:"+path+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	applyMigrationsThrough(t, raw, 32)

	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	const ownerID = "u_legacy_033"
	if _, err := raw.Exec(`INSERT INTO users
		(owner_id, email, display_name, salt, password_hash, kdf, created_at, last_seen_at,
		 updated_at)
		VALUES (?, 'legacy-033@example.test', 'Legacy033', x'01', x'02',
		        'scrypt:N=32768,r=8,p=1', ?, ?, ?)`,
		ownerID, nowString(now), nowString(now), nowString(now)); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`INSERT INTO transactions
		(id, owner_id, direction, source, amount_minor, currency, event_at_ms, month_id,
		 fingerprint, category_origin, sensitive_ciphertext, sensitive_iv, sensitive_tag,
		 key_version, created_at, updated_at)
		VALUES ('tx_legacy_033', ?, 'DEBIT', 'EMAIL', 54321, 'IDR', ?, '2026-12', ?, 'IMPORTED',
		        x'01', x'02', x'03', 1, ?, ?)`,
		ownerID, now.UnixMilli(), strings.Repeat("f", 32), nowString(now),
		nowString(now)); err != nil {
		t.Fatal(err)
	}
	// Consent and a device exist before the upgrade: if any legacy row accidentally received the
	// marker, reconciliation would create an event and a delivery immediately.
	if _, err := raw.Exec(`INSERT INTO notification_preferences
		(owner_id, enabled, notice_version, updated_at) VALUES (?, 1, 'notice-v1', ?)`,
		ownerID, nowString(now)); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`INSERT INTO device_registrations
		(id, owner_id, install_id, platform, push_token_ciphertext, push_token_iv,
		 push_token_tag, push_token_key_version, active_at, revoked_at)
		VALUES ('dev_legacy_033', ?, 'install-legacy', 'ANDROID', x'01', x'02', x'03', 1, ?, NULL)`,
		ownerID, nowString(now)); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`INSERT INTO notification_events
		(id, owner_id, event_key, origin, tx_count, state, committed_at, created_at)
		VALUES ('ntf_legacy_033', ?, 'delta:legacy033', 'DELTA', 1, 'PENDING', ?, ?)`,
		ownerID, nowString(now), nowString(now)); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`INSERT INTO notification_deliveries
		(owner_id, event_id, device_id, state, attempts)
		VALUES (?, 'ntf_legacy_033', 'dev_legacy_033', 'PENDING', 0)`,
		ownerID); err != nil {
		t.Fatal(err)
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}

	db, err := Open(ctx, config.Database{URL: "file:" + path})
	if err != nil {
		t.Fatalf("upgrade from 032 failed: %v", err)
	}
	defer db.Close()
	var migrations int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations`).Scan(&migrations); err != nil {
		t.Fatal(err)
	}
	if migrations != 36 {
		t.Fatalf("upgraded migrations = %d, want 36", migrations)
	}
	var applied int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations WHERE version = 33`).
		Scan(&applied); err != nil || applied != 1 {
		t.Fatalf("migration 033 applied=%d err=%v", applied, err)
	}
	notNull, defaultValue, found := columnDefinition(t, db, "transactions", "notification_eligible")
	if !found || notNull != 1 || !defaultValue.Valid || defaultValue.String != "0" {
		t.Fatalf("upgraded notification_eligible notNull=%d default=%v found=%v",
			notNull, defaultValue, found)
	}
	if _, _, found := columnDefinition(t, db, "notification_deliveries", "claimed_until"); !found {
		t.Fatal("claimed_until missing after upgrade")
	}
	for _, index := range []string{"idx_transactions_notification_backlog",
		"idx_notification_deliveries_active"} {
		if !recoveryIndexExists(t, db, index) {
			t.Fatalf("upgraded index %s missing", index)
		}
	}

	var eligible int
	if err := db.QueryRowContext(ctx, `SELECT notification_eligible FROM transactions
		WHERE id = 'tx_legacy_033'`).Scan(&eligible); err != nil {
		t.Fatal(err)
	}
	if eligible != 0 {
		t.Fatalf("legacy transaction became eligible: %d", eligible)
	}
	var claimed sql.NullString
	var deliveryState string
	if err := db.QueryRowContext(ctx, `SELECT claimed_until, state FROM notification_deliveries
		WHERE owner_id = ? AND event_id = 'ntf_legacy_033'`, ownerID).
		Scan(&claimed, &deliveryState); err != nil {
		t.Fatal(err)
	}
	if claimed.Valid || deliveryState != "PENDING" {
		t.Fatalf("legacy delivery claimed=%v state=%s, want NULL/PENDING", claimed, deliveryState)
	}

	s := New(db, make([]byte, 32), 1)
	if reconciled, err := s.ReconcileNotificationBacklog(ctx, 0); err != nil || reconciled != 0 {
		t.Fatalf("upgrade reconcile = %d err=%v, want no retroactive event", reconciled, err)
	}
	var events, deliveries, links int
	if err := db.QueryRowContext(ctx, `SELECT
		(SELECT COUNT(*) FROM notification_events WHERE owner_id = ?),
		(SELECT COUNT(*) FROM notification_deliveries WHERE owner_id = ?),
		(SELECT COUNT(*) FROM notification_event_transactions WHERE owner_id = ?)`,
		ownerID, ownerID, ownerID).Scan(&events, &deliveries, &links); err != nil {
		t.Fatal(err)
	}
	if events != 1 || deliveries != 1 || links != 0 {
		t.Fatalf("after upgrade reconcile events=%d deliveries=%d links=%d, want 1/1/0",
			events, deliveries, links)
	}
	if _, err := db.ExecContext(ctx, `UPDATE transactions SET notification_eligible = 2
		WHERE id = 'tx_legacy_033'`); err == nil {
		t.Fatal("CHECK constraint accepted notification_eligible = 2 after upgrade")
	}
	assertNoForeignKeyViolations(t, db)
	t.Logf("upgrade 032->033: migrations=%d legacyEligible=0 events=%d deliveries=%d links=%d "+
		"claimedUntil=null foreignKeys=clean", migrations, events, deliveries, links)

	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db2, err := Open(ctx, config.Database{URL: "file:" + path})
	if err != nil {
		t.Fatalf("second boot from 033 failed: %v", err)
	}
	defer db2.Close()
	var after int
	if err := db2.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations`).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if after != 36 {
		t.Fatalf("second boot migrations = %d, want 36", after)
	}
	if err := db2.QueryRowContext(ctx, `SELECT notification_eligible FROM transactions
		WHERE id = 'tx_legacy_033'`).Scan(&eligible); err != nil {
		t.Fatal(err)
	}
	if eligible != 0 {
		t.Fatalf("second boot made legacy transaction eligible: %d", eligible)
	}
	assertNoForeignKeyViolations(t, db2)
}
