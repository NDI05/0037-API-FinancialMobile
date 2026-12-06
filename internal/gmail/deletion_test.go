package gmail

import (
	"context"
	"testing"
)

// TestWorkerStopsAfterDeletionDuringPageScan covers the race the R-08 guard exists for: a
// coordinator tick lists a connection, then the owner requests deletion while the first page is
// in flight. The next per-message check must stop before any Gmail download or finance write, and
// the later sweep must clear the connection.
func TestWorkerStopsAfterDeletionDuringPageScan(t *testing.T) {
	f := newSyncFixture(t)
	f.connect(t, "100")
	triggered := false
	f.Provider.OnList = func(ctx context.Context, query, pageToken string) (MessageList, error) {
		if !triggered {
			triggered = true
			if _, err := f.Store.CreateOrGetDeletion(context.Background(), f.Owner,
				"receipt-mid-run", f.Now); err != nil {
				t.Fatalf("request deletion mid-run: %v", err)
			}
		}
		return MessageList{Messages: []MessageRef{{ID: "mid-run-message"}},
			NextPageToken: "page-2"}, nil
	}
	f.Provider.OnGet = func(ctx context.Context, id string) (RawMessage, error) {
		t.Fatalf("GetMessage called after deletion: %s", id)
		return RawMessage{}, nil
	}

	report, err := f.Service.RunOnce(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !triggered {
		t.Fatal("provider list was never called")
	}
	if f.Provider.ListCalls != 1 {
		t.Fatalf("list calls after deletion = %d, want 1", f.Provider.ListCalls)
	}
	if report.Failures == 0 {
		t.Fatalf("mid-run deletion was reported as success: %+v", report)
	}
	if count := f.transactionCount(t); count != 0 {
		t.Fatalf("transactions imported after deletion: %d", count)
	}
	completed, err := f.Store.SweepDeletions(context.Background(), f.Now)
	if err != nil || completed != 1 {
		t.Fatalf("sweep completed=%d err=%v", completed, err)
	}
	if _, err := f.Store.GetGmailConnection(context.Background(), f.Owner); err == nil {
		t.Fatal("gmail connection survived the sweep")
	}
}
