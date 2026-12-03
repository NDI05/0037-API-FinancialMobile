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

// PM follow-up: migrations after 029 must be additive on an installed 029 database. A legacy job
// has no per-bank rows, so coverage must fall back to manual instead of inheriting another bank's
// COMPLETE state. The two Jago sources become available, and legacy rows keep bank_id NULL.
func TestUpgradeFrom029KeepsLegacyCoverageSafeAndActivatesJagoSources(t *testing.T) {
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
	if count != 35 {
		t.Fatalf("upgraded migrations = %d, want 35", count)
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

	assertJagoSourcesActive(t, db)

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
	t.Logf("upgrade 029->032: migrations=%d importJobBanks=%d jagoTransfer=held jagoQRIS=held "+
		"legacyBankNull=true coverage=manual foreignKeys=clean", count, jobBankRows)

	// A second boot must apply nothing and leave the hold and legacy rows unchanged.
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db2, err := Open(ctx, config.Database{URL: "file:" + path})
	if err != nil {
		t.Fatalf("second boot from 032 failed: %v", err)
	}
	defer db2.Close()
	var after int
	if err := db2.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations`).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if after != 35 {
		t.Fatalf("second boot migrations = %d, want 35", after)
	}
	assertJagoSourcesActive(t, db2)
	var bankIDAfter, methodCodeAfter sql.NullString
	var amountAfter int64
	if err := db2.QueryRowContext(ctx, `SELECT bank_id, method_code, amount_minor
		FROM transactions WHERE id = 'tx_legacy_029'`).
		Scan(&bankIDAfter, &methodCodeAfter, &amountAfter); err != nil {
		t.Fatal(err)
	}
	if bankIDAfter.Valid || methodCodeAfter.Valid || amountAfter != 12345 {
		t.Fatalf("legacy transaction changed on second boot: bank=%v method=%v amount=%d",
			bankIDAfter, methodCodeAfter, amountAfter)
	}
	assertNoForeignKeyViolations(t, db2)
}

type importSourceState struct {
	Active          int
	ActivatedAt     sql.NullString
	EvidenceRef     string
	CatalogID       string
	MethodCode      string
	TemplateVersion string
	SenderDomains   string
	UpdatedAt       string
}

func readImportSource(t *testing.T, db *sql.DB, id string) importSourceState {
	t.Helper()
	var state importSourceState
	if err := db.QueryRowContext(context.Background(), `SELECT active, activated_at,
		COALESCE(evidence_ref, ''), catalog_id, method_code, template_version, sender_domains,
		updated_at FROM bank_import_sources WHERE id = ?`, id).Scan(&state.Active,
		&state.ActivatedAt, &state.EvidenceRef, &state.CatalogID, &state.MethodCode,
		&state.TemplateVersion, &state.SenderDomains, &state.UpdatedAt); err != nil {
		t.Fatalf("read import source %s: %v", id, err)
	}
	return state
}

// assertJagoSourcesActive verifies the audited source identities and activation metadata.
func assertJagoSourcesActive(t *testing.T, db *sql.DB) {
	t.Helper()
	for _, want := range []struct {
		id, method, anchor string
	}{
		{"src_jago_transfer", "TRANSFER", "LIVE_CLOSURE_2026-12-03.md#32-transfer-november-2026"},
		{"src_jago_qris", "QRIS", "LIVE_CLOSURE_2026-12-03.md#31-qris-desember-2026"},
	} {
		state := readImportSource(t, db, want.id)
		if state.Active != 1 || !state.ActivatedAt.Valid ||
			state.ActivatedAt.String != "2026-12-03T17:00:00Z" {
			t.Fatalf("%s active=%d activatedAt=%v, want active at 2026-12-03T17:00:00Z",
				want.id, state.Active, state.ActivatedAt)
		}
		if state.CatalogID != "bank_jago" || state.MethodCode != want.method ||
			state.TemplateVersion != "gmail-jago-v1" {
			t.Fatalf("%s identity = %s/%s/%s, want bank_jago/%s/gmail-jago-v1",
				want.id, state.CatalogID, state.MethodCode, state.TemplateVersion, want.method)
		}
		if !strings.Contains(state.EvidenceRef, want.anchor) {
			t.Fatalf("%s evidence ref = %q, want %s", want.id, state.EvidenceRef, want.anchor)
		}
	}
}

func TestUpgradeFrom033ActivatesAuditedJagoSources(t *testing.T) {
	ctx := context.Background()
	dsn := "file:" + filepath.Join(t.TempDir(), "pam.db")
	raw, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	applyMigrationsThrough(t, raw, 33)
	for _, id := range []string{"src_jago_qris", "src_jago_transfer"} {
		if state := readImportSource(t, raw, id); state.Active != 0 || state.ActivatedAt.Valid {
			t.Fatalf("before upgrade, source %s must be held", id)
		}
	}
	otherIDs := []string{"src_mandiri_qris", "src_mandiri_bifast", "src_bri_qris",
		"src_bri_transfer", "src_bri_bifast"}
	before := map[string]importSourceState{}
	for _, id := range otherIDs {
		before[id] = readImportSource(t, raw, id)
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := Open(ctx, config.Database{URL: dsn})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	assertJagoSourcesActive(t, db)
	for _, id := range otherIDs {
		if after := readImportSource(t, db, id); after != before[id] {
			t.Fatalf("migration 034 changed %s: before=%#v after=%#v", id, before[id], after)
		}
	}
	assertNoForeignKeyViolations(t, db)
}
