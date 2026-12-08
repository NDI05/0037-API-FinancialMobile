package store

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"time"
)

var (
	// ErrDeletionNotPending is returned when a request exists but is not in PENDING state. A
	// COMPLETED request cannot be cancelled: the data is already gone and rewriting the lifecycle
	// would break the receipt/audit guarantee. A concurrent cancel that wins the compare-and-set
	// is reported as already cancelled instead.
	ErrDeletionNotPending = errors.New("deletion request is not pending")
	// ErrMultiplePendingDeletions refuses a targeted cancel when the owner still has another open
	// request. Cancelling one of two rows would not unblock Gmail and would hide the ambiguity.
	ErrMultiplePendingDeletions = errors.New("owner has more than one pending deletion request")
	// ErrCancelReasonInvalid keeps the audit reason a machine-readable code instead of free text,
	// so an operator cannot accidentally paste an email, token or other PII into admin_audit.
	ErrCancelReasonInvalid = errors.New("cancel reason must be a 3..64 character lowercase code")
	// ErrCancelActorInvalid means the actor is missing, not active, or not the owner/an admin.
	ErrCancelActorInvalid = errors.New("cancel actor must be an active owner or admin")
)

// cancelReasonPattern is intentionally narrower than FreeText: lowercase slug only. Examples:
// owner-requested, uat-recovery, request-created-in-error.
var cancelReasonPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{2,63}$`)

// CancelDeletionInput identifies exactly one request and one owner. There is no bulk variant and
// no wildcard: the store query is scoped by request id AND owner id.
type CancelDeletionInput struct {
	OwnerID   string
	RequestID string
	ActorID   string
	Reason    string
	Now       time.Time
}

// DeletionCancellation is the PII-free result of a cancel attempt. State is the state after the
// operation (or the current state for a dry run). WouldCancel is true only for a dry run against
// a PENDING request.
type DeletionCancellation struct {
	State            string
	PreviousState    string
	CancelledAt      *time.Time
	AlreadyCancelled bool
	WouldCancel      bool
	Changed          bool
	AuditRowsAdded   int
}

// CancelDeletion withdraws one PENDING workspace deletion request. It is a compare-and-set:
// only (id, owner_id, state='PENDING') may become CANCELLED. The row's receipt hash and aggregate
// counter are preserved; completed_at stays NULL. An admin_audit row is written in the same
// transaction, so a cancelled request always has an actor and a reason. Nothing outside
// deletion_requests and admin_audit is touched.
//
// apply=false runs the same validations and CAS shape but rolls back, so an operator dry run cannot
// change data. A second apply for an already CANCELLED request reports AlreadyCancelled and writes
// no second audit row.
func (s *Store) CancelDeletion(ctx context.Context, input CancelDeletionInput,
	apply bool) (DeletionCancellation, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return DeletionCancellation{}, err
	}
	defer func() { _ = tx.Rollback() }()

	var state string
	var cancelledAt sql.NullString
	if err := tx.QueryRowContext(ctx, `SELECT state, cancelled_at
		FROM deletion_requests WHERE id = ? AND owner_id = ?`,
		input.RequestID, input.OwnerID).Scan(&state, &cancelledAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return DeletionCancellation{}, ErrNotFound
		}
		return DeletionCancellation{}, err
	}
	result := DeletionCancellation{State: state, PreviousState: state}
	if cancelledAt.Valid {
		when := parseTime(cancelledAt.String)
		result.CancelledAt = &when
	}
	if state == "CANCELLED" {
		result.AlreadyCancelled = true
		return result, nil
	}
	if state != "PENDING" {
		return DeletionCancellation{}, ErrDeletionNotPending
	}
	if !cancelReasonPattern.MatchString(input.Reason) {
		return DeletionCancellation{}, ErrCancelReasonInvalid
	}

	var ownerStatus string
	if err := tx.QueryRowContext(ctx, `SELECT status FROM users WHERE owner_id = ?`,
		input.OwnerID).Scan(&ownerStatus); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return DeletionCancellation{}, ErrNotFound
		}
		return DeletionCancellation{}, err
	}
	if ownerStatus == "DELETED" {
		// A tombstone must not be resurrected by cancelling a stale request.
		return DeletionCancellation{}, ErrAccountInactive
	}

	var actorRole, actorStatus string
	if err := tx.QueryRowContext(ctx, `SELECT role, status FROM users WHERE owner_id = ?`,
		input.ActorID).Scan(&actorRole, &actorStatus); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return DeletionCancellation{}, ErrCancelActorInvalid
		}
		return DeletionCancellation{}, err
	}
	if actorStatus != "ACTIVE" || (input.ActorID != input.OwnerID && actorRole != "ADMIN") {
		return DeletionCancellation{}, ErrCancelActorInvalid
	}

	// The preflight invariant is one open request per owner. Refuse rather than leave a second
	// PENDING row keeping the Gmail guard closed after this command reports success.
	var otherPending int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM deletion_requests
		WHERE owner_id = ? AND state = 'PENDING' AND id <> ?`,
		input.OwnerID, input.RequestID).Scan(&otherPending); err != nil {
		return DeletionCancellation{}, err
	}
	if otherPending > 0 {
		return DeletionCancellation{}, ErrMultiplePendingDeletions
	}

	if !apply {
		result.WouldCancel = true
		return result, nil
	}

	now := input.Now.UTC()
	update, err := tx.ExecContext(ctx, `UPDATE deletion_requests
		SET state = 'CANCELLED', cancelled_at = ?, cancel_reason = ?, cancelled_by = ?,
		    completed_at = NULL
		WHERE id = ? AND owner_id = ? AND state = 'PENDING'`,
		nowString(now), input.Reason, input.ActorID, input.RequestID, input.OwnerID)
	if err != nil {
		return DeletionCancellation{}, err
	}
	affected, err := update.RowsAffected()
	if err != nil {
		return DeletionCancellation{}, err
	}
	if affected != 1 {
		// A concurrent writer changed the row after our SELECT. If it was another cancel, this is
		// an idempotent success; any other state is a refusal.
		var current string
		var currentCancelled sql.NullString
		if err := tx.QueryRowContext(ctx, `SELECT state, cancelled_at FROM deletion_requests
			WHERE id = ? AND owner_id = ?`, input.RequestID, input.OwnerID).Scan(&current,
			&currentCancelled); err != nil {
			return DeletionCancellation{}, err
		}
		if current == "CANCELLED" {
			result.State = current
			result.AlreadyCancelled = true
			if currentCancelled.Valid {
				when := parseTime(currentCancelled.String)
				result.CancelledAt = &when
			}
			return result, nil
		}
		return DeletionCancellation{}, ErrDeletionNotPending
	}
	if err := insertAuditTx(ctx, tx, input.ActorID, input.OwnerID, "deletion.request.cancel",
		map[string]any{
			"requestId":   input.RequestID,
			"reason":      input.Reason,
			"fromState":   "PENDING",
			"toState":     "CANCELLED",
			"cancelledAt": nowString(now),
		}, now); err != nil {
		return DeletionCancellation{}, err
	}
	if err := tx.Commit(); err != nil {
		return DeletionCancellation{}, err
	}
	result.State = "CANCELLED"
	result.CancelledAt = &now
	result.Changed = true
	result.AuditRowsAdded = 1
	return result, nil
}
