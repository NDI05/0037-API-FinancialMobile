-- Per-bank accounting for one multi-source import job.
--
-- import_jobs records one aggregate state for a scan that may cover several selected banks. That
-- aggregate cannot answer "was Mandiri complete while BRI failed/empty?" without leaking one bank's
-- outcome into another. This table keeps the intended bank set from job creation plus the observed
-- per-bank candidate counts, so summary coverage can be scoped to owner + bank + month.
--
-- A job only writes rows here when the store can prove the bank was part of the scan:
--   * CreateImportJob snapshots every selected, non-archived bank that has an active import source
--     for the Gmail multi-source lane (gmail-multi-source-v1). Those rows start PENDING and inherit
--     the job's terminal state at finalization.
--   * ImportBatch records a bank observed on a candidate even when the source was activated after
--     the snapshot.
-- Legacy/device jobs have no per-bank rows and therefore must not claim email completeness for a
-- selected bank; coverage falls back to the manual-only PARTIAL/EMPTY answer.
CREATE TABLE import_job_banks (
  owner_id         TEXT NOT NULL,
  job_id           TEXT NOT NULL,
  bank_id          TEXT NOT NULL,
  catalog_id       TEXT REFERENCES bank_catalog(id),
  state            TEXT NOT NULL DEFAULT 'PENDING'
    CHECK (state IN ('PENDING', 'RUNNING', 'COMPLETE', 'PARTIAL', 'FAILED', 'EMPTY',
                     'PERMISSION_REQUIRED')),
  matched_count    INTEGER NOT NULL DEFAULT 0 CHECK (matched_count >= 0),
  imported_count   INTEGER NOT NULL DEFAULT 0 CHECK (imported_count >= 0),
  duplicate_count  INTEGER NOT NULL DEFAULT 0 CHECK (duplicate_count >= 0),
  skipped_count    INTEGER NOT NULL DEFAULT 0 CHECK (skipped_count >= 0),
  unresolved_count INTEGER NOT NULL DEFAULT 0 CHECK (unresolved_count >= 0),
  created_at       TEXT NOT NULL,
  updated_at       TEXT NOT NULL,
  PRIMARY KEY (owner_id, job_id, bank_id),
  FOREIGN KEY (owner_id, job_id) REFERENCES import_jobs(owner_id, id) ON DELETE CASCADE,
  FOREIGN KEY (owner_id, bank_id) REFERENCES user_banks(owner_id, bank_id) ON DELETE CASCADE
);
CREATE INDEX idx_import_job_banks_owner_bank
  ON import_job_banks(owner_id, bank_id, updated_at DESC);
CREATE INDEX idx_import_job_banks_owner_job
  ON import_job_banks(owner_id, job_id);

-- Skips are auditable per bank when the candidate carried a proven bank. Unresolved notifications
-- that never passed the source gate stay NULL instead of being guessed into a bank.
ALTER TABLE import_skipped ADD COLUMN bank_id TEXT;
CREATE INDEX idx_import_skipped_owner_bank
  ON import_skipped(owner_id, bank_id, job_id);
