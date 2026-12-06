package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/pam/recap/backend-go/internal/retention"
)

var (
	ErrNotFound            = errors.New("not found")
	ErrEmailExists         = errors.New("email already registered")
	ErrConflict            = errors.New("conflict")
	ErrCategoryInUse       = errors.New("category is still referenced")
	ErrBuiltinCategory     = errors.New("built-in category cannot be deleted")
	ErrRevisionConflict    = errors.New("revision conflict")
	ErrDeletionInProgress  = errors.New("deletion in progress")
	ErrIdempotencyConflict = errors.New("idempotency key conflict")
	ErrInvalidCursor       = errors.New("cursor does not match the current query")
	ErrConsentChanged      = errors.New("consent changed")
	ErrSessionStale        = errors.New("session no longer active")
	ErrCrossOwner          = errors.New("object belongs to another owner")
	ErrAccountInactive     = errors.New("account is not active")
	// Merchant-label repair guards (P0 PAN-as-merchant fix). Each one fails closed: no update.
	ErrFingerprintRequired  = errors.New("expectedFingerprint is required to repair a merchant label")
	ErrFingerprintMismatch  = errors.New("expectedFingerprint does not match the stored row")
	ErrSourceRefRequired    = errors.New("sourceRef is required to adopt a legacy row before repair")
	ErrIdentityMismatch     = errors.New("sourceRef belongs to a different notification")
	ErrInvalidMerchantLabel = errors.New("merchantLabel must be a business name, not an identifier")
)

// Store is the owner-scoped persistence layer. Every method that touches finance data takes the
// owner from the authenticated session, never from a request body.
type Store struct {
	DB         *sql.DB
	DataKey    []byte
	KeyVersion int
	// Now is the clock used by retention checks and by the scheduled cleanup. It is a field so the
	// boundary tests can pin it; production leaves it at time.Now.
	Now func() time.Time
}

func New(db *sql.DB, dataKey []byte, keyVersion int) *Store {
	return &Store{DB: db, DataKey: dataKey, KeyVersion: keyVersion, Now: time.Now}
}

// clock returns the retention clock, falling back to the wall clock for a zero-value Store.
func (s *Store) clock() time.Time {
	if s.Now == nil {
		return time.Now()
	}
	return s.Now()
}

func (s *Store) Close() error { return s.DB.Close() }

func (s *Store) ensureNoDeletion(ctx context.Context, ownerID string) error {
	var status string
	err := s.DB.QueryRowContext(ctx, `SELECT status FROM users WHERE owner_id = ?`,
		ownerID).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrAccountInactive
	}
	if err != nil {
		return err
	}
	if status != "ACTIVE" {
		return ErrAccountInactive
	}
	pending, err := s.HasPendingDeletion(ctx, ownerID)
	if err != nil {
		return err
	}
	if pending {
		return ErrDeletionInProgress
	}
	return nil
}

// OwnerWritable reports whether an owner may still receive new work. It is the read-side guard
// used by background workers: a DELETED/SUSPENDED account and an owner with a PENDING deletion
// request are both closed for Gmail, AI and notification work.
func (s *Store) OwnerWritable(ctx context.Context, ownerID string) (bool, error) {
	var allowed int
	err := s.DB.QueryRowContext(ctx, `SELECT CASE WHEN
		EXISTS (SELECT 1 FROM users WHERE owner_id = ? AND status = 'ACTIVE')
		AND NOT EXISTS (SELECT 1 FROM deletion_requests
			WHERE owner_id = ? AND state = 'PENDING')
		THEN 1 ELSE 0 END`, ownerID, ownerID).Scan(&allowed)
	return allowed == 1, err
}

// ensureNoDeletionTx is the commit-time guard: a request that passed the early check still cannot
// insert data after a deletion request wins or the account becomes inactive.
func ensureNoDeletionTx(ctx context.Context, tx *sql.Tx, ownerID string) error {
	var status string
	err := tx.QueryRowContext(ctx, `SELECT status FROM users WHERE owner_id = ?`,
		ownerID).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrAccountInactive
	}
	if err != nil {
		return err
	}
	if status != "ACTIVE" {
		return ErrAccountInactive
	}
	var count int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM deletion_requests
		WHERE owner_id = ? AND state = 'PENDING'`, ownerID).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return ErrDeletionInProgress
	}
	return nil
}

// OwnerIDForEmail is byte-for-byte compatible with the Node owner id derivation.
func OwnerIDForEmail(email string) string {
	normalized := NormalizeEmail(email)
	sum := sha256.Sum256([]byte("pam-owner:" + normalized))
	return "u_" + hex.EncodeToString(sum[:])[:32]
}

func NormalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// NormalizeSearchTerm makes a free-text filter and the cursor scope derived from it agree. A
// whitespace-only term means "no filter" instead of searching for a space, and surrounding spaces
// are ignored by both, so equal result sets always share one cursor scope.
func NormalizeSearchTerm(q string) string {
	return strings.TrimSpace(q)
}

func NewID(prefix string) string {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		// crypto/rand failure is unrecoverable for identity generation; fail loudly rather than
		// silently reusing an id.
		panic("crypto/rand unavailable: " + err.Error())
	}
	return prefix + "_" + hex.EncodeToString(raw)
}

func nowString(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

func parseTime(raw string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return time.Time{}
	}
	return t.UTC()
}

func isUnique(errorString string) bool {
	return strings.Contains(errorString, "UNIQUE constraint failed") ||
		strings.Contains(errorString, "constraint failed: UNIQUE")
}

func isForeignKey(errorString string) bool {
	return strings.Contains(errorString, "FOREIGN KEY constraint failed")
}

func isLastAdmin(errorString string) bool {
	return strings.Contains(errorString, "last_active_admin")
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

func intBool(value int64) bool { return value != 0 }

func monthIDFor(t time.Time) string {
	jakarta := t.In(jakartaLocation)
	return fmt.Sprintf("%04d-%02d", jakarta.Year(), int(jakarta.Month()))
}

// jakartaLocation is the single Asia/Jakarta location shared with the retention policy, so month
// IDs and retention boundaries can never disagree about the timezone.
var jakartaLocation = retention.Jakarta()

func validateAttributes(attributes map[string]any) error {
	if len(attributes) > 10 {
		return fmt.Errorf("attributes must contain at most 10 key/value pairs")
	}
	for key, value := range attributes {
		if strings.TrimSpace(key) == "" || len(key) > 40 {
			return fmt.Errorf("attribute key is invalid")
		}
		if text, ok := value.(string); ok && len([]rune(text)) > 200 {
			return fmt.Errorf("attribute value exceeds 200 characters")
		}
	}
	raw, err := json.Marshal(attributes)
	if err != nil {
		return fmt.Errorf("attributes are not JSON")
	}
	if len(raw) > 2048 {
		return fmt.Errorf("attributes exceed 2 KB")
	}
	return nil
}

// ParseMonth validates YYYY-MM and returns the half-open Jakarta month range.
func ParseMonth(raw string) (time.Time, time.Time, error) {
	if len(raw) != 7 || raw[4] != '-' {
		return time.Time{}, time.Time{}, fmt.Errorf("month must be YYYY-MM")
	}
	year, err := strconv.Atoi(raw[:4])
	if err != nil {
		return time.Time{}, time.Time{}, fmt.Errorf("month must be YYYY-MM")
	}
	month, err := strconv.Atoi(raw[5:])
	if err != nil || month < 1 || month > 12 {
		return time.Time{}, time.Time{}, fmt.Errorf("month must be YYYY-MM")
	}
	start := time.Date(year, time.Month(month), 1, 0, 0, 0, 0, jakartaLocation)
	end := start.AddDate(0, 1, 0)
	return start.UTC(), end.UTC(), nil
}

// ParseDay validates a canonical YYYY-MM-DD WIB calendar date and returns its half-open
// [00:00, 24:00) range in UTC. A date that time.Date would normalize (for example 2026-02-30)
// is rejected instead of silently becoming another day.
func ParseDay(raw string) (time.Time, time.Time, error) {
	if len(raw) != 10 || raw[4] != '-' || raw[7] != '-' {
		return time.Time{}, time.Time{}, fmt.Errorf("day must be YYYY-MM-DD")
	}
	for i, r := range raw {
		if i == 4 || i == 7 {
			continue
		}
		if r < '0' || r > '9' {
			return time.Time{}, time.Time{}, fmt.Errorf("day must be YYYY-MM-DD")
		}
	}
	year, _ := strconv.Atoi(raw[:4])
	month, _ := strconv.Atoi(raw[5:7])
	day, _ := strconv.Atoi(raw[8:])
	if month < 1 || month > 12 || day < 1 || day > 31 {
		return time.Time{}, time.Time{}, fmt.Errorf("day must be YYYY-MM-DD")
	}
	start := time.Date(year, time.Month(month), day, 0, 0, 0, 0, jakartaLocation)
	if start.Format("2006-01-02") != raw {
		return time.Time{}, time.Time{}, fmt.Errorf("day must be YYYY-MM-DD")
	}
	return start.UTC(), start.AddDate(0, 0, 1).UTC(), nil
}
