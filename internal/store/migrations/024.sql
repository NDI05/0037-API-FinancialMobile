-- Finance Mobile v0.3 bank dimension for transactions.
--
-- bank_id is nullable because every row written before this migration has no trustworthy bank
-- mapping. The migration deliberately does not guess or backfill one (FR-95, DR-06). New manual
-- rows are required to carry a bank by the trigger below; imported rows attach a bank only when
-- the parser can prove it.
ALTER TABLE transactions ADD COLUMN bank_id TEXT;
ALTER TABLE transactions ADD COLUMN method_code TEXT;

CREATE INDEX idx_transactions_owner_bank_month
  ON transactions(owner_id, bank_id, month_id, deleted_at, event_at_ms DESC, id);
