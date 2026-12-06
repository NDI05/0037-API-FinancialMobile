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

// TestDeletionWorkerRunsOnStartAndStop completes a pending request through the same lifecycle
// main uses: Start performs one immediate tick and Stop waits for it to finish.
func TestDeletionWorkerRunsOnStartAndStop(t *testing.T) {
	h := newHarness(t)
	h.register("worker-deletion@example.test")
	token, _ := h.login("worker-deletion@example.test")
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
	if pending != 0 {
		t.Fatalf("worker left %d pending requests", pending)
	}
	// The interval default is a full hour; the immediate tick must not wait for it.
	if worker.interval != time.Hour {
		t.Fatalf("worker interval = %s", worker.interval)
	}
}
