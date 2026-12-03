-- Delta notification recovery and single-claim delivery.
--
-- A Gmail delta import commits transactions and then asks the store to persist one notification
-- event. That second write can fail, and the batch replay afterwards reports every row as a
-- duplicate, so the event would be lost until the same transaction is seen again (never). The
-- eligibility marker is written by ImportBatch inside the same transaction that inserts the row:
-- it is durable provenance, not a temporary queue, and only a newly inserted delta DEBIT gets it.
-- Backfill and history-recovery batches pass 0, which is also the default for every legacy row, so
-- no historical row can ever become a notification after this migration.
ALTER TABLE transactions ADD COLUMN notification_eligible INTEGER NOT NULL DEFAULT 0
  CHECK (notification_eligible IN (0, 1));

-- Reconciliation reads owner-scoped eligible rows with no event link, oldest first.
CREATE INDEX idx_transactions_notification_backlog
  ON transactions(owner_id, created_at, id) WHERE notification_eligible = 1;

-- A delivery claim prevents two workers from sending the same push twice. The lease is cleared on
-- a recorded result and expires by itself if the claiming process dies mid-send, which keeps the
-- existing at-least-once retry behaviour instead of losing the delivery.
ALTER TABLE notification_deliveries ADD COLUMN claimed_until TEXT;

CREATE INDEX idx_notification_deliveries_active
  ON notification_deliveries(owner_id, state, next_retry_at, claimed_until);
