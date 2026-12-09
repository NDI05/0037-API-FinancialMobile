package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pam/recap/backend-go/internal/config"
	"github.com/pam/recap/backend-go/internal/store"
)

func privacyTestEnv(t *testing.T) map[string]string {
	t.Helper()
	return map[string]string{
		"APP_ENV":      "development",
		"DATABASE_URL": "file:" + filepath.Join(t.TempDir(), "privacy-command.db"),
	}
}

func seedPrivacyOwner(t *testing.T, env map[string]string) (owner, request string) {
	t.Helper()
	ctx := context.Background()
	cfg, err := config.Load(env)
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(ctx, cfg.Database)
	if err != nil {
		t.Fatal(err)
	}
	data := store.New(db, cfg.DataKey, cfg.KeyVersion)
	now := time.Date(2026, 12, 6, 10, 41, 0, 0, time.UTC)
	account, err := data.CreateAccount(ctx, "privacy-command@example.test", "Privacy Command",
		store.PasswordDigest{Salt: []byte("salt"), Hash: []byte("hash"), KDF: "test"}, now)
	if err != nil {
		t.Fatal(err)
	}
	owner = account.OwnerID
	if _, err := data.SaveGmailConnection(ctx, store.GmailConnectionInput{
		OwnerID: owner, AccountEmail: "privacy-mailbox@example.test",
		Scope: "https://www.googleapis.com/auth/gmail.readonly", RefreshToken: "refresh",
		Now: now,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := data.CreateOrGetDeletion(ctx, owner, "receipt-privacy-command", now); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT id FROM deletion_requests
		WHERE owner_id = ? AND state = 'PENDING'`, owner).Scan(&request); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE gmail_connections SET last_sync_at = ?,
		last_success_at = ? WHERE owner_id = ?`,
		"2026-12-04T15:28:00Z", "2026-12-04T15:28:00Z", owner); err != nil {
		t.Fatal(err)
	}
	if err := data.Close(); err != nil {
		t.Fatal(err)
	}
	return owner, request
}

func decodeReport(t *testing.T, out bytes.Buffer) map[string]any {
	t.Helper()
	var report map[string]any
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatalf("report %q: %v", out.String(), err)
	}
	return report
}

func TestPrivacyAuditIsReadOnlyAndPIIFree(t *testing.T) {
	env := privacyTestEnv(t)
	owner, request := seedPrivacyOwner(t, env)

	var out bytes.Buffer
	if err := run([]string{"audit", "--owner", owner, "--request", request}, env, &out); err != nil {
		t.Fatal(err)
	}
	report := decodeReport(t, out)
	if report["mode"] != "audit" || report["ownerFound"] != true ||
		report["schemaReady"] != true || report["targetIsOnlyPending"] != true ||
		report["pendingRequestCount"].(float64) != 1 {
		t.Fatalf("audit report = %#v", report)
	}
	target := report["target"].(map[string]any)
	if target["state"] != "PENDING" || target["cancelledAt"] != nil ||
		target["ageHours"] == nil {
		t.Fatalf("audit target = %#v", target)
	}
	gmail := report["gmail"].(map[string]any)
	if gmail["connected"] != true || gmail["state"] != "ACTIVE" ||
		gmail["hasRefreshToken"] != true || gmail["lastSyncAt"] != "2026-12-04T15:28:00Z" {
		t.Fatalf("audit gmail = %#v", gmail)
	}
	for _, secret := range []string{owner, request, "privacy-command@example.test",
		"privacy-mailbox@example.test", "refresh"} {
		if strings.Contains(out.String(), secret) {
			t.Fatalf("audit output leaked %q: %s", secret, out.String())
		}
	}

	// Audit must not alter the request or create an audit row.
	check := openPrivacyStore(t, env)
	defer check.Close()
	var state string
	if err := check.DB.QueryRow(`SELECT state FROM deletion_requests WHERE id = ?`,
		request).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if state != "PENDING" {
		t.Fatalf("audit changed request state to %s", state)
	}
	var audits int
	if err := check.DB.QueryRow(`SELECT COUNT(*) FROM admin_audit`).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if audits != 0 {
		t.Fatalf("audit wrote %d admin_audit rows", audits)
	}
}

func TestPrivacyCancelDryRunApplyAndReplay(t *testing.T) {
	env := privacyTestEnv(t)
	owner, request := seedPrivacyOwner(t, env)
	base := []string{"cancel", "--owner", owner, "--request", request, "--actor", owner,
		"--reason", "owner-requested"}

	var out bytes.Buffer
	if err := run(base, env, &out); err != nil {
		t.Fatal(err)
	}
	report := decodeReport(t, out)
	if report["mode"] != "dry-run" || report["changed"] != false ||
		report["wouldCancel"] != true || report["requestState"] != "PENDING" ||
		report["auditRowsAdded"].(float64) != 0 {
		t.Fatalf("dry-run report = %#v", report)
	}
	check := openPrivacyStore(t, env)
	var state string
	if err := check.DB.QueryRow(`SELECT state FROM deletion_requests WHERE id = ?`,
		request).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if state != "PENDING" {
		t.Fatalf("dry run changed state to %s", state)
	}
	if audits := countAudits(t, check); audits != 0 {
		t.Fatalf("dry run wrote %d audit rows", audits)
	}
	check.Close()

	out.Reset()
	if err := run(append(base, "--apply"), env, &out); err != nil {
		t.Fatal(err)
	}
	report = decodeReport(t, out)
	if report["mode"] != "apply" || report["changed"] != true ||
		report["requestState"] != "CANCELLED" || report["auditRowsAdded"].(float64) != 1 ||
		report["cancelledAt"] == nil {
		t.Fatalf("apply report = %#v", report)
	}

	check = openPrivacyStore(t, env)
	defer check.Close()
	if err := check.DB.QueryRow(`SELECT state FROM deletion_requests WHERE id = ?`,
		request).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if state != "CANCELLED" {
		t.Fatalf("state after apply = %s", state)
	}
	var status string
	if err := check.DB.QueryRow(`SELECT status FROM users WHERE owner_id = ?`, owner).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "ACTIVE" {
		t.Fatalf("owner status after cancel = %s", status)
	}
	if connections := countRows(t, check, `SELECT COUNT(*) FROM gmail_connections
		WHERE owner_id = ? AND refresh_token_ciphertext IS NOT NULL`, owner); connections != 1 {
		t.Fatalf("gmail connection/token after cancel = %d", connections)
	}
	if audits := countAudits(t, check); audits != 1 {
		t.Fatalf("audit rows after apply = %d", audits)
	}

	// Replay writes nothing and keeps the same cancel timestamp.
	var cancelledAt string
	if err := check.DB.QueryRow(`SELECT cancelled_at FROM deletion_requests WHERE id = ?`,
		request).Scan(&cancelledAt); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := run(append(base, "--apply"), env, &out); err != nil {
		t.Fatal(err)
	}
	report = decodeReport(t, out)
	if report["alreadyCancelled"] != true || report["changed"] != false ||
		report["auditRowsAdded"].(float64) != 0 {
		t.Fatalf("replay report = %#v", report)
	}
	if audits := countAudits(t, check); audits != 1 {
		t.Fatalf("replay wrote %d audit rows", audits)
	}
	var after string
	if err := check.DB.QueryRow(`SELECT cancelled_at FROM deletion_requests WHERE id = ?`,
		request).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if after != cancelledAt {
		t.Fatalf("replay changed cancelled_at: %s -> %s", cancelledAt, after)
	}
}

func TestPrivacyCancelRejectsConflictingFlagsAndUnknownTarget(t *testing.T) {
	env := privacyTestEnv(t)
	owner, request := seedPrivacyOwner(t, env)
	args := []string{"cancel", "--owner", owner, "--request", request, "--actor", owner,
		"--reason", "owner-requested", "--dry-run", "--apply"}
	var out bytes.Buffer
	if err := run(args, env, &out); err == nil {
		t.Fatal("--dry-run --apply was accepted")
	}
	out.Reset()
	if err := run([]string{"cancel", "--owner", owner, "--request", "del_missing",
		"--actor", owner, "--reason", "owner-requested", "--apply"}, env, &out); err == nil {
		t.Fatal("unknown request id was accepted")
	}
	check := openPrivacyStore(t, env)
	defer check.Close()
	var state string
	if err := check.DB.QueryRow(`SELECT state FROM deletion_requests WHERE id = ?`,
		request).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if state != "PENDING" {
		t.Fatalf("conflicting/unknown cancel changed state to %s", state)
	}
	var audits int
	if err := check.DB.QueryRow(`SELECT COUNT(*) FROM admin_audit`).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if audits != 0 {
		t.Fatalf("conflicting/unknown cancel wrote %d audit rows", audits)
	}
}

func TestPrivacySchemaReports35Then36WithoutPII(t *testing.T) {
	env := privacyTestEnv(t)
	path := strings.TrimPrefix(env["DATABASE_URL"], "file:")
	dsn := "file:" + path + "?_pragma=foreign_keys(1)"
	ctx := context.Background()

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	applyMigrationsThrough(t, db, 35)
	if _, err := db.ExecContext(ctx, `INSERT INTO deletion_requests
		(id, owner_id, state, sla_days, requested_at, completed_at, aggregates_deleted,
		 receipt_hash, created_at)
		VALUES ('del_schema_marker', 'owner-schema-secret', 'PENDING', 7,
		        '2026-12-06T10:41:00Z', NULL, 0, 'receipt-schema-secret',
		        '2026-12-06T10:41:00Z')`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if err := run([]string{"schema"}, env, &out); err != nil {
		t.Fatal(err)
	}
	report := decodeReport(t, out)
	if report["mode"] != "schema" || report["schemaVersion"].(float64) != 35 ||
		report["cancellationColumns"] != false || report["migration036Applied"] != false ||
		report["readyForCancel"] != false || report["deletionRequestsTable"] != true {
		t.Fatalf("schema 35 report = %#v", report)
	}
	for _, secret := range []string{"owner-schema-secret", "receipt-schema-secret",
		"del_schema_marker"} {
		if strings.Contains(out.String(), secret) {
			t.Fatalf("schema report leaked %q: %s", secret, out.String())
		}
	}

	// The gate must still print the aggregate report before it fails.
	out.Reset()
	if err := run([]string{"schema", "--require", "36"}, env, &out); err == nil {
		t.Fatal("schema 35 passed a --require 36 gate")
	}
	report = decodeReport(t, out)
	if report["schemaVersion"].(float64) != 35 {
		t.Fatalf("failed gate report = %#v", report)
	}

	db, err = sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(ctx, db, time.Now); err != nil {
		t.Fatal(err)
	}
	// 036 rebuilds the table; the pre-existing row must survive the copy intact.
	var state, receipt string
	if err := db.QueryRowContext(ctx, `SELECT state, receipt_hash FROM deletion_requests
		WHERE id = 'del_schema_marker'`).Scan(&state, &receipt); err != nil {
		t.Fatalf("row after migration 036: %v", err)
	}
	if state != "PENDING" || receipt != "receipt-schema-secret" {
		t.Fatalf("migration 036 changed the row: state=%s receipt=%s", state, receipt)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	out.Reset()
	if err := run([]string{"schema", "--require", "36"}, env, &out); err != nil {
		t.Fatal(err)
	}
	report = decodeReport(t, out)
	if report["schemaVersion"].(float64) != 36 || report["cancellationColumns"] != true ||
		report["migration036Applied"] != true || report["readyForCancel"] != true {
		t.Fatalf("schema 36 report = %#v", report)
	}
	if strings.Contains(out.String(), "owner-schema-secret") ||
		strings.Contains(out.String(), "receipt-schema-secret") {
		t.Fatalf("schema 36 report leaked row data: %s", out.String())
	}
}

// applyMigrationsThrough recreates the real embedded migration chain up to max, so the report is
// exercised against the same SQL the API runs rather than a hand-written schema stub.
func applyMigrationsThrough(t *testing.T, db *sql.DB, max int) {
	t.Helper()
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (
		version    INTEGER PRIMARY KEY,
		applied_at TEXT NOT NULL
	)`); err != nil {
		t.Fatal(err)
	}
	migrations, err := store.LoadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	for _, migration := range migrations {
		if migration.Version > max {
			continue
		}
		for _, statement := range migration.Statements {
			if strings.TrimSpace(statement) == "" {
				continue
			}
			if _, err := db.Exec(statement); err != nil {
				t.Fatalf("migration %d: %v", migration.Version, err)
			}
		}
		if _, err := db.Exec(`INSERT INTO schema_migrations (version, applied_at)
			VALUES (?, ?)`, migration.Version, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
			t.Fatalf("record migration %d: %v", migration.Version, err)
		}
	}
}

func openPrivacyStore(t *testing.T, env map[string]string) *store.Store {
	t.Helper()
	cfg, err := config.Load(env)
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.OpenExisting(context.Background(), cfg.Database)
	if err != nil {
		t.Fatal(err)
	}
	return store.New(db, cfg.DataKey, cfg.KeyVersion)
}

func countAudits(t *testing.T, data *store.Store) int {
	t.Helper()
	var count int
	if err := data.DB.QueryRow(`SELECT COUNT(*) FROM admin_audit
		WHERE action = 'deletion.request.cancel'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

func countRows(t *testing.T, data *store.Store, query string, args ...any) int {
	t.Helper()
	var count int
	if err := data.DB.QueryRow(query, args...).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}
