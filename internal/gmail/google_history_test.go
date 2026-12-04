package gmail

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

// TestGoogleProviderHistoryParsesNestedMessageIDs is the regression for the DELTA miss on
// 2026-12-04: Gmail returns messagesAdded as [{"message":{"id":...}}], but the adapter used to
// decode a flat {"id":...}. Every history page therefore looked empty, the cursor advanced to
// historyId, and real bank notifications were skipped without a single seen/skipped count.
func TestGoogleProviderHistoryParsesNestedMessageIDs(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/users/me/history" {
			t.Errorf("path = %q, want /users/me/history", r.URL.Path)
		}
		query := r.URL.Query()
		if got := query.Get("startHistoryId"); got != "900" {
			t.Errorf("startHistoryId = %q, want 900", got)
		}
		if got := query.Get("historyTypes"); got != "messageAdded" {
			t.Errorf("historyTypes = %q, want messageAdded", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{
			"history": [
				{"id": "901", "messagesAdded": [
					{"message": {"id": "m1", "threadId": "t1", "labelIds": ["INBOX"]}},
					{"message": {"id": "m2", "threadId": "t2", "labelIds": ["INBOX"]}}
				]},
				{"id": "902", "messagesAdded": [
					{"message": {"id": "m1", "threadId": "t1", "labelIds": ["INBOX"]}},
					{"message": {"id": "m3", "threadId": "t3", "labelIds": ["INBOX"]}}
				]}
			],
			"historyId": "999"
		}`)
	}))
	defer server.Close()

	provider := &GoogleProvider{BaseURL: server.URL, Client: server.Client()}
	page, err := provider.History(context.Background(), "access-token", "900", "", 100)
	if err != nil {
		t.Fatalf("History() error = %v", err)
	}
	want := []string{"m1", "m2", "m3"}
	if !reflect.DeepEqual(page.MessageIDs, want) {
		t.Fatalf("MessageIDs = %v, want %v", page.MessageIDs, want)
	}
	if page.LatestHistoryID != "999" {
		t.Fatalf("LatestHistoryID = %q, want 999", page.LatestHistoryID)
	}
}
