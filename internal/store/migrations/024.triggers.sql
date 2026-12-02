-- Bank ownership is enforced in the database so a bug in a write path cannot attach a transaction
-- to another owner's bank. Both triggers fail closed with stable error strings the store maps.
CREATE TRIGGER trg_transactions_bank_owner_insert
BEFORE INSERT ON transactions
WHEN NEW.bank_id IS NOT NULL
 AND NOT EXISTS (
   SELECT 1 FROM user_banks ub
    WHERE ub.owner_id = NEW.owner_id AND ub.bank_id = NEW.bank_id
 )
BEGIN
  SELECT RAISE(ABORT, 'transaction_bank_owner_mismatch');
END
-- @statement
CREATE TRIGGER trg_transactions_bank_owner_update
BEFORE UPDATE OF owner_id, bank_id ON transactions
WHEN NEW.bank_id IS NOT NULL
 AND NOT EXISTS (
   SELECT 1 FROM user_banks ub
    WHERE ub.owner_id = NEW.owner_id AND ub.bank_id = NEW.bank_id
 )
BEGIN
  SELECT RAISE(ABORT, 'transaction_bank_owner_mismatch');
END
-- @statement
CREATE TRIGGER trg_transactions_manual_bank_insert
BEFORE INSERT ON transactions
WHEN NEW.source = 'MANUAL' AND NEW.bank_id IS NULL
BEGIN
  SELECT RAISE(ABORT, 'manual_bank_required');
END
-- @statement
-- CHECK-equivalent for engines that accept the column: only the three reviewed methods (or NULL
-- for a legacy/repaired row without a proven method) may be written.
CREATE TRIGGER trg_transactions_method_code_insert
BEFORE INSERT ON transactions
WHEN NEW.method_code IS NOT NULL
 AND NEW.method_code NOT IN ('QRIS', 'TRANSFER', 'BI_FAST')
BEGIN
  SELECT RAISE(ABORT, 'invalid_method_code');
END
-- @statement
CREATE TRIGGER trg_transactions_method_code_update
BEFORE UPDATE OF method_code ON transactions
WHEN NEW.method_code IS NOT NULL
 AND NEW.method_code NOT IN ('QRIS', 'TRANSFER', 'BI_FAST')
BEGIN
  SELECT RAISE(ABORT, 'invalid_method_code');
END
