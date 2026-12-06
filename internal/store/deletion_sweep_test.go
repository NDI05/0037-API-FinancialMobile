package store

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

// deletionSweepFixture seeds one row in every owner-bound table the sweep is responsible for. The
// assertions afterwards walk the same schema list, so a future table added without a sweep entry
// fails this test instead of silently surviving a workspace deletion.
type deletionSweepFixture struct {
	store  *Store
	now    time.Time
	owners []string
}

func newDeletionSweepFixture(t *testing.T, emails ...string) *deletionSweepFixture {
	t.Helper()
	s := testRetentionStore(t)
	now := time.Date(2026, 12, 6, 3, 0, 0, 0, time.UTC)
	digest := PasswordDigest{Salt: []byte("salt"), Hash: []byte("hash"), KDF: "test"}
	fixture := &deletionSweepFixture{store: s, now: now}
	for _, email := range emails {
		account, err := s.CreateAccount(context.Background(), email, "Nama "+email, digest, now)
		if err != nil {
			t.Fatal(err)
		}
		fixture.owners = append(fixture.owners, account.OwnerID)
	}
	return fixture
}

// seed inserts every owner-bound row. suffix must be a single character so fingerprints and
// simulated email hashes stay unique across owners without a random source.
func (f *deletionSweepFixture) seed(t *testing.T, owner, suffix string) {
	t.Helper()
	ctx := context.Background()
	now := nowString(f.now)
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := f.store.DB.ExecContext(ctx, query, args...); err != nil {
			t.Fatalf("seed %s: %v\n%s", suffix, err, query)
		}
	}
	var categoryID string
	if err := f.store.DB.QueryRowContext(ctx, `SELECT id FROM categories
		WHERE owner_id = ? AND code = 'food'`, owner).Scan(&categoryID); err != nil {
		t.Fatal(err)
	}
	txID := "tx_" + suffix
	jobID := "job_" + suffix
	summaryID := "sum_" + suffix
	planID := "plan_" + suffix
	connectionID := "gconn_" + suffix
	deviceID := "dev_" + suffix
	eventID := "event_" + suffix
	authSessionID := "as_" + suffix

	// Consent ledger is intentionally retained for audit.
	exec(`INSERT INTO consents
		(id, owner_id, purpose, decision, notice_version, created_at)
		VALUES (?, ?, 'GMAIL_READ', 'GRANTED', 'v0.4-review', ?)`, "consent_"+suffix, owner, now)

	// Bank selection and import provenance.
	exec(`INSERT INTO user_banks
		(owner_id, bank_id, catalog_id, label_snapshot, selected_at, updated_at)
		VALUES (?, 'bank_mandiri', 'bank_mandiri', 'Bank Mandiri', ?, ?)`, owner, now, now)
	exec(`INSERT INTO import_jobs
		(id, owner_id, month_id, state, template_version, pages_processed, counters_json,
		 started_at)
		VALUES (?, ?, '2026-11', 'COMPLETE', 'livin-v1', 1, '{}', ?)`, jobID, owner, now)
	exec(`INSERT INTO import_job_banks
		(owner_id, job_id, bank_id, state, updated_at)
		VALUES (?, ?, 'bank_mandiri', 'COMPLETE', ?)`, owner, jobID, now)
	exec(`INSERT INTO import_batches
		(id, owner_id, job_id, batch_key, request_hash, counts_json, created_at)
		VALUES (?, ?, ?, 'page-1', 'hash', '{}', ?)`, "batch_"+suffix, owner, jobID, now)
	exec(`INSERT INTO import_skipped
		(id, owner_id, job_id, reason_code, page_ordinal, candidate_ordinal, created_at)
		VALUES (?, ?, ?, 'not_financial', 0, 0, ?)`, "skip_"+suffix, owner, jobID, now)

	// Finance rows.
	exec(`INSERT INTO transactions
		(id, owner_id, category_id, bank_id, method_code, direction, source, amount_minor,
		 currency, event_at_ms, month_id, fingerprint, category_origin,
		 sensitive_ciphertext, sensitive_iv, sensitive_tag, key_version, created_at, updated_at)
		VALUES (?, ?, ?, 'bank_mandiri', 'QRIS', 'DEBIT', 'MANUAL', 1000, 'IDR', ?, '2026-11',
		        ?, 'USER', x'01', x'02', x'03', 1, ?, ?)`,
		txID, owner, categoryID, f.now.UnixMilli(), strings.Repeat(suffix, 32), now, now)
	exec(`INSERT INTO attachments
		(id, owner_id, transaction_id, local_file_id, device_ref, mime, size_bytes, sha256,
		 storage_ref, sensitive_ciphertext, sensitive_iv, sensitive_tag, key_version,
		 created_at_ms, created_at, updated_at)
		VALUES (?, ?, ?, ?, 'install-one', 'image/jpeg', 1024, ?, ?, x'01', x'02', x'03', 1,
		        ?, ?, ?)`,
		"att_"+suffix, owner, txID, "file_"+suffix, strings.Repeat("0", 64),
		"files/"+suffix+".jpg", f.now.UnixMilli(), now, now)
	exec(`INSERT INTO budget_plans
		(id, owner_id, month_id, ciphertext, iv, tag, key_version, created_at, updated_at)
		VALUES (?, ?, '2026-11', x'01', x'02', x'03', 1, ?, ?)`, planID, owner, now, now)
	exec(`INSERT INTO budget_limits
		(owner_id, plan_id, category_id, amount_minor, created_at, updated_at)
		VALUES (?, ?, ?, 1000, ?, ?)`, owner, planID, categoryID, now, now)
	exec(`INSERT INTO summaries
		(id, owner_id, month_id, bank_id, input_revision, coverage, ciphertext, iv, tag,
		 key_version, created_at, updated_at)
		VALUES (?, ?, '2026-11', 'bank_mandiri', 1, 'FULL', x'01', x'02', x'03', 1, ?, ?)`,
		summaryID, owner, now, now)
	exec(`INSERT INTO analyses
		(id, owner_id, month_id, bank_id, summary_id, input_revision, provider, model,
		 prompt_version, ciphertext, iv, tag, key_version, status, idempotency_key,
		 request_hash, created_at)
		VALUES (?, ?, '2026-11', 'bank_mandiri', ?, 1, 'fake', 'fake', 'v1', x'01', x'02',
		        x'03', 1, 'AVAILABLE', ?, 'hash', ?)`,
		"an_"+suffix, owner, summaryID, "idem_"+suffix, now)

	// Category/AI pipeline state.
	exec(`INSERT INTO category_jobs
		(id, owner_id, transaction_id, expected_revision, state, created_at, updated_at)
		VALUES (?, ?, ?, 0, 'PENDING', ?, ?)`, "cjob_"+suffix, owner, txID, now, now)
	exec(`INSERT INTO category_cache
		(owner_id, cache_key, direction, method, taxonomy_version, model, prompt_version,
		 category_code, needs_review, reason_code, updated_at)
		VALUES (?, ?, 'DEBIT', 'RULE', 'v1', 'fake', 'v1', 'food', 0, 'OK', ?)`,
		owner, "cache_"+suffix, now)
	exec(`INSERT INTO category_reservations
		(id, owner_id, day_bucket, month_bucket, reserve_usd, estimated_usd, actual_usd,
		 usage_unknown, state, created_at)
		VALUES (?, ?, '2026-12-06', '2026-12', 0.10, 0, 0, 0, 'RESERVED', ?)`,
		"resv_"+suffix, owner, now)
	exec(`INSERT INTO category_queue_state
		(owner_id, next_drain_at, last_drain_at, last_result, updated_at)
		VALUES (?, NULL, NULL, NULL, ?)`, owner, now)
	exec(`INSERT INTO month_revisions (owner_id, month_id, revision, updated_at)
		VALUES (?, '2026-11', 1, ?)`, owner, now)

	// Authentication material. The session row is retained (revoked); bearer hashes and the
	// opaque legacy session row are removed by the sweep.
	exec(`INSERT INTO auth_sessions
		(id, owner_id, family_id, created_at, last_seen_at, expires_at)
		VALUES (?, ?, ?, ?, ?, ?)`, authSessionID, owner, "fam_"+suffix, now, now,
		nowString(f.timePlus(24*time.Hour)))
	exec(`INSERT INTO refresh_tokens
		(id, owner_id, session_id, family_id, token_hash, issued_at, expires_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`, "rt_"+suffix, owner, authSessionID, "fam_"+suffix,
		"refresh-hash-"+suffix, now, nowString(f.timePlus(24*time.Hour)))
	exec(`INSERT INTO sessions
		(id, owner_id, token_hash, created_at, expires_at)
		VALUES (?, ?, ?, ?, ?)`, "old_session_"+suffix, owner, "old-token-hash-"+suffix, now,
		nowString(f.timePlus(24*time.Hour)))
	exec(`INSERT INTO http_idempotency
		(id, owner_id, operation, idem_key, request_hash, created_at)
		VALUES (?, ?, 'POST /v1/transactions', ?, 'hash', ?)`,
		"idem_row_"+suffix, owner, "key_"+suffix, now)
	exec(`INSERT INTO google_identities
		(issuer, subject, owner_id, email, created_at)
		VALUES ('https://accounts.google.com', ?, ?, ?, ?)`,
		"sub_"+suffix, owner, "identity-"+suffix+"@example.test", now)

	// Gmail access and work queue.
	exec(`INSERT INTO gmail_connections
		(id, owner_id, account_email_hash, account_email_ciphertext, account_email_iv,
		 account_email_tag, account_email_key_version, scope, state, sync_state, connected_at,
		 updated_at)
		VALUES (?, ?, ?, x'01', x'02', x'03', 1,
		        'https://www.googleapis.com/auth/gmail.readonly', 'ACTIVE', 'idle', ?, ?)`,
		connectionID, owner, "email-hash-"+suffix, now, now)
	exec(`INSERT INTO gmail_oauth_states
		(id, state_hash, owner_id, code_verifier_ciphertext, code_verifier_iv,
		 code_verifier_tag, code_verifier_key_version, redirect_uri, created_at, expires_at)
		VALUES (?, ?, ?, x'01', x'02', x'03', 1,
		        'https://api.example.test/v1/gmail/connect/callback', ?, ?)`,
		"oauth_"+suffix, "state-hash-"+suffix, owner, now, nowString(f.timePlus(10*time.Minute)))
	exec(`INSERT INTO gmail_sync_jobs
		(id, owner_id, kind, month_id, state, period_start, period_end, created_at, updated_at)
		VALUES (?, ?, 'BACKFILL', '2026-11', 'COMPLETE', ?, ?, ?, ?)`,
		"gsync_"+suffix, owner, now, now, now, now)
	exec(`INSERT INTO gmail_push_events
		(id, event_key, owner_id, connection_id, payload_ciphertext, payload_iv, payload_tag,
		 payload_key_version, published_at, state, created_at)
		VALUES (?, ?, ?, ?, x'01', x'02', x'03', 1, ?, 'PENDING', ?)`,
		"gpush_"+suffix, "event-key-"+suffix, owner, connectionID, now, now)

	// Notification queue.
	exec(`INSERT INTO notification_preferences
		(owner_id, enabled, notice_version, updated_at)
		VALUES (?, 1, 'v1', ?)`, owner, now)
	exec(`INSERT INTO device_registrations
		(id, owner_id, install_id, platform, active_at)
		VALUES (?, ?, ?, 'ANDROID', ?)`, deviceID, owner, "install_"+suffix, now)
	exec(`INSERT INTO notification_events
		(id, owner_id, event_key, origin, tx_count, state, committed_at, created_at)
		VALUES (?, ?, ?, 'DELTA', 1, 'PENDING', ?, ?)`, eventID, owner, "event_"+suffix, now, now)
	exec(`INSERT INTO notification_event_transactions (owner_id, event_id, tx_id)
		VALUES (?, ?, ?)`, owner, eventID, txID)
	exec(`INSERT INTO notification_deliveries
		(owner_id, event_id, device_id, state)
		VALUES (?, ?, ?, 'PENDING')`, owner, eventID, deviceID)

	// Usage ledgers use scope instead of owner_id; the shared "*" rows are seeded once globally.
	exec(`INSERT INTO usage_counters (scope, bucket, analyses) VALUES (?, '2026-11', 1)`, owner)
	exec(`INSERT INTO category_usage (scope, bucket, attempts) VALUES (?, '2026-11', 1)`, owner)
}

func (f *deletionSweepFixture) timePlus(d time.Duration) time.Time { return f.now.Add(d) }

func (f *deletionSweepFixture) requestDeletion(t *testing.T, owner, suffix string) {
	t.Helper()
	if _, err := f.store.CreateOrGetDeletion(context.Background(), owner, "receipt-"+suffix,
		f.now); err != nil {
		t.Fatal(err)
	}
}

func TestDeletionTableInventoryCoversEveryOwnerTable(t *testing.T) {
	ctx := context.Background()
	s := testRetentionStore(t)
	rows, err := s.DB.QueryContext(ctx, `SELECT m.name FROM sqlite_master m
		WHERE m.type = 'table' AND m.name NOT LIKE 'sqlite_%'
		  AND EXISTS (SELECT 1 FROM pragma_table_info(m.name) p WHERE p.name = 'owner_id')
		ORDER BY m.name`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	deleted := map[string]bool{}
	for _, table := range deletionTables {
		deleted[table] = true
	}
	// Tables that intentionally keep an owner-scoped row after R-08, with a documented reason.
	retained := map[string]bool{
		"auth_sessions":     true, // revoked session audit, no token
		"consents":          true, // consent ledger
		"deletion_requests": true, // request lifecycle + receipt
		"refresh_tokens":    true, // handled separately: rows are deleted, not retained
		"users":             true, // DELETED tombstone
	}
	found := 0
	for rows.Next() {
		var table string
		if err := rows.Scan(&table); err != nil {
			t.Fatal(err)
		}
		found++
		if !deleted[table] && !retained[table] {
			t.Errorf("table %s has owner_id but is not in deletionTables or the retained allowlist",
				table)
		}
		if deleted[table] && retained[table] {
			t.Errorf("table %s is both deleted and retained", table)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if found == 0 {
		t.Fatal("owner table inventory is empty")
	}
	for table := range deleted {
		var count int
		if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM pragma_table_info(?) p
			WHERE p.name = 'owner_id'`, table).Scan(&count); err != nil {
			t.Fatalf("inspect %s: %v", table, err)
		}
		if count != 1 {
			t.Errorf("deletionTables entry %s has no owner_id column", table)
		}
	}
}

// TestSweepDeletionLeavesOtherOwnerIntact deletes only owner A and proves owner B keeps every
// owner-bound row, its ACTIVE status, and its Gmail connection. This is the isolation claim the
// report makes; the "clear every table" test above deletes both owners and cannot prove it.
func TestSweepDeletionLeavesOtherOwnerIntact(t *testing.T) {
	ctx := context.Background()
	fixture := newDeletionSweepFixture(t, "delete-only-a@example.test", "keep-b@example.test")
	ownerA, ownerB := fixture.owners[0], fixture.owners[1]
	fixture.seed(t, ownerA, "a")
	fixture.seed(t, ownerB, "b")
	fixture.requestDeletion(t, ownerA, "a")

	completed, err := fixture.store.SweepDeletions(ctx, fixture.now)
	if err != nil || completed != 1 {
		t.Fatalf("sweep completed=%d err=%v", completed, err)
	}

	for _, table := range deletionTables {
		var aRows, bRows int
		if err := fixture.store.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+table+`
			WHERE owner_id = ?`, ownerA).Scan(&aRows); err != nil {
			t.Fatalf("count %s for A: %v", table, err)
		}
		if aRows != 0 {
			t.Fatalf("%s retained %d rows for the deleted owner", table, aRows)
		}
		if err := fixture.store.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+table+`
			WHERE owner_id = ?`, ownerB).Scan(&bRows); err != nil {
			t.Fatalf("count %s for B: %v", table, err)
		}
		if bRows == 0 {
			t.Fatalf("%s lost the surviving owner's rows", table)
		}
	}

	var statusA, statusB string
	if err := fixture.store.DB.QueryRowContext(ctx,
		`SELECT status FROM users WHERE owner_id = ?`, ownerA).Scan(&statusA); err != nil {
		t.Fatal(err)
	}
	if err := fixture.store.DB.QueryRowContext(ctx,
		`SELECT status FROM users WHERE owner_id = ?`, ownerB).Scan(&statusB); err != nil {
		t.Fatal(err)
	}
	if statusA != "DELETED" || statusB != "ACTIVE" {
		t.Fatalf("user status A=%s B=%s", statusA, statusB)
	}

	var gmailState string
	if err := fixture.store.DB.QueryRowContext(ctx, `SELECT state FROM gmail_connections
		WHERE owner_id = ?`, ownerB).Scan(&gmailState); err != nil {
		t.Fatal(err)
	}
	if gmailState != "ACTIVE" {
		t.Fatalf("surviving Gmail connection state = %s", gmailState)
	}

	var bRequests int
	if err := fixture.store.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM deletion_requests
		WHERE owner_id = ?`, ownerB).Scan(&bRequests); err != nil {
		t.Fatal(err)
	}
	if bRequests != 0 {
		t.Fatalf("surviving owner gained %d deletion requests", bRequests)
	}
}

func TestSweepDeletionsClearsEveryOwnerTableAndKeepsMinimumAudit(t *testing.T) {
	ctx := context.Background()
	fixture := newDeletionSweepFixture(t, "delete-a@example.test", "delete-b@example.test")
	for index, owner := range fixture.owners {
		fixture.seed(t, owner, string(rune('a'+index)))
		fixture.requestDeletion(t, owner, string(rune('a'+index)))
	}
	// Shared configuration and aggregate usage must survive.
	if _, err := fixture.store.DB.ExecContext(ctx, `INSERT INTO usage_counters
		(scope, bucket, analyses) VALUES ('*', '2026-11', 7)`); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.store.DB.ExecContext(ctx, `INSERT INTO category_usage
		(scope, bucket, attempts) VALUES ('*', '2026-11', 9)`); err != nil {
		t.Fatal(err)
	}
	var catalogBefore, sourcesBefore int
	if err := fixture.store.DB.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM bank_catalog`).Scan(&catalogBefore); err != nil {
		t.Fatal(err)
	}
	if err := fixture.store.DB.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM bank_import_sources`).Scan(&sourcesBefore); err != nil {
		t.Fatal(err)
	}

	stats, err := fixture.store.PendingDeletionStats(ctx)
	if err != nil || stats.PendingRequests != 2 || stats.PendingOwners != 2 ||
		stats.OldestRequestedAt == nil {
		t.Fatalf("pending stats before sweep = %+v err=%v", stats, err)
	}

	completed, err := fixture.store.SweepDeletions(ctx, fixture.now)
	if err != nil || completed != 2 {
		t.Fatalf("sweep completed=%d err=%v", completed, err)
	}

	for _, table := range deletionTables {
		var rows int
		if err := fixture.store.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+table+`
			WHERE owner_id IN (?, ?)`, fixture.owners[0], fixture.owners[1]).Scan(&rows); err != nil {
			t.Fatalf("count %s: %v", table, err)
		}
		if rows != 0 {
			t.Fatalf("%s retained %d owner rows", table, rows)
		}
	}
	for _, table := range []string{"usage_counters", "category_usage"} {
		var rows int
		if err := fixture.store.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+table+`
			WHERE scope IN (?, ?)`, fixture.owners[0], fixture.owners[1]).Scan(&rows); err != nil {
			t.Fatalf("count %s: %v", table, err)
		}
		if rows != 0 {
			t.Fatalf("%s retained %d owner-scoped rows", table, rows)
		}
		var shared int
		if err := fixture.store.DB.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM `+table+` WHERE scope = '*'`).Scan(&shared); err != nil {
			t.Fatal(err)
		}
		if shared != 1 {
			t.Fatalf("%s shared aggregate rows = %d", table, shared)
		}
	}

	// Consent ledger and the revoked session row are the retained audit minimum.
	var consents int
	if err := fixture.store.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM consents
		WHERE owner_id IN (?, ?)`, fixture.owners[0], fixture.owners[1]).Scan(&consents); err != nil {
		t.Fatal(err)
	}
	if consents != 2 {
		t.Fatalf("consent ledger rows = %d", consents)
	}
	var liveSessions int
	if err := fixture.store.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM auth_sessions
		WHERE owner_id IN (?, ?) AND revoked_at IS NULL`, fixture.owners[0],
		fixture.owners[1]).Scan(&liveSessions); err != nil {
		t.Fatal(err)
	}
	if liveSessions != 0 {
		t.Fatalf("live auth sessions after sweep = %d", liveSessions)
	}
	var authSessions int
	if err := fixture.store.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM auth_sessions
		WHERE owner_id IN (?, ?)`, fixture.owners[0], fixture.owners[1]).Scan(&authSessions); err != nil {
		t.Fatal(err)
	}
	if authSessions != 2 {
		t.Fatalf("auth session audit rows = %d", authSessions)
	}

	// Tombstone: no display name, but the row and lifecycle receipt remain for audit.
	for _, owner := range fixture.owners {
		var status string
		var displayName *string
		var passwordHash []byte
		if err := fixture.store.DB.QueryRowContext(ctx, `SELECT status, display_name, password_hash
			FROM users WHERE owner_id = ?`, owner).Scan(&status, &displayName,
			&passwordHash); err != nil {
			t.Fatal(err)
		}
		if status != "DELETED" || displayName != nil || len(passwordHash) == 0 {
			t.Fatalf("tombstone %s status=%s display=%v passwordHash=%d", owner, status,
				displayName, len(passwordHash))
		}
	}
	var requests int
	var minAggregates int
	if err := fixture.store.DB.QueryRowContext(ctx, `SELECT COUNT(*), MIN(aggregates_deleted)
		FROM deletion_requests WHERE state = 'COMPLETED' AND owner_id IN (?, ?)`,
		fixture.owners[0], fixture.owners[1]).Scan(&requests, &minAggregates); err != nil {
		t.Fatal(err)
	}
	if requests != 2 || minAggregates == 0 {
		t.Fatalf("completed requests=%d minAggregates=%d", requests, minAggregates)
	}

	var catalogAfter, sourcesAfter int
	if err := fixture.store.DB.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM bank_catalog`).Scan(&catalogAfter); err != nil {
		t.Fatal(err)
	}
	if err := fixture.store.DB.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM bank_import_sources`).Scan(&sourcesAfter); err != nil {
		t.Fatal(err)
	}
	if catalogAfter != catalogBefore || sourcesAfter != sourcesBefore {
		t.Fatalf("shared bank config changed: catalog %d->%d sources %d->%d", catalogBefore,
			catalogAfter, sourcesBefore, sourcesAfter)
	}

	stats, err = fixture.store.PendingDeletionStats(ctx)
	if err != nil || stats.PendingRequests != 0 || stats.PendingOwners != 0 ||
		stats.OldestRequestedAt != nil {
		t.Fatalf("pending stats after sweep = %+v err=%v", stats, err)
	}
	// A replay (overlapping worker, retried cron, second API instance) is a no-op.
	completed, err = fixture.store.SweepDeletions(ctx, fixture.now.Add(time.Minute))
	if err != nil || completed != 0 {
		t.Fatalf("replay completed=%d err=%v", completed, err)
	}
}

func TestSweepDeletionsRollsBackTheWholeOwnerOnFailure(t *testing.T) {
	ctx := context.Background()
	fixture := newDeletionSweepFixture(t, "rollback@example.test")
	owner := fixture.owners[0]
	fixture.seed(t, owner, "r")
	fixture.requestDeletion(t, owner, "r")
	if _, err := fixture.store.DB.ExecContext(ctx, `CREATE TRIGGER fail_sweep_delete
		BEFORE DELETE ON transactions BEGIN SELECT RAISE(ABORT, 'forced_sweep_failure'); END`); err != nil {
		t.Fatal(err)
	}
	if completed, err := fixture.store.SweepDeletions(ctx, fixture.now); err == nil || completed != 0 {
		t.Fatalf("forced failure completed=%d err=%v", completed, err)
	}
	// The first child tables in deletionTables were already deleted inside the transaction; the
	// rollback must restore them along with the still-PENDING request and ACTIVE account.
	for _, table := range []string{"gmail_connections", "import_jobs", "transactions",
		"categories"} {
		var rows int
		if err := fixture.store.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+table+`
			WHERE owner_id = ?`, owner).Scan(&rows); err != nil {
			t.Fatalf("count %s: %v", table, err)
		}
		if rows == 0 {
			t.Fatalf("rollback lost %s rows", table)
		}
	}
	var status, state string
	if err := fixture.store.DB.QueryRowContext(ctx,
		`SELECT status FROM users WHERE owner_id = ?`, owner).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if err := fixture.store.DB.QueryRowContext(ctx,
		`SELECT state FROM deletion_requests WHERE owner_id = ?`, owner).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if status != "ACTIVE" || state != "PENDING" {
		t.Fatalf("after rollback status=%s request=%s", status, state)
	}
	if _, err := fixture.store.DB.ExecContext(ctx, `DROP TRIGGER fail_sweep_delete`); err != nil {
		t.Fatal(err)
	}
	if completed, err := fixture.store.SweepDeletions(ctx, fixture.now); err != nil || completed != 1 {
		t.Fatalf("retry after rollback completed=%d err=%v", completed, err)
	}
}

func TestSweepDeletionsContinuesAfterOneOwnerFails(t *testing.T) {
	ctx := context.Background()
	fixture := newDeletionSweepFixture(t, "blocked-owner@example.test", "healthy-owner@example.test")
	for index, owner := range fixture.owners {
		fixture.seed(t, owner, string(rune('a'+index)))
		fixture.requestDeletion(t, owner, string(rune('a'+index)))
	}
	if _, err := fixture.store.DB.ExecContext(ctx,
		`CREATE TABLE fail_owner (owner_id TEXT)`); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.store.DB.ExecContext(ctx, `INSERT INTO fail_owner (owner_id)
		VALUES (?)`, fixture.owners[0]); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.store.DB.ExecContext(ctx, `CREATE TRIGGER fail_one_sweep
		BEFORE DELETE ON transactions
		WHEN OLD.owner_id IN (SELECT owner_id FROM fail_owner)
		BEGIN SELECT RAISE(ABORT, 'forced_one_owner_failure'); END`); err != nil {
		t.Fatal(err)
	}
	completed, err := fixture.store.SweepDeletions(ctx, fixture.now)
	if err == nil || completed != 1 {
		t.Fatalf("partial sweep completed=%d err=%v", completed, err)
	}
	var pending, done int
	if err := fixture.store.DB.QueryRowContext(ctx, `SELECT
		SUM(CASE WHEN state = 'PENDING' THEN 1 ELSE 0 END),
		SUM(CASE WHEN state = 'COMPLETED' THEN 1 ELSE 0 END)
		FROM deletion_requests`).Scan(&pending, &done); err != nil {
		t.Fatal(err)
	}
	if pending != 1 || done != 1 {
		t.Fatalf("request states after partial sweep: pending=%d done=%d", pending, done)
	}
	if _, err := fixture.store.DB.ExecContext(ctx, `DROP TRIGGER fail_one_sweep`); err != nil {
		t.Fatal(err)
	}
	completed, err = fixture.store.SweepDeletions(ctx, fixture.now)
	if err != nil || completed != 1 {
		t.Fatalf("retry after failure completed=%d err=%v", completed, err)
	}
}

func TestSweepDeletionsConcurrentWorkersCompleteOnce(t *testing.T) {
	ctx := context.Background()
	fixture := newDeletionSweepFixture(t, "concurrent-sweep@example.test")
	owner := fixture.owners[0]
	fixture.seed(t, owner, "c")
	fixture.requestDeletion(t, owner, "c")

	var wait sync.WaitGroup
	results := make(chan int, 2)
	errs := make(chan error, 2)
	for index := 0; index < 2; index++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			completed, err := fixture.store.SweepDeletions(ctx, fixture.now)
			results <- completed
			errs <- err
		}()
	}
	wait.Wait()
	close(results)
	close(errs)
	total := 0
	for completed := range results {
		total += completed
	}
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent sweep: %v", err)
		}
	}
	if total != 1 {
		t.Fatalf("concurrent sweeps completed %d owners, want 1", total)
	}
}

func TestOwnerWritableClosesOnStatusAndPendingDeletion(t *testing.T) {
	ctx := context.Background()
	fixture := newDeletionSweepFixture(t, "writable-a@example.test", "writable-b@example.test")
	for _, owner := range fixture.owners {
		writable, err := fixture.store.OwnerWritable(ctx, owner)
		if err != nil || !writable {
			t.Fatalf("fresh owner writable=%v err=%v", writable, err)
		}
	}
	fixture.requestDeletion(t, fixture.owners[0], "a")
	writable, err := fixture.store.OwnerWritable(ctx, fixture.owners[0])
	if err != nil || writable {
		t.Fatalf("pending deletion writable=%v err=%v", writable, err)
	}
	if err := fixture.store.ensureNoDeletion(ctx, fixture.owners[0]); !errors.Is(err,
		ErrDeletionInProgress) {
		t.Fatalf("ensureNoDeletion pending err=%v", err)
	}

	// A suspended account is closed before any deletion request exists.
	if _, err := fixture.store.DB.ExecContext(ctx, `UPDATE users SET status = 'SUSPENDED'
		WHERE owner_id = ?`, fixture.owners[1]); err != nil {
		t.Fatal(err)
	}
	writable, err = fixture.store.OwnerWritable(ctx, fixture.owners[1])
	if err != nil || writable {
		t.Fatalf("suspended owner writable=%v err=%v", writable, err)
	}
	if err := fixture.store.ensureNoDeletion(ctx, fixture.owners[1]); !errors.Is(err,
		ErrAccountInactive) {
		t.Fatalf("ensureNoDeletion suspended err=%v", err)
	}
	// A swept tombstone is inactive forever, not merely "missing".
	if _, err := fixture.store.DB.ExecContext(ctx, `UPDATE users SET status = 'DELETED',
		display_name = NULL WHERE owner_id = ?`, fixture.owners[1]); err != nil {
		t.Fatal(err)
	}
	if err := fixture.store.ensureNoDeletion(ctx, fixture.owners[1]); !errors.Is(err,
		ErrAccountInactive) {
		t.Fatalf("ensureNoDeletion tombstone err=%v", err)
	}
}

func TestSweepDeletionRefusesLastActiveAdmin(t *testing.T) {
	ctx := context.Background()
	s := testRetentionStore(t)
	now := time.Date(2026, 12, 6, 3, 0, 0, 0, time.UTC)
	digest := PasswordDigest{Salt: []byte("salt"), Hash: []byte("hash"), KDF: "test"}
	account, err := s.CreateAccount(ctx, "last-admin-sweep@example.test", "Admin", digest, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.ExecContext(ctx, `UPDATE users SET role = 'ADMIN' WHERE owner_id = ?`,
		account.OwnerID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.ExecContext(ctx, `INSERT INTO deletion_requests
		(id, owner_id, state, sla_days, requested_at, created_at)
		VALUES ('del-last-admin', ?, 'PENDING', 7, ?, ?)`, account.OwnerID, nowString(now),
		nowString(now)); err != nil {
		t.Fatal(err)
	}
	if completed, err := s.SweepDeletions(ctx, now); err == nil || completed != 0 {
		t.Fatalf("last admin sweep completed=%d err=%v", completed, err)
	}
	var state string
	if err := s.DB.QueryRowContext(ctx, `SELECT state FROM deletion_requests
		WHERE id = 'del-last-admin'`).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if state != "PENDING" {
		t.Fatalf("last admin request state = %s", state)
	}
}
