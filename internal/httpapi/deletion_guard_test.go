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
