package httpapi

import (
	"context"
	"time"
)

// DeletionWorker completes R-08 workspace deletions on a schedule. It is a separate worker from
// the CR-005 retention sweep and starts only when DELETION_SWEEP_ENABLED=true. A dry run is
// available through `cmd/sweep --dry-run` for operators who do not want the HTTP process to
// perform the sweep itself.
//
// Each tick logs aggregate queue state only: request/owner counts, the oldest request timestamp,
// and how many owners were completed. It never logs an owner id, email, or financial row.
type DeletionWorker struct {
	api      *Server
	interval time.Duration
	stop     chan struct{}
	done     chan struct{}
}

// NewDeletionWorker builds a worker from the loaded configuration.
func NewDeletionWorker(api *Server) *DeletionWorker {
	interval := api.Config.Deletion.SweepInterval
	if interval <= 0 {
		interval = time.Hour
	}
	return &DeletionWorker{api: api, interval: interval, stop: make(chan struct{}),
		done: make(chan struct{})}
}

// Start launches the schedule. The first action is a report-only tick that logs aggregate queue
// state; the first destructive sweep waits one full interval. This gives operators a window to see
// how many pending requests activation would complete and to stop the worker before data is
// destroyed. The default interval is one hour, well inside the seven-day R-08 SLA.
func (w *DeletionWorker) Start() { go w.run() }

// Stop waits for the current sweep to finish; call it before the HTTP server drains.
func (w *DeletionWorker) Stop() {
	close(w.stop)
	<-w.done
}

func (w *DeletionWorker) run() {
	defer close(w.done)
	w.logPending()
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()
	for {
		select {
		case <-w.stop:
			return
		case <-ticker.C:
			w.sweep()
		}
	}
}

// logPending is the preflight tick: it only reads aggregate counts so activation is observable
// before the schedule is allowed to delete anything.
func (w *DeletionWorker) logPending() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	stats, err := w.api.Store.PendingDeletionStats(ctx)
	if err != nil {
		w.api.Log.Warn("deletion_sweep_failed", "stage", "stats", "error", err.Error())
		return
	}
	attrs := []any{
		"pendingRequests", stats.PendingRequests,
		"pendingOwners", stats.PendingOwners,
		"mode", "preflight",
	}
	if stats.OldestRequestedAt != nil {
		attrs = append(attrs, "oldestRequestedAt", stats.OldestRequestedAt.UTC().Format(time.RFC3339))
	}
	w.api.Log.Info("deletion_sweep", attrs...)
}

func (w *DeletionWorker) sweep() {
	// A workspace may own many rows; the sweep is one transaction per owner and must not be cut
	// short by a short HTTP-scale timeout. The process stop path still waits for this tick.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	started := time.Now()

	stats, err := w.api.Store.PendingDeletionStats(ctx)
	if err != nil {
		w.api.Log.Warn("deletion_sweep_failed", "stage", "stats", "error", err.Error())
		return
	}
	completed := 0
	if stats.PendingRequests > 0 {
		completed, err = w.api.Store.SweepDeletions(ctx, w.api.Now())
		if err != nil {
			// completed counts owners already committed before the failing owner rolled back.
			w.api.Log.Warn("deletion_sweep_failed", "stage", "sweep", "completed", completed,
				"error", err.Error())
			return
		}
	}
	attrs := []any{
		"pendingRequests", stats.PendingRequests,
		"pendingOwners", stats.PendingOwners,
		"completed", completed,
		"ms", time.Since(started).Milliseconds(),
	}
	if stats.OldestRequestedAt != nil {
		attrs = append(attrs, "oldestRequestedAt", stats.OldestRequestedAt.UTC().Format(time.RFC3339))
	}
	w.api.Log.Info("deletion_sweep", attrs...)
}
