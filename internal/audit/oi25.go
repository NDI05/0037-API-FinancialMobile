// Package audit contains read-only reconciliation reports over an existing Finance Mobile
// database. Every function opens no write transaction and never mutates a row; corrections belong
// to a separately authorized migration or operator action.
package audit

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sort"
	"strings"

	"github.com/pam/recap/backend-go/internal/crypto"
)

// OI25Candidate is one imported transaction whose ledger amount is still the principal while its
// sealed audit attributes prove a larger validated total. The proposed amount is totalMinor.
type OI25Candidate struct {
	TransactionID       string `json:"transactionId"`
	MonthID             string `json:"monthId"`
	Direction           string `json:"direction"`
	ParserVersion       string `json:"parserVersion"`
	CurrentAmountMinor  int64  `json:"currentAmountMinor"`
	PrincipalMinor      int64  `json:"principalMinor"`
	FeeMinor            int64  `json:"feeMinor"`
	TotalMinor          int64  `json:"totalMinor"`
	ProposedAmountMinor int64  `json:"proposedAmountMinor"`
}

// OI25Excluded records a row that has some OI-25 evidence but cannot be corrected automatically.
// The reason is stable so operators can group the follow-up without reading merchant text.
type OI25Excluded struct {
	TransactionID string `json:"transactionId"`
	MonthID       string `json:"monthId"`
	ParserVersion string `json:"parserVersion"`
	Reason        string `json:"reason"`
}

// NullBankGroup counts legacy rows that have no trustworthy bank mapping. The audit never guesses
// a bank from the description, merchant, or destination bank mentioned in an email.
type NullBankGroup struct {
	Source        string `json:"source"`
	ParserVersion string `json:"parserVersion"`
	Direction     string `json:"direction"`
	Count         int    `json:"count"`
}

// MonthImpact estimates how many cached aggregates would change after an authorized correction.
// Cache rows are only counted, never rewritten: changing an amount bumps the month revision, which
// invalidates the deterministic summary and any analysis generated from the old revision.
type MonthImpact struct {
	MonthID            string `json:"monthId"`
	CandidateCount     int    `json:"candidateCount"`
	DeltaMinor         int64  `json:"deltaMinor"`
	AffectedSummaries  int    `json:"affectedSummaries"`
	AffectedAnalyses   int    `json:"affectedAnalyses"`
	AffectedOwnerMonth int    `json:"affectedOwnerMonths"`
}

// OI25Report is the complete read-only result. Counts are safe to publish; transaction ids are
// opaque internal identifiers and no description, merchant, email, or account text is included.
type OI25Report struct {
	Scanned           int             `json:"scanned"`
	CandidateCount    int             `json:"candidateCount"`
	ExcludedCount     int             `json:"excludedCount"`
	NullBankCount     int             `json:"nullBankCount"`
	Candidates        []OI25Candidate `json:"candidates"`
	Excluded          []OI25Excluded  `json:"excluded"`
	NullBankGroups    []NullBankGroup `json:"nullBankGroups"`
	ImpactByMonth     []MonthImpact   `json:"impactByMonth"`
	AffectedSummaries int             `json:"affectedSummaries"`
	AffectedAnalyses  int             `json:"affectedAnalyses"`
	Notes             []string        `json:"notes"`
}

const (
	reasonMissingEvidence   = "missing_evidence"
	reasonInvalidValues     = "invalid_values"
	reasonInconsistentTotal = "inconsistent_total"
	reasonAmountBasis       = "unknown_amount_basis"
	reasonAmountMismatch    = "stored_amount_is_not_principal_or_total"
	reasonDecryptFailed     = "sensitive_payload_unreadable"
)

// RunOI25 scans imported EMAIL transactions and reports principal-priced legacy rows without
// writing anything. The caller supplies the data key; each row's own key_version is used for AAD.
func RunOI25(ctx context.Context, db *sql.DB, dataKey []byte) (OI25Report, error) {
	if len(dataKey) != 32 {
		return OI25Report{}, errors.New("data key must be 32 bytes")
	}
	report := OI25Report{
		Candidates: []OI25Candidate{}, Excluded: []OI25Excluded{},
		NullBankGroups: []NullBankGroup{}, ImpactByMonth: []MonthImpact{},
		Notes: []string{
			"read-only audit: no row is updated, inserted, or deleted",
			"a correction must be a separately authorized idempotent migration",
			"changing an amount bumps the month revision; summaries and analyses are regenerated, not rewritten here",
		},
	}

	rows, err := db.QueryContext(ctx, `SELECT id, owner_id, month_id, direction, amount_minor,
		COALESCE(parser_version, ''), sensitive_ciphertext, sensitive_iv, sensitive_tag, key_version
		FROM transactions WHERE source = 'EMAIL' ORDER BY owner_id, month_id, id`)
	if err != nil {
		return OI25Report{}, err
	}
	defer rows.Close()

	type monthKey struct{ ownerID, monthID string }
	impact := map[monthKey]int64{}
	for rows.Next() {
		var (
			id, ownerID, monthID, direction, parserVersion string
			amountMinor                                    int64
			ciphertext, iv, tag                            []byte
			keyVersion                                     int
		)
		if err := rows.Scan(&id, &ownerID, &monthID, &direction, &amountMinor, &parserVersion,
			&ciphertext, &iv, &tag, &keyVersion); err != nil {
			return OI25Report{}, err
		}
		report.Scanned++

		var sensitive struct {
			Attributes map[string]any `json:"attributes"`
		}
		if err := crypto.OpenJSON(crypto.Sealed{Ciphertext: ciphertext, IV: iv, Tag: tag,
			KeyVersion: keyVersion}, dataKey, ownerID, "transaction", &sensitive); err != nil {
			report.Excluded = append(report.Excluded, OI25Excluded{TransactionID: id,
				MonthID: monthID, ParserVersion: parserVersion, Reason: reasonDecryptFailed})
			continue
		}
		attrs := sensitive.Attributes
		if attrs == nil {
			continue
		}
		principal, havePrincipal := intAttribute(attrs, "principalMinor")
		fee, haveFee := intAttribute(attrs, "feeMinor")
		total, haveTotal := intAttribute(attrs, "totalMinor")
		_, haveBasis := attrs["amountBasis"]
		if !havePrincipal && !haveFee && !haveTotal && !haveBasis {
			// A row written before the audit attributes existed has no correction evidence.
			continue
		}
		if !havePrincipal || !haveFee || !haveTotal {
			report.Excluded = append(report.Excluded, OI25Excluded{TransactionID: id,
				MonthID: monthID, ParserVersion: parserVersion, Reason: reasonMissingEvidence})
			continue
		}
		if principal <= 0 || fee < 0 || total <= 0 || total > 1_000_000_000_000_000 {
			report.Excluded = append(report.Excluded, OI25Excluded{TransactionID: id,
				MonthID: monthID, ParserVersion: parserVersion, Reason: reasonInvalidValues})
			continue
		}
		if principal+fee != total {
			report.Excluded = append(report.Excluded, OI25Excluded{TransactionID: id,
				MonthID: monthID, ParserVersion: parserVersion, Reason: reasonInconsistentTotal})
			continue
		}
		basis := strings.ToUpper(strings.TrimSpace(stringAttribute(attrs, "amountBasis")))
		switch {
		case amountMinor == total:
			// Already priced at the debited total. Either a post-OI-25 row or an earlier manual
			// repair; re-running the audit must keep this out of the candidate set.
			continue
		case amountMinor != principal:
			report.Excluded = append(report.Excluded, OI25Excluded{TransactionID: id,
				MonthID: monthID, ParserVersion: parserVersion, Reason: reasonAmountMismatch})
			continue
		case basis != "" && basis != "PRINCIPAL" && basis != "TOTAL":
			report.Excluded = append(report.Excluded, OI25Excluded{TransactionID: id,
				MonthID: monthID, ParserVersion: parserVersion, Reason: reasonAmountBasis})
			continue
		case basis == "TOTAL":
			// The marker claims the total while the stored amount is the principal: contradictory
			// evidence, so the row is held rather than guessed.
			report.Excluded = append(report.Excluded, OI25Excluded{TransactionID: id,
				MonthID: monthID, ParserVersion: parserVersion, Reason: reasonAmountBasis})
			continue
		}
		report.Candidates = append(report.Candidates, OI25Candidate{
			TransactionID: id, MonthID: monthID, Direction: direction,
			ParserVersion: parserVersion, CurrentAmountMinor: amountMinor,
			PrincipalMinor: principal, FeeMinor: fee, TotalMinor: total,
			ProposedAmountMinor: total,
		})
		impact[monthKey{ownerID: ownerID, monthID: monthID}] += total - amountMinor
	}
	if err := rows.Err(); err != nil {
		return OI25Report{}, err
	}
	report.CandidateCount = len(report.Candidates)
	report.ExcludedCount = len(report.Excluded)

	nullGroups, nullCount, err := nullBankGroups(ctx, db)
	if err != nil {
		return OI25Report{}, err
	}
	report.NullBankGroups = nullGroups
	report.NullBankCount = nullCount

	impactByMonth := map[string]*MonthImpact{}
	keys := make([]monthKey, 0, len(impact))
	for key := range impact {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].monthID != keys[j].monthID {
			return keys[i].monthID < keys[j].monthID
		}
		return keys[i].ownerID < keys[j].ownerID
	})
	for _, key := range keys {
		entry := impactByMonth[key.monthID]
		if entry == nil {
			entry = &MonthImpact{MonthID: key.monthID}
			impactByMonth[key.monthID] = entry
		}
		entry.CandidateCount++
		entry.DeltaMinor += impact[key]
		var summaries, analyses int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM summaries
			WHERE owner_id = ? AND month_id = ?`, key.ownerID, key.monthID).Scan(&summaries); err != nil {
			return OI25Report{}, err
		}
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM analyses
			WHERE owner_id = ? AND month_id = ?`, key.ownerID, key.monthID).Scan(&analyses); err != nil {
			return OI25Report{}, err
		}
		entry.AffectedSummaries += summaries
		entry.AffectedAnalyses += analyses
		entry.AffectedOwnerMonth++
		report.AffectedSummaries += summaries
		report.AffectedAnalyses += analyses
	}
	months := make([]string, 0, len(impactByMonth))
	for month := range impactByMonth {
		months = append(months, month)
	}
	sort.Strings(months)
	for _, month := range months {
		report.ImpactByMonth = append(report.ImpactByMonth, *impactByMonth[month])
	}
	return report, nil
}

func nullBankGroups(ctx context.Context, db *sql.DB) ([]NullBankGroup, int, error) {
	rows, err := db.QueryContext(ctx, `SELECT source, COALESCE(parser_version, ''), direction,
		COUNT(*) FROM transactions WHERE bank_id IS NULL
		GROUP BY source, COALESCE(parser_version, ''), direction
		ORDER BY COUNT(*) DESC, source, parser_version, direction`)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	groups := []NullBankGroup{}
	total := 0
	for rows.Next() {
		var group NullBankGroup
		if err := rows.Scan(&group.Source, &group.ParserVersion, &group.Direction,
			&group.Count); err != nil {
			return nil, 0, err
		}
		if group.ParserVersion == "" {
			group.ParserVersion = "(none)"
		}
		total += group.Count
		groups = append(groups, group)
	}
	return groups, total, rows.Err()
}

// intAttribute reads a JSON number without accepting floats that are not exact integers. Sealed
// attributes round-trip through encoding/json, where every number is a float64.
func intAttribute(attrs map[string]any, name string) (int64, bool) {
	value, ok := attrs[name]
	if !ok {
		return 0, false
	}
	switch typed := value.(type) {
	case int64:
		return typed, true
	case int:
		return int64(typed), true
	case float64:
		if float64(int64(typed)) != typed {
			return 0, false
		}
		return int64(typed), true
	case json.Number:
		parsed, err := typed.Int64()
		return parsed, err == nil
	default:
		return 0, false
	}
}

func stringAttribute(attrs map[string]any, name string) string {
	value, ok := attrs[name]
	if !ok {
		return ""
	}
	text, ok := value.(string)
	if !ok {
		return ""
	}
	return text
}

// Marshal renders the report deterministically for CLI output.
func (r OI25Report) Marshal() ([]byte, error) {
	return json.MarshalIndent(r, "", "  ")
}
