-- Per-bank outcome of one multi-source import job. A single Gmail scan can cover Mandiri and BRI in
-- the same owner/month; the bank summary must not inherit the other bank's job state. Rows are
-- created when the worker starts a job and their counters advance inside ImportBatch.
CREATE TABLE import_job_banks (
  owner_id         TEXT NOT NULL,
  job_id           TEXT NOT NULL,
  bank_id          TEXT NOT NULL,
  state            TEXT NOT NULL
    CHECK (state IN ('CREATED', 'RUNNING', 'COMPLETE', 'PARTIAL', 'FAILED', 'EMPTY', 'PERMISSION_REQUIRED')),
  matched_count    INTEGER NOT NULL DEFAULT 0,
  imported_count   INTEGER NOT NULL DEFAULT 0,
  duplicate_count  INTEGER NOT NULL DEFAULT 0,
  skipped_count    INTEGER NOT NULL DEFAULT 0,
  unresolved_count INTEGER NOT NULL DEFAULT 0,
  updated_at       TEXT NOT NULL,
  PRIMARY KEY (owner_id, job_id, bank_id),
  FOREIGN KEY (owner_id, job_id) REFERENCES import_jobs(owner_id, id) ON DELETE CASCADE,
  FOREIGN KEY (owner_id, bank_id) REFERENCES user_banks(owner_id, bank_id) ON DELETE CASCADE
);
CREATE INDEX idx_import_job_banks_owner_bank
  ON import_job_banks(owner_id, bank_id, updated_at DESC);
