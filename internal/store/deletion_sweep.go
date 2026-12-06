package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// DeletionStats is the aggregate, PII-free view of the deletion queue. It is what the scheduled
// worker and `cmd/sweep --dry-run` report before executing a sweep.
type DeletionStats struct {
	PendingRequests   int
	PendingOwners     int
	OldestRequestedAt *time.Time
}

// PendingDeletionStats counts open deletion requests without selecting an owner id. The oldest
// request timestamp is enough to reason about the 7-day SLA from an operator shell.
func (s *Store) PendingDeletionStats(ctx context.Context) (DeletionStats, error) {
	var stats DeletionStats
	var oldest sql.NullString
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*), COUNT(DISTINCT owner_id), MIN(requested_at)
		FROM deletion_requests WHERE state = 'PENDING'`).Scan(&stats.PendingRequests,
		&stats.PendingOwners, &oldest)
	if err != nil {
		return DeletionStats{}, err
	}
	if oldest.Valid {
		when := parseTime(oldest.String)
		stats.OldestRequestedAt = &when
	}
	return stats, nil
}

// SweepDeletions completes pending workspace deletions. Every owner-bound table is cleared in one
// transaction, child rows first; the account row is retained as DELETED for audit, the revoked
// session rows stay as a non-token audit trail, and the deletion request keeps its lifecycle.
// Shared configuration (bank_catalog, bank_import_sources) and the minimum audit set
// (deletion_requests + receipt, consent ledger, aggregate sweep rows) are never touched. A failure
// rolls the whole owner back, so COMPLETED can only mean every delete succeeded.
func (s *Store) SweepDeletions(ctx context.Context, now time.Time) (int, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT DISTINCT owner_id FROM deletion_requests
		WHERE state = 'PENDING' ORDER BY requested_at`)
	if err != nil {
		return 0, err
	}
	var owners []string
	for rows.Next() {
		var owner string
		if err := rows.Scan(&owner); err != nil {
			rows.Close()
			return 0, err
		}
		owners = append(owners, owner)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	completed := 0
	failed := 0
	var firstErr error
	for _, owner := range owners {
		done, err := s.sweepOwner(ctx, owner, now)
		if err != nil {
			// One broken owner must not block the rest of the queue. The failed owner rolled
			// back and stays PENDING for the next run; other owners can still meet the SLA.
			failed++
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if done {
			completed++
		}
	}
	if failed > 0 {
		return completed, fmt.Errorf("%d owner(s) failed: %w", failed, firstErr)
	}
	return completed, nil
}

// deletionTables lists every owner-bound row that must disappear with the workspace. Order is
// child-first: notification links before events/devices, Gmail push events before connections,
// import bank coverage before jobs/banks, attachments before transactions, analyses before
// summaries, and summaries/import_job_banks before user_banks. The two shared bank configuration
// tables are deliberately absent.
var deletionTables = []string{
	"notification_deliveries",
	"notification_event_transactions",
	"notification_events",
	"gmail_push_events",
	"gmail_sync_jobs",
	"gmail_oauth_states",
	"gmail_connections",
	"device_registrations",
	"notification_preferences",
	"import_skipped",
	"import_batches",
	"import_job_banks",
	"import_jobs",
	"attachments",
	"budget_limits",
	"budget_plans",
	"analyses",
	"summaries",
	"transactions",
	"categories",
	"category_jobs",
	"category_cache",
	"category_reservations",
	"category_queue_state",
	"month_revisions",
	"account_keys",
	"http_idempotency",
	"google_identities",
	"user_banks",
	// Legacy session table (migration 002/003) is unused by the Go runtime but still owner-bound.
	"sessions",
}

// sweepOwner deletes one owner atomically. The returned bool is false when another worker already
// completed the request, which makes overlapping cron runs a safe no-op instead of an error.
func (s *Store) sweepOwner(ctx context.Context, ownerID string, now time.Time) (bool, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()

	var role, status string
	if err := tx.QueryRowContext(ctx, `SELECT role, status FROM users WHERE owner_id = ?`,
		ownerID).Scan(&role, &status); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, ErrNotFound
		}
		return false, err
	}

	// A concurrent cron/worker may have completed this request between the outer SELECT and this
	// transaction. Nothing is left to do; committing an empty transaction is safe and idempotent.
	var pending int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM deletion_requests
		WHERE owner_id = ? AND state = 'PENDING'`, ownerID).Scan(&pending); err != nil {
		return false, err
	}
	if pending == 0 {
		return false, tx.Commit()
	}

	// A closing ADMIN must not become the "last active admin" by disappearing.
	var activeAdmins int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM users
		WHERE role = 'ADMIN' AND status = 'ACTIVE'`).Scan(&activeAdmins); err != nil {
		return false, err
	}
	if role == "ADMIN" && status == "ACTIVE" && activeAdmins <= 1 {
		return false, errors.New("last active admin cannot delete the workspace")
	}

	deleted := 0
	for _, table := range deletionTables {
		result, err := tx.ExecContext(ctx, `DELETE FROM `+table+` WHERE owner_id = ?`, ownerID)
		if err != nil {
			return false, err
		}
		affected, _ := result.RowsAffected()
		deleted += int(affected)
	}
	// The usage ledgers are keyed by scope instead of owner_id. The "*" rows are shared aggregate
	// budgets and must stay; only this owner's counters are removed.
	for _, table := range []string{"usage_counters", "category_usage"} {
		result, err := tx.ExecContext(ctx, `DELETE FROM `+table+` WHERE scope = ?`, ownerID)
		if err != nil {
			return false, err
		}
		affected, _ := result.RowsAffected()
		deleted += int(affected)
	}

	// Refresh tokens are bearer material, not audit: remove the hashes. Sessions keep a revoked
	// row so the session-stale path stays deterministic and an audit trail remains.
	if _, err := tx.ExecContext(ctx, `DELETE FROM refresh_tokens WHERE owner_id = ?`,
		ownerID); err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE auth_sessions SET revoked_at = COALESCE(revoked_at, ?),
		revoked_reason = COALESCE(revoked_reason, 'workspace_deleted') WHERE owner_id = ?`,
		nowString(now), ownerID); err != nil {
		return false, err
	}

	// Only the tombstone remains: no display name, no login material beyond the status block and
	// the non-reversible password verifier the existing login path already checked. The revision
	// bump invalidates any stale access token even before its session row is read.
	if _, err := tx.ExecContext(ctx, `UPDATE users SET status = 'DELETED', display_name = NULL,
		updated_at = ?, revision = revision + 1 WHERE owner_id = ? AND status <> 'DELETED'`,
		nowString(now), ownerID); err != nil {
		return false, err
	}

	// COMPLETED is the commit marker for the whole owner. A zero-row transition means the request
	// was completed concurrently (checked above) or the row changed shape; fail closed rather than
	// claiming a deletion that may not have happened.
	result, err := tx.ExecContext(ctx, `UPDATE deletion_requests SET state = 'COMPLETED',
		completed_at = ?, aggregates_deleted = ? WHERE owner_id = ? AND state = 'PENDING'`,
		nowString(now), deleted, ownerID)
	if err != nil {
		return false, err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	if affected == 0 {
		return false, errors.New("deletion request changed during sweep")
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}
