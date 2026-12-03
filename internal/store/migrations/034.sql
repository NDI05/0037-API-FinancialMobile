-- Activate the Jago templates verified against live mail and approved 4 December 2026.
-- The QRIS parser still rejects positive or missing tips and unaudited templates.
UPDATE bank_import_sources
   SET active = 1,
       evidence_ref = 'docs/reports/evidence/LIVE_CLOSURE_2026-12-03.md#31-qris-desember-2026',
       activated_at = '2026-12-03T17:00:00Z',
       updated_at = '2026-12-03T17:00:00Z'
 WHERE id = 'src_jago_qris'
   AND catalog_id = 'bank_jago'
   AND method_code = 'QRIS'
   AND template_version = 'gmail-jago-v1';

UPDATE bank_import_sources
   SET active = 1,
       evidence_ref = 'docs/reports/evidence/LIVE_CLOSURE_2026-12-03.md#32-transfer-november-2026',
       activated_at = '2026-12-03T17:00:00Z',
       updated_at = '2026-12-03T17:00:00Z'
 WHERE id = 'src_jago_transfer'
   AND catalog_id = 'bank_jago'
   AND method_code = 'TRANSFER'
   AND template_version = 'gmail-jago-v1';
