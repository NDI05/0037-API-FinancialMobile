package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/pam/recap/backend-go/internal/crypto"
)

var (
	ErrInvalidNotificationSettings = errors.New("invalid notification settings")
	ErrInvalidDevice               = errors.New("invalid device registration")
)

// NotificationPreferences is the owner's explicit opt-in. Notifications are off by default and the
// notice version records which disclosure the owner accepted.
type NotificationPreferences struct {
	OwnerID       string    `json:"-"`
	Enabled       bool      `json:"enabled"`
	NoticeVersion string    `json:"noticeVersion"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

// DeviceRegistration is the non-secret view of a registered Android install. The push token is
// sealed at rest and never returned by the API.
type DeviceRegistration struct {
	ID           string     `json:"deviceId"`
	OwnerID      string     `json:"-"`
	InstallID    string     `json:"installId"`
	Platform     string     `json:"platform"`
	HasPushToken bool       `json:"hasPushToken"`
	ActiveAt     time.Time  `json:"activeAt"`
	RevokedAt    *time.Time `json:"revokedAt"`
}

// GetNotificationPreferences returns the stored row or the default-off value when the owner has
// never changed the setting.
func (s *Store) GetNotificationPreferences(ctx context.Context, ownerID string) (NotificationPreferences, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT enabled, notice_version, updated_at
		FROM notification_preferences WHERE owner_id = ?`, ownerID)
	prefs := NotificationPreferences{OwnerID: ownerID}
	var enabled int
	var updated string
	if err := row.Scan(&enabled, &prefs.NoticeVersion, &updated); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return prefs, nil
		}
		return NotificationPreferences{}, err
	}
	prefs.Enabled = enabled == 1
	prefs.UpdatedAt = parseTime(updated)
	return prefs, nil
}

// UpsertNotificationPreferences stores an explicit opt-in/out. Enabling requires a bounded notice
// version so a push can always be traced to the disclosure the owner saw.
func (s *Store) UpsertNotificationPreferences(ctx context.Context, ownerID string, enabled bool,
	noticeVersion string, now time.Time) (NotificationPreferences, error) {
	noticeVersion = strings.TrimSpace(noticeVersion)
	if len(noticeVersion) > 64 || (enabled && noticeVersion == "") {
		return NotificationPreferences{}, ErrInvalidNotificationSettings
	}
	if err := s.ensureNoDeletion(ctx, ownerID); err != nil {
		return NotificationPreferences{}, err
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO notification_preferences
		(owner_id, enabled, notice_version, updated_at) VALUES (?, ?, ?, ?)
		ON CONFLICT(owner_id) DO UPDATE SET enabled = excluded.enabled,
			notice_version = excluded.notice_version, updated_at = excluded.updated_at`,
		ownerID, boolInt(enabled), noticeVersion, nowString(now))
	if err != nil {
		return NotificationPreferences{}, err
	}
	return s.GetNotificationPreferences(ctx, ownerID)
}

// RegisterDevice is idempotent per (owner, install). Re-registering reactivates the same device id
// and replaces the sealed token; an empty token clears the stored one.
func (s *Store) RegisterDevice(ctx context.Context, ownerID, installID, platform, pushToken string,
	now time.Time) (DeviceRegistration, error) {
	installID = strings.TrimSpace(installID)
	platform = strings.ToUpper(strings.TrimSpace(platform))
	pushToken = strings.TrimSpace(pushToken)
	if len(installID) == 0 || len(installID) > 128 || platform != "ANDROID" ||
		len(pushToken) > 4096 {
		return DeviceRegistration{}, ErrInvalidDevice
	}
	var ciphertext, iv, tag any
	var keyVersion any
	if pushToken != "" {
		sealed, err := crypto.Seal([]byte(pushToken), s.DataKey, s.KeyVersion, ownerID, "push_token")
		if err != nil {
			return DeviceRegistration{}, err
		}
		ciphertext, iv, tag, keyVersion = sealed.Ciphertext, sealed.IV, sealed.Tag, s.KeyVersion
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return DeviceRegistration{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := ensureNoDeletionTx(ctx, tx, ownerID); err != nil {
		return DeviceRegistration{}, err
	}
	deviceID := NewID("dev")
	_, err = tx.ExecContext(ctx, `INSERT INTO device_registrations
		(id, owner_id, install_id, platform, push_token_ciphertext, push_token_iv,
		 push_token_tag, push_token_key_version, active_at, revoked_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, NULL)
		ON CONFLICT(owner_id, install_id) DO UPDATE SET
			platform = excluded.platform,
			push_token_ciphertext = excluded.push_token_ciphertext,
			push_token_iv = excluded.push_token_iv,
			push_token_tag = excluded.push_token_tag,
			push_token_key_version = excluded.push_token_key_version,
			active_at = excluded.active_at,
			revoked_at = NULL`,
		deviceID, ownerID, installID, platform, ciphertext, iv, tag, keyVersion, nowString(now))
	if err != nil {
		return DeviceRegistration{}, err
	}
	if err := tx.Commit(); err != nil {
		return DeviceRegistration{}, err
	}
	return s.getDeviceByInstall(ctx, ownerID, installID)
}

func (s *Store) ListDevices(ctx context.Context, ownerID string) ([]DeviceRegistration, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, owner_id, install_id, platform,
		push_token_ciphertext IS NOT NULL, active_at, revoked_at
		FROM device_registrations WHERE owner_id = ?
		ORDER BY active_at DESC, id`, ownerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	devices := []DeviceRegistration{}
	for rows.Next() {
		device, err := scanDevice(rows)
		if err != nil {
			return nil, err
		}
		devices = append(devices, device)
	}
	return devices, rows.Err()
}

func (s *Store) RevokeDevice(ctx context.Context, ownerID, deviceID string, now time.Time) error {
	if err := s.ensureNoDeletion(ctx, ownerID); err != nil {
		return err
	}
	result, err := s.DB.ExecContext(ctx, `UPDATE device_registrations SET revoked_at = ?
		WHERE owner_id = ? AND id = ? AND revoked_at IS NULL`,
		nowString(now), ownerID, deviceID)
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

func (s *Store) getDeviceByInstall(ctx context.Context, ownerID, installID string) (DeviceRegistration, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT id, owner_id, install_id, platform,
		push_token_ciphertext IS NOT NULL, active_at, revoked_at
		FROM device_registrations WHERE owner_id = ? AND install_id = ?`, ownerID, installID)
	device, err := scanDevice(row)
	if errors.Is(err, sql.ErrNoRows) {
		return DeviceRegistration{}, ErrNotFound
	}
	return device, err
}

func scanDevice(row rowScanner) (DeviceRegistration, error) {
	var device DeviceRegistration
	var hasToken int
	var active string
	var revoked sql.NullString
	if err := row.Scan(&device.ID, &device.OwnerID, &device.InstallID, &device.Platform,
		&hasToken, &active, &revoked); err != nil {
		return DeviceRegistration{}, err
	}
	device.HasPushToken = hasToken == 1
	device.ActiveAt = parseTime(active)
	if revoked.Valid {
		when := parseTime(revoked.String)
		device.RevokedAt = &when
	}
	return device, nil
}

// notificationEventBatchLimit caps one event. It matches NotifyImported's public contract and keeps
// a reconciliation chunk small enough to retry as a unit.
const notificationEventBatchLimit = 200

// notificationDeliveryLease is how long one worker owns a delivery before another may retry it. It
// only has to exceed a single FCM round trip; an expired lease falls back to at-least-once delivery.
const notificationDeliveryLease = 5 * time.Minute

// NotifyImported is the Gmail delta seam. Backfill and recovery never call it, so an event can only
// describe transactions that became new during a committed delta batch. The event key is derived
// from the sorted transaction ids and already linked ids are skipped, so a retried or overlapping
// notification is idempotent. Preferences are read in the same transaction: a disabled owner
// receives no event at all.
func (s *Store) NotifyImported(ctx context.Context, ownerID string, transactionIDs []string) error {
	allIDs := uniqueSortedIDs(transactionIDs)
	if len(allIDs) == 0 {
		return nil
	}
	if len(allIDs) > notificationEventBatchLimit {
		return fmt.Errorf("too many transactions in one notification")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	// Notification events are owner data. The same commit-time gate the finance writes use keeps a
	// deleted or closing owner from receiving a new event after its workspace was swept.
	if err := ensureNoDeletionTx(ctx, tx, ownerID); err != nil {
		return err
	}
	// A transaction already linked to an event has been notified. Dropping it here makes the
	// operation idempotent for overlapping batches too: reconciliation can race a delta notify and
	// read a superset, and a retried caller may pass a batch that grew after the first attempt.
	ids, err := unlinkedTransactionIDsTx(ctx, tx, ownerID, allIDs)
	if err != nil {
		return err
	}
	if len(ids) == 0 {
		// Consume any marker left by an unusual partial write; a linked row must never be retried.
		if err := clearNotificationEligibilityTx(ctx, tx, ownerID, allIDs); err != nil {
			return err
		}
		return tx.Commit()
	}
	var enabled int
	if err := tx.QueryRowContext(ctx, `SELECT enabled FROM notification_preferences
		WHERE owner_id = ?`, ownerID).Scan(&enabled); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			// Default off. Consume the eligibility markers in the same transaction so the backlog
			// reconciler does not retry a row the owner never consented to notify about.
			if err := clearNotificationEligibilityTx(ctx, tx, ownerID, allIDs); err != nil {
				return err
			}
			return tx.Commit()
		}
		return err
	}
	if enabled != 1 {
		if err := clearNotificationEligibilityTx(ctx, tx, ownerID, allIDs); err != nil {
			return err
		}
		return tx.Commit()
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, 0, len(ids)+1)
	args = append(args, ownerID)
	for _, id := range ids {
		args = append(args, id)
	}
	var owned int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM transactions
		WHERE owner_id = ? AND deleted_at IS NULL AND id IN (`+placeholders+`)`, args...).Scan(&owned); err != nil {
		return err
	}
	if owned != len(ids) {
		return ErrCrossOwner
	}
	sum := sha256.Sum256([]byte(strings.Join(ids, "\x00")))
	eventKey := "delta:" + hex.EncodeToString(sum[:])
	eventID := NewID("ntf")
	result, err := tx.ExecContext(ctx, `INSERT INTO notification_events
		(id, owner_id, event_key, origin, tx_count, state, committed_at, created_at)
		VALUES (?, ?, ?, 'DELTA', ?, 'PENDING', ?, ?)
		ON CONFLICT(owner_id, event_key) DO NOTHING`,
		eventID, ownerID, eventKey, len(ids), nowString(s.clock()), nowString(s.clock()))
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected != 1 {
		// An earlier committed attempt already built this event. Consume the markers so a crash
		// between the event insert and the flag clear cannot resurrect the same batch forever.
		if err := clearNotificationEligibilityTx(ctx, tx, ownerID, allIDs); err != nil {
			return err
		}
		return tx.Commit() // an earlier committed attempt already built this event
	}
	for _, id := range ids {
		if _, err := tx.ExecContext(ctx, `INSERT INTO notification_event_transactions
			(owner_id, event_id, tx_id) VALUES (?, ?, ?)`, ownerID, eventID, id); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO notification_deliveries
		(owner_id, event_id, device_id, state)
		SELECT owner_id, ?, id, 'PENDING' FROM device_registrations
		WHERE owner_id = ? AND revoked_at IS NULL AND push_token_ciphertext IS NOT NULL`,
		eventID, ownerID); err != nil {
		return err
	}
	if err := clearNotificationEligibilityTx(ctx, tx, ownerID, allIDs); err != nil {
		return err
	}
	return tx.Commit()
}

// unlinkedTransactionIDsTx returns only ids that do not already belong to a notification event.
// The link table is owner-scoped, so a foreign or unknown id stays in the result and is rejected
// by the ownership check instead of silently disappearing. Callers pass sorted unique ids.
func unlinkedTransactionIDsTx(ctx context.Context, tx *sql.Tx, ownerID string,
	ids []string) ([]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, 0, len(ids)+1)
	args = append(args, ownerID)
	for _, id := range ids {
		args = append(args, id)
	}
	rows, err := tx.QueryContext(ctx, `SELECT tx_id FROM notification_event_transactions
		WHERE owner_id = ? AND tx_id IN (`+placeholders+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	linked := make(map[string]bool, len(ids))
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		linked[id] = true
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	unlinked := make([]string, 0, len(ids))
	for _, id := range ids {
		if !linked[id] {
			unlinked = append(unlinked, id)
		}
	}
	return unlinked, nil
}

// clearNotificationEligibilityTx consumes the durable delta markers for the ids this call handled,
// including ids that were already linked and skipped. It runs in the same transaction as the event
// write, so a committed event always clears its markers and a rolled-back write leaves them for the
// reconciler.
func clearNotificationEligibilityTx(ctx context.Context, tx *sql.Tx, ownerID string,
	ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, 0, len(ids)+1)
	args = append(args, ownerID)
	for _, id := range ids {
		args = append(args, id)
	}
	_, err := tx.ExecContext(ctx, `UPDATE transactions SET notification_eligible = 0
		WHERE owner_id = ? AND notification_eligible = 1 AND id IN (`+placeholders+`)`, args...)
	return err
}

// NotificationBacklog is one owner's committed delta debit rows that still have no event. It never
// contains an amount, merchant or account value: reconciliation only needs identities and a count.
type NotificationBacklog struct {
	OwnerID        string
	TransactionIDs []string
}

// PendingDeltaNotificationTransactions lists owner-scoped, newly imported delta DEBIT rows whose
// event write did not commit. Only rows inserted by a delta batch carry notification_eligible, so
// backfill, recovery, manual and legacy rows can never enter this backlog. A row that is already
// linked to an event is excluded even if its marker survived a partial write.
func (s *Store) PendingDeltaNotificationTransactions(ctx context.Context,
	limit int) ([]NotificationBacklog, error) {
	if limit <= 0 || limit > 1000 {
		limit = notificationEventBatchLimit
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT t.owner_id, t.id
		FROM transactions t
		JOIN users u ON u.owner_id = t.owner_id AND u.status = 'ACTIVE'
		WHERE t.notification_eligible = 1
		  AND t.deleted_at IS NULL
		  AND NOT EXISTS (
		    SELECT 1 FROM deletion_requests dr
		    WHERE dr.owner_id = t.owner_id AND dr.state = 'PENDING')
		  AND NOT EXISTS (
		    SELECT 1 FROM notification_event_transactions l
		    WHERE l.owner_id = t.owner_id AND l.tx_id = t.id)
		ORDER BY t.owner_id, t.created_at, t.id
		LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	groups := []NotificationBacklog{}
	for rows.Next() {
		var ownerID, txID string
		if err := rows.Scan(&ownerID, &txID); err != nil {
			return nil, err
		}
		if len(groups) == 0 || groups[len(groups)-1].OwnerID != ownerID {
			groups = append(groups, NotificationBacklog{OwnerID: ownerID})
		}
		groups[len(groups)-1].TransactionIDs = append(groups[len(groups)-1].TransactionIDs, txID)
	}
	return groups, rows.Err()
}

// ReconcileNotificationBacklog rebuilds the event/delivery rows for committed delta transactions
// whose notification write failed, including after a process restart. It is idempotent: the event
// key and delivery primary key make a second pass a no-op, and each successful batch clears its
// markers in the same transaction. It never notifies about backfill, recovery, replay or manual
// rows because those never carry a marker.
func (s *Store) ReconcileNotificationBacklog(ctx context.Context, limit int) (int, error) {
	groups, err := s.PendingDeltaNotificationTransactions(ctx, limit)
	if err != nil {
		return 0, err
	}
	reconciled := 0
	for _, group := range groups {
		for start := 0; start < len(group.TransactionIDs); start += notificationEventBatchLimit {
			end := start + notificationEventBatchLimit
			if end > len(group.TransactionIDs) {
				end = len(group.TransactionIDs)
			}
			if err := s.NotifyImported(ctx, group.OwnerID, group.TransactionIDs[start:end]); err != nil {
				return reconciled, err
			}
			reconciled += end - start
		}
	}
	return reconciled, nil
}

// DueNotificationDelivery is one PENDING/retryable delivery joined with the event count and the
// decrypted device token. The token exists only in memory for the duration of the send attempt.
type DueNotificationDelivery struct {
	OwnerID   string
	EventID   string
	DeviceID  string
	TxCount   int
	Attempts  int
	PushToken string
}

// DueNotificationDeliveries returns deliveries whose retry time has arrived. Only owners whose
// preference is still enabled and devices that are still registered are eligible, so an opt-out or
// a revoked install stops delivery without deleting the historical event.
func (s *Store) DueNotificationDeliveries(ctx context.Context, now time.Time,
	limit int) ([]DueNotificationDelivery, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT d.owner_id, d.event_id, d.device_id, d.attempts,
		e.tx_count, dr.push_token_ciphertext, dr.push_token_iv, dr.push_token_tag,
		dr.push_token_key_version
		FROM notification_deliveries d
		JOIN notification_events e ON e.owner_id = d.owner_id AND e.id = d.event_id
		JOIN device_registrations dr ON dr.owner_id = d.owner_id AND dr.id = d.device_id
		JOIN notification_preferences p ON p.owner_id = d.owner_id
		JOIN users u ON u.owner_id = d.owner_id AND u.status = 'ACTIVE'
		WHERE d.state IN ('PENDING', 'FAILED')
		  AND (d.next_retry_at IS NULL OR d.next_retry_at <= ?)
		  AND (d.claimed_until IS NULL OR d.claimed_until <= ?)
		  AND e.state = 'PENDING'
		  AND p.enabled = 1
		  AND dr.revoked_at IS NULL
		  AND dr.push_token_ciphertext IS NOT NULL
		  AND NOT EXISTS (SELECT 1 FROM deletion_requests del
		    WHERE del.owner_id = d.owner_id AND del.state = 'PENDING')
		ORDER BY COALESCE(d.next_retry_at, ''), d.rowid
		LIMIT ?`, nowString(now), nowString(now), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	deliveries := make([]DueNotificationDelivery, 0, limit)
	for rows.Next() {
		var delivery DueNotificationDelivery
		var ciphertext, iv, tag []byte
		var keyVersion int
		if err := rows.Scan(&delivery.OwnerID, &delivery.EventID, &delivery.DeviceID,
			&delivery.Attempts, &delivery.TxCount, &ciphertext, &iv, &tag,
			&keyVersion); err != nil {
			return nil, err
		}
		token, err := crypto.Open(crypto.Sealed{Ciphertext: ciphertext, IV: iv, Tag: tag,
			KeyVersion: keyVersion}, s.DataKey, delivery.OwnerID, "push_token")
		if err != nil {
			return nil, err
		}
		delivery.PushToken = string(token)
		deliveries = append(deliveries, delivery)
	}
	return deliveries, rows.Err()
}

// ClaimNotificationDelivery reserves one due delivery for notificationDeliveryLease. Two workers
// draining in parallel race here: exactly one gets true and sends, the other skips the row. The
// lease expires on its own so a crash mid-send is retried instead of losing the delivery.
func (s *Store) ClaimNotificationDelivery(ctx context.Context, ownerID, eventID, deviceID string,
	now time.Time) (bool, error) {
	result, err := s.DB.ExecContext(ctx, `UPDATE notification_deliveries
		SET claimed_until = ?
		WHERE owner_id = ? AND event_id = ? AND device_id = ?
		  AND state IN ('PENDING', 'FAILED')
		  AND (claimed_until IS NULL OR claimed_until <= ?)
		  AND (next_retry_at IS NULL OR next_retry_at <= ?)
		  AND EXISTS (SELECT 1 FROM users u
		    WHERE u.owner_id = notification_deliveries.owner_id AND u.status = 'ACTIVE')
		  AND NOT EXISTS (SELECT 1 FROM deletion_requests del
		    WHERE del.owner_id = notification_deliveries.owner_id AND del.state = 'PENDING')`,
		nowString(now.Add(notificationDeliveryLease)), ownerID, eventID, deviceID,
		nowString(now), nowString(now))
	if err != nil {
		return false, err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	return affected == 1, nil
}

// MarkNotificationDeliverySent records the provider reference and completes the event when no
// delivery remains pending.
func (s *Store) MarkNotificationDeliverySent(ctx context.Context, ownerID, eventID, deviceID,
	providerRef string, now time.Time) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `UPDATE notification_deliveries
		SET state = 'SENT', attempts = attempts + 1, next_retry_at = NULL, claimed_until = NULL,
			sent_at = ?, provider_ref = ?
		WHERE owner_id = ? AND event_id = ? AND device_id = ?`,
		nowString(now), nullString(providerRef), ownerID, eventID, deviceID); err != nil {
		return err
	}
	if err := finishNotificationEventTx(ctx, tx, ownerID, eventID); err != nil {
		return err
	}
	return tx.Commit()
}

// MarkNotificationDeliveryFailed schedules a bounded retry, or cancels the delivery when the
// provider proved the token unusable or the attempt budget is exhausted.
func (s *Store) MarkNotificationDeliveryFailed(ctx context.Context, ownerID, eventID, deviceID string,
	retryAt *time.Time, permanent bool, now time.Time) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	state := "FAILED"
	var next any
	if retryAt != nil {
		next = nowString(*retryAt)
	}
	if permanent {
		state = "CANCELLED"
		next = nil
	}
	if _, err := tx.ExecContext(ctx, `UPDATE notification_deliveries
		SET state = ?, attempts = attempts + 1, next_retry_at = ?, claimed_until = NULL
		WHERE owner_id = ? AND event_id = ? AND device_id = ?`,
		state, next, ownerID, eventID, deviceID); err != nil {
		return err
	}
	if err := finishNotificationEventTx(ctx, tx, ownerID, eventID); err != nil {
		return err
	}
	return tx.Commit()
}

func finishNotificationEventTx(ctx context.Context, tx *sql.Tx, ownerID, eventID string) error {
	var pending int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM notification_deliveries
		WHERE owner_id = ? AND event_id = ? AND state IN ('PENDING', 'FAILED')`,
		ownerID, eventID).Scan(&pending); err != nil {
		return err
	}
	if pending > 0 {
		return nil
	}
	var sent int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM notification_deliveries
		WHERE owner_id = ? AND event_id = ? AND state = 'SENT'`, ownerID, eventID).Scan(&sent); err != nil {
		return err
	}
	state := "CANCELLED"
	if sent > 0 {
		state = "SENT"
	}
	_, err := tx.ExecContext(ctx, `UPDATE notification_events SET state = ?
		WHERE owner_id = ? AND id = ? AND state = 'PENDING'`, state, ownerID, eventID)
	return err
}

func uniqueSortedIDs(values []string) []string {
	seen := make(map[string]bool, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}
