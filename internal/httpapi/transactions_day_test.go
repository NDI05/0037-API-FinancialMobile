package httpapi

import (
	"fmt"
	"testing"
	"time"
)

// TestTransactionDayFilterReturnsTheWholeWIBDay proves GET /v1/transactions?day= is a server-side
// WIB calendar filter, not a client-side page filter: rows before and after the day stay out while
// the entire [00:00, 24:00) WIB interval is returned.
func TestTransactionDayFilterReturnsTheWholeWIBDay(t *testing.T) {
	h := newHarness(t)
	pinRetentionClock(h)
	h.register("day@example.test")
	token, _ := h.login("day@example.test")
	ownerID := h.ownerIDOf("day@example.test")
	food := h.category(token, "food")

	events := []time.Time{
		time.Date(2026, 11, 12, 16, 59, 59, 0, time.UTC), // 12 Nov 23:59:59 WIB
		time.Date(2026, 11, 12, 17, 0, 0, 0, time.UTC),   // 13 Nov 00:00:00 WIB
		time.Date(2026, 11, 13, 4, 10, 0, 0, time.UTC),   // 13 Nov 11:10 WIB
		time.Date(2026, 11, 13, 16, 59, 59, 0, time.UTC), // 13 Nov 23:59:59 WIB
		time.Date(2026, 11, 13, 17, 0, 0, 0, time.UTC),   // 14 Nov 00:00 WIB
	}
	for i, eventAt := range events {
		seedTransaction(h, ownerID, food, "DEBIT", fmt.Sprintf("day-row-%d", i), 1_000, eventAt)
	}

	status, body := h.request("GET", "/v1/transactions?month=2026-11&day=2026-11-13", token, nil)
	if status != 200 {
		t.Fatalf("day query: %d %#v", status, body)
	}
	items := body["items"].([]any)
	if len(items) != 3 {
		t.Fatalf("day 13 returned %d rows, want 3", len(items))
	}
	for _, raw := range items {
		item := raw.(map[string]any)
		at, err := time.Parse(time.RFC3339, item["eventAt"].(string))
		if err != nil {
			t.Fatal(err)
		}
		if at.Before(time.Date(2026, 11, 12, 17, 0, 0, 0, time.UTC)) ||
			!at.Before(time.Date(2026, 11, 13, 17, 0, 0, 0, time.UTC)) {
			t.Fatalf("row outside the WIB day: %s", item["eventAt"])
		}
	}
}

func TestTransactionDayRejectsInvalidPeriods(t *testing.T) {
	h := newHarness(t)
	pinRetentionClock(h)
	h.register("day-invalid@example.test")
	token, _ := h.login("day-invalid@example.test")

	cases := []string{
		"/v1/transactions?month=2026-11&day=13-11-2026",
		"/v1/transactions?month=2026-11&day=2026-11-31",
		"/v1/transactions?month=2026-11&day=2026-11-13T00:00:00Z",
		"/v1/transactions?month=2026-11&day=2026-10-31",
		"/v1/transactions?month=2026-11&day=2026-11-25",
		"/v1/transactions?month=2025-11&day=2025-11-01",
	}
	for _, path := range cases {
		status, body := h.request("GET", path, token, nil)
		if status != 400 || body["code"] != "invalid_request" {
			t.Fatalf("%s = %d %#v, want 400 invalid_request", path, status, body)
		}
	}
}

// TestTransactionDayCursorIsScopedAndPagesCompletely walks more than one page of the same day and
// proves a cursor issued for that day cannot be replayed against another day or a month listing.
func TestTransactionDayCursorIsScopedAndPagesCompletely(t *testing.T) {
	h := newHarness(t)
	pinRetentionClock(h)
	h.register("day-pager@example.test")
	token, _ := h.login("day-pager@example.test")
	ownerID := h.ownerIDOf("day-pager@example.test")
	food := h.category(token, "food")

	base := time.Date(2026, 11, 13, 1, 0, 0, 0, time.UTC)
	const rows = 7
	for i := 0; i < rows; i++ {
		seedTransaction(h, ownerID, food, "DEBIT", fmt.Sprintf("day-page-%02d", i), 1_000,
			base.Add(time.Duration(i)*time.Minute))
	}

	seen := map[string]bool{}
	cursor := ""
	var lastCursor string
	for page := 0; page < rows+1; page++ {
		path := "/v1/transactions?month=2026-11&day=2026-11-13&limit=3"
		if cursor != "" {
			path += "&cursor=" + cursor
		}
		status, body := h.request("GET", path, token, nil)
		if status != 200 {
			t.Fatalf("day page %d: %d %#v", page, status, body)
		}
		for _, raw := range body["items"].([]any) {
			id := raw.(map[string]any)["id"].(string)
			if seen[id] {
				t.Fatalf("row %s repeated across day pages", id)
			}
			seen[id] = true
		}
		next, _ := body["nextCursor"].(string)
		if next == "" {
			break
		}
		cursor = next
		lastCursor = next
	}
	if len(seen) != rows {
		t.Fatalf("walked %d of %d day rows", len(seen), rows)
	}

	for _, path := range []string{
		"/v1/transactions?month=2026-11&day=2026-11-14&limit=3&cursor=" + lastCursor,
		"/v1/transactions?month=2026-11&limit=3&cursor=" + lastCursor,
	} {
		status, body := h.request("GET", path, token, nil)
		if status != 400 || body["code"] != "invalid_cursor" {
			t.Fatalf("foreign day cursor %s: %d %#v", path, status, body)
		}
	}
}

// TestTransactionDayKeepsSearchScannedSemantics proves the day narrows what search scans without
// changing the envelope: scanned counts rows inspected inside the day, not the whole month, and a
// full page still stops after limit+1 decrypted matches exactly as a month search does.
func TestTransactionDayKeepsSearchScannedSemantics(t *testing.T) {
	h := newHarness(t)
	pinRetentionClock(h)
	h.register("day-search@example.test")
	token, _ := h.login("day-search@example.test")
	ownerID := h.ownerIDOf("day-search@example.test")
	food := h.category(token, "food")

	day := time.Date(2026, 11, 13, 2, 0, 0, 0, time.UTC)
	for i := 0; i < 5; i++ {
		seedTransaction(h, ownerID, food, "DEBIT", fmt.Sprintf("kopi-%02d", i), 1_000,
			day.Add(time.Duration(i)*time.Minute))
	}
	for i := 0; i < 2; i++ {
		seedTransaction(h, ownerID, food, "DEBIT", fmt.Sprintf("teh-%02d", i), 1_000,
			day.AddDate(0, 0, 1).Add(time.Duration(i)*time.Minute))
	}

	// A limit wider than the day means the whole day is scanned. The two rows on 14 Nov are never
	// inspected, so scanned stays at the five rows inside the day instead of the month total.
	status, body := h.request("GET",
		"/v1/transactions?month=2026-11&day=2026-11-13&q=kopi&limit=10", token, nil)
	if status != 200 {
		t.Fatalf("day search: %d %#v", status, body)
	}
	if got := len(body["items"].([]any)); got != 5 {
		t.Fatalf("day search returned %d rows, want 5", got)
	}
	envelope := body["search"].(map[string]any)
	if envelope["scanned"] != float64(5) || envelope["truncated"] != false {
		t.Fatalf("whole-day search envelope = %#v, want scanned=5 truncated=false", envelope)
	}

	// A full page keeps the existing early-stop rule: scan stops after limit+1 matches. This is
	// unchanged search behavior, only bounded by the day filter.
	status, body = h.request("GET",
		"/v1/transactions?month=2026-11&day=2026-11-13&q=kopi&limit=2", token, nil)
	if status != 200 {
		t.Fatalf("day paged search: %d %#v", status, body)
	}
	if got := len(body["items"].([]any)); got != 2 {
		t.Fatalf("paged search returned %d rows, want 2", got)
	}
	envelope = body["search"].(map[string]any)
	if envelope["scanned"] != float64(3) || envelope["truncated"] != false {
		t.Fatalf("paged search envelope = %#v, want scanned=3 truncated=false", envelope)
	}
}
