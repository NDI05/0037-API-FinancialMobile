package httpapi

import (
	"strings"
	"testing"

	"github.com/pam/recap/backend-go/internal/categoryllm"
)

// TestEnqueueAndDrainDoNotResurrectFailedJob pins the retry contract Android status polling must
// follow: the automatic queue never revives a terminal FAILED job, while an explicit manual
// classify call does reset and re-attempt it under the same gates.
func TestEnqueueAndDrainDoNotResurrectFailedJob(t *testing.T) {
	stub := &failingCategory{err: categoryllm.ErrProviderTransient}
	h := newCategoryHarness(t, stub)
	h.register("queue-retry@example.test")
	token, _ := h.login("queue-retry@example.test")
	grantConsent(t, h, token)
	txID := classifyBody(t, h, token, "BAKSO UJI", "QRIS", "8"+strings.Repeat("0", 31))

	_, first := h.request("POST", "/v1/category-jobs", token,
		map[string]any{"transactionIds": []string{txID}})
	jobID := first["jobs"].([]any)[0].(map[string]any)["id"].(string)
	NewCategoryWorker(h.api).tick() // one bounded retry, then terminal FAILED
	_, failed := h.request("GET", "/v1/category-jobs/"+jobID, token, nil)
	if failed["state"] != "FAILED" {
		t.Fatalf("job did not reach FAILED: %v", failed)
	}
	if _, hasError := failed["errorCode"]; !hasError {
		t.Fatalf("FAILED job has no errorCode: %v", failed)
	}
	before := stub.count()

	// Enqueue is ON CONFLICT DO NOTHING: the existing FAILED row is not reset and no new PENDING
	// row is created, so the status panel must not expect the queue to recover it.
	status, queued := h.request("POST", "/v1/category-jobs/enqueue", token,
		map[string]any{"transactionIds": []string{txID}})
	if status != 200 {
		t.Fatalf("enqueue = %d %#v", status, queued)
	}
	if queued["queued"] != float64(0) || queued["pending"] != float64(0) {
		t.Fatalf("enqueue revived a FAILED job: %#v", queued)
	}

	status, drained := h.request("POST", "/v1/category-jobs/drain", token, nil)
	if status != 200 {
		t.Fatalf("drain = %d %#v", status, drained)
	}
	if drained["state"] != "empty" {
		t.Fatalf("drain state = %v, want empty (no PENDING rows)", drained["state"])
	}
	if stub.count() != before {
		t.Fatalf("queue retried a FAILED job: calls %d -> %d", before, stub.count())
	}
	_, stillFailed := h.request("GET", "/v1/category-jobs/"+jobID, token, nil)
	if stillFailed["state"] != "FAILED" {
		t.Fatalf("queue changed terminal state: %v", stillFailed)
	}

	// The documented recovery path is the explicit manual call: it resets FAILED to PENDING and
	// spends one more attempt. The provider is still failing, so the job returns to PENDING for
	// the bounded retry rather than being silently lost.
	status, retried := h.request("POST", "/v1/category-jobs", token,
		map[string]any{"transactionIds": []string{txID}})
	if status != 200 {
		t.Fatalf("manual retry = %d %#v", status, retried)
	}
	job := retried["jobs"].([]any)[0].(map[string]any)
	if job["state"] != "PENDING" {
		t.Fatalf("manual retry state = %v, want PENDING", job["state"])
	}
	if stub.count() != before+1 {
		t.Fatalf("manual retry did not reach provider: %d -> %d", before, stub.count())
	}
}
