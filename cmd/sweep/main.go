// Command sweep completes pending Finance Mobile workspace deletions from an operator shell.
//
// It is the cron/systemd-timer counterpart of the in-process deletion worker. Both use the same
// atomic, idempotent store path; running either is safe when the other is also enabled because a
// completed owner is a no-op. Exactly one of --once or --dry-run is required so an accidental
// invocation can never sweep silently.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/pam/recap/backend-go/internal/config"
	"github.com/pam/recap/backend-go/internal/store"
)

func main() {
	if err := runSweep(os.Args[1:], nil, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// sweepReport is aggregate-only. It never contains an owner id, email, receipt token or financial
// value, so it is safe to keep in cron mail or a scheduler log.
type sweepReport struct {
	Mode                       string  `json:"mode"`
	PendingRequests            int     `json:"pendingRequests"`
	PendingOwners              int     `json:"pendingOwners"`
	OldestRequestedAt          *string `json:"oldestRequestedAt,omitempty"`
	Completed                  *int    `json:"completed,omitempty"`
	RemainingRequests          int     `json:"remainingRequests"`
	RemainingOwners            int     `json:"remainingOwners"`
	RemainingOldestRequestedAt *string `json:"remainingOldestRequestedAt,omitempty"`
}

func runSweep(args []string, env map[string]string, out io.Writer) error {
	flags := flag.NewFlagSet("sweep", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	once := flags.Bool("once", false, "complete every pending workspace deletion")
	dryRun := flags.Bool("dry-run", false, "report the pending deletion queue without deleting")
	if err := flags.Parse(args); err != nil {
		return fmt.Errorf("%w (usage: sweep --once|--dry-run)", err)
	}
	if flags.NArg() > 0 {
		return fmt.Errorf("unexpected arguments: %v (usage: sweep --once|--dry-run)", flags.Args())
	}
	if *once == *dryRun {
		return fmt.Errorf("exactly one of --once or --dry-run is required")
	}

	cfg, err := config.Load(env)
	if err != nil {
		return fmt.Errorf("configuration: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	db, err := store.OpenExisting(ctx, cfg.Database)
	if err != nil {
		return fmt.Errorf("database: %w", err)
	}
	data := store.New(db, cfg.DataKey, cfg.KeyVersion)
	defer data.Close()

	stats, err := data.PendingDeletionStats(ctx)
	if err != nil {
		return fmt.Errorf("deletion stats: %w", err)
	}
	report := sweepReport{
		Mode:              "dry-run",
		PendingRequests:   stats.PendingRequests,
		PendingOwners:     stats.PendingOwners,
		OldestRequestedAt: formatTime(stats.OldestRequestedAt),
		RemainingRequests: stats.PendingRequests,
		RemainingOwners:   stats.PendingOwners,
	}
	if !*dryRun {
		report.Mode = "once"
		completed, sweepErr := data.SweepDeletions(ctx, time.Now())
		report.Completed = &completed
		if sweepErr != nil {
			return fmt.Errorf("deletion sweep completed %d owner(s), but the queue still has failures: %w",
				completed, sweepErr)
		}
		remaining, statsErr := data.PendingDeletionStats(ctx)
		if statsErr != nil {
			return fmt.Errorf("remaining deletion stats: %w", statsErr)
		}
		report.RemainingRequests = remaining.PendingRequests
		report.RemainingOwners = remaining.PendingOwners
		report.RemainingOldestRequestedAt = formatTime(remaining.OldestRequestedAt)
	}

	encoded, err := json.Marshal(report)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, string(encoded))
	return err
}

func formatTime(value *time.Time) *string {
	if value == nil {
		return nil
	}
	formatted := value.UTC().Format(time.RFC3339)
	return &formatted
}
