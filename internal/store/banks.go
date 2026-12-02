package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

var (
	ErrOnboardingBankRequired = errors.New("at least one bank is required")
	ErrInvalidBankSelection   = errors.New("invalid bank selection")
	ErrLastActiveBank         = errors.New("cannot archive the last active bank")
	ErrInvalidMethodCode      = errors.New("invalid transaction method code")
	ErrManualBankRequired     = errors.New("manual transaction requires a bank")
)

// Transaction method codes are the only values accepted by the schema trigger and the Go guard.
const (
	MethodQRIS     = "QRIS"
	MethodTransfer = "TRANSFER"
	MethodBIFast   = "BI_FAST"
)

// ValidateTransactionMethodCode is the Go-side equivalent of the method_code trigger. An empty
// value is allowed only for legacy rows whose method was never proven.
func ValidateTransactionMethodCode(code string) error {
	switch strings.TrimSpace(code) {
	case "", MethodQRIS, MethodTransfer, MethodBIFast:
		return nil
	}
	return ErrInvalidMethodCode
}

// BankImportSupport is a capability derived from active bank_import_sources rows, never a mutable
// flag on the selected bank itself. Manual entry is always available.
type BankImportSupport struct {
	Manual   bool `json:"manual"`
	QRIS     bool `json:"qris"`
	Transfer bool `json:"transfer"`
	BIFast   bool `json:"biFast"`
}

type BankCatalogEntry struct {
	ID              string
	StableCode      string
	DisplayName     string
	Aliases         []string
	CatalogRevision int
	Active          bool
	ImportSupport   BankImportSupport
}

type UserBank struct {
	BankID        string
	CatalogID     string
	StableCode    string
	DisplayName   string
	CustomName    string
	LabelSnapshot string
	SelectedAt    time.Time
	UpdatedAt     time.Time
	ArchivedAt    *time.Time
	ImportSupport BankImportSupport
}

func (b UserBank) IsActive() bool { return b.ArchivedAt == nil }

// BankSelection is one catalog choice or one bounded custom "Bank Lain" label. Exactly one field
// must be set.
type BankSelection struct {
	CatalogID  string
	CustomName string
}

// ListBankCatalog searches the curated snapshot by display name, stable code and aliases. The
// catalog is deliberately small, so filtering happens in Go; that keeps alias matching identical on
// SQLite and libSQL without depending on JSON table functions. The cursor is an offset.
func (s *Store) ListBankCatalog(ctx context.Context, q string, limit int, cursor string) ([]BankCatalogEntry, string, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 100 {
		limit = 100
	}
	offset := 0
	if cursor != "" {
		parsed, err := strconv.Atoi(cursor)
		if err != nil || parsed < 0 {
			return nil, "", ErrInvalidCursor
		}
		offset = parsed
	}
	// Load support before opening the catalog rows: the local driver is limited to one connection,
	// so a nested query while a Rows is open would deadlock.
	support, err := s.activeImportSupport(ctx)
	if err != nil {
		return nil, "", err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id, stable_code, display_name, aliases,
		catalog_revision, active FROM bank_catalog WHERE active = 1
		ORDER BY display_name COLLATE NOCASE, stable_code`)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	needle := strings.ToLower(strings.TrimSpace(q))
	matches := make([]BankCatalogEntry, 0, 40)
	for rows.Next() {
		var entry BankCatalogEntry
		var aliasesJSON string
		var active int
		if err := rows.Scan(&entry.ID, &entry.StableCode, &entry.DisplayName, &aliasesJSON,
			&entry.CatalogRevision, &active); err != nil {
			return nil, "", err
		}
		entry.Active = active == 1
		if err := json.Unmarshal([]byte(aliasesJSON), &entry.Aliases); err != nil {
			return nil, "", fmt.Errorf("bank catalog %s aliases: %w", entry.ID, err)
		}
		if entry.Aliases == nil {
			entry.Aliases = []string{}
		}
		entry.ImportSupport = support[entry.ID]
		entry.ImportSupport.Manual = true
		if needle != "" && !catalogMatches(entry, needle) {
			continue
		}
		matches = append(matches, entry)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	if offset >= len(matches) {
		return []BankCatalogEntry{}, "", nil
	}
	end := offset + limit
	next := ""
	if end < len(matches) {
		next = strconv.Itoa(end)
	} else {
		end = len(matches)
	}
	return matches[offset:end], next, nil
}

func catalogMatches(entry BankCatalogEntry, lowerNeedle string) bool {
	if strings.Contains(strings.ToLower(entry.DisplayName), lowerNeedle) ||
		strings.Contains(strings.ToLower(entry.StableCode), lowerNeedle) {
		return true
	}
	for _, alias := range entry.Aliases {
		if strings.Contains(strings.ToLower(alias), lowerNeedle) {
			return true
		}
	}
	return false
}

func (s *Store) activeImportSupport(ctx context.Context) (map[string]BankImportSupport, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT catalog_id, method_code
		FROM bank_import_sources WHERE active = 1`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	support := map[string]BankImportSupport{}
	for rows.Next() {
		var catalogID, method string
		if err := rows.Scan(&catalogID, &method); err != nil {
			return nil, err
		}
		value := support[catalogID]
		value.Manual = true
		switch method {
		case MethodQRIS:
			value.QRIS = true
		case MethodTransfer:
			value.Transfer = true
		case MethodBIFast:
			value.BIFast = true
		}
		support[catalogID] = value
	}
	return support, rows.Err()
}

func (s *Store) ListUserBanks(ctx context.Context, ownerID string, includeArchived bool) ([]UserBank, error) {
	sqlText := `SELECT ub.bank_id, COALESCE(ub.catalog_id, ''), COALESCE(bc.stable_code, ''),
		COALESCE(bc.display_name, ''), COALESCE(ub.custom_name, ''), ub.label_snapshot,
		ub.selected_at, ub.updated_at, ub.archived_at
		FROM user_banks ub
		LEFT JOIN bank_catalog bc ON bc.id = ub.catalog_id
		WHERE ub.owner_id = ?`
	if !includeArchived {
		sqlText += ` AND ub.archived_at IS NULL`
	}
	sqlText += ` ORDER BY ub.selected_at, ub.bank_id`
	// Same single-connection rule: finish the support query before opening the bank rows.
	support, err := s.activeImportSupport(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx, sqlText, ownerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	banks := []UserBank{}
	for rows.Next() {
		bank, err := scanUserBank(rows)
		if err != nil {
			return nil, err
		}
		bank.ImportSupport = support[bank.CatalogID]
		bank.ImportSupport.Manual = true
		banks = append(banks, bank)
	}
	return banks, rows.Err()
}

// ensureOwnerBank proves that bankID is one of the owner's selections. It deliberately returns the
// same error for an unknown id and another owner's id so the endpoint cannot be used to enumerate
// other owners' banks.
func (s *Store) ensureOwnerBank(ctx context.Context, ownerID, bankID string) error {
	var archived sql.NullString
	err := s.DB.QueryRowContext(ctx, `SELECT archived_at FROM user_banks
		WHERE owner_id = ? AND bank_id = ?`, ownerID, bankID).Scan(&archived)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrInvalidBankSelection
	}
	return err
}

// ensureActiveOwnerBank additionally rejects archived selections for new writes. Archived banks
// stay resolvable for historical rows but cannot receive new transactions.
func (s *Store) ensureActiveOwnerBank(ctx context.Context, ownerID, bankID string) error {
	var archived sql.NullString
	err := s.DB.QueryRowContext(ctx, `SELECT archived_at FROM user_banks
		WHERE owner_id = ? AND bank_id = ?`, ownerID, bankID).Scan(&archived)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrInvalidBankSelection
	}
	if err != nil {
		return err
	}
	if archived.Valid {
		return ErrInvalidBankSelection
	}
	return nil
}

func (s *Store) GetUserBank(ctx context.Context, ownerID, bankID string) (UserBank, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT ub.bank_id, COALESCE(ub.catalog_id, ''),
		COALESCE(bc.stable_code, ''), COALESCE(bc.display_name, ''),
		COALESCE(ub.custom_name, ''), ub.label_snapshot, ub.selected_at, ub.updated_at,
		ub.archived_at
		FROM user_banks ub
		LEFT JOIN bank_catalog bc ON bc.id = ub.catalog_id
		WHERE ub.owner_id = ? AND ub.bank_id = ?`, ownerID, bankID)
	bank, err := scanUserBank(row)
	if errors.Is(err, sql.ErrNoRows) {
		return UserBank{}, ErrNotFound
	}
	if err != nil {
		return UserBank{}, err
	}
	support, err := s.activeImportSupport(ctx)
	if err != nil {
		return UserBank{}, err
	}
	bank.ImportSupport = support[bank.CatalogID]
	bank.ImportSupport.Manual = true
	return bank, nil
}

func scanUserBank(row rowScanner) (UserBank, error) {
	var bank UserBank
	var selected, updated string
	var archived sql.NullString
	if err := row.Scan(&bank.BankID, &bank.CatalogID, &bank.StableCode, &bank.DisplayName,
		&bank.CustomName, &bank.LabelSnapshot, &selected, &updated, &archived); err != nil {
		return UserBank{}, err
	}
	bank.SelectedAt = parseTime(selected)
	bank.UpdatedAt = parseTime(updated)
	if archived.Valid {
		t := parseTime(archived.String)
		bank.ArchivedAt = &t
	}
	if bank.CatalogID == "" {
		bank.DisplayName = bank.CustomName
	}
	return bank, nil
}

// AddUserBank is idempotent for a catalog choice and for an identical custom label. Re-adding an
// archived selection unarchives the same bank id instead of creating a second row.
func (s *Store) AddUserBank(ctx context.Context, ownerID string, selection BankSelection) (UserBank, bool, error) {
	now := s.clock()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return UserBank{}, false, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := ensureNoDeletionTx(ctx, tx, ownerID); err != nil {
		return UserBank{}, false, err
	}
	prepared, err := prepareSelectionTx(ctx, tx, selection)
	if err != nil {
		return UserBank{}, false, err
	}
	bankID, created, err := addUserBankTx(ctx, tx, ownerID, prepared, now)
	if err != nil {
		return UserBank{}, false, err
	}
	if err := tx.Commit(); err != nil {
		return UserBank{}, false, err
	}
	bank, err := s.GetUserBank(ctx, ownerID, bankID)
	if err != nil {
		return UserBank{}, false, err
	}
	return bank, created, nil
}

type preparedBank struct {
	catalogID  string
	customName string
	label      string
}

func prepareSelectionTx(ctx context.Context, tx *sql.Tx, selection BankSelection) (preparedBank, error) {
	catalogID := strings.TrimSpace(selection.CatalogID)
	customName := strings.TrimSpace(selection.CustomName)
	if (catalogID == "") == (customName == "") {
		return preparedBank{}, ErrInvalidBankSelection
	}
	if catalogID != "" {
		var displayName string
		err := tx.QueryRowContext(ctx, `SELECT display_name FROM bank_catalog
			WHERE id = ? AND active = 1`, catalogID).Scan(&displayName)
		if errors.Is(err, sql.ErrNoRows) {
			return preparedBank{}, ErrInvalidBankSelection
		}
		if err != nil {
			return preparedBank{}, err
		}
		return preparedBank{catalogID: catalogID, label: displayName}, nil
	}
	if runes := []rune(customName); len(runes) == 0 || len(runes) > 80 {
		return preparedBank{}, ErrInvalidBankSelection
	}
	return preparedBank{customName: customName, label: customName}, nil
}

func addUserBankTx(ctx context.Context, tx *sql.Tx, ownerID string, prepared preparedBank,
	now time.Time) (string, bool, error) {
	var existingID string
	var archived sql.NullString
	var err error
	if prepared.catalogID != "" {
		err = tx.QueryRowContext(ctx, `SELECT bank_id, archived_at FROM user_banks
			WHERE owner_id = ? AND catalog_id = ?`, ownerID, prepared.catalogID).
			Scan(&existingID, &archived)
	} else {
		err = tx.QueryRowContext(ctx, `SELECT bank_id, archived_at FROM user_banks
			WHERE owner_id = ? AND catalog_id IS NULL AND custom_name = ?`,
			ownerID, prepared.customName).Scan(&existingID, &archived)
	}
	switch {
	case err == nil:
		if archived.Valid {
			if _, err := tx.ExecContext(ctx, `UPDATE user_banks SET archived_at = NULL,
				updated_at = ? WHERE owner_id = ? AND bank_id = ?`,
				nowString(now), ownerID, existingID); err != nil {
				return "", false, err
			}
		}
		return existingID, false, nil
	case !errors.Is(err, sql.ErrNoRows):
		return "", false, err
	}

	bankID := NewID("ub")
	_, err = tx.ExecContext(ctx, `INSERT INTO user_banks
		(owner_id, bank_id, catalog_id, custom_name, label_snapshot, selected_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		ownerID, bankID, nullableString(prepared.catalogID), nullableString(prepared.customName),
		prepared.label, nowString(now), nowString(now))
	if err == nil {
		return bankID, true, nil
	}
	if !isUnique(err.Error()) {
		return "", false, err
	}
	// A concurrent request inserted the same selection first. Re-read and treat it as a retry.
	if prepared.catalogID != "" {
		err = tx.QueryRowContext(ctx, `SELECT bank_id, archived_at FROM user_banks
			WHERE owner_id = ? AND catalog_id = ?`, ownerID, prepared.catalogID).
			Scan(&existingID, &archived)
	} else {
		err = tx.QueryRowContext(ctx, `SELECT bank_id, archived_at FROM user_banks
			WHERE owner_id = ? AND catalog_id IS NULL AND custom_name = ?`,
			ownerID, prepared.customName).Scan(&existingID, &archived)
	}
	if err != nil {
		return "", false, err
	}
	if archived.Valid {
		if _, err := tx.ExecContext(ctx, `UPDATE user_banks SET archived_at = NULL,
			updated_at = ? WHERE owner_id = ? AND bank_id = ?`,
			nowString(now), ownerID, existingID); err != nil {
			return "", false, err
		}
	}
	return existingID, false, nil
}

// UpdateUserBank applies a custom-label change and/or an archive state. Archiving the last active
// bank of an owner whose registration is complete is refused (OI-33 conservative default).
func (s *Store) UpdateUserBank(ctx context.Context, ownerID, bankID string, customName *string,
	archived *bool) (UserBank, error) {
	now := s.clock()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return UserBank{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := ensureNoDeletionTx(ctx, tx, ownerID); err != nil {
		return UserBank{}, err
	}
	var catalogID, storedCustom, label string
	var archivedAt sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT COALESCE(catalog_id, ''), COALESCE(custom_name, ''),
		label_snapshot, archived_at FROM user_banks WHERE owner_id = ? AND bank_id = ?`,
		ownerID, bankID).Scan(&catalogID, &storedCustom, &label, &archivedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return UserBank{}, ErrNotFound
	}
	if err != nil {
		return UserBank{}, err
	}
	if customName != nil {
		trimmed := strings.TrimSpace(*customName)
		if catalogID != "" || len([]rune(trimmed)) == 0 || len([]rune(trimmed)) > 80 {
			return UserBank{}, ErrInvalidBankSelection
		}
		if _, err := tx.ExecContext(ctx, `UPDATE user_banks SET custom_name = ?,
			label_snapshot = ?, updated_at = ? WHERE owner_id = ? AND bank_id = ?`,
			trimmed, trimmed, nowString(now), ownerID, bankID); err != nil {
			return UserBank{}, err
		}
		storedCustom = trimmed
	}
	if archived != nil {
		if *archived && !archivedAt.Valid {
			completed, _, err := registrationCompletedTx(ctx, tx, ownerID)
			if err != nil {
				return UserBank{}, err
			}
			var active int
			if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM user_banks
				WHERE owner_id = ? AND archived_at IS NULL`, ownerID).Scan(&active); err != nil {
				return UserBank{}, err
			}
			if completed && active <= 1 {
				return UserBank{}, ErrLastActiveBank
			}
			if _, err := tx.ExecContext(ctx, `UPDATE user_banks SET archived_at = ?,
				updated_at = ? WHERE owner_id = ? AND bank_id = ?`,
				nowString(now), nowString(now), ownerID, bankID); err != nil {
				return UserBank{}, err
			}
		} else if !*archived && archivedAt.Valid {
			if _, err := tx.ExecContext(ctx, `UPDATE user_banks SET archived_at = NULL,
				updated_at = ? WHERE owner_id = ? AND bank_id = ?`,
				nowString(now), ownerID, bankID); err != nil {
				return UserBank{}, err
			}
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE user_banks SET updated_at = ?
		WHERE owner_id = ? AND bank_id = ?`, nowString(now), ownerID, bankID); err != nil {
		return UserBank{}, err
	}
	if err := tx.Commit(); err != nil {
		return UserBank{}, err
	}
	return s.GetUserBank(ctx, ownerID, bankID)
}
