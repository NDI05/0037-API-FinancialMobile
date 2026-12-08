-- 036: allow a deletion request to be withdrawn without pretending it completed.
--
-- The original CHECK constraint only accepted PENDING/COMPLETED. SQLite cannot alter a CHECK in
-- place, so the table is rebuilt with CANCELLED plus the cancellation receipt columns. Every
-- existing row is copied verbatim; receipt hashes, timestamps and aggregate counts are unchanged.
-- A cancelled request is terminal: the owner must submit a new deletion request if they change
-- their mind. Creating a new request stays a separate, authenticated API action.

CREATE TABLE deletion_requests_new (
  id                 TEXT PRIMARY KEY,
  owner_id           TEXT NOT NULL,
  state              TEXT NOT NULL CHECK (state IN ('PENDING', 'COMPLETED', 'CANCELLED')),
  sla_days           INTEGER NOT NULL,
  requested_at       TEXT NOT NULL,
  completed_at       TEXT,
  cancelled_at       TEXT,
  cancel_reason      TEXT,
  cancelled_by       TEXT,
  aggregates_deleted INTEGER NOT NULL DEFAULT 0,
  receipt_hash       TEXT NOT NULL DEFAULT '',
  created_at         TEXT NOT NULL
);

INSERT INTO deletion_requests_new
  (id, owner_id, state, sla_days, requested_at, completed_at, aggregates_deleted,
   receipt_hash, created_at)
SELECT id, owner_id, state, sla_days, requested_at, completed_at, aggregates_deleted,
       receipt_hash, created_at
FROM deletion_requests;

DROP TABLE deletion_requests;

ALTER TABLE deletion_requests_new RENAME TO deletion_requests;

CREATE INDEX idx_deletion_owner_state ON deletion_requests(owner_id, state);

CREATE INDEX idx_deletion_receipt ON deletion_requests(receipt_hash);
