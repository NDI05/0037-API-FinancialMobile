-- Forward-only hold for Jago TRANSFER. Migration 031 activated the audited transfer template, but
-- the parser fix on this branch has no live OAuth/mailbox proof and two PM P0 regressions remain
-- open against real mail. Jago QRIS was never activated. A fresh install and every upgrade must
-- therefore end with both Jago sources inactive.
--
-- Reactivation requires a separate forward migration after all of: (1) both Jago P0 regressions
-- pass against authorized live or synthetic mailbox evidence, (2) storage and duplicate-replay
-- behaviour are verified, and (3) the owner authorizes live use. Never edit 031 or this file.
UPDATE bank_import_sources
   SET active = 0,
       evidence_ref = 'docs/reports/evidence/DATA_FOLLOWUP_2026-12-03.md#jago-transfer-hold',
       activated_at = NULL,
       updated_at = '2026-12-03T00:00:00Z'
 WHERE id = 'src_jago_transfer'
   AND catalog_id = 'bank_jago'
   AND method_code = 'TRANSFER'
   AND template_version = 'gmail-jago-v1';

UPDATE bank_import_sources
   SET active = 0,
       evidence_ref = 'docs/reports/evidence/DATA_FOLLOWUP_2026-12-03.md#jago-qris-hold',
       activated_at = NULL,
       updated_at = '2026-12-03T00:00:00Z'
 WHERE id = 'src_jago_qris'
   AND catalog_id = 'bank_jago'
   AND method_code = 'QRIS'
   AND template_version = 'gmail-jago-v1';
