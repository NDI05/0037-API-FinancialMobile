package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

// SnapshotDependencies is the minimum state identity needed to prove an analysis payload is still
// current. The hash covers the target and prior month revisions, category revisions/kinds, the
// bank coverage identity, and the latest import coverage records. The payload hash alone is not
// enough. Budget is retired from v0.3 and deliberately absent: a legacy budget row can no longer
// invalidate an analysis.
type SnapshotDependencies struct {
	BankID         string
	TargetRevision int
	PriorRevision  int
	CategoriesHash string
	CoverageHash   string
	Hash           string
}

func (s *Store) SnapshotDependencies(ctx context.Context, ownerID, monthID,
	bankID string) (SnapshotDependencies, error) {
	bankID = strings.TrimSpace(bankID)
	if bankID != "" {
		if err := s.ensureOwnerBank(ctx, ownerID, bankID); err != nil {
			return SnapshotDependencies{}, err
		}
	}
	return dependenciesFor(ctx, s.DB, ownerID, monthID, bankID)
}

func (s *Store) DependencyHash(ctx context.Context, ownerID, monthID,
	bankID string) (string, int, error) {
	deps, err := s.SnapshotDependencies(ctx, ownerID, monthID, bankID)
	if err != nil {
		return "", 0, err
	}
	return deps.Hash, deps.TargetRevision, nil
}

type queryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func dependenciesFor(ctx context.Context, q queryer, ownerID, monthID,
	bankID string) (SnapshotDependencies, error) {
	previousID := PreviousMonthID(monthID)
	targetRev, err := revisionFor(ctx, q, ownerID, monthID)
	if err != nil {
		return SnapshotDependencies{}, err
	}
	priorRev, err := revisionFor(ctx, q, ownerID, previousID)
	if err != nil {
		return SnapshotDependencies{}, err
	}
	categories, err := queryStrings(ctx, q, `SELECT id || '|' || code || '|' || kind || '|' ||
		revision || '|' || COALESCE(deleted_at, '') FROM categories
		WHERE owner_id = ? ORDER BY id`, ownerID)
	if err != nil {
		return SnapshotDependencies{}, err
	}
	bankScope, err := bankCoverageIdentity(ctx, q, ownerID, bankID)
	if err != nil {
		return SnapshotDependencies{}, err
	}
	coverageRows, err := q.QueryContext(ctx, `SELECT id, state, pages_processed, matched_count,
		imported_count, duplicate_count, skipped_count, unresolved_count, COALESCE(finished_at,'')
		FROM import_jobs WHERE owner_id = ? AND month_id = ?
		ORDER BY started_at DESC, rowid DESC`, ownerID, monthID)
	if err != nil {
		return SnapshotDependencies{}, err
	}
	var coverage stringsBuilder
	for coverageRows.Next() {
		var id, state, finished string
		var pages, matched, imported, duplicates, skipped, unresolved int
		if err := coverageRows.Scan(&id, &state, &pages, &matched, &imported, &duplicates,
			&skipped, &unresolved, &finished); err != nil {
			coverageRows.Close()
			return SnapshotDependencies{}, err
		}
		coverage.WriteString(fmt.Sprintf("%s|%s|%d|%d|%d|%d|%d|%d|%s;", id, state, pages,
			matched, imported, duplicates, skipped, unresolved, finished))
	}
	coverageRows.Close()
	if err := coverageRows.Err(); err != nil {
		return SnapshotDependencies{}, err
	}
	coverageIdentity := bankScope + "|" + coverage.String()
	deps := SnapshotDependencies{
		BankID: bankID, TargetRevision: targetRev, PriorRevision: priorRev,
		CategoriesHash: hashText(joinStrings(categories)),
		CoverageHash:   hashText(coverageIdentity),
	}
	deps.Hash = hashText(fmt.Sprintf("bank:%s|target:%d|prior:%d|categories:%s|coverage:%s",
		deps.BankID, deps.TargetRevision, deps.PriorRevision, deps.CategoriesHash,
		deps.CoverageHash))
	return deps, nil
}

// bankCoverageIdentity pins the bank scope to its selected catalog, lifecycle state and the
// reviewed import sources for that catalog. A per-bank analysis therefore cannot reuse a cached
// result after the bank is archived, renamed, or its source allowlist changes. An empty bankID
// keeps the legacy all-banks identity but still covers every selected bank.
func bankCoverageIdentity(ctx context.Context, q queryer, ownerID, bankID string) (string, error) {
	var identity stringsBuilder
	if bankID != "" {
		var catalogID, stableCode, label, archived string
		err := q.QueryRowContext(ctx, `SELECT COALESCE(ub.catalog_id, ''), COALESCE(bc.stable_code, ''),
			ub.label_snapshot, COALESCE(ub.archived_at, '')
			FROM user_banks ub LEFT JOIN bank_catalog bc ON bc.id = ub.catalog_id
			WHERE ub.owner_id = ? AND ub.bank_id = ?`, ownerID, bankID).Scan(
			&catalogID, &stableCode, &label, &archived)
		if err != nil {
			return "", err
		}
		identity.WriteString(fmt.Sprintf("B%s|%s|%s|%s|%s;", bankID, catalogID, stableCode, label,
			archived))
		if catalogID != "" {
			if err := appendSourceIdentity(ctx, q, &identity, `WHERE catalog_id = ?`, catalogID); err != nil {
				return "", err
			}
		}
		return identity.String(), nil
	}
	rows, err := q.QueryContext(ctx, `SELECT ub.bank_id, COALESCE(ub.catalog_id, ''),
		COALESCE(bc.stable_code, ''), ub.label_snapshot, COALESCE(ub.archived_at, '')
		FROM user_banks ub LEFT JOIN bank_catalog bc ON bc.id = ub.catalog_id
		WHERE ub.owner_id = ? ORDER BY ub.bank_id`, ownerID)
	if err != nil {
		return "", err
	}
	for rows.Next() {
		var id, catalogID, stableCode, label, archived string
		if err := rows.Scan(&id, &catalogID, &stableCode, &label, &archived); err != nil {
			rows.Close()
			return "", err
		}
		identity.WriteString(fmt.Sprintf("B%s|%s|%s|%s|%s;", id, catalogID, stableCode, label,
			archived))
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return "", err
	}
	if err := appendSourceIdentity(ctx, q, &identity, `WHERE catalog_id IN (
		SELECT catalog_id FROM user_banks WHERE owner_id = ? AND catalog_id IS NOT NULL)`, ownerID); err != nil {
		return "", err
	}
	return identity.String(), nil
}

func appendSourceIdentity(ctx context.Context, q queryer, identity *stringsBuilder, filter string,
	arg any) error {
	rows, err := q.QueryContext(ctx, `SELECT id, catalog_id, method_code, template_version, active
		FROM bank_import_sources `+filter+` ORDER BY id`, arg)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, catalogID, method, template string
		var active int
		if err := rows.Scan(&id, &catalogID, &method, &template, &active); err != nil {
			return err
		}
		identity.WriteString(fmt.Sprintf("S%s|%s|%s|%s|%d;", id, catalogID, method, template, active))
	}
	return rows.Err()
}

func revisionFor(ctx context.Context, q queryer, ownerID, monthID string) (int, error) {
	var revision int
	err := q.QueryRowContext(ctx, `SELECT revision FROM month_revisions
		WHERE owner_id = ? AND month_id = ?`, ownerID, monthID).Scan(&revision)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return revision, err
}

func queryStrings(ctx context.Context, q queryer, query string, args ...any) ([]string, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var values []string
	for rows.Next() {
		var value string
		if err := rows.Scan(&value); err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, rows.Err()
}

func hashText(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func joinStrings(values []string) string {
	out := ""
	for _, value := range values {
		out += value + ";"
	}
	return out
}

type stringsBuilder struct{ value string }

func (b *stringsBuilder) WriteString(value string) { b.value += value }
func (b *stringsBuilder) String() string           { return b.value }
