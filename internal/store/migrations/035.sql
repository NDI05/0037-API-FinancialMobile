-- Bank-scoped backfill jobs.
--
-- The initial rolling-window backfill has one BACKFILL job per owner/month and scans every selected
-- bank with an active source. When a bank source is activated after those month jobs already
-- completed (for example Jago on an older account), the month cannot be reopened without rescanning
-- every other bank. A bank scope makes that rescan independent, resumable and idempotent: one job
-- per owner/bank/month, while legacy all-bank jobs keep bank_id NULL.
ALTER TABLE gmail_sync_jobs ADD COLUMN bank_id TEXT;

-- The old unique index allowed only one BACKFILL row per owner/month. COALESCE keeps the legacy
-- all-bank scope unique while giving each bank its own row for the same month.
DROP INDEX IF EXISTS idx_gmail_sync_jobs_backfill_month;
CREATE UNIQUE INDEX idx_gmail_sync_jobs_backfill_scope
  ON gmail_sync_jobs(owner_id, month_id, COALESCE(bank_id, '')) WHERE kind = 'BACKFILL';

CREATE INDEX idx_gmail_sync_jobs_backfill_bank
  ON gmail_sync_jobs(owner_id, bank_id, month_id)
  WHERE kind = 'BACKFILL' AND bank_id IS NOT NULL;
