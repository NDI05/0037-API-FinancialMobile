-- A row that becomes MANUAL through an update must also carry a bank. The insert-only trigger in
-- 024 would let an EMAIL row be relabelled MANUAL with no bank, so close that path as well.
CREATE TRIGGER trg_transactions_manual_bank_update
BEFORE UPDATE OF source, bank_id ON transactions
WHEN NEW.source = 'MANUAL' AND NEW.bank_id IS NULL
BEGIN
  SELECT RAISE(ABORT, 'manual_bank_required');
END
