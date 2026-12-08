package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func pendingDeletionID(t *testing.T, s *Store, ownerID string) string {
	t.Helper()
	var id string
	if err := s.DB.QueryRow(`SELECT id FROM deletion_requests
		WHERE owner_id = ? AND state = 'PENDING'`, ownerID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func countRows(t *testing.T, s *Store, query string, args ...any) int {
	t.Helper()
	var count int
	if err := s.DB.QueryRow(query, args...).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

// TestCancelDeletionKeepsDataAndUnblocksGmail proves the targeted cancel is a lifecycle change,
// not a data deletion: only the request row and one audit row move, while financial rows, the
// Gmail connection/token material, and another owner's pending request stay exactly as they were.
func TestCancelDeletionKeepsDataAndUnblocksGmail(t *testing.T) {
	ctx := context.Background()
	fixture := newDeletionSweepFixture(t, "cancel-a@example.test", "cancel-b@example.test")
	ownerA, ownerB := fixture.owners[0], fixture.owners[1]
	fixture.seed(t, ownerA, "a")
	fixture.seed(t, ownerB, "b")

	// Replace the seeded connection with one that carries sealed refresh-token material so the test
	// can prove the token columns survive the cancel.
	if _, err := fixture.store.SaveGmailConnection(ctx, GmailConnectionInput{
		OwnerID: ownerA, AccountEmail: "cancel-owner@example.test",
		Scope: "https://www.googleapis.com/auth/gmail.readonly", RefreshToken: "refresh-a",
		Now: fixture.now,
	}); err != nil {
		t.Fatal(err)
	}
	fixture.requestDeletion(t, ownerA, "a")
	fixture.requestDeletion(t, ownerB, "b")
	requestA := pendingDeletionID(t, fixture.store, ownerA)
	requestB := pendingDeletionID(t, fixture.store, ownerB)

	if _, err := fixture.store.GetGmailConnection(ctx, ownerA); !errors.Is(err,
		ErrGmailNotConnected) {
		t.Fatalf("GetGmailConnection before cancel = %v", err)
	}
	if _, err := fixture.store.EnsureGmailDeltaJob(ctx, ownerA, fixture.now,
		fixture.now.Add(time.Hour), fixture.now); !errors.Is(err, ErrDeletionInProgress) {
		t.Fatalf("EnsureGmailDeltaJob before cancel = %v", err)
	}

	txBefore := countRows(t, fixture.store, `SELECT COUNT(*) FROM transactions WHERE owner_id = ?`, ownerA)
	catBefore := countRows(t, fixture.store, `SELECT COUNT(*) FROM categories WHERE owner_id = ?`, ownerA)
	gmailBefore := countRows(t, fixture.store, `SELECT COUNT(*) FROM gmail_connections WHERE owner_id = ?`, ownerA)
	tokenBefore := countRows(t, fixture.store, `SELECT COUNT(*) FROM gmail_connections
		WHERE owner_id = ? AND refresh_token_ciphertext IS NOT NULL`, ownerA)
	otherTxBefore := countRows(t, fixture.store, `SELECT COUNT(*) FROM transactions WHERE owner_id = ?`, ownerB)
	otherGmailBefore := countRows(t, fixture.store, `SELECT COUNT(*) FROM gmail_connections WHERE owner_id = ?`, ownerB)
	if tokenBefore != 1 {
		t.Fatalf("seeded refresh token rows = %d, want 1", tokenBefore)
	}

	result, err := fixture.store.CancelDeletion(ctx, CancelDeletionInput{
		OwnerID: ownerA, RequestID: requestA, ActorID: ownerA,
		Reason: "owner-requested", Now: fixture.now,
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Changed || result.AlreadyCancelled || result.AuditRowsAdded != 1 ||
		result.State != "CANCELLED" || result.PreviousState != "PENDING" ||
		result.CancelledAt == nil {
		t.Fatalf("cancel result = %+v", result)
	}

	var state, reason, actor, receipt string
	var completed, cancelled sql.NullString
	var aggregates int
	if err := fixture.store.DB.QueryRow(`SELECT state, completed_at, cancelled_at, cancel_reason,
		cancelled_by, receipt_hash, aggregates_deleted FROM deletion_requests WHERE id = ? AND
		owner_id = ?`, requestA, ownerA).Scan(&state, &completed, &cancelled, &reason, &actor,
		&receipt, &aggregates); err != nil {
		t.Fatal(err)
	}
	if state != "CANCELLED" || completed.Valid || !cancelled.Valid || reason != "owner-requested" ||
		actor != ownerA || receipt != "receipt-a" || aggregates != 0 {
		t.Fatalf("cancelled row = state=%s completed=%v cancelled=%v reason=%s actor=%s receipt=%s agg=%d",
			state, completed.Valid, cancelled.Valid, reason, actor, receipt, aggregates)
	}
	if cancelled.String != nowString(fixture.now) {
		t.Fatalf("cancelled_at = %s", cancelled.String)
	}

	var ownerStatus string
	if err := fixture.store.DB.QueryRow(`SELECT status FROM users WHERE owner_id = ?`,
		ownerA).Scan(&ownerStatus); err != nil {
		t.Fatal(err)
	}
	if ownerStatus != "ACTIVE" {
		t.Fatalf("owner status after cancel = %s", ownerStatus)
	}
	if stateB := pendingDeletionID(t, fixture.store, ownerB); stateB != requestB {
		t.Fatalf("other owner's pending request changed: %s", stateB)
	}
	if n := countRows(t, fixture.store, `SELECT COUNT(*) FROM admin_audit
		WHERE target_owner_id = ?`, ownerB); n != 0 {
		t.Fatalf("other owner gained %d audit rows", n)
	}

	if after := countRows(t, fixture.store, `SELECT COUNT(*) FROM transactions WHERE owner_id = ?`,
		ownerA); after != txBefore {
		t.Fatalf("transactions changed: %d -> %d", txBefore, after)
	}
	if after := countRows(t, fixture.store, `SELECT COUNT(*) FROM categories WHERE owner_id = ?`,
		ownerA); after != catBefore {
		t.Fatalf("categories changed: %d -> %d", catBefore, after)
	}
	if after := countRows(t, fixture.store, `SELECT COUNT(*) FROM gmail_connections WHERE owner_id = ?`,
		ownerA); after != gmailBefore {
		t.Fatalf("gmail connections changed: %d -> %d", gmailBefore, after)
	}
	if after := countRows(t, fixture.store, `SELECT COUNT(*) FROM gmail_connections
		WHERE owner_id = ? AND refresh_token_ciphertext IS NOT NULL`, ownerA); after != tokenBefore {
		t.Fatalf("refresh token material changed: %d -> %d", tokenBefore, after)
	}
	if after := countRows(t, fixture.store, `SELECT COUNT(*) FROM transactions WHERE owner_id = ?`,
		ownerB); after != otherTxBefore {
		t.Fatalf("other owner's transactions changed: %d -> %d", otherTxBefore, after)
	}
	if after := countRows(t, fixture.store, `SELECT COUNT(*) FROM gmail_connections WHERE owner_id = ?`,
		ownerB); after != otherGmailBefore {
		t.Fatalf("other owner's gmail changed: %d -> %d", otherGmailBefore, after)
	}

	// The Gmail guards must see the owner as open again, while the other owner remains closed.
	pending, err := fixture.store.HasPendingDeletion(ctx, ownerA)
	if err != nil || pending {
		t.Fatalf("HasPendingDeletion after cancel = %v err=%v", pending, err)
	}
	writable, err := fixture.store.OwnerWritable(ctx, ownerA)
	if err != nil || !writable {
		t.Fatalf("OwnerWritable after cancel = %v err=%v", writable, err)
	}
	connection, err := fixture.store.GetGmailConnection(ctx, ownerA)
	if err != nil || connection.State != "ACTIVE" {
		t.Fatalf("GetGmailConnection after cancel = %+v err=%v", connection, err)
	}
	active, err := fixture.store.ListActiveGmailConnections(ctx, 10)
	if err != nil || len(active) != 1 || active[0].OwnerID != ownerA {
		t.Fatalf("ListActiveGmailConnections after cancel = %+v err=%v", active, err)
	}
	if _, err := fixture.store.EnsureGmailDeltaJob(ctx, ownerA, fixture.now,
		fixture.now.Add(time.Hour), fixture.now); err != nil {
		t.Fatalf("EnsureGmailDeltaJob after cancel = %v", err)
	}

	var auditActor, metadata string
	if err := fixture.store.DB.QueryRow(`SELECT actor_owner_id, metadata_json FROM admin_audit
		WHERE action = 'deletion.request.cancel' AND target_owner_id = ?`,
		ownerA).Scan(&auditActor, &metadata); err != nil {
		t.Fatal(err)
	}
	if auditActor != ownerA {
		t.Fatalf("audit actor = %s", auditActor)
	}
	var fields map[string]any
	if err := json.Unmarshal([]byte(metadata), &fields); err != nil {
		t.Fatal(err)
	}
	if fields["requestId"] != requestA || fields["reason"] != "owner-requested" ||
		fields["fromState"] != "PENDING" || fields["toState"] != "CANCELLED" {
		t.Fatalf("audit metadata = %#v", fields)
	}

	// Replay is a no-op: no second audit row and the original timestamp is retained.
	replay, err := fixture.store.CancelDeletion(ctx, CancelDeletionInput{
		OwnerID: ownerA, RequestID: requestA, ActorID: ownerA,
		Reason: "owner-requested", Now: fixture.now.Add(time.Hour),
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	if !replay.AlreadyCancelled || replay.Changed || replay.AuditRowsAdded != 0 ||
		replay.State != "CANCELLED" || replay.CancelledAt == nil ||
		!replay.CancelledAt.Equal(fixture.now) {
		t.Fatalf("replay result = %+v", replay)
	}
	if n := countRows(t, fixture.store, `SELECT COUNT(*) FROM admin_audit
		WHERE action = 'deletion.request.cancel' AND target_owner_id = ?`, ownerA); n != 1 {
		t.Fatalf("replay wrote %d audit rows", n)
	}
}

func TestCancelDeletionRefusesWrongStateAndWrongOwner(t *testing.T) {
	ctx := context.Background()
	fixture := newDeletionSweepFixture(t, "cancel-state@example.test", "cancel-other@example.test")
	owner, other := fixture.owners[0], fixture.owners[1]
	fixture.seed(t, owner, "s")
	fixture.seed(t, other, "o")
	fixture.requestDeletion(t, owner, "s")
	requestID := pendingDeletionID(t, fixture.store, owner)

	// A completed request is terminal. Cancelling it would rewrite history and the receipt.
	if _, err := fixture.store.DB.ExecContext(ctx, `UPDATE deletion_requests
		SET state = 'COMPLETED', completed_at = ? WHERE id = ?`,
		nowString(fixture.now), requestID); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.store.CancelDeletion(ctx, CancelDeletionInput{
		OwnerID: owner, RequestID: requestID, ActorID: owner,
		Reason: "owner-requested", Now: fixture.now,
	}, true); !errors.Is(err, ErrDeletionNotPending) {
		t.Fatalf("cancel completed request = %v", err)
	}
	var state string
	var cancelled sql.NullString
	if err := fixture.store.DB.QueryRow(`SELECT state, cancelled_at FROM deletion_requests
		WHERE id = ?`, requestID).Scan(&state, &cancelled); err != nil {
		t.Fatal(err)
	}
	if state != "COMPLETED" || cancelled.Valid {
		t.Fatalf("completed row changed: state=%s cancelled=%v", state, cancelled.Valid)
	}
	if n := countRows(t, fixture.store, `SELECT COUNT(*) FROM admin_audit
		WHERE target_owner_id = ?`, owner); n != 0 {
		t.Fatalf("refused cancel wrote %d audit rows", n)
	}

	// The owner id is part of the predicate; the same request id under another owner is a miss.
	if _, err := fixture.store.DB.ExecContext(ctx, `UPDATE deletion_requests
		SET state = 'PENDING', completed_at = NULL WHERE id = ?`, requestID); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.store.CancelDeletion(ctx, CancelDeletionInput{
		OwnerID: other, RequestID: requestID, ActorID: other,
		Reason: "owner-requested", Now: fixture.now,
	}, true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cancel with wrong owner = %v", err)
	}
	if state := pendingDeletionID(t, fixture.store, owner); state != requestID {
		t.Fatalf("wrong-owner attempt changed the request: %s", state)
	}
	if n := countRows(t, fixture.store, `SELECT COUNT(*) FROM admin_audit
		WHERE target_owner_id = ?`, owner); n != 0 {
		t.Fatalf("wrong-owner attempt wrote %d audit rows", n)
	}

	// Dry run uses the same validations but must leave PENDING untouched.
	result, err := fixture.store.CancelDeletion(ctx, CancelDeletionInput{
		OwnerID: owner, RequestID: requestID, ActorID: owner,
		Reason: "owner-requested", Now: fixture.now,
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	if !result.WouldCancel || result.Changed || result.State != "PENDING" ||
		result.AuditRowsAdded != 0 {
		t.Fatalf("dry-run result = %+v", result)
	}
	if state := pendingDeletionID(t, fixture.store, owner); state != requestID {
		t.Fatalf("dry run changed the request: %s", state)
	}
	if n := countRows(t, fixture.store, `SELECT COUNT(*) FROM admin_audit
		WHERE target_owner_id = ?`, owner); n != 0 {
		t.Fatalf("dry run wrote %d audit rows", n)
	}
}

func TestCancelDeletionRefusesNonAdminActorAndMultiplePending(t *testing.T) {
	ctx := context.Background()
	fixture := newDeletionSweepFixture(t, "cancel-actor@example.test", "cancel-third@example.test")
	owner, third := fixture.owners[0], fixture.owners[1]
	fixture.seed(t, owner, "x")
	fixture.requestDeletion(t, owner, "x")
	requestID := pendingDeletionID(t, fixture.store, owner)

	if _, err := fixture.store.CancelDeletion(ctx, CancelDeletionInput{
		OwnerID: owner, RequestID: requestID, ActorID: third,
		Reason: "owner-requested", Now: fixture.now,
	}, true); !errors.Is(err, ErrCancelActorInvalid) {
		t.Fatalf("cancel by unrelated non-admin = %v", err)
	}

	if _, err := fixture.store.DB.ExecContext(ctx, `INSERT INTO deletion_requests
		(id, owner_id, state, sla_days, requested_at, aggregates_deleted, receipt_hash, created_at)
		VALUES ('del_second_pending', ?, 'PENDING', 7, ?, 0, 'receipt-second', ?)`,
		owner, nowString(fixture.now), nowString(fixture.now)); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.store.CancelDeletion(ctx, CancelDeletionInput{
		OwnerID: owner, RequestID: requestID, ActorID: owner,
		Reason: "owner-requested", Now: fixture.now,
	}, true); !errors.Is(err, ErrMultiplePendingDeletions) {
		t.Fatalf("cancel with two pending requests = %v", err)
	}
	if state := pendingDeletionID(t, fixture.store, owner); state != requestID {
		t.Fatalf("ambiguous attempt changed the request: %s", state)
	}
	if n := countRows(t, fixture.store, `SELECT COUNT(*) FROM admin_audit
		WHERE target_owner_id = ?`, owner); n != 0 {
		t.Fatalf("ambiguous attempt wrote %d audit rows", n)
	}
}
