-- Search and onboarding-status indices. Bank selection and import support stay separate entities;
-- import support is derived from bank_import_sources.active, not stored as a mutable bank flag.
CREATE INDEX idx_bank_catalog_active_name
  ON bank_catalog(active, display_name COLLATE NOCASE);
CREATE INDEX idx_bank_catalog_active_code
  ON bank_catalog(active, stable_code COLLATE NOCASE);
CREATE INDEX idx_user_banks_catalog
  ON user_banks(catalog_id) WHERE catalog_id IS NOT NULL;
CREATE INDEX idx_users_onboarding_incomplete
  ON users(registration_completed_at) WHERE registration_completed_at IS NULL;
CREATE INDEX idx_auth_sessions_owner_scope
  ON auth_sessions(owner_id, scope);
