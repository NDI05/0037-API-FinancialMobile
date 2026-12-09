// Command pam-privacy is the operator-side privacy console for a single Finance Mobile workspace.
//
//   - schema reports the applied schema version and whether the migration 036 cancellation columns
//     exist. It is read-only and prints aggregate JSON without owner ids or row data.
//   - audit reports owner/request/Gmail state without email addresses, tokens, or owner ids.
//   - cancel withdraws exactly one PENDING deletion request (id + owner predicate) and records an
//     admin_audit row. It is dry-run by default; --apply is required for a write.
//
// The command never migrates, never enables the deletion sweep, and never touches finance rows,
// Gmail connections/tokens, or another owner. It uses store.OpenExisting, so the API/deploy must
// have applied migration 036 before --apply or a 036 readiness check can succeed.
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/pam/recap/backend-go/internal/config"
	"github.com/pam/recap/backend-go/internal/store"
)

func main() {
	if err := run(os.Args[1:], nil, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string, env map[string]string, out io.Writer) error {
	if len(args) == 0 {
		return usageError()
	}
	switch args[0] {
	case "schema":
		return runSchema(args[1:], env, out)
	case "audit":
		return runAudit(args[1:], env, out)
	case "cancel":
		return runCancel(args[1:], env, out)
	default:
		return usageError()
	}
}

func usageError() error {
	return errors.New("usage: pam-privacy schema [--require <version>] | " +
		"pam-privacy audit --owner <owner-id> [--request <request-id>] | " +
		"pam-privacy cancel --owner <owner-id> --request <request-id> " +
		"--actor <owner-id> --reason <code> [--dry-run|--apply]")
}

// --- schema ---------------------------------------------------------------------------------

// schemaReport is deliberately aggregate-only: it never includes an owner id, email, request id,
// receipt hash, or row payload. It answers just enough to gate a deploy.
type schemaReport struct {
	Mode                  string `json:"mode"`
	SchemaMigrationsTable bool   `json:"schemaMigrationsTable"`
	SchemaVersion         int    `json:"schemaVersion"`
	AppliedCount          int    `json:"appliedCount"`
	DeletionRequestsTable bool   `json:"deletionRequestsTable"`
	CancellationColumns   bool   `json:"cancellationColumns"`
	Migration036Applied   bool   `json:"migration036Applied"`
	ReadyForCancel        bool   `json:"readyForCancel"`
}

func runSchema(args []string, env map[string]string, out io.Writer) error {
	flags := flag.NewFlagSet("schema", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	require := flags.Int("require", 0, "minimum schema version that must be applied")
	if err := flags.Parse(args); err != nil {
		return fmt.Errorf("%w (usage: pam-privacy schema [--require <version>])", err)
	}
	if flags.NArg() > 0 {
		return errors.New("usage: pam-privacy schema [--require <version>]")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	data, err := openExisting(ctx, env)
	if err != nil {
		return err
	}
	defer data.Close()
	report, err := buildSchemaReport(ctx, data.DB)
	if err != nil {
		return fmt.Errorf("schema: %w", err)
	}
	if err := json.NewEncoder(out).Encode(report); err != nil {
		return err
	}
	// Print the report first so a failed gate still leaves an operator-visible aggregate.
	if *require > 0 && report.SchemaVersion < *require {
		return fmt.Errorf("schema version %d is below required %d",
			report.SchemaVersion, *require)
	}
	if *require >= 36 && !report.ReadyForCancel {
		return errors.New("schema version 36 is recorded but the cancellation columns are missing")
	}
	return nil
}

func buildSchemaReport(ctx context.Context, db *sql.DB) (schemaReport, error) {
	report := schemaReport{Mode: "schema"}
	table, err := tableExists(ctx, db, "schema_migrations")
	if err != nil {
		return report, err
	}
	report.SchemaMigrationsTable = table
	if table {
		if err := db.QueryRowContext(ctx,
			`SELECT COUNT(*), COALESCE(MAX(version), 0) FROM schema_migrations`).
			Scan(&report.AppliedCount, &report.SchemaVersion); err != nil {
			return report, err
		}
	}
	report.DeletionRequestsTable, err = tableExists(ctx, db, "deletion_requests")
	if err != nil {
		return report, err
	}
	report.CancellationColumns, err = hasCancellationColumns(ctx, db)
	if err != nil {
		return report, err
	}
	var applied036 int
	if table {
		if err := db.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM schema_migrations WHERE version = 36`).
			Scan(&applied036); err != nil {
			return report, err
		}
	}
	report.Migration036Applied = applied036 == 1 && report.CancellationColumns
	report.ReadyForCancel = report.DeletionRequestsTable &&
		report.Migration036Applied && report.CancellationColumns
	return report, nil
}

func tableExists(ctx context.Context, db *sql.DB, name string) (bool, error) {
	var count int
	if err := db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`,
		name).Scan(&count); err != nil {
		return false, err
	}
	return count == 1, nil
}

// --- audit ----------------------------------------------------------------------------------

type requestView struct {
	State        string   `json:"state"`
	RequestedAt  string   `json:"requestedAt"`
	CompletedAt  *string  `json:"completedAt"`
	CancelledAt  *string  `json:"cancelledAt"`
	CancelReason *string  `json:"cancelReason"`
	AgeHours     *float64 `json:"ageHours"`
	AgeDays      *float64 `json:"ageDays"`
}

type gmailView struct {
	Connected         bool    `json:"connected"`
	State             string  `json:"state,omitempty"`
	SyncState         string  `json:"syncState,omitempty"`
	HasRefreshToken   bool    `json:"hasRefreshToken"`
	HasHistoryCursor  bool    `json:"hasHistoryCursor"`
	WatchExpiresAt    *string `json:"watchExpiresAt"`
	LastAttemptAt     *string `json:"lastAttemptAt"`
	LastSuccessAt     *string `json:"lastSuccessAt"`
	LastSyncAt        *string `json:"lastSyncAt"`
	SyncRequestedAt   *string `json:"syncRequestedAt"`
	LastJobKind       *string `json:"lastJobKind"`
	LastJobState      *string `json:"lastJobState"`
	LastJobUpdatedAt  *string `json:"lastJobUpdatedAt"`
	LastJobFinishedAt *string `json:"lastJobFinishedAt"`
}

type auditReport struct {
	Mode                string         `json:"mode"`
	OwnerFound          bool           `json:"ownerFound"`
	OwnerStatus         string         `json:"ownerStatus,omitempty"`
	SchemaReady         bool           `json:"schemaReady"`
	PendingRequestCount int            `json:"pendingRequestCount"`
	RequestStateCounts  map[string]int `json:"requestStateCounts"`
	Requests            []requestView  `json:"requests"`
	TargetFound         *bool          `json:"targetFound,omitempty"`
	Target              *requestView   `json:"target,omitempty"`
	TargetIsOnlyPending *bool          `json:"targetIsOnlyPending,omitempty"`
	Gmail               gmailView      `json:"gmail"`
	CancelAuditCount    int            `json:"cancelAuditCount"`
	LastCancelAuditAt   *string        `json:"lastCancelAuditAt"`
}

func runAudit(args []string, env map[string]string, out io.Writer) error {
	flags := flag.NewFlagSet("audit", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	owner := flags.String("owner", "", "owner id supplied out-of-band")
	request := flags.String("request", "", "optional request id to prove the target is the only pending request")
	if err := flags.Parse(args); err != nil {
		return fmt.Errorf("%w (usage: pam-privacy audit --owner <owner-id> [--request <request-id>])", err)
	}
	if flags.NArg() > 0 || strings.TrimSpace(*owner) == "" {
		return errors.New("usage: pam-privacy audit --owner <owner-id> [--request <request-id>]")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	data, err := openExisting(ctx, env)
	if err != nil {
		return err
	}
	defer data.Close()
	report, err := buildAuditReport(ctx, data.DB, strings.TrimSpace(*owner),
		strings.TrimSpace(*request), time.Now().UTC())
	if err != nil {
		return fmt.Errorf("audit: %w", err)
	}
	return json.NewEncoder(out).Encode(report)
}

func buildAuditReport(ctx context.Context, db *sql.DB, ownerID, requestID string,
	now time.Time) (auditReport, error) {
	report := auditReport{
		Mode:               "audit",
		RequestStateCounts: map[string]int{},
		Requests:           []requestView{},
	}
	var ownerStatus string
	err := db.QueryRowContext(ctx, `SELECT status FROM users WHERE owner_id = ?`,
		ownerID).Scan(&ownerStatus)
	if errors.Is(err, sql.ErrNoRows) {
		return report, nil
	}
	if err != nil {
		return report, err
	}
	report.OwnerFound = true
	report.OwnerStatus = ownerStatus
	withCancel, err := hasCancellationColumns(ctx, db)
	if err != nil {
		return report, err
	}
	report.SchemaReady = withCancel

	rows, err := db.QueryContext(ctx, `SELECT state, COUNT(*) FROM deletion_requests
		WHERE owner_id = ? GROUP BY state`, ownerID)
	if err != nil {
		return report, err
	}
	for rows.Next() {
		var state string
		var count int
		if err := rows.Scan(&state, &count); err != nil {
			rows.Close()
			return report, err
		}
		report.RequestStateCounts[state] = count
		if state == "PENDING" {
			report.PendingRequestCount = count
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return report, err
	}

	columns := "state, requested_at, completed_at"
	if withCancel {
		columns += ", cancelled_at, cancel_reason, cancelled_by"
	}
	rows, err = db.QueryContext(ctx, `SELECT `+columns+` FROM deletion_requests
		WHERE owner_id = ? ORDER BY requested_at DESC, id DESC LIMIT 20`, ownerID)
	if err != nil {
		return report, err
	}
	for rows.Next() {
		row, err := scanRequest(rows, withCancel)
		if err != nil {
			rows.Close()
			return report, err
		}
		report.Requests = append(report.Requests, row.view(now))
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return report, err
	}

	if requestID != "" {
		found := false
		row, err := scanRequest(db.QueryRowContext(ctx, `SELECT `+columns+` FROM deletion_requests
			WHERE id = ? AND owner_id = ?`, requestID, ownerID), withCancel)
		switch {
		case err == nil:
			found = true
		case !errors.Is(err, sql.ErrNoRows):
			return report, err
		}
		report.TargetFound = &found
		if found {
			view := row.view(now)
			report.Target = &view
			onlyPending := row.State == "PENDING" && report.PendingRequestCount == 1
			report.TargetIsOnlyPending = &onlyPending
		}
	}

	gmail, err := auditGmail(ctx, db, ownerID)
	if err != nil {
		return report, err
	}
	report.Gmail = gmail

	var lastAudit sql.NullString
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*), MAX(created_at) FROM admin_audit
		WHERE target_owner_id = ? AND action = 'deletion.request.cancel'`,
		ownerID).Scan(&report.CancelAuditCount, &lastAudit); err != nil {
		return report, err
	}
	if lastAudit.Valid {
		report.LastCancelAuditAt = stringPtr(lastAudit.String)
	}
	return report, nil
}

type requestRow struct {
	State        string
	RequestedAt  string
	CompletedAt  sql.NullString
	CancelledAt  sql.NullString
	CancelReason sql.NullString
	CancelledBy  sql.NullString
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanRequest(scanner rowScanner, withCancel bool) (requestRow, error) {
	var row requestRow
	dest := []any{&row.State, &row.RequestedAt, &row.CompletedAt}
	if withCancel {
		dest = append(dest, &row.CancelledAt, &row.CancelReason, &row.CancelledBy)
	}
	return row, scanner.Scan(dest...)
}

func (row requestRow) view(now time.Time) requestView {
	view := requestView{
		State:        row.State,
		RequestedAt:  row.RequestedAt,
		CompletedAt:  nullStringPtr(row.CompletedAt),
		CancelledAt:  nullStringPtr(row.CancelledAt),
		CancelReason: nullStringPtr(row.CancelReason),
	}
	if requested, err := time.Parse(time.RFC3339Nano, row.RequestedAt); err == nil {
		hours := now.Sub(requested).Hours()
		days := hours / 24
		view.AgeHours = &hours
		view.AgeDays = &days
	}
	return view
}

func auditGmail(ctx context.Context, db *sql.DB, ownerID string) (gmailView, error) {
	var view gmailView
	var refreshToken, historyCursor int
	var watch, attempt, success, lastSync, requested sql.NullString
	err := db.QueryRowContext(ctx, `SELECT state, sync_state,
		refresh_token_ciphertext IS NOT NULL, history_cursor IS NOT NULL, watch_expires_at,
		last_attempt_at, last_success_at, last_sync_at, sync_requested_at
		FROM gmail_connections WHERE owner_id = ?`, ownerID).Scan(&view.State, &view.SyncState,
		&refreshToken, &historyCursor, &watch, &attempt, &success, &lastSync, &requested)
	if errors.Is(err, sql.ErrNoRows) {
		return view, nil
	}
	if err != nil {
		return view, err
	}
	view.Connected = true
	view.HasRefreshToken = refreshToken == 1
	view.HasHistoryCursor = historyCursor == 1
	view.WatchExpiresAt = nullStringPtr(watch)
	view.LastAttemptAt = nullStringPtr(attempt)
	view.LastSuccessAt = nullStringPtr(success)
	view.LastSyncAt = nullStringPtr(lastSync)
	view.SyncRequestedAt = nullStringPtr(requested)

	var kind, jobState, updated sql.NullString
	var finished sql.NullString
	err = db.QueryRowContext(ctx, `SELECT kind, state, updated_at, finished_at
		FROM gmail_sync_jobs WHERE owner_id = ? ORDER BY updated_at DESC, id DESC LIMIT 1`,
		ownerID).Scan(&kind, &jobState, &updated, &finished)
	if errors.Is(err, sql.ErrNoRows) {
		return view, nil
	}
	if err != nil {
		return view, err
	}
	view.LastJobKind = nullStringPtr(kind)
	view.LastJobState = nullStringPtr(jobState)
	view.LastJobUpdatedAt = nullStringPtr(updated)
	view.LastJobFinishedAt = nullStringPtr(finished)
	return view, nil
}

func hasCancellationColumns(ctx context.Context, db *sql.DB) (bool, error) {
	var count int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM pragma_table_info('deletion_requests')
		WHERE name IN ('cancelled_at', 'cancel_reason', 'cancelled_by')`).Scan(&count); err != nil {
		return false, err
	}
	return count == 3, nil
}

// --- cancel ---------------------------------------------------------------------------------

type cancelReport struct {
	Mode             string  `json:"mode"`
	SchemaReady      bool    `json:"schemaReady"`
	RequestFound     bool    `json:"requestFound"`
	PreviousState    string  `json:"previousState,omitempty"`
	RequestState     string  `json:"requestState,omitempty"`
	WouldCancel      bool    `json:"wouldCancel"`
	Changed          bool    `json:"changed"`
	AlreadyCancelled bool    `json:"alreadyCancelled"`
	AuditRowsAdded   int     `json:"auditRowsAdded"`
	CancelledAt      *string `json:"cancelledAt"`
}

func runCancel(args []string, env map[string]string, out io.Writer) error {
	flags := flag.NewFlagSet("cancel", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	owner := flags.String("owner", "", "owner id supplied out-of-band")
	request := flags.String("request", "", "exactly one deletion request id")
	actor := flags.String("actor", "", "owner id of the person approving the cancellation")
	reason := flags.String("reason", "", "lowercase machine-readable reason code, no PII")
	dryRun := flags.Bool("dry-run", false, "validate and report without writing (default)")
	apply := flags.Bool("apply", false, "perform the cancel and append the audit row")
	if err := flags.Parse(args); err != nil {
		return fmt.Errorf("%w (usage: pam-privacy cancel --owner ... --request ... --actor ... "+
			"--reason ... [--dry-run|--apply])", err)
	}
	if flags.NArg() > 0 {
		return errors.New("unexpected arguments; cancel accepts no positional arguments")
	}
	if *dryRun && *apply {
		return errors.New("--dry-run and --apply are mutually exclusive")
	}
	for name, value := range map[string]string{
		"owner": *owner, "request": *request, "actor": *actor, "reason": *reason,
	} {
		if strings.TrimSpace(value) == "" {
			return fmt.Errorf("--%s is required", name)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	data, err := openExisting(ctx, env)
	if err != nil {
		return err
	}
	defer data.Close()

	ready, err := hasCancellationColumns(ctx, data.DB)
	if err != nil {
		return err
	}
	report := cancelReport{Mode: "dry-run", SchemaReady: ready}
	if !ready {
		return errors.New("deletion_requests is missing the migration 036 cancellation columns; " +
			"deploy the API migration before cancelling")
	}

	result, err := data.CancelDeletion(ctx, store.CancelDeletionInput{
		OwnerID:   strings.TrimSpace(*owner),
		RequestID: strings.TrimSpace(*request),
		ActorID:   strings.TrimSpace(*actor),
		Reason:    strings.TrimSpace(*reason),
		Now:       time.Now().UTC(),
	}, *apply)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return errors.New("deletion request not found for this owner; nothing was changed")
		}
		return fmt.Errorf("cancel refused: %w", err)
	}
	report.RequestFound = true
	report.PreviousState = result.PreviousState
	report.RequestState = result.State
	report.WouldCancel = result.WouldCancel
	report.Changed = result.Changed
	report.AlreadyCancelled = result.AlreadyCancelled
	report.AuditRowsAdded = result.AuditRowsAdded
	if result.CancelledAt != nil {
		report.CancelledAt = stringPtr(result.CancelledAt.UTC().Format(time.RFC3339Nano))
	}
	if *apply {
		report.Mode = "apply"
	}
	return json.NewEncoder(out).Encode(report)
}

// --- shared ---------------------------------------------------------------------------------

func openExisting(ctx context.Context, env map[string]string) (*store.Store, error) {
	cfg, err := config.Load(env)
	if err != nil {
		return nil, fmt.Errorf("configuration: %w", err)
	}
	if path, local := localDatabasePath(cfg.Database.URL); local {
		if _, err := os.Stat(path); err != nil {
			return nil, fmt.Errorf("database file is not reachable: %w", err)
		}
	}
	db, err := store.OpenExisting(ctx, cfg.Database)
	if err != nil {
		return nil, fmt.Errorf("database: %w", err)
	}
	return store.New(db, cfg.DataKey, cfg.KeyVersion), nil
}

func localDatabasePath(url string) (string, bool) {
	if !strings.HasPrefix(url, "file:") {
		return "", false
	}
	raw := strings.TrimPrefix(url, "file:")
	if raw == "" || raw == ":memory:" || strings.Contains(raw, "mode=memory") {
		return "", false
	}
	if idx := strings.Index(raw, "?"); idx >= 0 {
		raw = raw[:idx]
	}
	return raw, raw != ""
}

func nullStringPtr(value sql.NullString) *string {
	if !value.Valid {
		return nil
	}
	return stringPtr(value.String)
}

func stringPtr(value string) *string {
	return &value
}
