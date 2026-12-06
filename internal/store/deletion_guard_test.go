package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestGmailStoreHidesAndRejectsClosingOwner(t *testing.T) {
	ctx := context.Background()
	fixture := newDeletionSweepFixture(t, "gmail-guard@example.test")
	owner := fixture.owners[0]
	connection, err := fixture.store.SaveGmailConnection(ctx, GmailConnectionInput{
		OwnerID: owner, AccountEmail: "guard-owner@example.test",
		Scope: "https://www.googleapis.com/auth/gmail.readonly", RefreshToken: "refresh",
		Now: fixture.now,
	})
	if err != nil {
		t.Fatal(err)
	}
	fixture.requestDeletion(t, owner, "g")

	if _, err := fixture.store.GetGmailConnection(ctx, owner); !errors.Is(err,
		ErrGmailNotConnected) {
		t.Fatalf("GetGmailConnection after request = %v", err)
	}
	connections, err := fixture.store.ListActiveGmailConnections(ctx, 10)
	if err != nil || len(connections) != 0 {
		t.Fatalf("ListActiveGmailConnections = %d err=%v", len(connections), err)
	}
	if _, err := fixture.store.GmailConnectionByEmailHash(ctx,
		connection.AccountEmailHash); !errors.Is(err, ErrGmailNotConnected) {
		t.Fatalf("GmailConnectionByEmailHash after request = %v", err)
	}
	if _, err := fixture.store.SaveGmailConnection(ctx, GmailConnectionInput{
		OwnerID: owner, AccountEmail: "guard@example.test",
		Scope: "https://www.googleapis.com/auth/gmail.readonly", RefreshToken: "refresh",
		Now: fixture.now,
	}); !errors.Is(err, ErrDeletionInProgress) {
		t.Fatalf("SaveGmailConnection after request = %v", err)
	}
	if err := fixture.store.CreateGmailOAuthState(ctx, owner, "state-guard", "verifier",
		"https://api.example.test/v1/gmail/connect/callback",
		fixture.now.Add(5*time.Minute), fixture.now); !errors.Is(err,
		ErrDeletionInProgress) {
		t.Fatalf("CreateGmailOAuthState after request = %v", err)
	}
	if _, err := fixture.store.RecordGmailPushEvent(ctx, owner, connection.ID, "event-guard",
		"payload", fixture.nowString(), fixture.now); !errors.Is(err, ErrDeletionInProgress) {
		t.Fatalf("RecordGmailPushEvent after request = %v", err)
	}
	if _, err := fixture.store.EnsureGmailDeltaJob(ctx, owner, fixture.now,
		fixture.now.Add(time.Hour), fixture.now); !errors.Is(err, ErrDeletionInProgress) {
		t.Fatalf("EnsureGmailDeltaJob after request = %v", err)
	}

	if completed, err := fixture.store.SweepDeletions(ctx, fixture.now); err != nil || completed != 1 {
		t.Fatalf("sweep completed=%d err=%v", completed, err)
	}
	if _, err := fixture.store.SaveGmailConnection(ctx, GmailConnectionInput{
		OwnerID: owner, AccountEmail: "guard@example.test",
		Scope: "https://www.googleapis.com/auth/gmail.readonly", RefreshToken: "refresh",
		Now: fixture.now,
	}); !errors.Is(err, ErrAccountInactive) {
		t.Fatalf("SaveGmailConnection after sweep = %v", err)
	}
}

func (f *deletionSweepFixture) nowString() string { return nowString(f.now) }

// TestClaimsStopForClosingOwner pins the two lease-acquisition statements that do not go through
// the generic writer guard. A queued job must not be claimable once the owner has a PENDING
// deletion, and the same must hold after the sweep marks the user DELETED.
func TestClaimsStopForClosingOwner(t *testing.T) {
	ctx := context.Background()
	fixture := newDeletionSweepFixture(t, "claim-guard@example.test")
	owner := fixture.owners[0]
	fixture.seed(t, owner, "c")
	gmailJob, err := fixture.store.EnsureGmailDeltaJob(ctx, owner, fixture.now,
		fixture.now.Add(time.Hour), fixture.now)
	if err != nil {
		t.Fatal(err)
	}
	fixture.requestDeletion(t, owner, "c")

	if _, ok, err := fixture.store.ClaimCategoryJob(ctx, owner, "cjob_c", fixture.now,
		CategoryLeaseDuration); err != nil || ok {
		t.Fatalf("category claim after 202 ok=%v err=%v", ok, err)
	}
	if _, err := fixture.store.StartGmailSyncJob(ctx, owner, gmailJob.ID, fixture.now); !errors.Is(err,
		ErrGmailJobNotOpen) {
		t.Fatalf("gmail start after 202 = %v", err)
	}
	var categoryState string
	if err := fixture.store.DB.QueryRowContext(ctx, `SELECT state FROM category_jobs
		WHERE owner_id = ? AND id = 'cjob_c'`, owner).Scan(&categoryState); err != nil {
		t.Fatal(err)
	}
	if categoryState != "PENDING" {
		t.Fatalf("category job state = %s", categoryState)
	}

	if completed, err := fixture.store.SweepDeletions(ctx, fixture.now); err != nil || completed != 1 {
		t.Fatalf("sweep completed=%d err=%v", completed, err)
	}
	if _, ok, err := fixture.store.ClaimCategoryJob(ctx, owner, "cjob_c", fixture.now,
		CategoryLeaseDuration); err != nil || ok {
		t.Fatalf("category claim after sweep ok=%v err=%v", ok, err)
	}
	if _, err := fixture.store.StartGmailSyncJob(ctx, owner, gmailJob.ID, fixture.now); !errors.Is(err,
		ErrGmailJobNotOpen) {
		t.Fatalf("gmail start after sweep = %v", err)
	}
}

func TestNotificationStoreStopsForClosingOwner(t *testing.T) {
	ctx := context.Background()
	fixture := newDeletionSweepFixture(t, "notify-guard@example.test")
	owner := fixture.owners[0]
	fixture.seed(t, owner, "n")
	if _, err := fixture.store.DB.ExecContext(ctx, `DELETE FROM notification_event_transactions
		WHERE owner_id = ?`, owner); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.store.DB.ExecContext(ctx, `UPDATE transactions
		SET notification_eligible = 1 WHERE owner_id = ?`, owner); err != nil {
		t.Fatal(err)
	}
	pending, err := fixture.store.PendingDeltaNotificationTransactions(ctx, 10)
	if err != nil || len(pending) != 1 {
		t.Fatalf("pending before request = %d err=%v", len(pending), err)
	}
	claimed, err := fixture.store.ClaimNotificationDelivery(ctx, owner, "event_n", "dev_n",
		fixture.now)
	if err != nil || !claimed {
		t.Fatalf("claim before request = %v err=%v", claimed, err)
	}
	if _, err := fixture.store.DB.ExecContext(ctx, `UPDATE notification_deliveries
		SET claimed_until = NULL WHERE owner_id = ?`, owner); err != nil {
		t.Fatal(err)
	}

	fixture.requestDeletion(t, owner, "n")
	if err := fixture.store.NotifyImported(ctx, owner, []string{"tx_n"}); !errors.Is(err,
		ErrDeletionInProgress) {
		t.Fatalf("NotifyImported after request = %v", err)
	}
	pending, err = fixture.store.PendingDeltaNotificationTransactions(ctx, 10)
	if err != nil || len(pending) != 0 {
		t.Fatalf("pending after request = %d err=%v", len(pending), err)
	}
	claimed, err = fixture.store.ClaimNotificationDelivery(ctx, owner, "event_n", "dev_n",
		fixture.now.Add(time.Minute))
	if err != nil || claimed {
		t.Fatalf("claim after request = %v err=%v", claimed, err)
	}
}

func TestCategoryQueueStopsForClosingOwner(t *testing.T) {
	ctx := context.Background()
	fixture := newDeletionSweepFixture(t, "category-guard@example.test")
	owner := fixture.owners[0]
	fixture.seed(t, owner, "k")
	owners, err := fixture.store.DueQueueOwners(ctx, fixture.now, 10)
	if err != nil || len(owners) != 1 || owners[0] != owner {
		t.Fatalf("due owners before request = %v err=%v", owners, err)
	}
	fixture.requestDeletion(t, owner, "k")
	owners, err = fixture.store.DueQueueOwners(ctx, fixture.now, 10)
	if err != nil || len(owners) != 0 {
		t.Fatalf("due owners after request = %v err=%v", owners, err)
	}
	jobs, err := fixture.store.ClaimCategoryJobsForRecovery(ctx, fixture.now,
		CategoryLeaseDuration, 10)
	if err != nil || len(jobs) != 0 {
		t.Fatalf("recovery claimed jobs after request = %d err=%v", len(jobs), err)
	}
}
