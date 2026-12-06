package httpapi

import (
	"context"
	"testing"
	"time"

	"github.com/pam/recap/backend-go/internal/llm"
)

// TestInternalDeletionSweepIsHiddenWithoutTokenAndRejectsBadToken pins the operational boundary:
// the manual sweep route does not exist unless an operator configured a token, and a configured
// token still requires an exact header match.
func TestInternalDeletionSweepIsHiddenWithoutTokenAndRejectsBadToken(t *testing.T) {
	disabled := newHarness(t)
	if status, _ := disabled.request("POST", "/v1/internal/sweep", "", nil); status != 404 {
		t.Fatalf("sweep without configured token = %d", status)
	}

	h := newHarnessWithConfig(t, &llm.Fake{Scenario: "valid"}, map[string]string{
		"INTERNAL_SWEEP_TOKEN": "deletion-test-token",
	})
	if status, _ := h.request("POST", "/v1/internal/sweep", "", nil); status != 401 {
		t.Fatalf("sweep without header = %d", status)
	}
	status, _ := h.requestWithHeaders("POST", "/v1/internal/sweep", "", nil,
		map[string]string{"x-internal-token": "wrong"})
	if status != 401 {
		t.Fatalf("sweep with wrong header = %d", status)
	}
	status, body := h.requestWithHeaders("POST", "/v1/internal/sweep", "", nil,
		map[string]string{"x-internal-token": "deletion-test-token"})
	if status != 200 || body["completed"].(float64) != 0 {
		t.Fatalf("empty sweep = %d %#v", status, body)
	}
}

// TestDeletionWorkerPreflightOnlyOnStart pins the activation guard: starting the worker logs
// aggregate queue state but does not delete anything until the first interval elapses.
func TestDeletionWorkerPreflightOnlyOnStart(t *testing.T) {
	h := newHarness(t)
	h.register("worker-preflight@example.test")
	token, _ := h.login("worker-preflight@example.test")
	status, deletion := h.request("POST", "/v1/deletion-requests", token, map[string]any{
		"password": testPassword, "confirmation": "DELETE_WORKSPACE",
	})
	if status != 202 {
		t.Fatalf("deletion request = %d %#v", status, deletion)
	}
	worker := NewDeletionWorker(h.api)
	worker.Start()
	worker.Stop()
	var pending int
	if err := h.store.DB.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM
		deletion_requests WHERE state = 'PENDING'`).Scan(&pending); err != nil {
		t.Fatal(err)
	}
	if pending != 1 {
		t.Fatalf("preflight tick deleted %d pending requests before the first interval", 1-pending)
	}
	if worker.interval != time.Hour {
		t.Fatalf("worker interval = %s", worker.interval)
	}
}

func TestDeletionPendingBlocksNewSessionsAndRefresh(t *testing.T) {
	h := newHarness(t)
	const email = "pending-gate@example.test"
	h.register(email)
	token, refresh := h.login(email)
	status, deletion := h.request("POST", "/v1/deletion-requests", token, map[string]any{
		"password": testPassword, "confirmation": "DELETE_WORKSPACE",
	})
	if status != 202 {
		t.Fatalf("deletion request = %d %#v", status, deletion)
	}

	// The 202 promise is that financial data is blocked immediately. The old bearer must already
	// be rejected even before the sweep runs.
	if status, _ := h.request("GET", "/v1/me", token, nil); status != 401 {
		t.Fatalf("old bearer after 202 = %d", status)
	}

	// A fresh password login must not mint a replacement session.
	status, body := h.request("POST", "/v1/sessions", "", map[string]any{
		"email": email, "password": testPassword,
	})
	if status != 403 || body["code"] != "deletion_pending" {
		t.Fatalf("login after 202 = %d %#v", status, body)
	}

	// A refresh token from before the request must not rotate either. The deletion request revokes
	// the family, so the API may answer refresh_reused instead of refresh_invalid; both are 401.
	status, body = h.request("POST", "/v1/sessions/refresh", "", map[string]any{
		"refreshToken": refresh,
	})
	if status != 401 || (body["code"] != "refresh_invalid" && body["code"] != "refresh_reused") {
		t.Fatalf("refresh after 202 = %d %#v", status, body)
	}

	// The receipt is the one status path that intentionally works without a session.
	receipt, _ := deletion["receiptToken"].(string)
	if receipt == "" {
		t.Fatal("202 did not return a receipt token")
	}
	if status, body := h.request("GET", "/v1/deletion-receipts/"+receipt, "", nil); status != 200 ||
		body["state"] != "PENDING" {
		t.Fatalf("receipt after 202 = %d %#v", status, body)
	}
}

// TestDeletionWorkerSweepsOnScheduledTick proves the schedule, not a manual call, completes a
// pending request once the interval elapses.
func TestDeletionWorkerSweepsOnScheduledTick(t *testing.T) {
	h := newHarness(t)
	h.register("worker-tick@example.test")
	token, _ := h.login("worker-tick@example.test")
	status, deletion := h.request("POST", "/v1/deletion-requests", token, map[string]any{
		"password": testPassword, "confirmation": "DELETE_WORKSPACE",
	})
	if status != 202 {
		t.Fatalf("deletion request = %d %#v", status, deletion)
	}
	worker := NewDeletionWorker(h.api)
	worker.interval = 20 * time.Millisecond
	worker.Start()
	defer worker.Stop()
	deadline := time.Now().Add(5 * time.Second)
	for {
		var pending int
		if err := h.store.DB.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM
			deletion_requests WHERE state = 'PENDING'`).Scan(&pending); err != nil {
			t.Fatal(err)
		}
		if pending == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("scheduled tick left %d pending requests", pending)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
