package gmail

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/pam/recap/backend-go/internal/retention"
	"github.com/pam/recap/backend-go/internal/store"
)

// pageProgress is the resumable state of one month scan. It is only advanced after ImportBatch
// acknowledged the page, so a crash re-reads a page instead of skipping notifications.
type pageProgress struct {
	NextToken  string
	Done       bool
	Seen       int
	Imported   int
	Duplicates int
	Skipped    int
	PagesDone  int
}

// runBackfill advances the rolling one-year window by one month (current month first). Once every
// month has completed for the banks that existed then, it also runs one bank-scoped rescan for a
// bank whose source was activated later (for example Jago on an older account).
func (s *Service) runBackfill(ctx context.Context, connection store.GmailConnection,
	accessToken string) error {
	_, err := s.runBackfillUnit(ctx, connection, accessToken)
	return err
}

// runBackfillUnit reports whether this tick actually finished a month. A bounded page is progress,
// not a completed sync, so the coordinator must not stamp last_success_at for it.
func (s *Service) runBackfillUnit(ctx context.Context, connection store.GmailConnection,
	accessToken string) (bool, error) {
	if err := s.ensureOwnerWritable(ctx, connection.OwnerID); err != nil {
		return false, err
	}
	gate, err := s.loadSourceGate(ctx, connection.OwnerID)
	if err != nil {
		return false, err
	}
	if !gate.eligible() {
		// No selected bank has an active import source: do not scan, and do not fabricate an
		// empty month job. The next tick re-checks after the owner selects/activates a source.
		return false, nil
	}
	now := s.Now()
	if month, ok := s.nextBackfillMonth(ctx, connection, now); ok {
		return s.runMonthBackfill(ctx, connection, accessToken, gate, month, now)
	}
	target, ok, err := s.nextBankBackfill(ctx, connection, now)
	if err != nil {
		return false, err
	}
	if !ok {
		return false, nil
	}
	return s.runBankBackfill(ctx, connection, accessToken, gate.onlyBank(target.BankID), target, now)
}

// runMonthBackfill runs the legacy all-bank scan for one WIB month.
func (s *Service) runMonthBackfill(ctx context.Context, connection store.GmailConnection,
	accessToken string, gate *sourceGate, month string, now time.Time) (bool, error) {
	start, end := monthWindow(month)
	job, err := s.Store.EnsureGmailBackfillJob(ctx, connection.OwnerID, month, start, end, now)
	if err != nil {
		return false, err
	}
	job, err = s.Store.StartGmailSyncJob(ctx, connection.OwnerID, job.ID, now)
	if err != nil {
		return false, err
	}
	if err := s.Store.UpdateGmailSyncState(ctx, connection.OwnerID, "backfill", "", "", time.Time{}, now); err != nil {
		return false, err
	}
	progress, err := s.importMonthPagesWithGate(ctx, connection, accessToken, gate, month,
		job.PageToken, "backfill:"+job.ID, "", func(page pageProgress) error {
			return s.Store.CheckpointGmailSyncJob(ctx, connection.OwnerID, job.ID, page.NextToken,
				job.Seen+page.Seen, job.Imported+page.Imported, job.Duplicates+page.Duplicates,
				job.Skipped+page.Skipped, job.PagesDone+page.PagesDone, s.Now())
		})
	if err != nil {
		s.failJob(ctx, connection, job, err)
		return false, err
	}
	if !progress.Done {
		// Bounded run: the next tick resumes from the persisted page token.
		return false, nil
	}
	if err := s.Store.FinishGmailSyncJob(ctx, connection.OwnerID, job.ID, "COMPLETE", "", s.Now()); err != nil {
		return false, err
	}
	// The last backfill month completed: open the category window immediately instead of leaving
	// the freshly imported transactions queued behind the next two-hour window.
	if _, remaining := s.nextBackfillMonth(ctx, connection, s.Now()); !remaining {
		if err := s.Store.ReleaseCategoryQueueNow(ctx, connection.OwnerID, s.Now()); err != nil {
			s.Log.Warn("category_queue_release_failed", "error", err.Error())
		}
	}
	if err := s.Store.UpdateGmailSyncState(ctx, connection.OwnerID, "idle", "", "", s.Now(), s.Now()); err != nil {
		return false, err
	}
	return true, nil
}

// runBankBackfill scans one retained month for exactly one bank. The scoped gate limits both the
// Gmail query and the source attribution, and TrackImportJobBanks records only this bank so the
// other banks keep the coverage they already earned.
func (s *Service) runBankBackfill(ctx context.Context, connection store.GmailConnection,
	accessToken string, gate *sourceGate, target store.BankBackfillTarget, now time.Time) (bool, error) {
	if err := s.ensureOwnerWritable(ctx, connection.OwnerID); err != nil {
		return false, err
	}
	if gate == nil || !gate.eligible() {
		// The source was deactivated between detection and this tick. Do not create an empty job.
		return false, nil
	}
	start, end := monthWindow(target.MonthID)
	job, err := s.Store.EnsureGmailBankBackfillJob(ctx, connection.OwnerID, target.MonthID,
		target.BankID, start, end, now)
	if err != nil {
		return false, err
	}
	job, err = s.Store.StartGmailSyncJob(ctx, connection.OwnerID, job.ID, now)
	if err != nil {
		return false, err
	}
	if err := s.Store.UpdateGmailSyncState(ctx, connection.OwnerID, "backfill", "", "",
		time.Time{}, now); err != nil {
		return false, err
	}
	progress, err := s.importMonthPagesWithGate(ctx, connection, accessToken, gate,
		target.MonthID, job.PageToken, "bank-backfill:"+job.ID, "", func(page pageProgress) error {
			return s.Store.CheckpointGmailSyncJob(ctx, connection.OwnerID, job.ID, page.NextToken,
				job.Seen+page.Seen, job.Imported+page.Imported, job.Duplicates+page.Duplicates,
				job.Skipped+page.Skipped, job.PagesDone+page.PagesDone, s.Now())
		})
	if err != nil {
		s.failJob(ctx, connection, job, err)
		return false, err
	}
	if !progress.Done {
		// The persisted page token resumes this bank/month on the next tick.
		return false, nil
	}
	if err := s.Store.FinishGmailSyncJob(ctx, connection.OwnerID, job.ID, "COMPLETE", "", s.Now()); err != nil {
		return false, err
	}
	if err := s.Store.UpdateGmailSyncState(ctx, connection.OwnerID, "idle", "", "", s.Now(), s.Now()); err != nil {
		return false, err
	}
	return true, nil
}

// syncDelta applies the Gmail history cursor. An expired cursor falls back to a staged re-scan of
// the retained backlog, then resumes from a captured profile history id.
func (s *Service) runDelta(ctx context.Context, connection store.GmailConnection,
	accessToken string) error {
	_, err := s.runDeltaUnit(ctx, connection, accessToken)
	return err
}

// runDeltaUnit returns completed=true only when this unit advanced the mailbox cursor. The
// coordinator uses that signal for last_success_at: a bounded page, an ineligible owner and a
// recovery whose replay could not be confirmed are work, not proof that the mailbox is in sync.
func (s *Service) runDeltaUnit(ctx context.Context, connection store.GmailConnection,
	accessToken string) (bool, error) {
	if err := s.ensureOwnerWritable(ctx, connection.OwnerID); err != nil {
		return false, err
	}
	gate, err := s.loadSourceGate(ctx, connection.OwnerID)
	if err != nil {
		return false, err
	}
	if !gate.eligible() {
		// Same gate as backfill and recovery: no verified active source means no history scan.
		return false, nil
	}
	now := s.Now()
	job, err := s.Store.EnsureGmailDeltaJob(ctx, connection.OwnerID, now.Add(-48*time.Hour), now, now)
	if err != nil {
		return false, err
	}
	job, err = s.Store.StartGmailSyncJob(ctx, connection.OwnerID, job.ID, now)
	if err != nil {
		return false, err
	}
	if err := s.Store.UpdateGmailSyncState(ctx, connection.OwnerID, "delta", "", "", time.Time{}, now); err != nil {
		return false, err
	}
	// A recovery run encodes its month/baseline/checkpoint in the sealed page token. Resume there
	// before touching history.list, otherwise a bounded recovery would restart from page one.
	if _, resuming := decodeRecoveryState(job.PageToken); resuming {
		return s.recoverHistory(ctx, connection, accessToken, gate, job, "history_expired")
	}
	cursor := connection.HistoryCursor
	if cursor == "" {
		return s.recoverHistory(ctx, connection, accessToken, gate, job, "cursor_missing")
	}
	replay := strings.HasPrefix(job.PageToken, recoveryReplayPrefix)
	pageToken := strings.TrimPrefix(job.PageToken, recoveryReplayPrefix)
	latest := cursor
	for pages := 0; pages < s.Settings.MaxPagesPerRun; pages++ {
		page, listErr := s.Provider.History(ctx, accessToken, cursor, pageToken,
			s.Settings.PageSize)
		if listErr != nil {
			if IsHistoryExpired(listErr) {
				return s.recoverHistory(ctx, connection, accessToken, gate, job, "history_expired")
			}
			s.failJob(ctx, connection, job, listErr)
			return false, listErr
		}
		progress, err := s.importHistoryMessages(ctx, connection, accessToken, gate,
			job, page.MessageIDs, !replay)
		if err != nil {
			s.failJob(ctx, connection, job, err)
			return false, err
		}
		job.Seen += progress.Seen
		job.Imported += progress.Imported
		job.Duplicates += progress.Duplicates
		job.Skipped += progress.Skipped
		pageToken = page.NextPageToken
		if page.LatestHistoryID != "" {
			latest = page.LatestHistoryID
		}
		job.PagesDone++
		if pageToken == "" {
			if err := s.Store.CompleteGmailDelta(ctx, job, latest, connection.SyncRequestedAt,
				s.Now()); err != nil {
				return false, err
			}
			return true, nil
		}
		checkpoint := pageToken
		if replay {
			checkpoint = recoveryReplayPrefix + pageToken
		}
		if err := s.Store.CheckpointGmailSyncJob(ctx, connection.OwnerID, job.ID, checkpoint,
			job.Seen, job.Imported, job.Duplicates, job.Skipped, job.PagesDone, s.Now()); err != nil {
			return false, err
		}
	}
	return false, nil
}

const (
	legacyRecoveryTokenPrefix = "recover:v1:"
	recoveryTokenPrefix       = "recover:v2:"
	recoveryReplayPrefix      = "recover-replay:v1:"
	recoveryScanComplete      = "scan-complete"
)

// recoveryState keeps the search window stable across worker ticks. Gmail requires the same
// search bounds when resuming with a page token.
type recoveryState struct {
	month     string
	baseline  string
	pageToken string
	start     time.Time
	end       time.Time
}

func (r recoveryState) encode() string {
	return fmt.Sprintf("%s%s:%s:%d:%d:%s", recoveryTokenPrefix, r.month, r.baseline, r.start.Unix(),
		r.end.Unix(), r.pageToken)
}

func decodeRecoveryState(raw string) (recoveryState, bool) {
	if strings.HasPrefix(raw, recoveryTokenPrefix) {
		parts := strings.SplitN(strings.TrimPrefix(raw, recoveryTokenPrefix), ":", 5)
		if len(parts) != 5 || parts[0] == "" {
			return recoveryState{}, false
		}
		start, startErr := strconv.ParseInt(parts[2], 10, 64)
		end, endErr := strconv.ParseInt(parts[3], 10, 64)
		if startErr != nil || endErr != nil || end < start {
			return recoveryState{}, false
		}
		return recoveryState{month: parts[0], baseline: parts[1], pageToken: parts[4],
			start: time.Unix(start, 0), end: time.Unix(end, 0)}, true
	}
	if strings.HasPrefix(raw, legacyRecoveryTokenPrefix) {
		parts := strings.SplitN(strings.TrimPrefix(raw, legacyRecoveryTokenPrefix), ":", 3)
		if len(parts) == 3 && parts[0] != "" {
			return recoveryState{month: parts[0], baseline: parts[1], pageToken: parts[2]}, true
		}
	}
	return recoveryState{}, false
}

// recoverHistory is the documented recovery path for an expired/missing history cursor. It:
//  1. captures the baseline profile historyId BEFORE scanning (never the post-scan id, which could
//     skip messages that arrived during the scan),
//  2. re-scans every WIB month from the last known success up to now, clamped to the 12-month
//     retention window, using after:<unix> + before:<unix> per month,
//  3. checkpoints after every acknowledged ImportBatch page (month + token + baseline),
//  4. sets the cursor back to the baseline and replays the delta from it.
//
// The scan is bounded by MaxPagesPerRun per tick, so a large downtime is resumed by the next tick
// from the sealed checkpoint instead of restarting.
func (s *Service) recoverHistory(ctx context.Context, connection store.GmailConnection,
	accessToken string, gate *sourceGate, job store.GmailSyncJob, reason string) (bool, error) {
	if err := s.ensureOwnerWritable(ctx, connection.OwnerID); err != nil {
		return false, err
	}
	if !gate.eligible() {
		return false, nil
	}
	now := s.Now()
	resume, resuming := decodeRecoveryState(job.PageToken)
	if resuming && (resume.start.IsZero() || resume.end.IsZero()) {
		// A legacy token carries no sealed query bounds. Reusing its Gmail page token with a freshly
		// computed window would send Gmail a token that belongs to a different query, so restart the
		// scan from a new baseline instead (imports are idempotent).
		resume, resuming = recoveryState{}, false
	}
	if !resuming {
		// Capture the baseline BEFORE the scan so arrivals during the scan replay from it.
		profile, err := s.Provider.Profile(withOwner(ctx, connection.OwnerID), accessToken)
		if err != nil {
			s.failJob(ctx, connection, job, err)
			return false, err
		}
		resume.baseline = profile.HistoryID
	}
	if resume.end.IsZero() {
		resume.end = s.Now().Truncate(time.Second)
		resume.start = s.recoveryWindowStart(ctx, connection, resume.end)
	}
	scanMonths := monthsBetween(resume.start, resume.end)
	startIndex := 0
	if resume.month == recoveryScanComplete {
		startIndex = len(scanMonths)
	} else if resuming {
		for index, month := range scanMonths {
			if month == resume.month {
				startIndex = index
				break
			}
		}
	}
	seen, imported, duplicates, skipped := job.Seen, job.Imported, job.Duplicates, job.Skipped
	pagesDone := job.PagesDone
	for index, month := range scanMonths[startIndex:] {
		monthStart, monthEnd := monthWindow(month)
		from := monthStart
		if resume.start.After(from) {
			from = resume.start
		}
		to := monthEnd
		if resume.end.Before(to) {
			to = resume.end
		}
		startToken := ""
		if resuming && month == resume.month {
			startToken = resume.pageToken
		}
		query := recoveryQuery(gate.queryFilter(), from, to)
		progress, err := s.importMonthPages(ctx, connection, accessToken, month, startToken,
			"recover:"+job.ID, query, func(page pageProgress) error {
				next := resume
				next.month, next.pageToken = month, page.NextToken
				if page.Done {
					next.month = recoveryScanComplete
					if nextIndex := startIndex + index + 1; nextIndex < len(scanMonths) {
						next.month = scanMonths[nextIndex]
					}
				}
				return s.Store.CheckpointGmailSyncJob(ctx, connection.OwnerID, job.ID, next.encode(),
					seen+page.Seen, imported+page.Imported, duplicates+page.Duplicates,
					skipped+page.Skipped, pagesDone+page.PagesDone, s.Now())
			})
		if err != nil {
			s.failJob(ctx, connection, job, err)
			return false, err
		}
		seen += progress.Seen
		imported += progress.Imported
		duplicates += progress.Duplicates
		skipped += progress.Skipped
		pagesDone += progress.PagesDone
		if !progress.Done {
			// Bounded run: the checkpoint holds this month and page; the next tick resumes it.
			return false, nil
		}
		resuming = false
	}
	if err := s.Store.FinishGmailSyncJob(ctx, connection.OwnerID, job.ID, "COMPLETE", reason,
		now); err != nil {
		return false, err
	}
	// The scan proved coverage through resume.end but the cursor has not been replayed yet. Mark the
	// phase as delta and keep last_sync_at untouched: only a confirmed replay may look like a sync.
	if err := s.Store.UpdateGmailSyncState(ctx, connection.OwnerID, "delta", resume.baseline, "",
		time.Time{}, now); err != nil {
		return false, err
	}
	// Replay from the baseline so notifications that arrived during the recovery scan are not lost.
	connection.HistoryCursor = resume.baseline
	return s.replayDeltaAfterRecovery(ctx, connection, accessToken, gate)
}

// recoveryWindowStart is the lower bound of a cursor-expiry rescan. It is the oldest trustworthy
// coverage point, never the newest: a completed DELTA with no error (minus one second of overlap) is
// the only proof that the mailbox was replayed through an instant, and connected_at is the safe
// lower bound when no such DELTA exists. last_success_at is used only as an additional, older bound
// next to a completed DELTA, because backfill months and source-gate closes also stamp it without
// ever verifying the cursor. LastAttemptAt is deliberately absent: an attempt proves nothing about
// coverage, and using it silently skipped every retained message older than the previous tick — a
// narrow window that still reported success. The retention window clamps the result.
func (s *Service) recoveryWindowStart(ctx context.Context, connection store.GmailConnection,
	end time.Time) time.Time {
	start := time.Time{}
	if anchor, ok, err := s.Store.LastCompletedGmailDeltaAt(ctx, connection.OwnerID); ok {
		// One second of overlap: a message that raced the final history page must be re-scanned
		// (a duplicate) rather than skipped by a scan window that starts marginally too late.
		start = anchor.Add(-time.Second)
		if !connection.LastSuccessAt.IsZero() && connection.LastSuccessAt.Before(start) {
			start = connection.LastSuccessAt
		}
	} else {
		if err != nil {
			s.Log.Warn("gmail_recovery_anchor_failed")
		}
		// No completed DELTA: last_success_at may come from a backfill month, a no-source close or
		// an earlier mailbox, so it cannot narrow the scan. Fall back to the current mailbox's
		// connected_at and rescan everything retained since then.
		start = connection.ConnectedAt
		if start.IsZero() {
			start = connection.LastSuccessAt
		}
	}
	retentionStart := retention.NewWindow(end).Start
	if start.IsZero() || start.Before(retentionStart) {
		start = retentionStart
	}
	if !start.Before(end) {
		// A future/equal anchor would produce an empty query that still claims coverage. Scan the
		// full retained window instead of reporting a sync over nothing.
		start = retentionStart
	}
	return start.Truncate(time.Second)
}

// recoveryQuery filters one recovery month by absolute unix bounds. after:/before: are inclusive of
// the email timestamp, and the local parser still re-checks the transaction month afterwards.
func recoveryQuery(base string, from, to time.Time) string {
	return fmt.Sprintf("%s after:%d before:%d", base, from.Unix(), to.Unix())
}

// monthsBetween returns the WIB months from start to end inclusive, ascending.
func monthsBetween(start, end time.Time) []string {
	first, last := monthOf(start), monthOf(end)
	months := []string{}
	for month := first; month != "" && month <= last; month = shiftMonth(month, 1) {
		months = append(months, month)
	}
	return months
}

// replayDeltaAfterRecovery runs one bounded history replay from the recovered baseline. A second
// expiry is not recovered recursively: the replay job is closed, the connection keeps a visible
// history_expired error instead of a fake success, and the normal 15-minute cadence retries later.
func (s *Service) replayDeltaAfterRecovery(ctx context.Context, connection store.GmailConnection,
	accessToken string, gate *sourceGate) (bool, error) {
	if err := s.ensureOwnerWritable(ctx, connection.OwnerID); err != nil {
		return false, err
	}
	now := s.Now()
	if connection.HistoryCursor == "" {
		return false, nil
	}
	job, err := s.Store.EnsureGmailDeltaJob(ctx, connection.OwnerID, now.Add(-48*time.Hour), now, now)
	if err != nil {
		return false, err
	}
	job, err = s.Store.StartGmailSyncJob(ctx, connection.OwnerID, job.ID, now)
	if err != nil {
		return false, err
	}
	latest := connection.HistoryCursor
	pageToken := job.PageToken
	for pages := 0; pages < s.Settings.MaxPagesPerRun; pages++ {
		page, listErr := s.Provider.History(withOwner(ctx, connection.OwnerID), accessToken,
			connection.HistoryCursor, pageToken, s.Settings.PageSize)
		if listErr != nil {
			if IsHistoryExpired(listErr) {
				// The provider still refuses the cursor. Close the replay, but never advertise the
				// connection as synced: no idle state, no success stamp, a visible error code.
				if finishErr := s.Store.FinishGmailSyncJob(ctx, connection.OwnerID, job.ID,
					"COMPLETE", "history_expired", now); finishErr != nil {
					return false, finishErr
				}
				s.recordFailure(ctx, connection, listErr, "delta")
				return false, nil
			}
			s.failJob(ctx, connection, job, listErr)
			return false, listErr
		}
		progress, err := s.importHistoryMessages(ctx, connection, accessToken, gate,
			job, page.MessageIDs, false)
		if err != nil {
			s.failJob(ctx, connection, job, err)
			return false, err
		}
		job.Seen += progress.Seen
		job.Imported += progress.Imported
		job.Duplicates += progress.Duplicates
		job.Skipped += progress.Skipped
		pageToken = page.NextPageToken
		if page.LatestHistoryID != "" {
			latest = page.LatestHistoryID
		}
		job.PagesDone++
		if pageToken == "" {
			if err := s.Store.CompleteGmailDelta(ctx, job, latest, connection.SyncRequestedAt,
				s.Now()); err != nil {
				return false, err
			}
			return true, nil
		}
		checkpoint := recoveryReplayPrefix + pageToken
		if err := s.Store.CheckpointGmailSyncJob(ctx, connection.OwnerID, job.ID, checkpoint,
			job.Seen, job.Imported, job.Duplicates, job.Skipped, job.PagesDone, s.Now()); err != nil {
			return false, err
		}
	}
	return false, nil
}

// failJob records a typed failure. A revoked grant becomes NEEDS_REAUTH (terminal until the owner
// reconnects); a retryable provider failure (rate limit, 5xx) keeps the same job open at its last
// acknowledged checkpoint so the next tick resumes instead of losing the batch.
func (s *Service) failJob(ctx context.Context, connection store.GmailConnection,
	job store.GmailSyncJob, cause error) {
	now := s.Now()
	code := classifyError(cause)
	phase := "delta"
	if job.Kind == "BACKFILL" {
		phase = "backfill"
	}
	if code == "needs_reauth" {
		if err := s.Store.FinishGmailSyncJob(ctx, connection.OwnerID, job.ID, "NEEDS_REAUTH", code,
			now); err != nil {
			s.Log.Warn("gmail_sync_finish_failed")
		}
		// A terminal job can never drain a manual request; drop the marker so status does not
		// stay "connecting" forever. The reconnect CTA is driven by needs_reauth instead.
		if err := s.Store.ClearGmailSyncRequest(ctx, connection.OwnerID, now, now); err != nil {
			s.Log.Warn("gmail_sync_request_clear_failed")
		}
		s.recordFailure(ctx, connection, cause, phase)
		return
	}
	if err := s.Store.RequeueGmailSyncJob(ctx, connection.OwnerID, job.ID, code, now); err != nil {
		s.Log.Warn("gmail_sync_requeue_failed")
	}
	s.recordFailure(ctx, connection, cause, phase)
}

// candidatePlacement pairs a parsed candidate with the WIB month of its transaction date. The
// transaction date — never the email's arrival date — decides the accounting month, so an email
// that arrives after the month boundary still lands in the correct month.
type candidatePlacement struct {
	candidate store.ImportCandidate
	month     string
}

// importMonthPages lists and imports one WIB month, page by page, checkpointing after each
// acknowledged page. It is used by the rolling backfill and by the history-recovery scan.
//
// Gmail's date search filters by email arrival, which is only approximate: a notification for a
// transaction on 30 Nov can arrive on 1 Dec. Rows routed to another month inside the retention
// window are written into that month's own import job (dedupe makes the later canonical scan safe),
// while rows older than the window are recorded with an explicit outside_retention reason instead
// of being silently dropped.
func (s *Service) importMonthPages(ctx context.Context, connection store.GmailConnection,
	accessToken, month, startToken, prefix, queryOverride string,
	checkpoint func(pageProgress) error) (pageProgress, error) {
	gate, err := s.loadSourceGate(ctx, connection.OwnerID)
	if err != nil {
		return pageProgress{}, err
	}
	return s.importMonthPagesWithGate(ctx, connection, accessToken, gate, month, startToken,
		prefix, queryOverride, checkpoint)
}

// importMonthPagesWithGate is the testable core of a month scan. The caller supplies the source
// snapshot so an all-bank backfill and a bank-scoped rescan share the same import path while using
// different query domains and coverage scope.
func (s *Service) importMonthPagesWithGate(ctx context.Context, connection store.GmailConnection,
	accessToken string, gate *sourceGate, month, startToken, prefix, queryOverride string,
	checkpoint func(pageProgress) error) (pageProgress, error) {
	if queryOverride == "" && !gate.eligible() {
		// The owner has no verified active source. Do not create a job and do not scan: a fake
		// "empty" scan would hide the missing bank selection.
		return pageProgress{Done: true}, nil
	}
	now := s.Now()
	templateVersion := ImportJobTemplateVersion
	if queryOverride != "" {
		templateVersion = store.GmailIncrementalImportTemplateVersion
	}
	importJob, err := s.Store.CreateImportJob(ctx, connection.OwnerID, month,
		templateVersion, now)
	if err != nil {
		return pageProgress{}, err
	}
	scanBanks := gate.bankIDs()
	if err := s.Store.TrackImportJobBanks(ctx, connection.OwnerID, importJob.ID, scanBanks,
		now); err != nil {
		s.finalizeMonthJob(ctx, connection.OwnerID, importJob.ID, pageProgress{}, "FAILED",
			"bank_scope_failed")
		return pageProgress{}, err
	}
	// A resumed run starts at page ordinal zero with a different page token; folding the token into
	// the batch key keeps ImportBatch replay detection from comparing two different pages.
	prefix = prefix + ":" + shortTokenHash(startToken)
	months := s.backfillMonths(now)
	window := retention.NewWindow(now)
	retention := monthSet(months)
	extraJobs := map[string]string{}
	extraSeen := map[string]int{}
	progress := pageProgress{NextToken: startToken}
	query := queryOverride
	if query == "" {
		query = s.monthQuery(gate, month)
	}
	for pages := 0; pages < s.Settings.MaxPagesPerRun; pages++ {
		if err := s.ensureOwnerWritable(ctx, connection.OwnerID); err != nil {
			s.finalizeMonthJob(ctx, connection.OwnerID, importJob.ID, progress, "PARTIAL",
				classifyError(err))
			return pageProgress{}, err
		}
		list, err := s.Provider.ListMessages(ctx, accessToken, query, progress.NextToken,
			s.Settings.PageSize)
		if err != nil {
			s.finalizeMonthJob(ctx, connection.OwnerID, importJob.ID, progress, "PARTIAL", classifyError(err))
			return pageProgress{}, err
		}
		placements, err := s.buildCandidates(ctx, connection, accessToken, gate,
			refIDs(list.Messages), month)
		if err != nil {
			s.finalizeMonthJob(ctx, connection.OwnerID, importJob.ID, progress, "PARTIAL", classifyError(err))
			return pageProgress{}, err
		}
		if len(placements) > 0 {
			groups, order := routePlacements(placements, month, retention, window)
			for _, target := range order {
				candidates := groups[target]
				jobID := importJob.ID
				batchKey := fmt.Sprintf("%s:p%d", prefix, pages)
				if target != month {
					jobID, err = s.extraImportJob(ctx, connection.OwnerID, target, extraJobs, now)
					if err != nil {
						s.finalizeMonthJob(ctx, connection.OwnerID, importJob.ID, progress, "PARTIAL", "import_failed")
						return pageProgress{}, err
					}
					batchKey = fmt.Sprintf("%s:%s:p%d", prefix, target, pages)
				}
				var counts store.ImportBatchCounts
				var importedIDs []string
				importErr := s.withDatabaseRetry(ctx, func() error {
					var inner error
					counts, importedIDs, _, inner = s.Store.ImportBatch(ctx, connection.OwnerID, jobID,
						batchKey, candidatesRequestHash(candidates), pages, candidates, false, now)
					return inner
				})
				if importErr != nil {
					s.finalizeMonthJob(ctx, connection.OwnerID, importJob.ID, progress, "FAILED", "import_failed")
					return pageProgress{}, importErr
				}
				progress.Seen += counts.Matched
				progress.Imported += counts.Imported
				progress.Duplicates += counts.Duplicates
				progress.Skipped += counts.Skipped
				if target != month {
					extraSeen[target] += counts.Matched
				}
				s.autoCategorize(ctx, connection.OwnerID, importedIDs)
			}
		}
		progress.NextToken = list.NextPageToken
		progress.PagesDone++
		progress.Done = progress.NextToken == ""
		if err := checkpoint(progress); err != nil {
			return pageProgress{}, err
		}
		if progress.Done {
			break
		}
	}
	if progress.Done {
		finalState := "COMPLETE"
		if progress.Seen == 0 {
			finalState = "EMPTY"
		}
		s.finalizeMonthJob(ctx, connection.OwnerID, importJob.ID, progress, finalState, "")
	} else {
		s.finalizeMonthJob(ctx, connection.OwnerID, importJob.ID, progress, "PARTIAL", "")
	}
	for target, jobID := range extraJobs {
		state := "COMPLETE"
		if extraSeen[target] == 0 {
			state = "EMPTY"
		}
		s.finalizeMonthJob(ctx, connection.OwnerID, jobID, pageProgress{Seen: extraSeen[target]}, state, "")
	}
	return progress, nil
}

// monthSet is the retention window used to accept a late notification for an older transaction.
// Anything outside it gets an explicit rejection instead of a silent drop.
func monthSet(months []string) map[string]bool {
	set := map[string]bool{}
	for _, month := range months {
		set[month] = true
	}
	return set
}

// outsideRetention turns a parsed candidate into an auditable skip. Source identity is preserved so
// a later run that widens the window can still recognise the row.
func outsideRetention(candidate store.ImportCandidate) store.ImportCandidate {
	return store.ImportCandidate{
		Fingerprint:   candidate.Fingerprint,
		SourceRef:     candidate.SourceRef,
		Status:        "UNRESOLVED",
		Reason:        "outside_retention",
		ParserVersion: TemplateVersion,
	}
}

// routePlacements groups parsed candidates by their transaction month. The scanning month stays
// first so the normal path is deterministic; other in-window months are imported into their own
// job; rows outside the exact NFR-15 window stay in the scanning page as UNRESOLVED so the skip is
// auditable. The exact check matters for the partially retained oldest month, whose days before
// Window.Start must not be offered to ImportBatch (validator rejects the whole page).
func routePlacements(placements []candidatePlacement, scanningMonth string,
	retentionMonths map[string]bool, window retention.Window) (map[string][]store.ImportCandidate, []string) {
	groups := map[string][]store.ImportCandidate{}
	order := []string{}
	for _, placement := range placements {
		candidate := placement.candidate
		target := scanningMonth
		if candidate.Status == "PARSED" {
			if !window.Contains(candidate.EventAt) {
				candidate = outsideRetention(candidate)
			} else if placement.month != "" && placement.month != scanningMonth {
				if retentionMonths[placement.month] {
					target = placement.month
				} else {
					candidate = outsideRetention(candidate)
				}
			}
		}
		groups[target] = append(groups[target], candidate)
	}
	// Scanning month first, then the routed months in ascending order for a stable provider plan.
	order = append(order, scanningMonth)
	sorted := make([]string, 0, len(groups))
	for target := range groups {
		if target != scanningMonth {
			sorted = append(sorted, target)
		}
	}
	sort.Strings(sorted)
	order = append(order, sorted...)
	if _, ok := groups[scanningMonth]; !ok {
		order = order[1:]
	}
	return groups, order
}

// extraImportJob keeps one ad-hoc import job per routed month for the duration of a scan, so the
// backfill state of the scanning month stays independent from the late-arrival imports.
func (s *Service) extraImportJob(ctx context.Context, ownerID, month string,
	cache map[string]string, now time.Time) (string, error) {
	if id, ok := cache[month]; ok {
		return id, nil
	}
	job, err := s.Store.CreateImportJob(ctx, ownerID, month, store.GmailIncrementalImportTemplateVersion, now)
	if err != nil {
		return "", err
	}
	cache[month] = job.ID
	return job.ID, nil
}

// transientDatabaseConflict reports the write conflicts a remote libSQL database returns instead
// of waiting for a peer writer. Retrying the bounded unit of work is safe: ImportBatch dedupes by
// batch key and a finalize retry returns the already-finished job unchanged.
func transientDatabaseConflict(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	for _, marker := range []string{"database is locked", "database table is locked", "database is busy", "sqlite_busy"} {
		if strings.Contains(msg, marker) {
			return true
		}
	}
	return false
}

func (s *Service) withDatabaseRetry(ctx context.Context, work func() error) error {
	const attempts = 4
	var err error
	for attempt := 0; attempt < attempts; attempt++ {
		if err = work(); err == nil || !transientDatabaseConflict(err) {
			return err
		}
		if attempt == attempts-1 {
			break
		}
		// The other writer's window is short; back off instead of hammering the shared database.
		time.Sleep(time.Duration(120*(attempt+1)) * time.Millisecond)
	}
	return err
}

func (s *Service) finalizeMonthJob(ctx context.Context, ownerID, jobID string,
	progress pageProgress, state, errorCode string) {
	finalize := func() error {
		_, err := s.Store.FinalizeImportJob(ctx, ownerID, jobID, state, errorCode, s.Now())
		return err
	}
	if err := s.withDatabaseRetry(ctx, finalize); err != nil {
		// The state alone is not actionable when a hosted import cannot finalize; keep the error
		// text (bounded) so operators can tell a count mismatch from a database/transport failure.
		msg := err.Error()
		if len(msg) > 240 {
			msg = msg[:240]
		}
		s.Log.Warn("gmail_import_finalize_failed", "state", state, "error", msg)
	}
}

// autoCategorize hands newly imported transactions to the server-side category pipeline: enqueue
// is provider-free, the drain is bounded and single-flight. A failure here is logged and retried by
// the durable category window; the import stays acknowledged either way.
func (s *Service) autoCategorize(ctx context.Context, ownerID string, transactionIDs []string) {
	if s.Categories == nil || len(transactionIDs) == 0 {
		return
	}
	queued, err := s.Categories.EnqueueImported(ctx, ownerID, transactionIDs)
	if err != nil {
		s.Log.Warn("gmail_category_enqueue_failed")
		return
	}
	if queued == 0 {
		return
	}
	if err := s.Categories.DrainOwner(ctx, ownerID); err != nil {
		s.Log.Warn("gmail_category_drain_failed")
		return
	}
	s.Log.Info("gmail_category_window", "queued", queued)
}

// notifyImported is the nil-safe delta-only notification seam. It runs after ImportBatch has
// committed, so a notifier failure can only lose a best-effort notification, never a transaction.
func (s *Service) notifyImported(ctx context.Context, ownerID string, transactionIDs []string) {
	if s.Notifier == nil || len(transactionIDs) == 0 {
		return
	}
	if err := s.Notifier.NotifyImported(ctx, ownerID, transactionIDs); err != nil {
		s.Log.Warn("gmail_import_notify_failed")
	}
}

// importHistoryMessages parses history message ids, groups them by WIB month and imports each
// group through the normal ingest pipeline. It returns the aggregate counts so the caller can
// checkpoint the DELTA job with the same numbers the per-month import jobs recorded.
func (s *Service) importHistoryMessages(ctx context.Context, connection store.GmailConnection,
	accessToken string, gate *sourceGate, job store.GmailSyncJob, messageIDs []string,
	notify bool) (pageProgress, error) {
	if len(messageIDs) == 0 {
		return pageProgress{}, nil
	}
	now := s.Now()
	byMonth := map[string][]store.ImportCandidate{}
	for _, messageID := range messageIDs {
		candidate, month, err := s.buildCandidate(ctx, connection, accessToken, gate, messageID)
		if err != nil {
			return pageProgress{}, err
		}
		if month == "" {
			month = monthOf(now)
		}
		byMonth[month] = append(byMonth[month], candidate)
	}
	months := make([]string, 0, len(byMonth))
	for month := range byMonth {
		months = append(months, month)
	}
	sort.Strings(months)
	var total pageProgress
	for _, month := range months {
		candidates := byMonth[month]
		importJob, err := s.Store.EnsureGmailHistoryImportJob(ctx, connection.OwnerID, month,
			job.ID, job.PagesDone, now)
		if err != nil {
			return total, err
		}
		for start := 0; start < len(candidates); start += 100 {
			end := start + 100
			if end > len(candidates) {
				end = len(candidates)
			}
			chunk := candidates[start:end]
			var counts store.ImportBatchCounts
			var importedIDs []string
			importErr := s.withDatabaseRetry(ctx, func() error {
				var inner error
				counts, importedIDs, _, inner = s.Store.ImportBatch(ctx, connection.OwnerID,
					importJob.ID, fmt.Sprintf("delta:%s:%d", importJob.ID, start/100),
					candidatesRequestHash(chunk), start/100, chunk, notify, now)
				return inner
			})
			if importErr != nil {
				return total, importErr
			}
			total.Seen += counts.Matched
			total.Imported += counts.Imported
			total.Duplicates += counts.Duplicates
			total.Skipped += counts.Skipped
			s.autoCategorize(ctx, connection.OwnerID, importedIDs)
			if notify {
				s.notifyImported(ctx, connection.OwnerID, importedIDs)
			}
		}
		if err := s.withDatabaseRetry(ctx, func() error {
			_, err := s.Store.FinalizeImportJob(ctx, connection.OwnerID, importJob.ID, "COMPLETE", "", now)
			return err
		}); err != nil {
			return total, err
		}
	}
	return total, nil
}

func (s *Service) buildCandidates(ctx context.Context, connection store.GmailConnection,
	accessToken string, gate *sourceGate, messageIDs []string,
	month string) ([]candidatePlacement, error) {
	placements := make([]candidatePlacement, 0, len(messageIDs))
	for _, messageID := range messageIDs {
		candidate, messageMonth, err := s.buildCandidate(ctx, connection, accessToken, gate,
			messageID)
		if err != nil {
			return nil, err
		}
		if candidate.Status == "PARSED" && messageMonth != month {
			// The Gmail date filter follows email arrival; the parser's transaction date is the
			// accounting truth. Routing (not dropping) happens in importMonthPages.
			placements = append(placements, candidatePlacement{candidate: candidate, month: messageMonth})
			continue
		}
		placements = append(placements, candidatePlacement{candidate: candidate, month: month})
	}
	return placements, nil
}

// buildCandidate fetches one raw message (memory only), decodes and parses it, and returns the
// candidate plus the WIB month it belongs to ("" for unparsed notifications).
func (s *Service) buildCandidate(ctx context.Context, connection store.GmailConnection,
	accessToken string, gate *sourceGate, messageID string) (store.ImportCandidate, string, error) {
	if err := s.ensureOwnerWritable(ctx, connection.OwnerID); err != nil {
		return store.ImportCandidate{}, "", err
	}
	sourceRef := store.GmailSourceRef(connection.AccountEmailHash, messageID)
	raw, err := s.Provider.GetMessage(ctx, accessToken, messageID)
	if err != nil {
		if IsMessageGone(err) {
			// The message was listed but is no longer fetchable (deleted, or moved out of the
			// mailbox view). Record an auditable skip with the source identity so the page, the job
			// and the next tick keep moving instead of replaying this id forever.
			return store.ImportCandidate{
				Fingerprint:   s.Store.IngestFingerprint(sourceRef, "", "", 0, time.Unix(0, 0)),
				SourceRef:     sourceRef,
				Status:        "UNRESOLVED",
				Reason:        ReasonMessageMissing,
				ParserVersion: ImportJobTemplateVersion,
			}, "", nil
		}
		return store.ImportCandidate{}, "", err
	}
	decoded, err := DecodeMessage(raw.Raw)
	if err != nil {
		return store.ImportCandidate{
			Fingerprint:   s.Store.IngestFingerprint(sourceRef, "", "", 0, time.Unix(0, 0)),
			SourceRef:     sourceRef,
			Status:        "UNRESOLVED",
			Reason:        "mime_unreadable",
			ParserVersion: ImportJobTemplateVersion,
		}, "", nil
	}
	gated := gate.parseWithGate(decoded)
	parsed := gated.Parsed
	if parsed.Status != "PARSED" {
		parserVersion := gated.TemplateVersion
		if parserVersion == "" {
			parserVersion = ImportJobTemplateVersion
		}
		return store.ImportCandidate{
			Fingerprint:   s.Store.IngestFingerprint(sourceRef, "", "", 0, time.Unix(0, 0)),
			SourceRef:     sourceRef,
			Status:        "UNRESOLVED",
			Reason:        firstNonEmpty(parsed.Reason, ReasonTemplateUnknown),
			ParserVersion: parserVersion,
			Description:   parsed.Description,
		}, "", nil
	}
	eventAt := parsed.EventAt
	if eventAt.Location() != jakarta {
		eventAt = eventAt.In(jakarta)
	}
	attributes := map[string]any{
		"sourceDomain":    gated.SourceDomain,
		"methodCode":      gated.MethodCode,
		"templateVersion": gated.TemplateVersion,
	}
	if parsed.Reference != "" {
		attributes["reference"] = truncate(sanitize(parsed.Reference), 200)
	}
	importedAmount := parsed.ImportAmountMinor()
	if parsed.TotalMinor > 0 {
		// OI-25 audit trail: the ledger amount is the debited total, while principal/fee/total stay
		// attributable. The fingerprint below still uses the principal so a re-import after this
		// parser upgrade deduplicates against the pre-upgrade row instead of creating a second one.
		attributes["principalMinor"] = parsed.AmountMinor
		attributes["feeMinor"] = parsed.FeeMinor
		attributes["totalMinor"] = parsed.TotalMinor
		attributes["amountBasis"] = "TOTAL"
	} else {
		attributes["amountBasis"] = "PRINCIPAL"
	}
	return store.ImportCandidate{
		Fingerprint: s.Store.IngestFingerprint(sourceRef, parsed.MerchantLabel, parsed.Direction,
			parsed.AmountMinor, eventAt),
		SourceRef:     sourceRef,
		Status:        "PARSED",
		Direction:     parsed.Direction,
		AmountMinor:   importedAmount,
		EventAt:       eventAt,
		BankID:        gated.BankID,
		MethodCode:    gated.MethodCode,
		ParserVersion: gated.TemplateVersion,
		Confidence:    1,
		Description:   parsed.Description,
		MerchantLabel: parsed.MerchantLabel,
		Attributes:    attributes,
	}, monthOf(eventAt), nil
}

// candidatesRequestHash makes the ImportBatch replay detection meaningful: the same page content
// must produce the same hash, a changed page must conflict instead of silently re-importing.
func shortTokenHash(token string) string {
	if token == "" {
		return "start"
	}
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:4])
}

func candidatesRequestHash(candidates []store.ImportCandidate) string {
	hasher := sha256.New()
	for _, candidate := range candidates {
		hasher.Write([]byte(candidate.Fingerprint))
		hasher.Write([]byte{0})
		hasher.Write([]byte(candidate.Status))
		hasher.Write([]byte{0})
		hasher.Write([]byte(candidate.SourceRef))
		hasher.Write([]byte{0})
	}
	return hex.EncodeToString(hasher.Sum(nil))
}

func refIDs(refs []MessageRef) []string {
	ids := make([]string, 0, len(refs))
	for _, ref := range refs {
		if ref.ID != "" {
			ids = append(ids, ref.ID)
		}
	}
	return ids
}
