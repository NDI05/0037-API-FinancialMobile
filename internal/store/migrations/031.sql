-- Jago TRANSFER activation after the 3 December 2026 mailbox audit. Only the exact audited
-- completed outgoing-transfer narrative is treated as a success marker by gmail-jago-v1. QRIS stays
-- inactive: the older explicit-QRIS form has no validated positive-status marker, and the recent
-- generic payment form proves success but not the method.
UPDATE bank_import_sources
   SET active = 1,
       evidence_ref = 'docs/reports/evidence/GMAIL_JAGO_FOLLOWUP_2026-12-03.md#transfer-keluar-selesai',
       activated_at = '2026-12-03T00:00:00Z',
       updated_at = '2026-12-03T00:00:00Z'
 WHERE id = 'src_jago_transfer';

UPDATE bank_import_sources
   SET evidence_ref = 'docs/reports/evidence/GMAIL_JAGO_FOLLOWUP_2026-12-03.md#qris-ditahan',
       updated_at = '2026-12-03T00:00:00Z'
 WHERE id = 'src_jago_qris';
