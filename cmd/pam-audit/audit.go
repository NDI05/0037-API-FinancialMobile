// Package main implements pam-audit, a read-only operator report for the OI-25 legacy amount
// question and the pre-bank transaction inventory.
//
// It never writes: the SQLite connection is opened with mode=ro and query_only, and every query is
// a SELECT. There is deliberately no apply mode. A real correction needs separate owner
// authorization and a reviewed, backed-up plan (see docs/reports/evidence/DATA_FOLLOWUP_2026-12-03.md).
package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/pam/recap/backend-go/internal/crypto"
	"github.com/pam/recap/backend-go/internal/store"
)

const reportSchemaVersion = 1

type Report struct {
	SchemaVersion            int             `json:"schemaVersion"`
	GeneratedAt              string          `json:"generatedAt"`
	ReadOnly                 bool            `json:"readOnly"`
	ScannedEmailTransactions int             `json:"scannedEmailTransactions"`
	Candidates               CandidateReport `json:"candidates"`
	Excluded                 ExcludedReport  `json:"excluded"`
	AlreadyAtTotal           int             `json:"alreadyAtTotal"`
	LegacyNullBank           NullBankReport  `json:"legacyNullBank"`
	Impact                   ImpactReport    `json:"impact"`
	Notes                    []string        `json:"notes"`
}

type CandidateReport struct {
	Count            int        `json:"count"`
	AmountDeltaMinor int64      `json:"amountDeltaMinor"`
	Proposals        []Proposal `json:"proposals"`
}

type Proposal struct {
	TransactionID       string `json:"transactionId"`
	OwnerRef            string `json:"ownerRef"`
	MonthID             string `json:"monthId"`
	BankID              string `json:"bankId,omitempty"`
	ParserVersion       string `json:"parserVersion,omitempty"`
	AmountBasis         string `json:"amountBasis,omitempty"`
	CurrentAmountMinor  int64  `json:"currentAmountMinor"`
	ProposedAmountMinor int64  `json:"proposedAmountMinor"`
}

type ExcludedReport struct {
	Count   int           `json:"count"`
	Reasons []ReasonCount `json:"reasons"`
	Rows    []ExcludedRow `json:"rows"`
}

type ReasonCount struct {
	Reason string `json:"reason"`
	Count  int    `json:"count"`
}

type ExcludedRow struct {
	TransactionID string `json:"transactionId"`
	OwnerRef      string `json:"ownerRef"`
	MonthID       string `json:"monthId"`
	Reason        string `json:"reason"`
}

type NullBankReport struct {
	Count  int             `json:"count"`
	Groups []NullBankGroup `json:"groups"`
}

type NullBankGroup struct {
	Source            string `json:"source"`
	ParserVersion     string `json:"parserVersion"`
	FingerprintPrefix string `json:"fingerprintPrefix"`
	Count             int    `json:"count"`
}

type ImpactReport struct {
	Months []ImpactMonth `json:"months"`
	Note   string        `json:"note"`
}

type ImpactMonth struct {
	OwnerRef         string `json:"ownerRef"`
	MonthID          string `json:"monthId"`
	CandidateCount   int    `json:"candidateCount"`
	AmountDeltaMinor int64  `json:"amountDeltaMinor"`
	CurrentRevision  int    `json:"currentRevision"`
	AnalysesAffected int    `json:"analysesAffected"`
}

type scanRow struct {
	id            string
	ownerID       string
	monthID       string
	bankID        sql.NullString
	parserVersion sql.NullString
	fingerprint   string
	amountMinor   int64
	ciphertext    []byte
	iv            []byte
	tag           []byte
	keyVersion    int
}

// RunAudit reads the database and returns the deterministic report. The caller supplies the data
// key; the database is expected to be opened read-only by OpenReadOnly.
func RunAudit(ctx context.Context, db *sql.DB, dataKey []byte, keyVersion int,
	now time.Time) (Report, error) {
	if len(dataKey) == 0 {
		return Report{}, errors.New("data key is required")
	}
	report := Report{
		SchemaVersion:  reportSchemaVersion,
		GeneratedAt:    now.UTC().Format(time.RFC3339),
		ReadOnly:       true,
		Candidates:     CandidateReport{Proposals: []Proposal{}},
		Excluded:       ExcludedReport{Reasons: []ReasonCount{}, Rows: []ExcludedRow{}},
		LegacyNullBank: NullBankReport{Groups: []NullBankGroup{}},
		Impact: ImpactReport{Months: []ImpactMonth{},
			Note: "Changing amount_minor changes the owner/month revision and therefore the analysis " +
				"dependency hash. Analyses are not rewritten by this audit; existing rows must be " +
				"treated as stale and regenerated after an authorized correction."},
		Notes: []string{
			"Read-only audit. No apply mode and no database writes.",
			"Owner IDs are replaced with a stable short hash; descriptions, merchants and email " +
				"addresses are never printed.",
			"Legacy NULL bank ids are reported as-is; no bank mapping is guessed.",
		},
	}
	rows, err := db.QueryContext(ctx, `SELECT id, owner_id, month_id, bank_id, parser_version,
		fingerprint, amount_minor, sensitive_ciphertext, sensitive_iv, sensitive_tag, key_version
		FROM transactions
		WHERE source = 'EMAIL' AND deleted_at IS NULL
		ORDER BY owner_id, month_id, id`)
	if err != nil {
		return Report{}, err
	}
	var scanned []scanRow
	for rows.Next() {
		var row scanRow
		if err := rows.Scan(&row.id, &row.ownerID, &row.monthID, &row.bankID,
			&row.parserVersion, &row.fingerprint, &row.amountMinor, &row.ciphertext, &row.iv,
			&row.tag, &row.keyVersion); err != nil {
			rows.Close()
			return Report{}, err
		}
		scanned = append(scanned, row)
	}
	if err := rows.Close(); err != nil {
		return Report{}, err
	}
	if err := rows.Err(); err != nil {
		return Report{}, err
	}
	report.ScannedEmailTransactions = len(scanned)

	ownerRefs := map[string]string{}
	ownerRef := func(ownerID string) string {
		if ref, ok := ownerRefs[ownerID]; ok {
			return ref
		}
		sum := sha256.Sum256([]byte("pam-audit-owner:" + ownerID))
		ref := "o_" + hex.EncodeToString(sum[:])[:12]
		ownerRefs[ownerID] = ref
		return ref
	}
	excludedReasons := map[string]int{}
	impact := map[string]*ImpactMonth{}
	for _, row := range scanned {
		sensitive, err := openSensitive(row, dataKey, keyVersion)
		if err != nil {
			report.Excluded.Count++
			excludedReasons["unreadable_payload"]++
			report.Excluded.Rows = append(report.Excluded.Rows, ExcludedRow{
				TransactionID: row.id, OwnerRef: ownerRef(row.ownerID), MonthID: row.monthID,
				Reason: "unreadable_payload",
			})
			continue
		}
		basis, principal, fee, total, evidenceOK := auditAttributes(sensitive.Attributes)
		decision, reason := decisionExcluded, ""
		if !evidenceOK {
			reason = "missing_evidence"
		} else {
			decision, reason = classifyAmount(row.amountMinor, basis, principal, fee, total)
		}
		switch decision {
		case decisionCandidate:
			report.Candidates.Count++
			delta := total - row.amountMinor
			report.Candidates.AmountDeltaMinor += delta
			report.Candidates.Proposals = append(report.Candidates.Proposals, Proposal{
				TransactionID: row.id, OwnerRef: ownerRef(row.ownerID), MonthID: row.monthID,
				BankID: row.bankID.String, ParserVersion: row.parserVersion.String,
				AmountBasis: basis, CurrentAmountMinor: row.amountMinor,
				ProposedAmountMinor: total,
			})
			key := row.ownerID + "\x00" + row.monthID
			entry := impact[key]
			if entry == nil {
				entry = &ImpactMonth{OwnerRef: ownerRef(row.ownerID), MonthID: row.monthID}
				impact[key] = entry
			}
			entry.CandidateCount++
			entry.AmountDeltaMinor += delta
		case decisionAlreadyTotal:
			report.AlreadyAtTotal++
		default:
			report.Excluded.Count++
			excludedReasons[reason]++
			report.Excluded.Rows = append(report.Excluded.Rows, ExcludedRow{
				TransactionID: row.id, OwnerRef: ownerRef(row.ownerID), MonthID: row.monthID,
				Reason: reason,
			})
		}
	}

	report.Excluded.Reasons = sortedReasonCounts(excludedReasons)
	sort.Slice(report.Candidates.Proposals, func(i, j int) bool {
		left, right := report.Candidates.Proposals[i], report.Candidates.Proposals[j]
		if left.OwnerRef != right.OwnerRef {
			return left.OwnerRef < right.OwnerRef
		}
		if left.MonthID != right.MonthID {
			return left.MonthID < right.MonthID
		}
		return left.TransactionID < right.TransactionID
	})
	sort.Slice(report.Excluded.Rows, func(i, j int) bool {
		left, right := report.Excluded.Rows[i], report.Excluded.Rows[j]
		if left.OwnerRef != right.OwnerRef {
			return left.OwnerRef < right.OwnerRef
		}
		if left.MonthID != right.MonthID {
			return left.MonthID < right.MonthID
		}
		return left.TransactionID < right.TransactionID
	})

	if err := fillImpact(ctx, db, impact, &report); err != nil {
		return Report{}, err
	}
	if err := fillNullBank(ctx, db, &report); err != nil {
		return Report{}, err
	}
	return report, nil
}

type amountDecision int

const (
	decisionExcluded amountDecision = iota
	decisionCandidate
	decisionAlreadyTotal
)

// classifyAmount is the candidate rule. It requires positive, integral evidence and an exact
// total = principal + fee. Missing evidence and inconsistent evidence are excluded, never guessed.
func classifyAmount(amount int64, basis string, principal, fee, total int64) (amountDecision, string) {
	if principal <= 0 || fee < 0 || total <= 0 {
		return decisionExcluded, "invalid_evidence"
	}
	if total != principal+fee {
		return decisionExcluded, "inconsistent_evidence"
	}
	switch basis {
	case "", "PRINCIPAL", "TOTAL":
	default:
		return decisionExcluded, "unknown_amount_basis"
	}
	if amount == total {
		return decisionAlreadyTotal, ""
	}
	if amount != principal {
		return decisionExcluded, "amount_mismatch"
	}
	if basis == "TOTAL" {
		// The row claims total basis but still stores the principal, so the evidence contradicts
		// itself. Do not rewrite it on this audit's authority.
		return decisionExcluded, "inconsistent_evidence"
	}
	return decisionCandidate, ""
}

func auditAttributes(attributes map[string]any) (basis string, principal, fee, total int64, ok bool) {
	if attributes == nil {
		return "", 0, 0, 0, false
	}
	if raw, exists := attributes["amountBasis"]; exists {
		text, isText := raw.(string)
		if !isText {
			return "", 0, 0, 0, false
		}
		basis = strings.ToUpper(strings.TrimSpace(text))
	}
	principal, okPrincipal := minorNumber(attributes["principalMinor"])
	fee, okFee := minorNumber(attributes["feeMinor"])
	total, okTotal := minorNumber(attributes["totalMinor"])
	if !okPrincipal || !okFee || !okTotal {
		return basis, 0, 0, 0, false
	}
	return basis, principal, fee, total, true
}

func minorNumber(value any) (int64, bool) {
	switch number := value.(type) {
	case float64:
		if math.IsNaN(number) || math.IsInf(number, 0) || math.Trunc(number) != number ||
			number < 0 || number > 1_000_000_000_000_000 {
			return 0, false
		}
		return int64(number), true
	case int64:
		if number < 0 || number > 1_000_000_000_000_000 {
			return 0, false
		}
		return number, true
	case int:
		if number < 0 || int64(number) > 1_000_000_000_000_000 {
			return 0, false
		}
		return int64(number), true
	case json.Number:
		parsed, err := number.Int64()
		if err != nil || parsed < 0 || parsed > 1_000_000_000_000_000 {
			return 0, false
		}
		return parsed, true
	default:
		return 0, false
	}
}

func openSensitive(row scanRow, dataKey []byte, keyVersion int) (store.TransactionSensitive, error) {
	var sensitive store.TransactionSensitive
	version := row.keyVersion
	if version == 0 {
		version = keyVersion
	}
	err := crypto.OpenJSON(crypto.Sealed{
		Ciphertext: row.ciphertext, IV: row.iv, Tag: row.tag, KeyVersion: version,
	}, dataKey, row.ownerID, "transaction", &sensitive)
	return sensitive, err
}

func sortedReasonCounts(counts map[string]int) []ReasonCount {
	reasons := make([]ReasonCount, 0, len(counts))
	for reason, count := range counts {
		reasons = append(reasons, ReasonCount{Reason: reason, Count: count})
	}
	sort.Slice(reasons, func(i, j int) bool { return reasons[i].Reason < reasons[j].Reason })
	return reasons
}

func fillImpact(ctx context.Context, db *sql.DB, impact map[string]*ImpactMonth,
	report *Report) error {
	report.Impact.Months = make([]ImpactMonth, 0, len(impact))
	for key, entry := range impact {
		// The map key keeps the raw owner id only in memory; the report stores OwnerRef.
		parts := strings.SplitN(key, "\x00", 2)
		if len(parts) != 2 {
			continue
		}
		ownerID, monthID := parts[0], parts[1]
		if err := db.QueryRowContext(ctx, `SELECT COALESCE((SELECT revision FROM month_revisions
			WHERE owner_id = ? AND month_id = ?), 0)`, ownerID, monthID).
			Scan(&entry.CurrentRevision); err != nil {
			return err
		}
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM analyses
			WHERE owner_id = ? AND month_id = ?`, ownerID, monthID).
			Scan(&entry.AnalysesAffected); err != nil {
			return err
		}
		report.Impact.Months = append(report.Impact.Months, *entry)
	}
	sort.Slice(report.Impact.Months, func(i, j int) bool {
		left, right := report.Impact.Months[i], report.Impact.Months[j]
		if left.OwnerRef != right.OwnerRef {
			return left.OwnerRef < right.OwnerRef
		}
		return left.MonthID < right.MonthID
	})
	return nil
}

func fillNullBank(ctx context.Context, db *sql.DB, report *Report) error {
	rows, err := db.QueryContext(ctx, `SELECT source, COALESCE(parser_version, ''), fingerprint
		FROM transactions WHERE bank_id IS NULL AND deleted_at IS NULL
		ORDER BY source, parser_version, fingerprint`)
	if err != nil {
		return err
	}
	defer rows.Close()
	type groupKey struct{ source, parser, prefix string }
	counts := map[groupKey]int{}
	total := 0
	for rows.Next() {
		var source, parser, fingerprint string
		if err := rows.Scan(&source, &parser, &fingerprint); err != nil {
			return err
		}
		prefix := fingerprint
		if len(prefix) > 8 {
			prefix = prefix[:8]
		}
		if parser == "" {
			parser = "(none)"
		}
		counts[groupKey{source: source, parser: parser, prefix: prefix}]++
		total++
	}
	if err := rows.Err(); err != nil {
		return err
	}
	report.LegacyNullBank.Count = total
	for key, count := range counts {
		report.LegacyNullBank.Groups = append(report.LegacyNullBank.Groups, NullBankGroup{
			Source: key.source, ParserVersion: key.parser, FingerprintPrefix: key.prefix,
			Count: count,
		})
	}
	sort.Slice(report.LegacyNullBank.Groups, func(i, j int) bool {
		left, right := report.LegacyNullBank.Groups[i], report.LegacyNullBank.Groups[j]
		if left.Source != right.Source {
			return left.Source < right.Source
		}
		if left.ParserVersion != right.ParserVersion {
			return left.ParserVersion < right.ParserVersion
		}
		return left.FingerprintPrefix < right.FingerprintPrefix
	})
	return nil
}

// OpenReadOnly opens an isolated SQLite file without any migration or write path. The database must
// already exist; a missing path is an error, not a new empty database.
func OpenReadOnly(path string) (*sql.DB, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, errors.New("database path is required")
	}
	dsn := fmt.Sprintf("file:%s?mode=ro&_pragma=query_only(1)&_pragma=busy_timeout(5000)", path)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}
