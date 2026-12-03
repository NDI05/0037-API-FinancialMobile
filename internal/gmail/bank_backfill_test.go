package gmail

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/pam/recap/backend-go/internal/store"
)

// seedLateBankActivation reproduces an older account: every rolling-window month completed for the
// banks that existed then, while Jago's source was held. It returns with Jago activated and only
// 2026-11 still missing Jago coverage, so exactly one bank rescan is due.
func seedLateBankActivation(t *testing.T, maxPages int) (*syncFixture, string, string) {
	t.Helper()
	ctx := context.Background()
	f := newPollingFixture(t, 12)
	if maxPages > 0 {
		f.Service.Settings.MaxPagesPerRun = maxPages
	}
	setJagoSourceEnabled(t, f, false)
	if _, _, err := f.Store.AddUserBank(ctx, f.Owner,
		store.BankSelection{CatalogID: "bank_jago"}); err != nil {
		t.Fatal(err)
	}
	f.connect(t, "100")
	setFixtureDomains(t, f.Store, "bank_mandiri", "bankmandiri.co.id.example")
	setFixtureDomains(t, f.Store, "bank_jago", "jago.com.example")
	jagoID := userBankID(t, f.Store, f.Owner, "bank_jago")
	mandiriID := userBankID(t, f.Store, f.Owner, "bank_mandiri")
	for _, month := range f.Service.backfillMonths(f.Now) {
		start, end := monthWindow(month)
		job, err := f.Store.EnsureGmailBackfillJob(ctx, f.Owner, month, start, end, f.Now)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.Store.FinishGmailSyncJob(ctx, f.Owner, job.ID, "COMPLETE", "", f.Now); err != nil {
			t.Fatal(err)
		}
		seedGmailCoverage(t, f, month, mandiriID, "COMPLETE")
		if month != "2026-11" {
			seedGmailCoverage(t, f, month, jagoID, "EMPTY")
		}
	}
	setJagoSourceEnabled(t, f, true)
	return f, jagoID, mandiriID
}

// jagoFixtureInWindow moves the audited 30 November fixture to 20 November. The test clock is
// 24 November, and an event dated in the future is correctly rejected as outside retention.
func jagoFixtureInWindow(t *testing.T, name string) []byte {
	t.Helper()
	raw := loadV03FixtureRaw(t, name)
	return bytes.ReplaceAll(raw, []byte("30 November 2026"), []byte("20 November 2026"))
}

func seedGmailCoverage(t *testing.T, f *syncFixture, monthID, bankID, state string) {
	t.Helper()
	jobID := "job_seed_" + strings.ReplaceAll(monthID, "-", "_") + "_" + bankID + "_" + state
	if _, err := f.Store.DB.Exec(`INSERT INTO import_jobs
		(id, owner_id, month_id, state, template_version, started_at)
		VALUES (?, ?, ?, ?, 'gmail-multi-source-v1', ?) ON CONFLICT(id) DO NOTHING`,
		jobID, f.Owner, monthID, state, f.Now.UTC().Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Store.DB.Exec(`INSERT INTO import_job_banks
		(owner_id, job_id, bank_id, state, updated_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(owner_id, job_id, bank_id) DO UPDATE SET state = excluded.state`,
		f.Owner, jobID, bankID, state, f.Now.UTC().Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
}

// An older account completed its rolling-window backfill before Jago was activated. Activating
// the source must schedule a bank-scoped Jago rescan: only Jago's domains are queried, only Jago
// is tracked on the import job, the history cursor and the other banks' coverage stay untouched,
// and a replay/restart does not create a second job.
func TestLateBankActivationSchedulesScopedRescanOnce(t *testing.T) {
	ctx := context.Background()
	f, jagoID, mandiriID := seedLateBankActivation(t, 0)
	connection := f.connection(t)

	// A Mandiri message inside the returned page is a decoy: the scoped gate must reject it even
	// if the provider ignores the from: filter.
	f.Provider.Pages = []MessageList{{Messages: []MessageRef{
		{ID: "jago-late-transfer"}, {ID: "decoy-mandiri"},
	}}}
	f.Provider.RawByID = map[string]RawMessage{
		"jago-late-transfer": {ID: "jago-late-transfer",
			Raw: jagoFixtureInWindow(t, "jago-transfer-thank-you-opening.eml")},
		"decoy-mandiri": {ID: "decoy-mandiri", Raw: loadV03FixtureRaw(t, "mandiri-qris.eml")},
	}
	if _, err := f.Service.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if len(f.Provider.ListQueries) != 1 {
		t.Fatalf("bank rescan list calls = %d, want 1: %#v", len(f.Provider.ListQueries),
			f.Provider.ListQueries)
	}
	query := f.Provider.ListQueries[0]
	if !strings.Contains(query, "from:jago.com.example") ||
		strings.Contains(query, "bankmandiri.co.id.example") {
		t.Fatalf("bank rescan query is not Jago-only: %q", query)
	}
	if got := f.transactionCount(t); got != 1 {
		t.Fatalf("transactions after bank rescan = %d, want 1 Jago row", got)
	}
	var bankID, methodCode string
	if err := f.Store.DB.QueryRowContext(ctx, `SELECT COALESCE(bank_id, ''), COALESCE(method_code, '')
		FROM transactions WHERE owner_id = ?`, f.Owner).Scan(&bankID, &methodCode); err != nil {
		t.Fatal(err)
	}
	if bankID != jagoID || methodCode != store.MethodTransfer {
		t.Fatalf("Jago rescan row = bank %q method %q", bankID, methodCode)
	}
	if after := f.connection(t); after.HistoryCursor != connection.HistoryCursor {
		t.Fatalf("bank rescan changed history cursor: %q -> %q", connection.HistoryCursor,
			after.HistoryCursor)
	}

	var normalJobs, bankJobs int
	if err := f.Store.DB.QueryRowContext(ctx, `SELECT
		COALESCE(SUM(CASE WHEN bank_id IS NULL THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN bank_id = ? THEN 1 ELSE 0 END), 0)
		FROM gmail_sync_jobs WHERE owner_id = ? AND kind = 'BACKFILL'`,
		jagoID, f.Owner).Scan(&normalJobs, &bankJobs); err != nil {
		t.Fatal(err)
	}
	if normalJobs != len(f.Service.backfillMonths(f.Now)) || bankJobs != 1 {
		t.Fatalf("jobs normal=%d bank=%d, want %d/1", normalJobs, bankJobs,
			len(f.Service.backfillMonths(f.Now)))
	}
	var jagoImportJobID string
	if err := f.Store.DB.QueryRowContext(ctx, `SELECT jb.job_id
		FROM import_job_banks jb
		JOIN import_jobs j ON j.owner_id = jb.owner_id AND j.id = jb.job_id
		WHERE jb.owner_id = ? AND j.month_id = '2026-11' AND jb.bank_id = ?
		  AND j.template_version <> ?
		ORDER BY j.started_at DESC, j.rowid DESC LIMIT 1`,
		f.Owner, jagoID, store.GmailIncrementalImportTemplateVersion).
		Scan(&jagoImportJobID); err != nil {
		t.Fatal(err)
	}
	var scopedJobBanks int
	var scopedBank string
	if err := f.Store.DB.QueryRowContext(ctx, `SELECT COUNT(*), MIN(bank_id)
		FROM import_job_banks WHERE owner_id = ? AND job_id = ?`, f.Owner, jagoImportJobID).
		Scan(&scopedJobBanks, &scopedBank); err != nil {
		t.Fatal(err)
	}
	if scopedJobBanks != 1 || scopedBank != jagoID {
		t.Fatalf("bank rescan tracked %d banks (%s), want only Jago %s", scopedJobBanks,
			scopedBank, jagoID)
	}
	for catalog, wantCoverage := range map[string]string{"bank_mandiri": "EMPTY",
		"bank_jago": "COMPLETE"} {
		summary, err := f.Store.ComputeSummaryForBank(ctx, f.Owner, "2026-11",
			userBankID(t, f.Store, f.Owner, catalog), f.Now)
		if err != nil {
			t.Fatal(err)
		}
		if summary.Coverage != wantCoverage {
			t.Fatalf("%s coverage = %s, want %s", catalog, summary.Coverage, wantCoverage)
		}
	}
	if summary, err := f.Store.ComputeSummaryForBank(ctx, f.Owner, "2026-11", mandiriID,
		f.Now); err != nil || summary.TransactionCount != 0 {
		t.Fatalf("Mandiri summary after Jago rescan = %#v err=%v", summary, err)
	}

	// Replay on the same coordinator and a fresh service instance must both be no-ops.
	beforeCalls := f.Provider.ListCalls
	if _, err := f.Service.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	restarted := NewService(f.Store, f.Provider, f.OAuth, f.Service.Settings,
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	restarted.Now = func() time.Time { return f.Now }
	if _, err := restarted.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if f.Provider.ListCalls != beforeCalls {
		t.Fatalf("replay/restart performed another provider scan: %d -> %d", beforeCalls,
			f.Provider.ListCalls)
	}
	var jobRows int
	if err := f.Store.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM gmail_sync_jobs
		WHERE owner_id = ? AND kind = 'BACKFILL' AND bank_id = ?`, f.Owner, jagoID).
		Scan(&jobRows); err != nil {
		t.Fatal(err)
	}
	if jobRows != 1 || f.transactionCount(t) != 1 {
		t.Fatalf("replay/restart jobs=%d transactions=%d, want 1/1", jobRows,
			f.transactionCount(t))
	}
}

// A bounded bank rescan (MaxPagesPerRun=1) must resume the same job with its page token instead of
// creating a second job or dropping the remaining page.
func TestBankRescanResumesSameJobAcrossRestart(t *testing.T) {
	ctx := context.Background()
	f, jagoID, _ := seedLateBankActivation(t, 1)
	f.Provider.Pages = []MessageList{
		{Messages: []MessageRef{{ID: "jago-page-1"}}, NextPageToken: "jago-page-2"},
		{Messages: []MessageRef{{ID: "jago-page-2"}}},
	}
	f.Provider.RawByID = map[string]RawMessage{
		"jago-page-1": {ID: "jago-page-1",
			Raw: jagoFixtureInWindow(t, "jago-transfer-thank-you-opening.eml")},
		"jago-page-2": {ID: "jago-page-2",
			Raw: jagoFixtureInWindow(t, "jago-transfer-opening-sentence.eml")},
	}
	if _, err := f.Service.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	bankJobID := func() string {
		t.Helper()
		var id string
		if err := f.Store.DB.QueryRowContext(ctx, `SELECT id FROM gmail_sync_jobs
			WHERE owner_id = ? AND kind = 'BACKFILL' AND bank_id = ?`, f.Owner, jagoID).
			Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}()
	var state string
	if err := f.Store.DB.QueryRowContext(ctx, `SELECT state
		FROM gmail_sync_jobs WHERE id = ?`, bankJobID).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if state != "RUNNING" {
		t.Fatalf("first bounded bank run state = %s, want RUNNING", state)
	}
	if got := f.transactionCount(t); got != 1 {
		t.Fatalf("transactions after first bank page = %d, want 1", got)
	}

	restarted := NewService(f.Store, f.Provider, f.OAuth, f.Service.Settings,
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	restarted.Now = func() time.Time { return f.Now }
	restarted.Settings.MaxPagesPerRun = 1
	if _, err := restarted.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if got := f.transactionCount(t); got != 2 {
		t.Fatalf("transactions after resumed page = %d, want 2", got)
	}
	var jobs int
	var finalState string
	if err := f.Store.DB.QueryRowContext(ctx, `SELECT COUNT(*), MAX(state) FROM gmail_sync_jobs
		WHERE owner_id = ? AND kind = 'BACKFILL' AND bank_id = ?`, f.Owner, jagoID).
		Scan(&jobs, &finalState); err != nil {
		t.Fatal(err)
	}
	if jobs != 1 || finalState != "COMPLETE" {
		t.Fatalf("resumed bank jobs=%d state=%s, want 1/COMPLETE", jobs, finalState)
	}
	var resumedJobID string
	if err := f.Store.DB.QueryRowContext(ctx, `SELECT id FROM gmail_sync_jobs
		WHERE owner_id = ? AND kind = 'BACKFILL' AND bank_id = ?`, f.Owner, jagoID).
		Scan(&resumedJobID); err != nil {
		t.Fatal(err)
	}
	if resumedJobID != bankJobID {
		t.Fatalf("resume created a different job: %s -> %s", bankJobID, resumedJobID)
	}
	if _, err := restarted.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if got := f.transactionCount(t); got != 2 {
		t.Fatalf("post-complete replay transactions = %d, want 2", got)
	}
}

func setJagoSourceEnabled(t *testing.T, f *syncFixture, active bool) {
	t.Helper()
	flag := 0
	if active {
		flag = 1
	}
	if _, err := f.Store.DB.Exec(`UPDATE bank_import_sources
		SET active = ?, activated_at = CASE WHEN ? = 1 THEN '2026-12-03T17:00:00Z' ELSE NULL END
		WHERE catalog_id = 'bank_jago'`, flag, flag); err != nil {
		t.Fatal(err)
	}
}

// The bank rescan must reach the oldest retained month, not just the newest gap. An account whose
// rolling window completed before Jago was activated can still have an August gap; once the newer
// months are covered, the scheduler must open one Jago-only scan for August and leave Mandiri's
// coverage untouched.
func TestBankRescanReachesOldestRetainedMonth(t *testing.T) {
	ctx := context.Background()
	f, jagoID, mandiriID := seedLateBankActivation(t, 0)
	// seedLateBankActivation leaves November as the gap and seeds every other month for Jago.
	// Cover November and remove August so the only remaining gap is the oldest retained month.
	seedGmailCoverage(t, f, "2026-11", jagoID, "EMPTY")
	if _, err := f.Store.DB.ExecContext(ctx, `DELETE FROM import_job_banks
		WHERE owner_id = ? AND bank_id = ?
		  AND job_id IN (SELECT id FROM import_jobs WHERE owner_id = ? AND month_id = '2026-08')`,
		f.Owner, jagoID, f.Owner); err != nil {
		t.Fatal(err)
	}

	f.Provider.Pages = []MessageList{{Messages: []MessageRef{{ID: "jago-august-transfer"}}}}
	f.Provider.RawByID = map[string]RawMessage{
		"jago-august-transfer": {ID: "jago-august-transfer",
			Raw: bytes.ReplaceAll(loadV03FixtureRaw(t, "jago-transfer-thank-you-opening.eml"),
				[]byte("30 November 2026"), []byte("20 August 2026"))},
	}
	if _, err := f.Service.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if len(f.Provider.ListQueries) != 1 {
		t.Fatalf("list calls = %d, want 1: %#v", len(f.Provider.ListQueries), f.Provider.ListQueries)
	}
	if query := f.Provider.ListQueries[0]; !strings.Contains(query, "from:jago.com.example") ||
		strings.Contains(query, "bankmandiri.co.id.example") {
		t.Fatalf("August rescan query is not Jago-only: %q", query)
	}
	if got := f.transactionCount(t); got != 1 {
		t.Fatalf("transactions after August rescan = %d, want 1", got)
	}
	var monthID string
	if err := f.Store.DB.QueryRowContext(ctx, `SELECT month_id FROM transactions
		WHERE owner_id = ?`, f.Owner).Scan(&monthID); err != nil {
		t.Fatal(err)
	}
	if monthID != "2026-08" {
		t.Fatalf("rescanned transaction month = %s, want 2026-08", monthID)
	}
	var jobs int
	if err := f.Store.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM gmail_sync_jobs
		WHERE owner_id = ? AND kind = 'BACKFILL' AND month_id = '2026-08' AND bank_id = ?
		  AND state = 'COMPLETE'`, f.Owner, jagoID).Scan(&jobs); err != nil {
		t.Fatal(err)
	}
	if jobs != 1 {
		t.Fatalf("August Jago jobs = %d, want 1", jobs)
	}
	var tracked int
	if err := f.Store.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM import_job_banks jb
		JOIN import_jobs j ON j.owner_id = jb.owner_id AND j.id = jb.job_id
		WHERE jb.owner_id = ? AND j.month_id = '2026-08' AND jb.bank_id = ?`,
		f.Owner, jagoID).Scan(&tracked); err != nil {
		t.Fatal(err)
	}
	if tracked != 1 {
		t.Fatalf("August import job tracked %d Jago rows, want 1", tracked)
	}
	var mandiriState string
	if err := f.Store.DB.QueryRowContext(ctx, `SELECT jb.state FROM import_job_banks jb
		JOIN import_jobs j ON j.owner_id = jb.owner_id AND j.id = jb.job_id
		WHERE jb.owner_id = ? AND j.month_id = '2026-08' AND jb.bank_id = ?
		ORDER BY j.started_at DESC, j.rowid DESC LIMIT 1`,
		f.Owner, mandiriID).Scan(&mandiriState); err != nil {
		t.Fatal(err)
	}
	if mandiriState != "COMPLETE" {
		t.Fatalf("Mandiri August job state = %s, want COMPLETE", mandiriState)
	}

	before := f.Provider.ListCalls
	if _, err := f.Service.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if f.Provider.ListCalls != before || f.transactionCount(t) != 1 {
		t.Fatalf("replay scanned again: calls %d -> %d, transactions %d",
			before, f.Provider.ListCalls, f.transactionCount(t))
	}
}
