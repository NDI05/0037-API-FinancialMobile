package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// OnboardingStatus is the client-facing state used by GET /v1/onboarding/status and login.
type OnboardingStatus struct {
	RegistrationRequired bool
	CompletedAt          *time.Time
	Banks                []UserBank
}

// OnboardingResult is the committed state returned by CompleteOnboarding.
type OnboardingResult struct {
	Banks       []UserBank
	CompletedAt time.Time
}

func registrationCompletedTx(ctx context.Context, tx *sql.Tx, ownerID string) (bool, *time.Time, error) {
	var raw sql.NullString
	err := tx.QueryRowContext(ctx, `SELECT registration_completed_at FROM users
		WHERE owner_id = ?`, ownerID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil, ErrNotFound
	}
	if err != nil {
		return false, nil, err
	}
	if !raw.Valid {
		return false, nil, nil
	}
	t := parseTime(raw.String)
	return true, &t, nil
}

// CompleteOnboarding validates every selection first, then writes all banks, the account
// completion timestamp and the current session upgrade in one transaction. Any error rolls
// everything back, so a bad second selection cannot leave a partial bank list.
func (s *Store) CompleteOnboarding(ctx context.Context, ownerID, sessionID string,
	selections []BankSelection, now time.Time) (OnboardingResult, error) {
	if len(selections) == 0 {
		return OnboardingResult{}, ErrOnboardingBankRequired
	}
	if strings.TrimSpace(sessionID) == "" {
		return OnboardingResult{}, ErrNotFound
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return OnboardingResult{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := ensureNoDeletionTx(ctx, tx, ownerID); err != nil {
		return OnboardingResult{}, err
	}
	completed, completedAt, err := registrationCompletedTx(ctx, tx, ownerID)
	if err != nil {
		return OnboardingResult{}, err
	}
	if completed {
		// Replay after a successful completion: same state, same timestamp, no duplicate banks.
		// The current session is upgraded too, so an onboarding token can be exchanged for full.
		if err := setSessionScopeTx(ctx, tx, ownerID, sessionID); err != nil {
			return OnboardingResult{}, err
		}
		if err := tx.Commit(); err != nil {
			return OnboardingResult{}, err
		}
		banks, err := s.ListUserBanks(ctx, ownerID, false)
		if err != nil {
			return OnboardingResult{}, err
		}
		return OnboardingResult{Banks: banks, CompletedAt: *completedAt}, nil
	}

	prepared := make([]preparedBank, 0, len(selections))
	for _, selection := range selections {
		value, err := prepareSelectionTx(ctx, tx, selection)
		if err != nil {
			return OnboardingResult{}, err
		}
		prepared = append(prepared, value)
	}
	for _, selection := range prepared {
		if _, _, err := addUserBankTx(ctx, tx, ownerID, selection, now); err != nil {
			return OnboardingResult{}, err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE users SET registration_completed_at = ?,
		updated_at = ? WHERE owner_id = ?`, nowString(now), nowString(now), ownerID); err != nil {
		return OnboardingResult{}, err
	}
	if err := setSessionScopeTx(ctx, tx, ownerID, sessionID); err != nil {
		return OnboardingResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return OnboardingResult{}, err
	}
	banks, err := s.ListUserBanks(ctx, ownerID, false)
	if err != nil {
		return OnboardingResult{}, err
	}
	return OnboardingResult{Banks: banks, CompletedAt: now.UTC()}, nil
}

func setSessionScopeTx(ctx context.Context, tx *sql.Tx, ownerID, sessionID string) error {
	result, err := tx.ExecContext(ctx, `UPDATE auth_sessions SET scope = 'full'
		WHERE id = ? AND owner_id = ?`, sessionID, ownerID)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected != 1 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) OnboardingStatus(ctx context.Context, ownerID string) (OnboardingStatus, error) {
	completed, completedAt, err := s.RegistrationCompleted(ctx, ownerID)
	if err != nil {
		return OnboardingStatus{}, err
	}
	banks, err := s.ListUserBanks(ctx, ownerID, false)
	if err != nil {
		return OnboardingStatus{}, err
	}
	return OnboardingStatus{
		RegistrationRequired: !completed,
		CompletedAt:          completedAt,
		Banks:                banks,
	}, nil
}

// CountLegacyAccountsWithoutBanks measures the upgrade surface: every account that predates the
// bank requirement and has no selection yet. It is audit/evidence only, never used to guess banks.
func (s *Store) CountLegacyAccountsWithoutBanks(ctx context.Context) (int, error) {
	var count int
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM users u
		WHERE NOT EXISTS (SELECT 1 FROM user_banks b WHERE b.owner_id = u.owner_id)`).Scan(&count)
	return count, err
}
