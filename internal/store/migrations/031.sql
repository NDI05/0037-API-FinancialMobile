-- Jago transfer source activation (2026-12-03 audit).
--
-- Evidence: fixtures/gmail/finance-mobile-v03/jago-mailbox-review/README.md groups eight observed
-- "You have transferred some money" notifications with From/To/Amount/Transaction Date and no
-- explicit success column. The audited transfer fixture/template is the only Jago variant promoted
-- here. It is activated at the source-capability level; the template parser still reports the
-- missing success/reference evidence as an unresolved skip until that work lands.
--
-- src_jago_qris stays inactive: the old QRIS positive status has never been proven, and the QR
-- failure controls must keep winning over any generic QRIS match. No other Jago method/template is
-- activated by this migration.
UPDATE bank_import_sources
SET active = 1,
    evidence_ref = 'fixture:gmail-jago-transfer-v1:audit-2026-12-03',
    activated_at = '2026-12-03T00:00:00Z',
    updated_at = '2026-12-03T00:00:00Z'
WHERE id = 'src_jago_transfer'
  AND catalog_id = 'bank_jago'
  AND method_code = 'TRANSFER'
  AND template_version = 'gmail-jago-v1'
  AND sender_domains = '["jago.com"]';

-- Fail closed for every other Jago variant, including QRIS. This also keeps an unexpected extra
-- Jago row from being active in an upgraded database.
UPDATE bank_import_sources
SET active = 0,
    activated_at = NULL,
    updated_at = '2026-12-03T00:00:00Z'
WHERE catalog_id = 'bank_jago'
  AND id <> 'src_jago_transfer'
  AND active = 1;
