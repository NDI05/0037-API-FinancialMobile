package store

import (
	"context"
	"sync"
	"testing"
	"time"
)

func recoveryCandidate(t *testing.T, s *Store, direction string, eventAt time.Time) ImportCandidate {
	t.Helper()
	amount := int64(2_500_000)
	return ImportCandidate{
		Fingerprint:   s.IngestFingerprint("", "TOKO CONTOH", direction, amount, eventAt),
		Status:        "PARSED",
		Direction:     direction,
		AmountMinor:   amount,
		EventAt:       eventAt,
		ParserVersion: "gmail-bri-v1",
		Confidence:    1,
		Description:   "Pembelian QRIS Berhasil",
		MerchantLabel: "TOKO CONTOH",
	}
}

func importRecoveryPage(t *testing.T, s *Store, ctx context.Context, ownerID string, now time.Time,
	candidate ImportCandidate, notifyEligible bool) string {
	t.Helper()
	job, err := s.CreateImportJob(ctx, ownerID, "2026-12", GmailIncrementalImportTemplateVersion, now)
	if err != nil {
		t.Fatal(err)
	}
	_, importedIDs, _, err := s.ImportBatch(ctx, ownerID, job.ID, "recovery-page", "recovery-hash",
		0, []ImportCandidate{candidate}, notifyEligible, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(importedIDs) != 1 {
		t.Fatalf("imported ids = %v", importedIDs)
	}
	return importedIDs[0]
}

func notificationRowCounts(t *testing.T, s *Store, ctx context.Context, ownerID string) (events, deliveries, eligible int) {
	t.Helper()
	if err := s.DB.QueryRowContext(ctx, `SELECT
		(SELECT COUNT(*) FROM notification_events WHERE owner_id = ?),
		(SELECT COUNT(*) FROM notification_deliveries WHERE owner_id = ?),
		(SELECT COUNT(*) FROM transactions WHERE owner_id = ? AND notification_eligible = 1)`,
		ownerID, ownerID, ownerID).Scan(&events, &deliveries, &eligible); err != nil {
		t.Fatal(err)
	}
	return events, deliveries, eligible
}

// A delta batch commits its transaction, then the event write fails. The batch replay sees only a
// duplicate, so without the durable marker the event is gone forever. Reconciliation rebuilds it
// exactly once, and a second pass (or a restarted store) is a no-op.
func TestReconcileRebuildsLostDeltaEventExactlyOnce(t *testing.T) {
	s, ctx := newSSOStore(t)
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	account, err := s.CreateAccount(ctx, "recovery@example.test", "Recovery", testBankDigest(), now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpsertNotificationPreferences(ctx, account.OwnerID, true, "notice-v1", now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RegisterDevice(ctx, account.OwnerID, "install-1", "ANDROID", "push-token-1", now); err != nil {
		t.Fatal(err)
	}
	eventAt := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	txID := importRecoveryPage(t, s, ctx, account.OwnerID, now,
		recoveryCandidate(t, s, "DEBIT", eventAt), true)

	// The notification write never happened (simulated failure after the batch committed).
	if events, deliveries, eligible := notificationRowCounts(t, s, ctx, account.OwnerID); events != 0 ||
		deliveries != 0 || eligible != 1 {
		t.Fatalf("pre-reconcile events=%d deliveries=%d eligible=%d", events, deliveries, eligible)
	}

	reconciled, err := s.ReconcileNotificationBacklog(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	if reconciled != 1 {
		t.Fatalf("reconciled = %d, want 1", reconciled)
	}
	events, deliveries, eligible := notificationRowCounts(t, s, ctx, account.OwnerID)
	if events != 1 || deliveries != 1 || eligible != 0 {
		t.Fatalf("after reconcile events=%d deliveries=%d eligible=%d", events, deliveries, eligible)
	}
	var linked int
	var txCount int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM notification_event_transactions
		WHERE owner_id = ? AND tx_id = ?`, account.OwnerID, txID).Scan(&linked); err != nil {
		t.Fatal(err)
	}
	if linked != 1 {
		t.Fatalf("event links = %d, want 1", linked)
	}
	if err := s.DB.QueryRowContext(ctx, `SELECT tx_count FROM notification_events
		WHERE owner_id = ?`, account.OwnerID).Scan(&txCount); err != nil {
		t.Fatal(err)
	}
	if txCount != 1 {
		t.Fatalf("event tx_count = %d", txCount)
	}

	// Idempotent second pass and a simulated restart over the same database.
	if reconciled, err := s.ReconcileNotificationBacklog(ctx, 0); err != nil || reconciled != 0 {
		t.Fatalf("second reconcile = %d err=%v", reconciled, err)
	}
	restarted := New(s.DB, make([]byte, 32), 1)
	if reconciled, err := restarted.ReconcileNotificationBacklog(ctx, 0); err != nil || reconciled != 0 {
		t.Fatalf("restart reconcile = %d err=%v", reconciled, err)
	}
	if events, deliveries, _ := notificationRowCounts(t, s, ctx, account.OwnerID); events != 1 || deliveries != 1 {
		t.Fatalf("duplicate after restart events=%d deliveries=%d", events, deliveries)
	}
}

// Backfill, recovery-style (notify=false) and CREDIT rows must never become events, while a delta
// DEBIT row in the same run does.
func TestReconcileOnlyNotifiesFreshDeltaDebit(t *testing.T) {
	s, ctx := newSSOStore(t)
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	account, err := s.CreateAccount(ctx, "scope@example.test", "Scope", testBankDigest(), now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpsertNotificationPreferences(ctx, account.OwnerID, true, "notice-v1", now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RegisterDevice(ctx, account.OwnerID, "install-1", "ANDROID", "push-token-1", now); err != nil {
		t.Fatal(err)
	}
	eventAt := time.Date(2026, 12, 2, 8, 0, 0, 0, time.UTC)
	importRecoveryPage(t, s, ctx, account.OwnerID, now,
		recoveryCandidate(t, s, "DEBIT", eventAt), false) // backfill/recovery
	importRecoveryPage(t, s, ctx, account.OwnerID, now,
		recoveryCandidate(t, s, "CREDIT", eventAt.Add(time.Hour)), true) // delta credit
	bank, _, err := s.AddUserBank(ctx, account.OwnerID, BankSelection{CatalogID: "bank_mandiri"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateTransaction(ctx, account.OwnerID, TransactionInput{
		Direction: "DEBIT", Source: "MANUAL", AmountMinor: 1_000_000,
		EventAt: eventAt.Add(2 * time.Hour), Description: "manual", BankID: bank.BankID,
	}, now); err != nil {
		t.Fatal(err)
	}

	if reconciled, err := s.ReconcileNotificationBacklog(ctx, 0); err != nil || reconciled != 0 {
		t.Fatalf("reconcile non-delta = %d err=%v", reconciled, err)
	}
	events, deliveries, eligible := notificationRowCounts(t, s, ctx, account.OwnerID)
	if events != 0 || deliveries != 0 || eligible != 0 {
		t.Fatalf("non-delta rows created events=%d deliveries=%d eligible=%d", events, deliveries, eligible)
	}
}

// An owner who never opted in consumes the marker without an event; re-enabling later must not
// retroactively notify about transactions imported while consent was absent.
func TestReconcileConsumesMarkerWithoutConsent(t *testing.T) {
	s, ctx := newSSOStore(t)
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	account, err := s.CreateAccount(ctx, "optout@example.test", "OptOut", testBankDigest(), now)
	if err != nil {
		t.Fatal(err)
	}
	importRecoveryPage(t, s, ctx, account.OwnerID, now,
		recoveryCandidate(t, s, "DEBIT", time.Date(2026, 12, 3, 8, 0, 0, 0, time.UTC)), true)

	if reconciled, err := s.ReconcileNotificationBacklog(ctx, 0); err != nil || reconciled != 1 {
		t.Fatalf("reconcile = %d err=%v", reconciled, err)
	}
	if events, _, eligible := notificationRowCounts(t, s, ctx, account.OwnerID); events != 0 || eligible != 0 {
		t.Fatalf("events=%d eligible=%d after opt-out reconcile", events, eligible)
	}
	if _, err := s.UpsertNotificationPreferences(ctx, account.OwnerID, true, "notice-v1", now); err != nil {
		t.Fatal(err)
	}
	if reconciled, err := s.ReconcileNotificationBacklog(ctx, 0); err != nil || reconciled != 0 {
		t.Fatalf("reconcile after opt-in = %d err=%v", reconciled, err)
	}
	if events, _, _ := notificationRowCounts(t, s, ctx, account.OwnerID); events != 0 {
		t.Fatalf("retroactive event = %d", events)
	}
}

// Two workers can list the same due row; the lease makes exactly one of them send it, and the
// claim expires by itself if the sender dies mid-flight.
func TestNotificationDeliveryClaimIsExclusiveAndLeased(t *testing.T) {
	s, ctx := newSSOStore(t)
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	account, err := s.CreateAccount(ctx, "claim@example.test", "Claim", testBankDigest(), now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpsertNotificationPreferences(ctx, account.OwnerID, true, "notice-v1", now); err != nil {
		t.Fatal(err)
	}
	device, err := s.RegisterDevice(ctx, account.OwnerID, "install-1", "ANDROID", "push-token-1", now)
	if err != nil {
		t.Fatal(err)
	}
	eventAt := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
	txID := importRecoveryPage(t, s, ctx, account.OwnerID, now,
		recoveryCandidate(t, s, "DEBIT", eventAt), true)
	if err := s.NotifyImported(ctx, account.OwnerID, []string{txID}); err != nil {
		t.Fatal(err)
	}
	due, err := s.DueNotificationDeliveries(ctx, now, 10)
	if err != nil || len(due) != 1 {
		t.Fatalf("due = %+v err=%v", due, err)
	}
	eventID := due[0].EventID

	claimed, err := s.ClaimNotificationDelivery(ctx, account.OwnerID, eventID, device.ID, now)
	if err != nil || !claimed {
		t.Fatalf("first claim = %v err=%v", claimed, err)
	}
	if again, err := s.ClaimNotificationDelivery(ctx, account.OwnerID, eventID, device.ID, now); err != nil || again {
		t.Fatalf("second claim = %v err=%v, want false", again, err)
	}
	if due, err := s.DueNotificationDeliveries(ctx, now, 10); err != nil || len(due) != 0 {
		t.Fatalf("claimed delivery still listed: %+v err=%v", due, err)
	}
	if due, err := s.DueNotificationDeliveries(ctx, now.Add(notificationDeliveryLease+time.Minute), 10); err != nil ||
		len(due) != 1 {
		t.Fatalf("expired lease must be retryable: %+v err=%v", due, err)
	}
	if err := s.MarkNotificationDeliverySent(ctx, account.OwnerID, eventID, device.ID,
		"projects/demo/messages/1", now); err != nil {
		t.Fatal(err)
	}
	var claimedUntil string
	if err := s.DB.QueryRowContext(ctx, `SELECT COALESCE(claimed_until, '') FROM notification_deliveries
		WHERE owner_id = ? AND event_id = ? AND device_id = ?`,
		account.OwnerID, eventID, device.ID).Scan(&claimedUntil); err != nil {
		t.Fatal(err)
	}
	if claimedUntil != "" {
		t.Fatalf("claim not cleared after send: %q", claimedUntil)
	}
}

// A delta notify may race reconciliation and read a superset of ids that another call already
// linked. Only unlinked ids may form the new event; otherwise one transaction is counted and
// pushed twice.
func TestNotifyImportedDoesNotRelinkOverlappingBatch(t *testing.T) {
	s, ctx := newSSOStore(t)
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	account, err := s.CreateAccount(ctx, "overlap@example.test", "Overlap", testBankDigest(), now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpsertNotificationPreferences(ctx, account.OwnerID, true, "notice-v1", now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RegisterDevice(ctx, account.OwnerID, "install-1", "ANDROID", "push-token-1", now); err != nil {
		t.Fatal(err)
	}
	eventAt := time.Date(2026, 12, 2, 8, 0, 0, 0, time.UTC)
	job, err := s.CreateImportJob(ctx, account.OwnerID, "2026-12", GmailIncrementalImportTemplateVersion, now)
	if err != nil {
		t.Fatal(err)
	}
	candidates := []ImportCandidate{
		recoveryCandidate(t, s, "DEBIT", eventAt),
		recoveryCandidate(t, s, "DEBIT", eventAt.Add(time.Hour)),
	}
	_, ids, _, err := s.ImportBatch(ctx, account.OwnerID, job.ID, "overlap-page", "overlap-hash",
		0, candidates, true, now)
	if err != nil || len(ids) != 2 {
		t.Fatalf("import ids=%v err=%v", ids, err)
	}

	if err := s.NotifyImported(ctx, account.OwnerID, ids[:1]); err != nil {
		t.Fatal(err)
	}
	// The retried/reconciled call sees both ids even though one is already linked.
	if err := s.NotifyImported(ctx, account.OwnerID, ids); err != nil {
		t.Fatal(err)
	}
	events, deliveries, eligible := notificationRowCounts(t, s, ctx, account.OwnerID)
	if events != 2 || deliveries != 2 || eligible != 0 {
		t.Fatalf("events=%d deliveries=%d eligible=%d, want 2/2/0", events, deliveries, eligible)
	}
	var totalLinks int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM notification_event_transactions
		WHERE owner_id = ?`, account.OwnerID).Scan(&totalLinks); err != nil {
		t.Fatal(err)
	}
	if totalLinks != 2 {
		t.Fatalf("links = %d, want one per transaction", totalLinks)
	}
	for _, id := range ids {
		var links int
		if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM notification_event_transactions
			WHERE owner_id = ? AND tx_id = ?`, account.OwnerID, id).Scan(&links); err != nil {
			t.Fatal(err)
		}
		if links != 1 {
			t.Fatalf("transaction %s links = %d, want 1", id, links)
		}
	}
	var multi int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM notification_events
		WHERE owner_id = ? AND tx_count <> 1`, account.OwnerID).Scan(&multi); err != nil {
		t.Fatal(err)
	}
	if multi != 0 {
		t.Fatalf("overlapping batch counted a transaction twice: %d events with tx_count != 1", multi)
	}
}

// A real write failure inside the event transaction must leave the durable marker behind; the
// reconciler is the only recovery path once the batch replay reports duplicates. A trigger makes
// the failure happen after ImportBatch has committed, not in a fake notifier.
func TestNotifyImportedFailureLeavesMarkerForReconcile(t *testing.T) {
	s, ctx := newSSOStore(t)
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	account, err := s.CreateAccount(ctx, "inject@example.test", "Inject", testBankDigest(), now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpsertNotificationPreferences(ctx, account.OwnerID, true, "notice-v1", now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RegisterDevice(ctx, account.OwnerID, "install-1", "ANDROID", "push-token-1", now); err != nil {
		t.Fatal(err)
	}
	txID := importRecoveryPage(t, s, ctx, account.OwnerID, now,
		recoveryCandidate(t, s, "DEBIT", time.Date(2026, 12, 3, 8, 0, 0, 0, time.UTC)), true)
	if _, err := s.DB.ExecContext(ctx, `CREATE TRIGGER inject_notification_event_failure
		BEFORE INSERT ON notification_events
		BEGIN
			SELECT RAISE(ABORT, 'injected notification write failure');
		END`); err != nil {
		t.Fatal(err)
	}
	if err := s.NotifyImported(ctx, account.OwnerID, []string{txID}); err == nil {
		t.Fatal("expected the injected event write to fail")
	}
	if events, deliveries, eligible := notificationRowCounts(t, s, ctx, account.OwnerID); events != 0 ||
		deliveries != 0 || eligible != 1 {
		t.Fatalf("after failed write events=%d deliveries=%d eligible=%d", events, deliveries, eligible)
	}
	if _, err := s.DB.ExecContext(ctx, `DROP TRIGGER inject_notification_event_failure`); err != nil {
		t.Fatal(err)
	}
	if reconciled, err := s.ReconcileNotificationBacklog(ctx, 0); err != nil || reconciled != 1 {
		t.Fatalf("reconcile after injected failure = %d err=%v", reconciled, err)
	}
	events, deliveries, eligible := notificationRowCounts(t, s, ctx, account.OwnerID)
	if events != 1 || deliveries != 1 || eligible != 0 {
		t.Fatalf("recovered events=%d deliveries=%d eligible=%d", events, deliveries, eligible)
	}
	if reconciled, err := s.ReconcileNotificationBacklog(ctx, 0); err != nil || reconciled != 0 {
		t.Fatalf("second reconcile = %d err=%v", reconciled, err)
	}
}

// Parallel workers list the same due row before either claims it. The conditional UPDATE must let
// exactly one win; an expired lease must become claimable again.
func TestNotificationDeliveryClaimIsAtomicUnderParallelWorkers(t *testing.T) {
	s, ctx := newSSOStore(t)
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	account, err := s.CreateAccount(ctx, "parallel@example.test", "Parallel", testBankDigest(), now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpsertNotificationPreferences(ctx, account.OwnerID, true, "notice-v1", now); err != nil {
		t.Fatal(err)
	}
	device, err := s.RegisterDevice(ctx, account.OwnerID, "install-1", "ANDROID", "push-token-1", now)
	if err != nil {
		t.Fatal(err)
	}
	txID := importRecoveryPage(t, s, ctx, account.OwnerID, now,
		recoveryCandidate(t, s, "DEBIT", time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)), true)
	if err := s.NotifyImported(ctx, account.OwnerID, []string{txID}); err != nil {
		t.Fatal(err)
	}
	due, err := s.DueNotificationDeliveries(ctx, now, 10)
	if err != nil || len(due) != 1 {
		t.Fatalf("due = %+v err=%v", due, err)
	}
	eventID := due[0].EventID

	claimRound := func(at time.Time) (wins int, errs int) {
		const workers = 8
		var wg sync.WaitGroup
		start := make(chan struct{})
		results := make(chan bool, workers)
		errsCh := make(chan error, workers)
		for i := 0; i < workers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				claimed, err := s.ClaimNotificationDelivery(ctx, account.OwnerID, eventID,
					device.ID, at)
				if err != nil {
					errsCh <- err
					return
				}
				results <- claimed
			}()
		}
		close(start)
		wg.Wait()
		close(results)
		close(errsCh)
		for err := range errsCh {
			t.Errorf("parallel claim: %v", err)
			errs++
		}
		for claimed := range results {
			if claimed {
				wins++
			}
		}
		return wins, errs
	}

	if wins, errs := claimRound(now); wins != 1 || errs != 0 {
		t.Fatalf("first parallel claim wins=%d errs=%d, want 1/0", wins, errs)
	}
	if wins, errs := claimRound(now.Add(time.Minute)); wins != 0 || errs != 0 {
		t.Fatalf("live lease allowed wins=%d errs=%d, want 0/0", wins, errs)
	}
	if wins, errs := claimRound(now.Add(notificationDeliveryLease + time.Minute)); wins != 1 ||
		errs != 0 {
		t.Fatalf("expired lease wins=%d errs=%d, want 1/0", wins, errs)
	}
}
