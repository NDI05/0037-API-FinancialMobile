package gmail

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestBackfillRetriesFailedImportAndAccumulatesPageCounts(t *testing.T) {
	ctx := context.Background()
	f := newSyncFixture(t)
	connection := f.connect(t, "100")
	f.Service.Settings.MaxPagesPerRun = 1
	f.Provider.RawByID = map[string]RawMessage{
		"m1": {Raw: rawEmail("Pembayaran Berhasil!", livinBodyFor("10 Nov 2026 09:00:00"))},
		"m2": {Raw: rawEmail("Pembayaran Berhasil!", livinBodyFor("11 Nov 2026 10:00:00"))},
	}
	f.Provider.OnList = func(_ context.Context, _, token string) (MessageList, error) {
		switch token {
		case "":
			return MessageList{Messages: []MessageRef{{ID: "m1"}}, NextPageToken: "second"}, nil
		case "second":
			return MessageList{Messages: []MessageRef{{ID: "m2"}}}, nil
		default:
			t.Fatalf("unexpected page token %q", token)
			return MessageList{}, nil
		}
	}
	if err := f.Service.runBackfill(ctx, connection, "access-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Store.DB.Exec(`CREATE TRIGGER reject_test_batch BEFORE INSERT ON import_batches
		BEGIN SELECT RAISE(ABORT, 'reject test batch'); END`); err != nil {
		t.Fatal(err)
	}
	if err := f.Service.runBackfill(ctx, connection, "access-1"); err == nil ||
		!strings.Contains(err.Error(), "reject test batch") {
		t.Fatalf("backfill must report import failure, got %v", err)
	}
	if seen, imported, _, _, state := f.jobCounts(t, "2026-11"); seen != 1 ||
		imported != 1 || state != "CREATED" {
		t.Fatalf("failed page changed checkpoint: state=%s seen=%d imported=%d", state, seen, imported)
	}
	if _, err := f.Store.DB.Exec("DROP TRIGGER reject_test_batch"); err != nil {
		t.Fatal(err)
	}
	if err := f.Service.runBackfill(ctx, connection, "access-1"); err != nil {
		t.Fatal(err)
	}
	if seen, imported, duplicates, skipped, state := f.jobCounts(t, "2026-11"); seen != 2 ||
		imported != 2 || duplicates != 0 || skipped != 0 || state != "COMPLETE" {
		t.Fatalf("resumed backfill: state=%s seen=%d imported=%d duplicates=%d skipped=%d",
			state, seen, imported, duplicates, skipped)
	}
}

func TestDeltaCompletesAtomicallyAndKeepsNewerManualRequest(t *testing.T) {
	ctx := context.Background()
	f := newPollingFixture(t, 12)
	f.connect(t, "100")
	if _, queued, err := f.Store.RequestGmailSync(ctx, f.Owner, time.Minute, f.Now.Add(-time.Minute)); err != nil || !queued {
		t.Fatalf("initial request: queued=%v err=%v", queued, err)
	}
	connection := f.connection(t)
	f.Provider.RawByID = map[string]RawMessage{
		"m1": {Raw: rawEmail("Pembayaran Berhasil!", livinBodyFor("24 Nov 2026 09:00:00"))},
	}
	f.Provider.OnHistory = func(_ context.Context, cursor, token string) (HistoryPage, error) {
		if cursor != "100" || token != "" {
			t.Fatalf("terminal page replay lost its checkpoint: cursor=%q token=%q", cursor, token)
		}
		return HistoryPage{MessageIDs: []string{"m1"}, LatestHistoryID: "900"}, nil
	}
	if _, err := f.Store.DB.Exec(`CREATE TRIGGER reject_test_cursor BEFORE UPDATE OF history_cursor
		ON gmail_connections WHEN NEW.history_cursor = '900'
		BEGIN SELECT RAISE(ABORT, 'reject test cursor'); END`); err != nil {
		t.Fatal(err)
	}
	if err := f.Service.runDelta(ctx, connection, "access-1"); err == nil {
		t.Fatal("delta unexpectedly completed with cursor write blocked")
	}
	job, open, err := f.Store.OpenGmailDeltaJob(ctx, f.Owner)
	if err != nil || !open || job.PagesDone != 0 || f.connection(t).HistoryCursor != "100" {
		t.Fatalf("cursor failure did not roll back completion: open=%v pages=%d err=%v", open, job.PagesDone, err)
	}
	if _, err := f.Store.DB.Exec("DROP TRIGGER reject_test_cursor"); err != nil {
		t.Fatal(err)
	}
	newRequest := f.Now.Add(time.Second)
	if _, queued, err := f.Store.RequestGmailSync(ctx, f.Owner, time.Minute, newRequest); err != nil || !queued {
		t.Fatalf("new request: queued=%v err=%v", queued, err)
	}
	if err := f.Service.runDelta(ctx, connection, "access-1"); err != nil {
		t.Fatal(err)
	}
	var seen, imported, duplicates int
	if err := f.Store.DB.QueryRow(`SELECT seen_count, imported_count, duplicate_count
		FROM gmail_sync_jobs WHERE id = ?`, job.ID).Scan(&seen, &imported, &duplicates); err != nil {
		t.Fatal(err)
	}
	if seen != 1 || imported != 1 || duplicates != 0 || f.transactionCount(t) != 1 {
		t.Fatalf("retry counts: seen=%d imported=%d duplicates=%d rows=%d",
			seen, imported, duplicates, f.transactionCount(t))
	}
	after := f.connection(t)
	if after.HistoryCursor != "900" || !after.SyncRequestedAt.Equal(newRequest) ||
		!f.Service.deltaDue(ctx, after, newRequest) {
		t.Fatalf("cursor=%q new request retained=%v", after.HistoryCursor, after.SyncRequestedAt.Equal(newRequest))
	}
}
