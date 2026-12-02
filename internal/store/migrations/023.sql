-- Finance Mobile v0.3 onboarding identity and curated bank catalog.
--
-- registration_completed_at is NULL until the owner has saved at least one bank through the
-- onboarding flow. Password accounts keep their legacy behavior (migration 028 backfills them).
ALTER TABLE users ADD COLUMN registration_completed_at TEXT;

-- Onboarding sessions may only use the small onboarding-safe route set. Existing sessions are
-- full sessions; the column default keeps that true for every row written before this migration.
ALTER TABLE auth_sessions ADD COLUMN scope TEXT NOT NULL DEFAULT 'full'
  CHECK (scope IN ('onboarding', 'full'));

-- Curated snapshot of Indonesian institutions. This is a reviewed copy served by the backend,
-- not a live remote lookup (FR-87). stable_code is the durable identity; display names and aliases
-- can be revised without changing it.
CREATE TABLE bank_catalog (
  id               TEXT PRIMARY KEY,
  stable_code      TEXT NOT NULL UNIQUE,
  display_name     TEXT NOT NULL,
  aliases          TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(aliases)),
  active           INTEGER NOT NULL DEFAULT 1 CHECK (active IN (0, 1)),
  catalog_revision INTEGER NOT NULL,
  created_at       TEXT NOT NULL,
  updated_at       TEXT NOT NULL
);

INSERT INTO bank_catalog
  (id, stable_code, display_name, aliases, active, catalog_revision, created_at, updated_at)
VALUES
  ('bank_mandiri', 'MANDIRI', 'Bank Mandiri',
   '["mandiri","bank mandiri","livin","livin by mandiri"]', 1, 1,
   '2026-12-02T00:00:00Z', '2026-12-02T00:00:00Z'),
  ('bank_bca', 'BCA', 'Bank Central Asia',
   '["bca","bank central asia","klikbca","mybca"]', 1, 1,
   '2026-12-02T00:00:00Z', '2026-12-02T00:00:00Z'),
  ('bank_bri', 'BRI', 'Bank Rakyat Indonesia',
   '["bri","bank rakyat indonesia","brimo"]', 1, 1,
   '2026-12-02T00:00:00Z', '2026-12-02T00:00:00Z'),
  ('bank_bni', 'BNI', 'Bank Negara Indonesia',
   '["bni","bank negara indonesia","wondr"]', 1, 1,
   '2026-12-02T00:00:00Z', '2026-12-02T00:00:00Z'),
  ('bank_btn', 'BTN', 'Bank Tabungan Negara',
   '["btn","bank tabungan negara"]', 1, 1,
   '2026-12-02T00:00:00Z', '2026-12-02T00:00:00Z'),
  ('bank_bsi', 'BSI', 'Bank Syariah Indonesia',
   '["bsi","bank syariah indonesia","mandiri syariah","bri syariah"]', 1, 1,
   '2026-12-02T00:00:00Z', '2026-12-02T00:00:00Z'),
  ('bank_cimb_niaga', 'CIMB_NIAGA', 'CIMB Niaga',
   '["cimb","cimb niaga","octo"]', 1, 1,
   '2026-12-02T00:00:00Z', '2026-12-02T00:00:00Z'),
  ('bank_permata', 'PERMATA', 'Bank Permata',
   '["permata","bank permata","permata me"]', 1, 1,
   '2026-12-02T00:00:00Z', '2026-12-02T00:00:00Z'),
  ('bank_danamon', 'DANAMON', 'Bank Danamon',
   '["danamon","bank danamon"]', 1, 1,
   '2026-12-02T00:00:00Z', '2026-12-02T00:00:00Z'),
  ('bank_mega', 'MEGA', 'Bank Mega',
   '["mega","bank mega"]', 1, 1,
   '2026-12-02T00:00:00Z', '2026-12-02T00:00:00Z'),
  ('bank_jago', 'JAGO', 'Bank Jago',
   '["jago","bank jago"]', 1, 1,
   '2026-12-02T00:00:00Z', '2026-12-02T00:00:00Z'),
  ('bank_btpn', 'BTPN', 'BTPN',
   '["btpn","bank btpn","jenius","jenius by btpn"]', 1, 1,
   '2026-12-02T00:00:00Z', '2026-12-02T00:00:00Z'),
  ('bank_ocbc', 'OCBC', 'OCBC Indonesia',
   '["ocbc","ocbc indonesia","ocbc nisp"]', 1, 1,
   '2026-12-02T00:00:00Z', '2026-12-02T00:00:00Z'),
  ('bank_panin', 'PANIN', 'Panin Bank',
   '["panin","panin bank"]', 1, 1,
   '2026-12-02T00:00:00Z', '2026-12-02T00:00:00Z'),
  ('bank_maybank', 'MAYBANK', 'Maybank Indonesia',
   '["maybank","maybank indonesia","bii"]', 1, 1,
   '2026-12-02T00:00:00Z', '2026-12-02T00:00:00Z'),
  ('bank_uob', 'UOB', 'UOB Indonesia',
   '["uob","uob indonesia","tabel"]', 1, 1,
   '2026-12-02T00:00:00Z', '2026-12-02T00:00:00Z'),
  ('bank_bjb', 'BJB', 'Bank BJB',
   '["bjb","bank bjb","bank jabar banten"]', 1, 1,
   '2026-12-02T00:00:00Z', '2026-12-02T00:00:00Z'),
  ('bank_dki', 'DKI', 'Bank DKI',
   '["dki","bank dki","jakone"]', 1, 1,
   '2026-12-02T00:00:00Z', '2026-12-02T00:00:00Z'),
  ('bank_jateng', 'JATENG', 'Bank Jateng',
   '["jateng","bank jateng","bank jawa tengah"]', 1, 1,
   '2026-12-02T00:00:00Z', '2026-12-02T00:00:00Z'),
  ('bank_jatim', 'JATIM', 'Bank Jatim',
   '["jatim","bank jatim","bank jawa timur"]', 1, 1,
   '2026-12-02T00:00:00Z', '2026-12-02T00:00:00Z'),
  ('bank_nagari', 'NAGARI', 'Bank Nagari',
   '["nagari","bank nagari","bank sumbar"]', 1, 1,
   '2026-12-02T00:00:00Z', '2026-12-02T00:00:00Z'),
  ('bank_sulselbar', 'SULSELBAR', 'Bank Sulselbar',
   '["sulselbar","bank sulselbar","bank sulawesi selatan barat"]', 1, 1,
   '2026-12-02T00:00:00Z', '2026-12-02T00:00:00Z'),
  ('bank_kalbar', 'KALBAR', 'Bank Kalbar',
   '["kalbar","bank kalbar","bank kalimantan barat"]', 1, 1,
   '2026-12-02T00:00:00Z', '2026-12-02T00:00:00Z'),
  ('bank_kaltimtara', 'KALTIMTARA', 'Bank Kaltimtara',
   '["kaltimtara","bank kaltimtara","bank kalimantan timur utara"]', 1, 1,
   '2026-12-02T00:00:00Z', '2026-12-02T00:00:00Z'),
  ('bank_babel', 'BABEL', 'Bank Babel',
   '["babel","bank babel","bank bangka belitung"]', 1, 1,
   '2026-12-02T00:00:00Z', '2026-12-02T00:00:00Z'),
  ('bank_lampung', 'LAMPUNG', 'Bank Lampung',
   '["lampung","bank lampung"]', 1, 1,
   '2026-12-02T00:00:00Z', '2026-12-02T00:00:00Z'),
  ('bank_ntb', 'NTB', 'Bank NTB Syariah',
   '["ntb","bank ntb","bank ntb syariah"]', 1, 1,
   '2026-12-02T00:00:00Z', '2026-12-02T00:00:00Z'),
  ('bank_ntt', 'NTT', 'Bank NTT',
   '["ntt","bank ntt"]', 1, 1,
   '2026-12-02T00:00:00Z', '2026-12-02T00:00:00Z'),
  ('bank_papua', 'PAPUA', 'Bank Papua',
   '["papua","bank papua"]', 1, 1,
   '2026-12-02T00:00:00Z', '2026-12-02T00:00:00Z'),
  ('bank_aceh', 'ACEH', 'Bank Aceh Syariah',
   '["aceh","bank aceh","bank aceh syariah"]', 1, 1,
   '2026-12-02T00:00:00Z', '2026-12-02T00:00:00Z'),
  ('bank_muamalat', 'MUAMALAT', 'Bank Muamalat',
   '["muamalat","bank muamalat"]', 1, 1,
   '2026-12-02T00:00:00Z', '2026-12-02T00:00:00Z'),
  ('bank_mega_syariah', 'MEGA_SYARIAH', 'Bank Mega Syariah',
   '["mega syariah","bank mega syariah"]', 1, 1,
   '2026-12-02T00:00:00Z', '2026-12-02T00:00:00Z'),
  ('bank_bca_syariah', 'BCA_SYARIAH', 'BCA Syariah',
   '["bca syariah","bank bca syariah"]', 1, 1,
   '2026-12-02T00:00:00Z', '2026-12-02T00:00:00Z'),
  ('bank_bni_syariah', 'BNI_SYARIAH', 'BNI Syariah',
   '["bni syariah"]', 1, 1,
   '2026-12-02T00:00:00Z', '2026-12-02T00:00:00Z');

-- Owner-scoped bank selection. bank_id is the stable user-facing id (ub_...). catalog_id is NULL
-- only for the "Bank Lain" custom option, which carries a bounded custom label instead.
-- Archiving never changes bank_id or label_snapshot, so historical transactions stay resolvable.
CREATE TABLE user_banks (
  owner_id       TEXT NOT NULL REFERENCES users(owner_id) ON DELETE CASCADE,
  bank_id        TEXT NOT NULL,
  catalog_id     TEXT REFERENCES bank_catalog(id),
  custom_name    TEXT,
  label_snapshot TEXT NOT NULL,
  selected_at    TEXT NOT NULL,
  updated_at     TEXT NOT NULL,
  archived_at    TEXT,
  PRIMARY KEY (owner_id, bank_id),
  -- Exactly one identity: a curated catalog row or a bounded user-supplied "Bank Lain" label.
  CHECK (
    (catalog_id IS NOT NULL AND custom_name IS NULL) OR
    (catalog_id IS NULL AND custom_name IS NOT NULL AND
      length(trim(custom_name)) BETWEEN 1 AND 80)
  )
);
CREATE UNIQUE INDEX ux_user_banks_owner_catalog
  ON user_banks(owner_id, catalog_id) WHERE catalog_id IS NOT NULL;
CREATE INDEX idx_user_banks_owner_active
  ON user_banks(owner_id, archived_at, selected_at);

-- Import support is a per-bank/method/template capability, deliberately separate from bank
-- selection (FR-86). A selected bank is still manual-only until its source row is active.
-- Production sender domains only; tests inject fixture domains through parser configuration.
CREATE TABLE bank_import_sources (
  id               TEXT PRIMARY KEY,
  catalog_id       TEXT NOT NULL REFERENCES bank_catalog(id),
  method_code      TEXT NOT NULL CHECK (method_code IN ('QRIS', 'TRANSFER', 'BI_FAST')),
  sender_domains   TEXT NOT NULL CHECK (json_valid(sender_domains)),
  template_version TEXT NOT NULL,
  active           INTEGER NOT NULL DEFAULT 0 CHECK (active IN (0, 1)),
  evidence_ref     TEXT,
  activated_at     TEXT,
  created_at       TEXT NOT NULL,
  updated_at       TEXT NOT NULL,
  UNIQUE (catalog_id, method_code, template_version)
);
CREATE INDEX idx_bank_import_sources_catalog_active
  ON bank_import_sources(catalog_id, active);

INSERT INTO bank_import_sources
  (id, catalog_id, method_code, sender_domains, template_version, active, evidence_ref,
   activated_at, created_at, updated_at)
VALUES
  ('src_mandiri_qris', 'bank_mandiri', 'QRIS', '["bankmandiri.co.id"]',
   'gmail-livin-v3', 1, 'parser:gmail-livin-v3', '2026-12-02T00:00:00Z',
   '2026-12-02T00:00:00Z', '2026-12-02T00:00:00Z'),
  ('src_mandiri_bifast', 'bank_mandiri', 'BI_FAST', '["bankmandiri.co.id"]',
   'gmail-livin-v3', 1, 'parser:gmail-livin-v3', '2026-12-02T00:00:00Z',
   '2026-12-02T00:00:00Z', '2026-12-02T00:00:00Z'),
  ('src_bri_qris', 'bank_bri', 'QRIS', '["bri.co.id"]',
   'gmail-bri-v1', 1, 'parser:gmail-bri-v1', '2026-12-02T00:00:00Z',
   '2026-12-02T00:00:00Z', '2026-12-02T00:00:00Z'),
  ('src_bri_transfer', 'bank_bri', 'TRANSFER', '["bri.co.id"]',
   'gmail-bri-v1', 1, 'parser:gmail-bri-v1', '2026-12-02T00:00:00Z',
   '2026-12-02T00:00:00Z', '2026-12-02T00:00:00Z'),
  ('src_bri_bifast', 'bank_bri', 'BI_FAST', '["bri.co.id"]',
   'gmail-bri-v1', 1, 'parser:gmail-bri-v1', '2026-12-02T00:00:00Z',
   '2026-12-02T00:00:00Z', '2026-12-02T00:00:00Z'),
  -- Jago stays inactive: fixture evidence is ambiguous (no QRIS marker and no explicit
  -- success/reference marker in transfer), so it must not be advertised as import-capable.
  ('src_jago_qris', 'bank_jago', 'QRIS', '["jago.com"]',
   'gmail-jago-v1', 0, 'fixture:gmail-jago-qris-ambiguous', NULL,
   '2026-12-02T00:00:00Z', '2026-12-02T00:00:00Z'),
  ('src_jago_transfer', 'bank_jago', 'TRANSFER', '["jago.com"]',
   'gmail-jago-v1', 0, 'fixture:gmail-jago-transfer-ambiguous', NULL,
   '2026-12-02T00:00:00Z', '2026-12-02T00:00:00Z');
