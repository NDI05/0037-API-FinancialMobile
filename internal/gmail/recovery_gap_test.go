package gmail

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pam/recap/backend-go/internal/store"
)

// This file pins the 2026-12-05 cursor-expiry recovery gap: a 404 from messages.get (a deleted
// notification) was typed exactly like a 404 from history.list (an expired cursor), so one dead
// message aborted the whole page, requeued the job at the same page forever, and imported nothing.

// recoveryFixture is a polling owner with a finished backfill, so RunOnce only exercises the delta
// and recovery path. The coverage anchor is moved back so a recovery scan has a real window.
func recoveryFixture(t *testing.T) *syncFixture {
	t.Helper()
	f := newPollingFixture(t, 12)
	f.connect(t, "100")
	f.completeBackfill(t)
	setCoverageStart(t, f, f.Now.Add(-72*time.Hour))
	return f
}

func setCoverageStart(t *testing.T, f *syncFixture, at time.Time) {
	t.Helper()
	stamp := at.UTC().Format(time.RFC3339)
	if _, err := f.Store.DB.Exec(`UPDATE gmail_connections SET last_success_at = ?,
		connected_at = ? WHERE owner_id = ?`, stamp, stamp, f.Owner); err != nil {
		t.Fatal(err)
	}
}

func expiredHistory() error {
	return &APIError{Status: 404, Code: "history_expired", Expired: true}
}

func answerHistory(firstExpired bool, page HistoryPage) func(context.Context, string, string) (HistoryPage, error) {
	calls := 0
	return func(context.Context, string, string) (HistoryPage, error) {
		calls++
		if firstExpired && calls == 1 {
			return HistoryPage{}, expiredHistory()
		}
		return page, nil
	}
}

// queryAfter extracts the unix `after:` bound from a recovery query.
func queryAfter(t *testing.T, query string) int64 {
	t.Helper()
	index := strings.Index(query, "after:")
	if index < 0 {
		t.Fatalf("query has no after bound: %q", query)
	}
	rest := query[index+len("after:"):]
	if space := strings.IndexByte(rest, ' '); space >= 0 {
		rest = rest[:space]
	}
	seconds, err := strconv.ParseInt(rest, 10, 64)
	if err != nil {
		t.Fatalf("after bound %q is not unix seconds: %v", rest, err)
	}
	return seconds
}

func skippedReasons(t *testing.T, f *syncFixture) map[string]int {
	t.Helper()
	rows, err := f.Store.DB.Query(`SELECT reason_code, COUNT(*) FROM import_skipped
		WHERE owner_id = ? GROUP BY reason_code`, f.Owner)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	reasons := map[string]int{}
	for rows.Next() {
		var reason string
		var count int
		if err := rows.Scan(&reason, &count); err != nil {
			t.Fatal(err)
		}
		reasons[reason] = count
	}
	return reasons
}

func openDeltaJob(t *testing.T, f *syncFixture) (jobID, state, code string) {
	t.Helper()
	if err := f.Store.DB.QueryRow(`SELECT id, state, COALESCE(last_error_code, '')
		FROM gmail_sync_jobs WHERE owner_id = ? AND kind = 'DELTA'
		ORDER BY created_at DESC, rowid DESC LIMIT 1`, f.Owner).Scan(&jobID, &state, &code); err != nil {
		t.Fatal(err)
	}
	return jobID, state, code
}

// A success stamp written by an unrelated no-op tick must never move the recovery window forward.
// The durable anchor is the last delta that completed with no error, so the scan still starts there.
func TestRecoveryStartIgnoresNoopSuccessStamp(t *testing.T) {
	ctx := context.Background()
	f := recoveryFixture(t)
	anchor := f.Now.Add(-72 * time.Hour)
	job, err := f.Store.EnsureGmailDeltaJob(ctx, f.Owner, anchor, anchor, anchor)
	if err != nil {
		t.Fatal(err)
	}
	if job, err = f.Store.StartGmailSyncJob(ctx, f.Owner, job.ID, anchor); err != nil {
		t.Fatal(err)
	}
	if err := f.Store.CompleteGmailDelta(ctx, job, "700", time.Time{}, anchor); err != nil {
		t.Fatal(err)
	}
	// Simulate the old poison: a bounded/no-op tick stamped last_success_at "now" without importing.
	if _, err := f.Store.DB.Exec(`UPDATE gmail_connections SET history_cursor = '100',
		last_success_at = ?, connected_at = ? WHERE owner_id = ?`,
		f.Now.UTC().Format(time.RFC3339), f.Now.Add(-100*time.Hour).UTC().Format(time.RFC3339),
		f.Owner); err != nil {
		t.Fatal(err)
	}
	f.Provider.OnHistory = answerHistory(true, HistoryPage{LatestHistoryID: "900"})
	f.Provider.OnList = func(context.Context, string, string) (MessageList, error) {
		return MessageList{}, nil
	}
	if err := f.Service.runDelta(ctx, f.connection(t), "access-1"); err != nil {
		t.Fatal(err)
	}
	if len(f.Provider.ListQueries) == 0 {
		t.Fatal("recovery made no list call")
	}
	want := anchor.Add(-time.Second).Unix()
	if got := queryAfter(t, f.Provider.ListQueries[0]); got != want {
		t.Fatalf("recovery started at %d, want the durable anchor %d (not the poisoned stamp)",
			got, want)
	}
}

// A success stamp can be written by work that never verified the cursor (a backfill month, or a
// source-gate close). With no completed DELTA in the job log, that stamp is not coverage: the scan
// must start at connected_at (clamped by retention) instead of trusting the recent stamp and
// skipping the retained backlog.
func TestRecoveryStartFallsBackToConnectedAtWhenSuccessStampIsPoisoned(t *testing.T) {
	ctx := context.Background()
	f := recoveryFixture(t)
	connected := f.Now.Add(-90 * 24 * time.Hour)
	if _, err := f.Store.DB.Exec(`DELETE FROM gmail_sync_jobs WHERE owner_id = ? AND kind = 'DELTA'`,
		f.Owner); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Store.DB.Exec(`UPDATE gmail_connections SET last_success_at = ?,
		connected_at = ? WHERE owner_id = ?`, f.Now.UTC().Format(time.RFC3339),
		connected.UTC().Format(time.RFC3339), f.Owner); err != nil {
		t.Fatal(err)
	}
	f.Provider.OnHistory = answerHistory(true, HistoryPage{LatestHistoryID: "900"})
	f.Provider.OnList = func(context.Context, string, string) (MessageList, error) {
		return MessageList{}, nil
	}
	if err := f.Service.runDelta(ctx, f.connection(t), "access-1"); err != nil {
		t.Fatal(err)
	}
	if len(f.Provider.ListQueries) == 0 {
		t.Fatal("recovery made no list call")
	}
	want := connected.Unix()
	if got := queryAfter(t, f.Provider.ListQueries[0]); got != want {
		t.Fatalf("recovery started at %d, want connected_at %d (not the unverified success stamp)",
			got, want)
	}
}

// Closing an open delta because the owner has no eligible source is bookkeeping, not a sync. It
// must not stamp last_success_at or last_sync_at: the status screen would otherwise report a
// successful Gmail sync for a tick that made no provider call at all.
func TestNoEligibleSourceCloseDoesNotStampSyncSuccess(t *testing.T) {
	ctx := context.Background()
	f := newPollingFixture(t, 1)
	f.connect(t, "100")
	before := f.connection(t)
	if _, err := f.Store.DB.Exec(`DELETE FROM user_banks WHERE owner_id = ?`, f.Owner); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Store.EnsureGmailDeltaJob(ctx, f.Owner, f.Now.Add(-48*time.Hour), f.Now, f.Now); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Service.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	after := f.connection(t)
	if after.SyncState != "idle" {
		t.Fatalf("sync state = %q, want idle", after.SyncState)
	}
	if !after.LastSuccessAt.Equal(before.LastSuccessAt) {
		t.Fatalf("no-source close advanced last_success_at: %s -> %s", before.LastSuccessAt,
			after.LastSuccessAt)
	}
	if !after.LastSyncAt.Equal(before.LastSyncAt) {
		t.Fatalf("no-source close advanced last_sync_at: %s -> %s", before.LastSyncAt,
			after.LastSyncAt)
	}
	if job, open, err := f.Store.OpenGmailDeltaJob(ctx, f.Owner); err != nil || open {
		t.Fatalf("delta job left open: %v err=%v", job.ID, err)
	}
}

// A legacy recovery token has no sealed window bounds, so its Gmail page token belongs to another
// query. The worker must restart the scan with an empty page token instead of replaying it.
func TestLegacyRecoveryTokenRestartsInsteadOfReusingStalePageToken(t *testing.T) {
	ctx := context.Background()
	f := recoveryFixture(t)
	job, err := f.Store.EnsureGmailDeltaJob(ctx, f.Owner, f.Now.Add(-48*time.Hour), f.Now, f.Now)
	if err != nil {
		t.Fatal(err)
	}
	if job, err = f.Store.StartGmailSyncJob(ctx, f.Owner, job.ID, f.Now); err != nil {
		t.Fatal(err)
	}
	if err := f.Store.CheckpointGmailSyncJob(ctx, f.Owner, job.ID,
		"recover:v1:2026-11:800:stale-page-token", 0, 0, 0, 0, 0, f.Now); err != nil {
		t.Fatal(err)
	}
	f.Provider.OnHistory = answerHistory(false, HistoryPage{LatestHistoryID: "900"})
	tokens := []string{}
	f.Provider.OnList = func(_ context.Context, _ string, token string) (MessageList, error) {
		tokens = append(tokens, token)
		return MessageList{}, nil
	}
	if err := f.Service.runDelta(ctx, f.connection(t), "access-1"); err != nil {
		t.Fatal(err)
	}
	if len(tokens) == 0 || tokens[0] != "" {
		t.Fatalf("legacy page token was replayed: %v", tokens)
	}
}

// One deleted notification inside the retained backlog must be counted as a typed skip and must not
// abort the page, the job, or the next tick.
func TestRecoverySkipsDeletedMessageInsteadOfLooping(t *testing.T) {
	ctx := context.Background()
	f := recoveryFixture(t)
	f.Provider.OnHistory = answerHistory(true, HistoryPage{LatestHistoryID: "900"})
	f.Provider.OnList = func(context.Context, string, string) (MessageList, error) {
		return MessageList{Messages: []MessageRef{{ID: "good-1"}, {ID: "deleted-1"}, {ID: "good-2"}}}, nil
	}
	f.Provider.RawByID = map[string]RawMessage{
		"good-1": {ID: "good-1", Raw: rawEmail("Pembayaran Berhasil!", livinBodyFor("22 Nov 2026 09:00:00"))},
		"good-2": {ID: "good-2", Raw: rawEmail("Pembayaran Berhasil!", livinBodyFor("23 Nov 2026 10:00:00"))},
	}

	if err := f.Service.runDelta(ctx, f.connection(t), "access-1"); err != nil {
		t.Fatalf("a deleted message must not fail recovery: %v", err)
	}
	if got := f.transactionCount(t); got != 2 {
		t.Fatalf("recovery imported %d transactions, want 2", got)
	}
	if reasons := skippedReasons(t, f); reasons["message_missing"] != 1 {
		t.Fatalf("missing message was not counted as message_missing: %v", reasons)
	}
	var auditJobs, openJobs int
	if err := f.Store.DB.QueryRow(`SELECT
		(SELECT COUNT(*) FROM gmail_sync_jobs WHERE owner_id = ? AND kind = 'DELTA'
		  AND state = 'COMPLETE' AND last_error_code = 'history_expired'),
		(SELECT COUNT(*) FROM gmail_sync_jobs WHERE owner_id = ? AND kind = 'DELTA'
		  AND state IN ('CREATED','RUNNING'))`, f.Owner, f.Owner).Scan(&auditJobs, &openJobs); err != nil {
		t.Fatal(err)
	}
	// The scan job keeps history_expired as the audit of why it ran; the replay job is the clean
	// completion. No job may stay open.
	if auditJobs != 1 || openJobs != 0 {
		t.Fatalf("recovery jobs: audit=%d open=%d, want 1/0", auditJobs, openJobs)
	}
	if cursor := f.connection(t).HistoryCursor; cursor != "900" {
		t.Fatalf("cursor after confirmed replay = %q, want 900", cursor)
	}

	// The next tick is a normal empty delta: no rescan loop, no second skip row, no duplicate row.
	if err := f.Service.runDelta(ctx, f.connection(t), "access-1"); err != nil {
		t.Fatal(err)
	}
	if got := f.transactionCount(t); got != 2 {
		t.Fatalf("second tick duplicated rows: %d", got)
	}
	if reasons := skippedReasons(t, f); reasons["message_missing"] != 1 {
		t.Fatalf("second tick re-skipped the deleted message: %v", reasons)
	}
}

// A 404 on messages.get during a normal delta must stay a per-message skip: it must not call
// users.getProfile and must not enter the history-recovery path.
func TestDeltaMissingMessageIsSkippedWithoutHistoryRecovery(t *testing.T) {
	ctx := context.Background()
	f := recoveryFixture(t)
	profileCalls := 0
	f.Provider.OnProfile = func(context.Context) (Profile, error) {
		profileCalls++
		return Profile{EmailAddress: "user@gmail.test", HistoryID: "900"}, nil
	}
	f.Provider.HistoryPages = []HistoryPage{{MessageIDs: []string{"good-1", "deleted-1"},
		LatestHistoryID: "950"}}
	f.Provider.RawByID = map[string]RawMessage{
		"good-1": {ID: "good-1", Raw: rawEmail("Pembayaran Berhasil!", livinBodyFor("23 Nov 2026 10:00:00"))},
	}

	if err := f.Service.runDelta(ctx, f.connection(t), "access-1"); err != nil {
		t.Fatalf("deleted delta message must not fail the job: %v", err)
	}
	if profileCalls != 0 {
		t.Fatalf("message 404 triggered history recovery (profile calls = %d)", profileCalls)
	}
	if got := f.transactionCount(t); got != 1 {
		t.Fatalf("imported %d transactions, want 1", got)
	}
	if cursor := f.connection(t).HistoryCursor; cursor != "950" {
		t.Fatalf("cursor = %q, want 950", cursor)
	}
	if _, state, code := openDeltaJob(t, f); state != "COMPLETE" || code != "" {
		t.Fatalf("delta job = %s/%s, want COMPLETE with no error code", state, code)
	}
	if reasons := skippedReasons(t, f); reasons["message_missing"] != 1 {
		t.Fatalf("missing delta message not counted: %v", reasons)
	}
}

// A transient provider failure mid-scan must keep the acknowledged page and resume the same
// recovery query without re-importing the first page.
func TestRecoveryRetriesProviderErrorWithoutLosingCheckpoint(t *testing.T) {
	ctx := context.Background()
	f := recoveryFixture(t)
	f.Service.Settings.MaxPagesPerRun = 2
	f.Provider.OnHistory = answerHistory(true, HistoryPage{LatestHistoryID: "900"})
	p2Calls := 0
	f.Provider.OnList = func(_ context.Context, _ string, token string) (MessageList, error) {
		if token == "" {
			return MessageList{Messages: []MessageRef{{ID: "m1"}}, NextPageToken: "p2"}, nil
		}
		p2Calls++
		if p2Calls <= 3 { // provider wrapper retries twice before surfacing the failure
			return MessageList{}, &APIError{Status: 503, Code: "provider_unavailable"}
		}
		return MessageList{Messages: []MessageRef{{ID: "m2"}}}, nil
	}
	f.Provider.RawByID = map[string]RawMessage{
		"m1": {ID: "m1", Raw: rawEmail("Pembayaran Berhasil!", livinBodyFor("22 Nov 2026 09:00:00"))},
		"m2": {ID: "m2", Raw: rawEmail("Pembayaran Berhasil!", livinBodyFor("23 Nov 2026 10:00:00"))},
	}

	if err := f.Service.runDelta(ctx, f.connection(t), "access-1"); err == nil {
		t.Fatal("exhausted provider retries must surface as a failure")
	}
	if got := f.transactionCount(t); got != 1 {
		t.Fatalf("acknowledged page must survive: %d transactions", got)
	}
	if _, state, _ := openDeltaJob(t, f); state != "CREATED" {
		t.Fatalf("retryable failure job state = %s, want CREATED", state)
	}

	if err := f.Service.runDelta(ctx, f.connection(t), "access-1"); err != nil {
		t.Fatalf("retry tick: %v", err)
	}
	if got := f.transactionCount(t); got != 2 {
		t.Fatalf("retry imported %d transactions, want 2", got)
	}
	for _, query := range f.Provider.ListQueries {
		if query != f.Provider.ListQueries[0] {
			t.Fatalf("retry changed the recovery query: %v", f.Provider.ListQueries)
		}
	}
	if _, state, _ := openDeltaJob(t, f); state != "COMPLETE" {
		t.Fatalf("retried recovery job state = %s, want COMPLETE", state)
	}
}

// A restart between the two bounded pages must resume the sealed checkpoint, not restart the scan.
func TestRecoveryRestartMidScanResumesAndDoesNotDuplicate(t *testing.T) {
	ctx := context.Background()
	f := recoveryFixture(t)
	f.Service.Settings.MaxPagesPerRun = 1
	f.Provider.OnHistory = answerHistory(true, HistoryPage{LatestHistoryID: "900"})
	f.Provider.OnList = func(_ context.Context, _ string, token string) (MessageList, error) {
		switch token {
		case "":
			return MessageList{Messages: []MessageRef{{ID: "m1"}}, NextPageToken: "p2"}, nil
		case "p2":
			return MessageList{Messages: []MessageRef{{ID: "m2"}}}, nil
		default:
			t.Fatalf("unexpected page token %q", token)
			return MessageList{}, nil
		}
	}
	f.Provider.RawByID = map[string]RawMessage{
		"m1": {ID: "m1", Raw: rawEmail("Pembayaran Berhasil!", livinBodyFor("22 Nov 2026 09:00:00"))},
		"m2": {ID: "m2", Raw: rawEmail("Pembayaran Berhasil!", livinBodyFor("23 Nov 2026 10:00:00"))},
	}
	if err := f.Service.runDelta(ctx, f.connection(t), "access-1"); err != nil {
		t.Fatal(err)
	}
	if got := f.transactionCount(t); got != 1 {
		t.Fatalf("first bounded page imported %d rows, want 1", got)
	}
	if cursor := f.connection(t).HistoryCursor; cursor != "100" {
		t.Fatalf("cursor advanced before the scan finished: %q", cursor)
	}

	restarted := NewService(f.Store, f.Provider, f.OAuth, f.Service.Settings, f.Service.Log)
	restarted.Now = f.Service.Now
	restarted.Categories = f.Categories
	if err := restarted.runDelta(ctx, f.connection(t), "access-1"); err != nil {
		t.Fatalf("resumed tick after restart: %v", err)
	}
	if got := f.transactionCount(t); got != 2 {
		t.Fatalf("restart imported %d transactions, want 2", got)
	}
	if len(f.Provider.ListQueries) != 2 || f.Provider.ListQueries[0] != f.Provider.ListQueries[1] {
		t.Fatalf("restart changed the recovery query: %v", f.Provider.ListQueries)
	}
	if cursor := f.connection(t).HistoryCursor; cursor != "900" {
		t.Fatalf("cursor after confirmed replay = %q, want 900", cursor)
	}

	if err := restarted.runDelta(ctx, f.connection(t), "access-1"); err != nil {
		t.Fatal(err)
	}
	if got := f.transactionCount(t); got != 2 {
		t.Fatalf("post-recovery delta duplicated rows: %d", got)
	}
}

// The replay from the captured baseline may overlap the scan. Overlap must be counted as duplicate
// and only the message that arrived during the scan may be imported.
func TestRecoveryReplayIsDuplicateOnly(t *testing.T) {
	ctx := context.Background()
	f := recoveryFixture(t)
	f.Service.Settings.MaxPagesPerRun = 1
	historyCalls := 0
	f.Provider.OnHistory = func(context.Context, string, string) (HistoryPage, error) {
		historyCalls++
		if historyCalls == 1 {
			return HistoryPage{}, expiredHistory()
		}
		return HistoryPage{MessageIDs: []string{"m1", "m2", "arrived-during-scan"},
			LatestHistoryID: "1100"}, nil
	}
	f.Provider.OnList = func(_ context.Context, _ string, token string) (MessageList, error) {
		switch token {
		case "":
			return MessageList{Messages: []MessageRef{{ID: "m1"}}, NextPageToken: "p2"}, nil
		case "p2":
			return MessageList{Messages: []MessageRef{{ID: "m2"}}}, nil
		default:
			t.Fatalf("unexpected page token %q", token)
			return MessageList{}, nil
		}
	}
	f.Provider.RawByID = map[string]RawMessage{
		"m1": {ID: "m1", Raw: rawEmail("Pembayaran Berhasil!", livinBodyFor("22 Nov 2026 09:00:00"))},
		"m2": {ID: "m2", Raw: rawEmail("Pembayaran Berhasil!", livinBodyFor("23 Nov 2026 10:00:00"))},
		"arrived-during-scan": {ID: "arrived-during-scan", Raw: rawEmail("Pembayaran Berhasil!",
			livinBodyFor("24 Nov 2026 04:00:00"))},
	}
	if err := f.Service.runDelta(ctx, f.connection(t), "access-1"); err != nil {
		t.Fatal(err)
	}
	if cursor := f.connection(t).HistoryCursor; cursor != "100" {
		t.Fatalf("cursor advanced before the scan finished: %q", cursor)
	}
	if err := f.Service.runDelta(ctx, f.connection(t), "access-1"); err != nil {
		t.Fatal(err)
	}
	if got := f.transactionCount(t); got != 3 {
		t.Fatalf("transactions after replay = %d, want 3", got)
	}
	var duplicates int
	if err := f.Store.DB.QueryRow(`SELECT duplicate_count FROM gmail_sync_jobs
		WHERE owner_id = ? AND kind = 'DELTA' AND state = 'COMPLETE'
		ORDER BY created_at DESC, rowid DESC LIMIT 1`, f.Owner).Scan(&duplicates); err != nil {
		t.Fatal(err)
	}
	if duplicates != 2 {
		t.Fatalf("replay overlap duplicates = %d, want 2", duplicates)
	}
	if cursor := f.connection(t).HistoryCursor; cursor != "1100" {
		t.Fatalf("cursor after confirmed replay = %q, want 1100", cursor)
	}
}

// The scan window must start at the last genuine coverage point, clamped to the retention window,
// and must only query active sources of selected banks.
func TestRecoveryWindowClampedToRetentionAndActiveBankFilter(t *testing.T) {
	ctx := context.Background()
	f := recoveryFixture(t)
	setJagoSourceEnabled(t, f, false)
	if _, _, err := f.Store.AddUserBank(ctx, f.Owner,
		store.BankSelection{CatalogID: "bank_jago"}); err != nil {
		t.Fatal(err)
	}
	setFixtureDomains(t, f.Store, "bank_mandiri", "bankmandiri.co.id.example")
	setFixtureDomains(t, f.Store, "bank_jago", "jago.com.example")
	// A coverage anchor older than retention must be clamped, never trusted as a huge scan.
	setCoverageStart(t, f, time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC))
	f.Provider.OnHistory = answerHistory(true, HistoryPage{LatestHistoryID: "900"})
	f.Provider.OnList = func(context.Context, string, string) (MessageList, error) {
		return MessageList{}, nil
	}
	if err := f.Service.runDelta(ctx, f.connection(t), "access-1"); err != nil {
		t.Fatal(err)
	}
	if len(f.Provider.ListQueries) == 0 {
		t.Fatal("recovery made no list call")
	}
	wantStart := retentionWindow(f.Now).Start.Unix()
	if got := queryAfter(t, f.Provider.ListQueries[0]); got != wantStart {
		t.Fatalf("recovery start = %d, want retention start %d", got, wantStart)
	}
	for _, query := range f.Provider.ListQueries {
		if !strings.Contains(query, "from:bankmandiri.co.id.example") {
			t.Fatalf("recovery dropped the active Mandiri source: %q", query)
		}
		if strings.Contains(query, "jago.com.example") {
			t.Fatalf("recovery queried an inactive Jago source: %q", query)
		}
	}
}

// When the replay cannot confirm the new cursor, the connection must not look like a successful
// sync: no idle state, a visible error code, and no last_success_at advance.
func TestRecoveryStatusStaysFailedWhenReplayCursorExpires(t *testing.T) {
	ctx := context.Background()
	f := recoveryFixture(t)
	before := f.connection(t).LastSuccessAt
	f.Provider.OnHistory = func(context.Context, string, string) (HistoryPage, error) {
		return HistoryPage{}, expiredHistory()
	}
	f.Provider.OnList = func(context.Context, string, string) (MessageList, error) {
		return MessageList{Messages: []MessageRef{{ID: "m1"}}}, nil
	}
	f.Provider.RawByID = map[string]RawMessage{
		"m1": {ID: "m1", Raw: rawEmail("Pembayaran Berhasil!", livinBodyFor("23 Nov 2026 10:00:00"))},
	}
	if _, err := f.Service.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	after := f.connection(t)
	if got := f.transactionCount(t); got != 1 {
		t.Fatalf("scan must keep its imported rows: %d", got)
	}
	if after.SyncState == "idle" || after.LastErrorCode != "history_expired" {
		t.Fatalf("failed recovery looks successful: state=%q code=%q", after.SyncState,
			after.LastErrorCode)
	}
	if !after.LastSuccessAt.Equal(before) {
		t.Fatalf("failed recovery advanced last_success_at: %s -> %s", before, after.LastSuccessAt)
	}
	if cursor := after.HistoryCursor; cursor != "900" {
		t.Fatalf("cursor = %q, want the captured baseline 900", cursor)
	}
}

// Recovery is silent by contract: no notification event or delivery may be created for rows the
// scan or replay imported. A later delta links each newly committed transaction exactly once.
func TestRecoverySilentAndDeltaNotifiesEachNewTransactionOnce(t *testing.T) {
	ctx := context.Background()
	f := recoveryFixture(t)
	if _, err := f.Store.UpsertNotificationPreferences(ctx, f.Owner, true, "notice-v1", f.Now); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Store.RegisterDevice(ctx, f.Owner, "install-1", "ANDROID", "push-token-1", f.Now); err != nil {
		t.Fatal(err)
	}
	f.Service.Notifier = f.Store
	historyCalls := 0
	f.Provider.OnHistory = func(context.Context, string, string) (HistoryPage, error) {
		historyCalls++
		switch historyCalls {
		case 1:
			return HistoryPage{}, expiredHistory()
		case 2: // replay overlaps the scan and must notify nobody
			return HistoryPage{MessageIDs: []string{"r1", "r2"}, LatestHistoryID: "900"}, nil
		default: // the next scheduled delta brings two genuinely new rows
			return HistoryPage{MessageIDs: []string{"d1", "d2"}, LatestHistoryID: "990"}, nil
		}
	}
	f.Provider.OnList = func(context.Context, string, string) (MessageList, error) {
		return MessageList{Messages: []MessageRef{{ID: "r1"}, {ID: "r2"}}}, nil
	}
	f.Provider.RawByID = map[string]RawMessage{
		"r1": {ID: "r1", Raw: rawEmail("Pembayaran Berhasil!", livinBodyFor("22 Nov 2026 09:00:00"))},
		"r2": {ID: "r2", Raw: rawEmail("Pembayaran Berhasil!", livinBodyFor("23 Nov 2026 10:00:00"))},
		"d1": {ID: "d1", Raw: rawEmail("Pembayaran Berhasil!", livinBodyFor("24 Nov 2026 02:00:00"))},
		"d2": {ID: "d2", Raw: rawEmail("Pembayaran Berhasil!", livinBodyFor("24 Nov 2026 03:00:00"))},
	}
	if err := f.Service.runDelta(ctx, f.connection(t), "access-1"); err != nil {
		t.Fatal(err)
	}
	if got := f.transactionCount(t); got != 2 {
		t.Fatalf("recovery rows = %d, want 2", got)
	}
	if events, deliveries, eligible := notificationCounts(t, f); events != 0 || deliveries != 0 || eligible != 0 {
		t.Fatalf("recovery notified: events=%d deliveries=%d eligible=%d", events, deliveries, eligible)
	}

	if err := f.Service.runDelta(ctx, f.connection(t), "access-1"); err != nil {
		t.Fatal(err)
	}
	if got := f.transactionCount(t); got != 4 {
		t.Fatalf("delta rows = %d, want 4", got)
	}
	events, deliveries, eligible := notificationCounts(t, f)
	if events != 1 || deliveries != 1 || eligible != 0 {
		t.Fatalf("delta notification: events=%d deliveries=%d eligible=%d", events, deliveries, eligible)
	}
	var memberships, distinct int
	if err := f.Store.DB.QueryRow(`SELECT COUNT(*), COUNT(DISTINCT tx_id)
		FROM notification_event_transactions WHERE owner_id = ?`, f.Owner).
		Scan(&memberships, &distinct); err != nil {
		t.Fatal(err)
	}
	if memberships != 2 || distinct != 2 {
		t.Fatalf("delta event membership = %d rows / %d transactions, want 2/2", memberships, distinct)
	}
	// A replayed delta page must not create a second event or a second membership.
	if err := f.Service.runDelta(ctx, f.connection(t), "access-1"); err != nil {
		t.Fatal(err)
	}
	if events, deliveries, _ := notificationCounts(t, f); events != 1 || deliveries != 1 {
		t.Fatalf("replayed delta duplicated events=%d deliveries=%d", events, deliveries)
	}
	if err := f.Store.DB.QueryRow(`SELECT COUNT(*) FROM notification_event_transactions
		WHERE owner_id = ?`, f.Owner).Scan(&memberships); err != nil {
		t.Fatal(err)
	}
	if memberships != 2 {
		t.Fatalf("replayed delta duplicated memberships: %d", memberships)
	}
}

// A second cursor-expiry scan over the same messages may only re-count duplicates. Nothing new may
// be imported, no skip may appear, and a following clean delta must report zero duplicates.
func TestSecondRecoveryScanImportsNothingAndDoesNotDuplicate(t *testing.T) {
	ctx := context.Background()
	f := recoveryFixture(t)
	calls := 0
	f.Provider.OnHistory = func(context.Context, string, string) (HistoryPage, error) {
		calls++
		switch calls {
		case 1, 3: // the initial expiry and a later one
			return HistoryPage{}, expiredHistory()
		default: // replay pages are empty: the scan already covered the backlog
			return HistoryPage{LatestHistoryID: "900"}, nil
		}
	}
	f.Provider.OnList = func(context.Context, string, string) (MessageList, error) {
		return MessageList{Messages: []MessageRef{{ID: "m1"}, {ID: "m2"}}}, nil
	}
	f.Provider.RawByID = map[string]RawMessage{
		"m1": {ID: "m1", Raw: rawEmail("Pembayaran Berhasil!", livinBodyFor("22 Nov 2026 09:00:00"))},
		"m2": {ID: "m2", Raw: rawEmail("Pembayaran Berhasil!", livinBodyFor("23 Nov 2026 10:00:00"))},
	}

	if err := f.Service.runDelta(ctx, f.connection(t), "access-1"); err != nil {
		t.Fatal(err)
	}
	if got := f.transactionCount(t); got != 2 {
		t.Fatalf("first recovery imported %d rows, want 2", got)
	}
	if reasons := skippedReasons(t, f); len(reasons) != 0 {
		t.Fatalf("first recovery skipped rows: %v", reasons)
	}

	// The cursor expires again, so the same backlog is scanned a second time.
	if err := f.Service.runDelta(ctx, f.connection(t), "access-1"); err != nil {
		t.Fatal(err)
	}
	if got := f.transactionCount(t); got != 2 {
		t.Fatalf("second scan duplicated rows: %d", got)
	}
	var imported, duplicates int
	if err := f.Store.DB.QueryRow(`SELECT imported_count, duplicate_count FROM gmail_sync_jobs
		WHERE owner_id = ? AND kind = 'DELTA' AND last_error_code = 'history_expired'
		ORDER BY rowid DESC LIMIT 1`, f.Owner).Scan(&imported, &duplicates); err != nil {
		t.Fatal(err)
	}
	if imported != 0 || duplicates != 2 {
		t.Fatalf("second scan imported=%d duplicates=%d, want 0/2", imported, duplicates)
	}

	// A normal delta after the second recovery has nothing to fetch and must not report duplicates.
	if err := f.Service.runDelta(ctx, f.connection(t), "access-1"); err != nil {
		t.Fatal(err)
	}
	if got := f.transactionCount(t); got != 2 {
		t.Fatalf("post-recovery delta changed rows: %d", got)
	}
	var deltaImported, deltaDuplicates int
	if err := f.Store.DB.QueryRow(`SELECT imported_count, duplicate_count FROM gmail_sync_jobs
		WHERE owner_id = ? AND kind = 'DELTA' AND state = 'COMPLETE'
		  AND COALESCE(last_error_code, '') = ''
		ORDER BY rowid DESC LIMIT 1`, f.Owner).Scan(&deltaImported, &deltaDuplicates); err != nil {
		t.Fatal(err)
	}
	if deltaImported != 0 || deltaDuplicates != 0 {
		t.Fatalf("clean delta imported=%d duplicates=%d, want 0/0", deltaImported, deltaDuplicates)
	}
	if cursor := f.connection(t).HistoryCursor; cursor != "900" {
		t.Fatalf("cursor = %q, want stable 900", cursor)
	}
}

// FCM semantics for a historical recovery: the scan and its replay emit no event, delivery or
// eligibility marker. Each later DELTA transaction produces exactly one event membership, and a
// provider replay of an already committed id produces none.
func TestRecoveryNotificationSilentAndDeltaEmitsOneEventPerTransaction(t *testing.T) {
	ctx := context.Background()
	f := recoveryFixture(t)
	if _, err := f.Store.UpsertNotificationPreferences(ctx, f.Owner, true, "notice-v1",
		f.Now); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Store.RegisterDevice(ctx, f.Owner, "install-1", "ANDROID",
		"push-token-1", f.Now); err != nil {
		t.Fatal(err)
	}
	f.Service.Notifier = f.Store
	calls := 0
	f.Provider.OnHistory = func(context.Context, string, string) (HistoryPage, error) {
		calls++
		switch calls {
		case 1:
			return HistoryPage{}, expiredHistory()
		case 2: // replay after the scan: silent
			return HistoryPage{LatestHistoryID: "900"}, nil
		case 3:
			return HistoryPage{MessageIDs: []string{"d1"}, LatestHistoryID: "1000"}, nil
		case 4: // the provider lists the same committed id again
			return HistoryPage{MessageIDs: []string{"d1"}, LatestHistoryID: "1000"}, nil
		default:
			return HistoryPage{MessageIDs: []string{"d2"}, LatestHistoryID: "1010"}, nil
		}
	}
	f.Provider.OnList = func(context.Context, string, string) (MessageList, error) {
		return MessageList{Messages: []MessageRef{{ID: "r1"}, {ID: "r2"}}}, nil
	}
	f.Provider.RawByID = map[string]RawMessage{
		"r1": {ID: "r1", Raw: rawEmail("Pembayaran Berhasil!", livinBodyFor("22 Nov 2026 09:00:00"))},
		"r2": {ID: "r2", Raw: rawEmail("Pembayaran Berhasil!", livinBodyFor("23 Nov 2026 10:00:00"))},
		"d1": {ID: "d1", Raw: rawEmail("Pembayaran Berhasil!", livinBodyFor("24 Nov 2026 02:00:00"))},
		"d2": {ID: "d2", Raw: rawEmail("Pembayaran Berhasil!", livinBodyFor("24 Nov 2026 03:00:00"))},
	}
	run := func() {
		t.Helper()
		if err := f.Service.runDelta(ctx, f.connection(t), "access-1"); err != nil {
			t.Fatal(err)
		}
	}

	run() // recovery scan + replay
	if got := f.transactionCount(t); got != 2 {
		t.Fatalf("recovery rows = %d, want 2", got)
	}
	if events, deliveries, eligible := notificationCounts(t, f); events != 0 || deliveries != 0 ||
		eligible != 0 {
		t.Fatalf("recovery notified: events=%d deliveries=%d eligible=%d", events, deliveries,
			eligible)
	}

	run() // delta d1
	if events, deliveries, eligible := notificationCounts(t, f); events != 1 || deliveries != 1 ||
		eligible != 0 {
		t.Fatalf("first delta: events=%d deliveries=%d eligible=%d", events, deliveries, eligible)
	}
	run() // provider replays d1: no second event
	if events, deliveries, _ := notificationCounts(t, f); events != 1 || deliveries != 1 {
		t.Fatalf("replayed delta duplicated events=%d deliveries=%d", events, deliveries)
	}
	run() // delta d2: one more event
	events, deliveries, eligible := notificationCounts(t, f)
	if events != 2 || deliveries != 2 || eligible != 0 {
		t.Fatalf("second delta: events=%d deliveries=%d eligible=%d", events, deliveries, eligible)
	}
	var memberships, distinct int
	if err := f.Store.DB.QueryRow(`SELECT COUNT(*), COUNT(DISTINCT tx_id)
		FROM notification_event_transactions WHERE owner_id = ?`, f.Owner).
		Scan(&memberships, &distinct); err != nil {
		t.Fatal(err)
	}
	if memberships != 2 || distinct != 2 {
		t.Fatalf("event membership = %d rows / %d transactions, want one per new transaction",
			memberships, distinct)
	}
	run() // empty delta: nothing new, nothing notified
	if events, deliveries, _ := notificationCounts(t, f); events != 2 || deliveries != 2 {
		t.Fatalf("empty delta changed events=%d deliveries=%d", events, deliveries)
	}
	if got := f.transactionCount(t); got != 4 {
		t.Fatalf("transactions = %d, want 4", got)
	}
}

// A message that arrives after the scan's upper bound is not part of the scan, so the replay from
// the captured baseline must import it exactly once with zero duplicates.
func TestRecoveryReplayImportsArrivalWithZeroDuplicates(t *testing.T) {
	ctx := context.Background()
	f := recoveryFixture(t)
	calls := 0
	f.Provider.OnHistory = func(context.Context, string, string) (HistoryPage, error) {
		calls++
		if calls == 1 {
			return HistoryPage{}, expiredHistory()
		}
		if calls == 2 {
			return HistoryPage{MessageIDs: []string{"late-1"}, LatestHistoryID: "900"}, nil
		}
		return HistoryPage{LatestHistoryID: "900"}, nil
	}
	f.Provider.OnList = func(context.Context, string, string) (MessageList, error) {
		return MessageList{}, nil
	}
	f.Provider.RawByID = map[string]RawMessage{
		"late-1": {ID: "late-1", Raw: rawEmail("Pembayaran Berhasil!",
			livinBodyFor("23 Nov 2026 10:00:00"))},
	}
	if err := f.Service.runDelta(ctx, f.connection(t), "access-1"); err != nil {
		t.Fatal(err)
	}
	if got := f.transactionCount(t); got != 1 {
		t.Fatalf("replay imported %d rows, want 1", got)
	}
	var imported, duplicates int
	if err := f.Store.DB.QueryRow(`SELECT imported_count, duplicate_count FROM gmail_sync_jobs
		WHERE owner_id = ? AND kind = 'DELTA' AND state = 'COMPLETE'
		  AND COALESCE(last_error_code, '') = ''
		ORDER BY rowid DESC LIMIT 1`, f.Owner).Scan(&imported, &duplicates); err != nil {
		t.Fatal(err)
	}
	if imported != 1 || duplicates != 0 {
		t.Fatalf("replay imported=%d duplicates=%d, want 1/0", imported, duplicates)
	}
	if cursor := f.connection(t).HistoryCursor; cursor != "900" {
		t.Fatalf("cursor = %q, want 900", cursor)
	}
	if err := f.Service.runDelta(ctx, f.connection(t), "access-1"); err != nil {
		t.Fatal(err)
	}
	if got := f.transactionCount(t); got != 1 {
		t.Fatalf("second tick duplicated the replay arrival: %d", got)
	}
}
