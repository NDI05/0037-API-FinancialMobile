package httpapi

import (
	"context"
	"net/http"
	"strconv"
	"testing"

	"github.com/pam/recap/backend-go/internal/store"
)

func (h *harness) addBank(token, catalogID string) string {
	h.t.Helper()
	status, body := h.request("POST", "/v1/me/banks", token, map[string]any{"catalogId": catalogID})
	if status != http.StatusCreated && status != http.StatusOK {
		h.t.Fatalf("add bank %s: %d %#v", catalogID, status, body)
	}
	return body["bankId"].(string)
}

func TestTransactionBankDimensionAndPerBankSummary(t *testing.T) {
	h := newHarness(t)
	h.register("bank-domain@example.test")
	token, _ := h.login("bank-domain@example.test")
	mandiri := h.addBank(token, "bank_mandiri")
	bca := h.addBank(token, "bank_bca")
	food := h.category(token, "food")

	create := func(bankID, amount, eventAt, method, description string) map[string]any {
		t.Helper()
		status, body := h.request("POST", "/v1/transactions", token, map[string]any{
			"direction": "DEBIT", "amountMinor": mustInt64(t, amount), "currency": "IDR",
			"eventAt": eventAt, "categoryId": food, "bankId": bankID,
			"methodCode": method, "description": description,
		})
		if status != http.StatusCreated {
			t.Fatalf("create tx %s: %d %#v", description, status, body)
		}
		return body
	}

	mandiriTx := create(mandiri, "100000", "2026-11-10T04:00:00Z", "QRIS", "mandiri qris")
	bcaTx := create(bca, "50000", "2026-11-11T05:00:00Z", "TRANSFER", "bca transfer")
	create(mandiri, "25000", "2026-10-09T04:00:00Z", "BI_FAST", "previous month")

	if mandiriTx["bankId"] != mandiri || mandiriTx["methodCode"] != "QRIS" {
		t.Fatalf("created tx bank fields = %#v", mandiriTx)
	}

	status, listed := h.request("GET", "/v1/transactions?month=2026-11&bankId="+mandiri, token, nil)
	if status != http.StatusOK || len(listed["items"].([]any)) != 1 {
		t.Fatalf("bank filter list: %d %#v", status, listed)
	}
	if got := listed["items"].([]any)[0].(map[string]any)["bankId"]; got != mandiri {
		t.Fatalf("filtered bankId = %v, want %s", got, mandiri)
	}

	status, all := h.request("GET", "/v1/summaries/2026-11", token, nil)
	if status != http.StatusOK || all["grossOutflowMinor"].(float64) != 150000 ||
		all["transactionCount"].(float64) != 2 {
		t.Fatalf("all-bank summary: %d %#v", status, all)
	}
	status, onlyMandiri := h.request("GET", "/v1/summaries/2026-11?bankId="+mandiri, token, nil)
	if status != http.StatusOK || onlyMandiri["grossOutflowMinor"].(float64) != 100000 ||
		onlyMandiri["transactionCount"].(float64) != 1 || onlyMandiri["bankId"] != mandiri {
		t.Fatalf("mandiri summary: %d %#v", status, onlyMandiri)
	}
	previous, ok := onlyMandiri["previousMonth"].(map[string]any)
	if !ok || previous["monthId"] != "2026-10" ||
		previous["classifiedExpenseMinor"].(float64) != 25000 {
		t.Fatalf("previous month comparison: %#v", onlyMandiri["previousMonth"])
	}
	status, onlyBCA := h.request("GET", "/v1/summaries/2026-11?bankId="+bca, token, nil)
	if status != http.StatusOK || onlyBCA["grossOutflowMinor"].(float64) != 50000 {
		t.Fatalf("bca summary: %d %#v", status, onlyBCA)
	}

	// Stored client summaries are separate per bank and do not leak into the all-bank row.
	status, stored := h.request("PUT", "/v1/summaries/2026-11?bankId="+mandiri, token, map[string]any{
		"inputRevision": 1, "payload": map[string]any{"monthId": "2026-11", "coverage": "COMPLETE"},
	})
	if status != http.StatusOK || stored["bankId"] != mandiri {
		t.Fatalf("put bank summary: %d %#v", status, stored)
	}
	status, fetched := h.request("GET", "/v1/summaries/2026-11?bankId="+mandiri, token, nil)
	if status != http.StatusOK || fetched["payload"] == nil {
		t.Fatalf("stored bank summary missing: %d %#v", status, fetched)
	}
	status, bcaFetched := h.request("GET", "/v1/summaries/2026-11?bankId="+bca, token, nil)
	if status != http.StatusOK || bcaFetched["payload"] != nil {
		t.Fatalf("bank summary leaked across banks: %d %#v", status, bcaFetched)
	}

	// A manual row must carry an owned, active bank.
	status, missing := h.request("POST", "/v1/transactions", token, map[string]any{
		"direction": "DEBIT", "amountMinor": 1000, "currency": "IDR",
		"eventAt": "2026-11-12T04:00:00Z", "bankId": "",
	})
	if status != http.StatusBadRequest || missing["code"] != "bank_required" {
		t.Fatalf("missing bank: %d %#v", status, missing)
	}
	h.register("bank-domain-other@example.test")
	other, _ := h.login("bank-domain-other@example.test")
	status, foreign := h.request("POST", "/v1/transactions", other, map[string]any{
		"direction": "DEBIT", "amountMinor": 1000, "currency": "IDR",
		"eventAt": "2026-11-12T04:00:00Z", "bankId": mandiri,
	})
	if status != http.StatusBadRequest || foreign["code"] != "invalid_bank_selection" {
		t.Fatalf("foreign bank: %d %#v", status, foreign)
	}
	if status, _ := h.request("GET", "/v1/summaries/2026-11?bankId="+mandiri, other, nil); status != http.StatusBadRequest {
		t.Fatalf("foreign summary read = %d, want 400", status)
	}

	// Archived banks stay resolvable for history but cannot receive new rows.
	status, archived := h.request("PATCH", "/v1/me/banks/"+bca, token, map[string]any{"archived": true})
	if status != http.StatusOK || archived["archivedAt"] == nil {
		t.Fatalf("archive bca: %d %#v", status, archived)
	}
	status, rejected := h.request("POST", "/v1/transactions", token, map[string]any{
		"direction": "DEBIT", "amountMinor": 1000, "currency": "IDR",
		"eventAt": "2026-11-12T04:00:00Z", "bankId": bca,
	})
	if status != http.StatusBadRequest || rejected["code"] != "invalid_bank_selection" {
		t.Fatalf("archived bank write: %d %#v", status, rejected)
	}
	status, historical := h.request("GET", "/v1/summaries/2026-11?bankId="+bca, token, nil)
	if status != http.StatusOK || historical["transactionCount"].(float64) != 1 {
		t.Fatalf("archived bank history: %d %#v", status, historical)
	}
	if bcaTx["bankId"] != bca {
		t.Fatalf("bca tx bankId = %v", bcaTx["bankId"])
	}
}

func TestAnalysisBankDimensionIsCachedSeparately(t *testing.T) {
	provider := &captureProvider{}
	h := newHarnessWithProvider(t, provider)
	h.register("bank-analysis@example.test")
	token, _ := h.login("bank-analysis@example.test")
	mandiri := h.addBank(token, "bank_mandiri")
	bca := h.addBank(token, "bank_bca")
	food := h.category(token, "food")
	for i, bankID := range []string{mandiri, bca} {
		if status, body := h.request("POST", "/v1/transactions", token, map[string]any{
			"direction": "DEBIT", "amountMinor": 1000 + i, "currency": "IDR",
			"eventAt": "2026-11-19T04:10:00Z", "categoryId": food, "bankId": bankID,
		}); status != http.StatusCreated {
			t.Fatalf("seed %s: %d %#v", bankID, status, body)
		}
	}
	if status, _ := h.request("POST", "/v1/consents", token, map[string]any{
		"purpose": "AI_PROCESSING", "decision": "GRANTED", "noticeVersion": "v0.3",
	}); status != http.StatusCreated {
		t.Fatal("AI consent")
	}
	payload := sampleAnalysisPayload("2026-11")
	for _, bankID := range []string{mandiri, bca} {
		status, body := h.requestWithHeaders("POST", "/v1/analyses", token, map[string]any{
			"monthId": "2026-11", "bankId": bankID, "inputRevision": 2, "payload": payload,
		}, map[string]string{"Idempotency-Key": "bank-analysis-" + bankID})
		if status != http.StatusOK || body["bankId"] != bankID {
			t.Fatalf("analysis %s: %d %#v", bankID, status, body)
		}
	}
	if provider.calls != 2 {
		t.Fatalf("provider calls = %d, want 2 (one per bank)", provider.calls)
	}
	for _, bankID := range []string{mandiri, bca} {
		status, body := h.request("GET", "/v1/analyses/2026-11?bankId="+bankID, token, nil)
		if status != http.StatusOK || body["bankId"] != bankID {
			t.Fatalf("latest analysis %s: %d %#v", bankID, status, body)
		}
	}
	if status, _ := h.request("GET", "/v1/analyses/2026-11", token, nil); status != http.StatusNotFound {
		t.Fatalf("all-bank analysis = %d, want 404 because no legacy all-bank row exists", status)
	}
}

func mustInt64(t *testing.T, raw string) int64 {
	t.Helper()
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func TestNotificationPreferencesDevicesAndDeltaEvents(t *testing.T) {
	h := newHarness(t)
	h.register("notify@example.test")
	token, _ := h.login("notify@example.test")
	owner := store.OwnerIDForEmail("notify@example.test")
	bankID := h.addBank(token, "bank_mandiri")
	food := h.category(token, "food")
	newTx := func(amount int64) string {
		t.Helper()
		status, body := h.request("POST", "/v1/transactions", token, map[string]any{
			"direction": "DEBIT", "amountMinor": amount, "currency": "IDR",
			"eventAt": "2026-11-19T04:10:00Z", "categoryId": food, "bankId": bankID,
		})
		if status != http.StatusCreated {
			t.Fatalf("seed tx: %d %#v", status, body)
		}
		return body["id"].(string)
	}

	status, prefs := h.request("GET", "/v1/me/notification-preferences", token, nil)
	if status != http.StatusOK || prefs["enabled"] != false {
		t.Fatalf("default preferences: %d %#v", status, prefs)
	}
	status, device := h.request("POST", "/v1/me/devices", token, map[string]any{
		"installId": "install-1", "platform": "ANDROID", "pushToken": "synthetic-token",
	})
	if status != http.StatusCreated || device["hasPushToken"] != true || device["deviceId"] == "" {
		t.Fatalf("register device: %d %#v", status, device)
	}
	deviceID := device["deviceId"].(string)
	status, sameDevice := h.request("POST", "/v1/me/devices", token, map[string]any{
		"installId": "install-1", "platform": "ANDROID", "pushToken": "synthetic-token-2",
	})
	if status != http.StatusCreated || sameDevice["deviceId"] != deviceID {
		t.Fatalf("idempotent device: %d %#v", status, sameDevice)
	}
	if status, body := h.request("PUT", "/v1/me/notification-preferences", token, map[string]any{
		"enabled": true,
	}); status != http.StatusBadRequest {
		t.Fatalf("enable without notice: %d %#v", status, body)
	}
	if status, body := h.request("PUT", "/v1/me/notification-preferences", token, map[string]any{
		"enabled": true, "noticeVersion": "notice-v1",
	}); status != http.StatusOK || body["enabled"] != true {
		t.Fatalf("enable preferences: %d %#v", status, body)
	}

	// A committed delta batch creates exactly one event and one delivery.
	tx1 := newTx(1000)
	if err := h.store.NotifyImported(context.Background(), owner, []string{tx1}); err != nil {
		t.Fatal(err)
	}
	countRows := func(query string, args ...any) int {
		t.Helper()
		var count int
		if err := h.store.DB.QueryRow(query, args...).Scan(&count); err != nil {
			t.Fatal(err)
		}
		return count
	}
	if got := countRows(`SELECT COUNT(*) FROM notification_events WHERE owner_id = ?`, owner); got != 1 {
		t.Fatalf("events = %d, want 1", got)
	}
	if got := countRows(`SELECT COUNT(*) FROM notification_deliveries WHERE owner_id = ?`, owner); got != 1 {
		t.Fatalf("deliveries = %d, want 1", got)
	}
	if got := countRows(`SELECT COUNT(*) FROM notification_event_transactions WHERE owner_id = ? AND tx_id = ?`, owner, tx1); got != 1 {
		t.Fatalf("event transaction link = %d, want 1", got)
	}
	// A retried notification must not duplicate the event or delivery.
	if err := h.store.NotifyImported(context.Background(), owner, []string{tx1, tx1}); err != nil {
		t.Fatal(err)
	}
	if got := countRows(`SELECT COUNT(*) FROM notification_events WHERE owner_id = ?`, owner); got != 1 {
		t.Fatalf("retry events = %d, want 1", got)
	}
	tx2 := newTx(2000)
	if err := h.store.NotifyImported(context.Background(), owner, []string{tx2}); err != nil {
		t.Fatal(err)
	}
	if got := countRows(`SELECT COUNT(*) FROM notification_events WHERE owner_id = ?`, owner); got != 2 {
		t.Fatalf("second delta events = %d, want 2", got)
	}
	// Delta ownership fails closed, so a forged id cannot create an event while the owner opted in.
	if err := h.store.NotifyImported(context.Background(), owner, []string{"tx_missing"}); err == nil {
		t.Fatalf("forged transaction id accepted for owner %s", owner)
	}
	// Opting out stops event creation for later deltas; existing events stay.
	if status, _ := h.request("PUT", "/v1/me/notification-preferences", token, map[string]any{
		"enabled": false, "noticeVersion": "notice-v1",
	}); status != http.StatusOK {
		t.Fatal("disable preferences")
	}
	tx3 := newTx(3000)
	if err := h.store.NotifyImported(context.Background(), owner, []string{tx3}); err != nil {
		t.Fatal(err)
	}
	if got := countRows(`SELECT COUNT(*) FROM notification_events WHERE owner_id = ?`, owner); got != 2 {
		t.Fatalf("opted-out events = %d, want 2", got)
	}

	if status, _ := h.request("DELETE", "/v1/me/devices/"+deviceID, token, nil); status != http.StatusNoContent {
		t.Fatalf("revoke device = %d", status)
	}
	status, devices := h.request("GET", "/v1/me/devices", token, nil)
	if status != http.StatusOK || len(devices["items"].([]any)) != 1 {
		t.Fatalf("device list: %d %#v", status, devices)
	}
	if devices["items"].([]any)[0].(map[string]any)["revokedAt"] == nil {
		t.Fatalf("revoked device missing revokedAt: %#v", devices)
	}
}

func TestDeletionReauthRequiresLinkedGoogleIdentity(t *testing.T) {
	h := newGoogleHarness(t)
	h.register("delete-google@example.test")
	access, _ := h.login("delete-google@example.test")
	nonce := h.nonce(t)
	idToken := h.tokenFor(t, "delete-google-sub", nonce, nil)
	if status, body := h.link(t, access, idToken, nonce); status != http.StatusOK {
		t.Fatalf("link google: %d %#v", status, body)
	}

	status, body := h.request("POST", "/v1/deletion-requests", access, map[string]any{
		"confirmation": "DELETE_WORKSPACE", "password": testPassword,
	})
	if status != http.StatusBadRequest || body["code"] != "reauth_required" {
		t.Fatalf("password-only deletion for linked account: %d %#v", status, body)
	}
	wrongNonce := h.nonce(t)
	wrongToken := h.tokenFor(t, "delete-google-other", wrongNonce, nil)
	status, body = h.request("POST", "/v1/deletion-requests", access, map[string]any{
		"confirmation": "DELETE_WORKSPACE", "googleIdToken": wrongToken, "googleNonce": wrongNonce,
	})
	if status != http.StatusForbidden || body["code"] != "reauth_failed" {
		t.Fatalf("wrong google identity: %d %#v", status, body)
	}
	rightNonce := h.nonce(t)
	rightToken := h.tokenFor(t, "delete-google-sub", rightNonce, nil)
	status, body = h.request("POST", "/v1/deletion-requests", access, map[string]any{
		"confirmation": "DELETE_WORKSPACE", "googleIdToken": rightToken, "googleNonce": rightNonce,
	})
	if status != http.StatusAccepted || body["receiptToken"] == nil {
		t.Fatalf("matching google identity: %d %#v", status, body)
	}
}
