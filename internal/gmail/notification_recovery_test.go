package gmail

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"
)

func notificationCounts(t *testing.T, f *syncFixture) (events, deliveries, eligible int) {
	t.Helper()
	if err := f.Store.DB.QueryRow(`SELECT
		(SELECT COUNT(*) FROM notification_events WHERE owner_id = ?),
		(SELECT COUNT(*) FROM notification_deliveries WHERE owner_id = ?),
		(SELECT COUNT(*) FROM transactions WHERE owner_id = ? AND notification_eligible = 1)`,
		f.Owner, f.Owner, f.Owner).Scan(&events, &deliveries, &eligible); err != nil {
		t.Fatal(err)
	}
	return events, deliveries, eligible
}

// The delta batch commits, the event write fails, and the next replay only sees a duplicate. A
// restart must recover the event exactly once from the durable delta marker, not from replay.
func TestDeltaNotificationEventRecoveredAfterLostWriteAndRestart(t *testing.T) {
	ctx := context.Background()
	f := newSyncFixture(t)
	f.connect(t, "100")
	if _, err := f.Store.UpsertNotificationPreferences(ctx, f.Owner, true, "notice-v1", f.Now); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Store.RegisterDevice(ctx, f.Owner, "install-1", "ANDROID", "push-token-1", f.Now); err != nil {
		t.Fatal(err)
	}
	notifier := &fakeNotifier{err: errors.New("notification store unavailable")}
	f.Service.Notifier = notifier

	page := HistoryPage{MessageIDs: []string{"delta-1"}, LatestHistoryID: "950"}
	f.Provider.HistoryPages = []HistoryPage{page, page}
	f.Provider.RawByID = map[string]RawMessage{
		"delta-1": {ID: "delta-1", Raw: rawEmail("Pembayaran Berhasil!",
			livinBodyFor("20 Nov 2026 09:00:00"))},
	}
	connection, err := f.Store.GetGmailConnection(ctx, f.Owner)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Service.runDelta(ctx, connection, "access-1"); err != nil {
		t.Fatalf("transaction import must survive a notifier failure: %v", err)
	}
	if got := f.transactionCount(t); got != 1 {
		t.Fatalf("imported transactions = %d, want 1", got)
	}
	if events, deliveries, eligible := notificationCounts(t, f); events != 0 || deliveries != 0 || eligible != 1 {
		t.Fatalf("lost write events=%d deliveries=%d eligible=%d", events, deliveries, eligible)
	}

	// The retry replay imports nothing (duplicate) and therefore does not call the notifier again.
	connection, err = f.Store.GetGmailConnection(ctx, f.Owner)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Service.runDelta(ctx, connection, "access-1"); err != nil {
		t.Fatal(err)
	}
	if got := f.transactionCount(t); got != 1 {
		t.Fatalf("replay doubled transactions: %d", got)
	}
	if len(notifier.calls) != 1 {
		t.Fatalf("replay notifier calls = %d, want only the failed first batch", len(notifier.calls))
	}

	// A restarted service reconciles the durable marker before any provider call.
	restarted := NewService(f.Store, f.Provider, f.OAuth, f.Service.Settings,
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	restarted.Now = func() time.Time { return f.Now }
	restarted.Notifier = &fakeNotifier{}
	if _, err := restarted.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	events, deliveries, eligible := notificationCounts(t, f)
	if events != 1 || deliveries != 1 || eligible != 0 {
		t.Fatalf("after restart events=%d deliveries=%d eligible=%d", events, deliveries, eligible)
	}
	if _, err := restarted.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if events, deliveries, _ := notificationCounts(t, f); events != 1 || deliveries != 1 {
		t.Fatalf("second run duplicated events=%d deliveries=%d", events, deliveries)
	}
}
