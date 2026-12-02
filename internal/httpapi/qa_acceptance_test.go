package httpapi

import (
	"net/http"
	"testing"

	"github.com/pam/recap/backend-go/internal/store"
)

// QA-01: a new Google identity lands in Daftar, cannot reach finance before saving a bank, and a
// retried completion is idempotent (one bank row, same completion timestamp).
func TestQADaftarGateAndIdempotentCompletion(t *testing.T) {
	h := newGoogleHarness(t)
	nonce := h.nonce(t)
	idToken := h.tokenFor(t, "qa-daftar-sub", nonce, nil)
	status, login := h.googleLogin(t, idToken, nonce)
	if status != http.StatusOK || login["sessionScope"] != "onboarding" {
		t.Fatalf("new google login: %d %#v", status, login)
	}
	onboarding := login["accessToken"].(string)

	status, body := h.request("GET", "/v1/onboarding/status", onboarding, nil)
	if status != http.StatusOK || body["registrationRequired"] != true {
		t.Fatalf("onboarding status: %d %#v", status, body)
	}
	status, body = h.request("POST", "/v1/transactions", onboarding, map[string]any{
		"direction": "DEBIT", "amountMinor": 1000, "currency": "IDR",
		"eventAt": "2026-11-19T04:10:00Z",
	})
	if status != http.StatusForbidden || body["code"] != "onboarding_required" {
		t.Fatalf("finance before bank: %d %#v", status, body)
	}
	status, body = h.request("POST", "/v1/onboarding/complete", onboarding, map[string]any{
		"banks": []map[string]any{}, "gmailChoice": "SKIP",
	})
	if status != http.StatusBadRequest || body["code"] != "onboarding_bank_required" {
		t.Fatalf("complete without bank: %d %#v", status, body)
	}
	status, completed := h.request("POST", "/v1/onboarding/complete", onboarding, map[string]any{
		"banks": []map[string]any{{"catalogId": "bank_mandiri"}}, "gmailChoice": "SKIP",
	})
	if status != http.StatusOK || completed["sessionScope"] != "full" {
		t.Fatalf("complete with bank: %d %#v", status, completed)
	}
	full := completed["accessToken"].(string)
	completedAt := completed["registrationCompletedAt"]
	if len(completed["banks"].([]any)) != 1 {
		t.Fatalf("completed banks: %#v", completed["banks"])
	}
	status, again := h.request("POST", "/v1/onboarding/complete", full, map[string]any{
		"banks": []map[string]any{{"catalogId": "bank_mandiri"}}, "gmailChoice": "SKIP",
	})
	if status != http.StatusOK || again["registrationCompletedAt"] != completedAt ||
		len(again["banks"].([]any)) != 1 {
		t.Fatalf("idempotent retry: %d %#v", status, again)
	}
	owner := store.OwnerIDForEmail("qa-daftar-sub@example.test")
	var bankRows int
	if err := h.store.DB.QueryRow(`SELECT COUNT(*) FROM user_banks WHERE owner_id = ?`, owner).
		Scan(&bankRows); err != nil || bankRows != 1 {
		t.Fatalf("bank rows = %d err=%v, want 1", bankRows, err)
	}

	// A registered Google identity logs straight back into Beranda with the saved bank.
	if status, _ := h.request("DELETE", "/v1/sessions", full, nil); status != http.StatusNoContent {
		t.Fatal("logout")
	}
	nonce = h.nonce(t)
	idToken = h.tokenFor(t, "qa-daftar-sub", nonce, nil)
	status, login = h.googleLogin(t, idToken, nonce)
	if status != http.StatusOK || login["sessionScope"] != "full" {
		t.Fatalf("returning google login: %d %#v", status, login)
	}
	status, me := h.request("GET", "/v1/me", login["accessToken"].(string), nil)
	if status != http.StatusOK || me["bankCount"].(float64) != 1 ||
		me["sessionScope"] != "full" {
		t.Fatalf("me after returning login: %d %#v", status, me)
	}
}

// QA-02: bank ownership is owner-scoped on both read and write paths.
func TestQABankOwnershipIsolation(t *testing.T) {
	h := newHarness(t)
	h.register("qa-bank-a@example.test")
	h.register("qa-bank-b@example.test")
	a, _ := h.login("qa-bank-a@example.test")
	b, _ := h.login("qa-bank-b@example.test")
	bankA := h.addBank(a, "bank_mandiri")
	bankB := h.addBank(b, "bank_bca")
	if status, _ := h.request("PATCH", "/v1/me/banks/"+bankA, b, map[string]any{
		"customName": "milik orang lain",
	}); status != http.StatusNotFound {
		t.Fatalf("foreign bank patch = %d, want 404", status)
	}
	status, body := h.request("POST", "/v1/transactions", b, map[string]any{
		"direction": "DEBIT", "amountMinor": 1000, "currency": "IDR",
		"eventAt": "2026-11-19T04:10:00Z", "bankId": bankA,
	})
	if status != http.StatusBadRequest || body["code"] != "invalid_bank_selection" {
		t.Fatalf("foreign bank transaction: %d %#v", status, body)
	}
	if status, _ := h.request("GET", "/v1/summaries/2026-11?bankId="+bankA, b, nil); status != http.StatusBadRequest {
		t.Fatalf("foreign bank summary = %d, want 400", status)
	}
	status, body = h.request("GET", "/v1/me/banks", b, nil)
	if status != http.StatusOK || len(body["items"].([]any)) != 1 ||
		body["items"].([]any)[0].(map[string]any)["bankId"] != bankB {
		t.Fatalf("owner b bank list: %d %#v", status, body)
	}
}

// QA-03: a deletion request blocks financial writes immediately and its receipt is public.
func TestQADeletionBlocksFinanceAndReceipt(t *testing.T) {
	h := newHarness(t)
	h.register("qa-delete@example.test")
	token, _ := h.login("qa-delete@example.test")
	status, deletion := h.request("POST", "/v1/deletion-requests", token, map[string]any{
		"confirmation": "DELETE_WORKSPACE", "password": testPassword,
	})
	if status != http.StatusAccepted {
		t.Fatalf("deletion: %d %#v", status, deletion)
	}
	status, body := h.request("POST", "/v1/transactions", token, map[string]any{
		"direction": "DEBIT", "amountMinor": 1000, "currency": "IDR",
		"eventAt": "2026-11-19T04:10:00Z", "bankId": "",
	})
	if status != http.StatusConflict && status != http.StatusUnauthorized {
		t.Fatalf("write during deletion: %d %#v", status, body)
	}
	if status == http.StatusConflict && body["code"] != "deletion_in_progress" {
		t.Fatalf("write during deletion: %d %#v", status, body)
	}
	if status == http.StatusUnauthorized && body["code"] != "session_stale" {
		t.Fatalf("write during deletion: %d %#v", status, body)
	}
	receipt := deletion["receiptToken"].(string)
	status, record := h.request("GET", "/v1/deletion-receipts/"+receipt, "", nil)
	if status != http.StatusOK || record["state"] == "" {
		t.Fatalf("public receipt: %d %#v", status, record)
	}
}

// QA-04 (FR-53): failed Google token validation is throttled by documented client class, and the
// response body never distinguishes registered from unknown identities.
func TestQAFR53GoogleLoginRateLimit(t *testing.T) {
	h := newGoogleHarness(t)
	for attempt := 0; attempt < store.LoginMaxFailures; attempt++ {
		nonce := h.nonce(t)
		status, body := h.googleLogin(t, "not-a-google-token", nonce)
		if status != http.StatusUnauthorized || body["code"] != "google_invalid_token" {
			t.Fatalf("failure %d: %d %#v", attempt, status, body)
		}
	}
	nonce := h.nonce(t)
	status, body := h.googleLogin(t, "not-a-google-token", nonce)
	if status != http.StatusTooManyRequests || body["code"] != "rate_limited" {
		t.Fatalf("throttled attempt: %d %#v", status, body)
	}

	// The valid-token path is also blocked until the window expires, so an attacker cannot use a
	// guessed/non-owned nonce to probe whether the owner exists.
	nonce = h.nonce(t)
	status, body = h.googleLogin(t, h.tokenFor(t, "qa-rate-limit-sub", nonce, nil), nonce)
	if status != http.StatusTooManyRequests {
		t.Fatalf("valid token during window: %d %#v", status, body)
	}
}

// QA-05 (FR-53): a successful login does not reset the class throttle, so one valid Google
// account cannot be used to keep probing invalid tokens in the same window.
func TestQAFR53GoogleLoginSuccessDoesNotResetThrottle(t *testing.T) {
	h := newGoogleHarness(t)
	for attempt := 0; attempt < 2; attempt++ {
		nonce := h.nonce(t)
		if status, _ := h.googleLogin(t, "not-a-google-token", nonce); status != http.StatusUnauthorized {
			t.Fatalf("prime failure %d = %d", attempt, status)
		}
	}
	nonce := h.nonce(t)
	status, body := h.googleLogin(t, h.tokenFor(t, "qa-throttle-sub", nonce, nil), nonce)
	if status != http.StatusOK {
		t.Fatalf("valid login after failures: %d %#v", status, body)
	}
	// Three failures reach the limit; the next request is throttled even with a valid token.
	for attempt := 0; attempt < 3; attempt++ {
		nonce = h.nonce(t)
		if status, _ := h.googleLogin(t, "not-a-google-token", nonce); status != http.StatusUnauthorized {
			t.Fatalf("post-success failure %d = %d, want 401", attempt, status)
		}
	}
	nonce = h.nonce(t)
	status, body = h.googleLogin(t, h.tokenFor(t, "qa-throttle-sub", nonce, nil), nonce)
	if status != http.StatusTooManyRequests || body["code"] != "rate_limited" {
		t.Fatalf("valid token after limit: %d %#v", status, body)
	}
}
