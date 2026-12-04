package gmail

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestDeltaHistoryProviderStoresReplaysAndRecovers exercises the production JSON adapter end to
// end: one realistic history page imports one transaction, a retryable provider failure leaves the
// job resumable, and replaying the same history event is deduplicated. The old adapter decoded
// messagesAdded[].id (instead of .message.id), so this test failed with zero transactions.
func TestDeltaHistoryProviderStoresReplaysAndRecovers(t *testing.T) {
	ctx := context.Background()
	f := newSyncFixture(t)
	setFixtureDomains(t, f.Store, "bank_mandiri", "bankmandiri.co.id.example")
	connection := f.connect(t, "900")

	raw := loadV03FixtureRaw(t, "mandiri-qris.eml")
	encoded := base64.RawURLEncoding.EncodeToString(raw)
	successCalls := 0
	failFirst := true
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/history"):
			if failFirst {
				failFirst = false
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = io.WriteString(w, `{"error":{"status":"UNAVAILABLE"}}`)
				return
			}
			successCalls++
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `{"history":[{"id":"901","messagesAdded":[
				{"message":{"id":"m1","threadId":"t1","labelIds":["INBOX"]}}]}],
				"historyId":"%d"}`, 950+successCalls)
		case strings.HasSuffix(r.URL.Path, "/messages/m1"):
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{"id": "m1", "raw": encoded})
		default:
			t.Errorf("unexpected provider path %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	f.Service.Provider = &GoogleProvider{BaseURL: server.URL, Client: server.Client()}

	// A transient 503 must not commit a transaction or advance the cursor.
	if err := f.Service.runDelta(ctx, connection, "access-1"); err == nil {
		t.Fatal("runDelta() with a 503 returned nil, want error")
	}
	if got := f.transactionCount(t); got != 0 {
		t.Fatalf("transactions after transient failure = %d, want 0", got)
	}

	// The next tick resumes the same durable job and imports exactly one transaction.
	if err := f.Service.runDelta(ctx, connection, "access-1"); err != nil {
		t.Fatalf("runDelta() retry error = %v", err)
	}
	if got := f.transactionCount(t); got != 1 {
		t.Fatalf("transactions after retry = %d, want 1", got)
	}
	refreshed, err := f.Store.GetGmailConnection(ctx, f.Owner)
	if err != nil {
		t.Fatal(err)
	}
	if refreshed.HistoryCursor != "951" {
		t.Fatalf("history cursor = %q, want 951", refreshed.HistoryCursor)
	}

	// Replaying the same history event must return duplicate, not a second transaction.
	if err := f.Service.runDelta(ctx, refreshed, "access-1"); err != nil {
		t.Fatalf("runDelta() replay error = %v", err)
	}
	if got := f.transactionCount(t); got != 1 {
		t.Fatalf("transactions after replay = %d, want 1", got)
	}
	var seen, imported, duplicates int
	if err := f.Store.DB.QueryRow(`SELECT seen_count, imported_count, duplicate_count
		FROM gmail_sync_jobs WHERE owner_id = ? AND kind = 'DELTA'
		ORDER BY rowid DESC LIMIT 1`, f.Owner).Scan(&seen, &imported, &duplicates); err != nil {
		t.Fatal(err)
	}
	if seen != 1 || imported != 0 || duplicates != 1 {
		t.Fatalf("replay counters = seen %d imported %d duplicates %d, want 1/0/1",
			seen, imported, duplicates)
	}
}
