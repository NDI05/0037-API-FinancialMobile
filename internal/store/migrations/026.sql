-- Finance Mobile v0.3 notification identity and delivery entities.
--
-- Notifications are opt-in (default 0), owner-scoped, and never carry financial values in the
-- event or delivery row. The encrypted push token is the only secret here.
CREATE TABLE notification_preferences (
  owner_id       TEXT PRIMARY KEY REFERENCES users(owner_id) ON DELETE CASCADE,
  enabled        INTEGER NOT NULL DEFAULT 0 CHECK (enabled IN (0, 1)),
  notice_version TEXT NOT NULL DEFAULT '',
  updated_at     TEXT NOT NULL
);

CREATE TABLE device_registrations (
  id                     TEXT PRIMARY KEY,
  owner_id               TEXT NOT NULL REFERENCES users(owner_id) ON DELETE CASCADE,
  install_id             TEXT NOT NULL,
  platform               TEXT NOT NULL CHECK (platform IN ('ANDROID')),
  push_token_ciphertext  BLOB,
  push_token_iv          BLOB,
  push_token_tag         BLOB,
  push_token_key_version INTEGER,
  active_at              TEXT NOT NULL,
  revoked_at             TEXT,
  UNIQUE (owner_id, install_id),
  UNIQUE (owner_id, id),
  CHECK (
    (push_token_ciphertext IS NULL AND push_token_iv IS NULL AND push_token_tag IS NULL
      AND push_token_key_version IS NULL)
    OR
    (push_token_ciphertext IS NOT NULL AND push_token_iv IS NOT NULL AND push_token_tag IS NOT NULL
      AND push_token_key_version IS NOT NULL)
  )
);
CREATE INDEX idx_device_registrations_owner_active
  ON device_registrations(owner_id, revoked_at, active_at);

CREATE TABLE notification_events (
  id           TEXT PRIMARY KEY,
  owner_id     TEXT NOT NULL REFERENCES users(owner_id) ON DELETE CASCADE,
  event_key    TEXT NOT NULL,
  origin       TEXT NOT NULL CHECK (origin = 'DELTA'),
  tx_count     INTEGER NOT NULL CHECK (tx_count > 0),
  state        TEXT NOT NULL CHECK (state IN ('PENDING', 'SENT', 'CANCELLED')),
  committed_at TEXT NOT NULL,
  created_at   TEXT NOT NULL,
  UNIQUE (owner_id, event_key),
  UNIQUE (owner_id, id)
);
CREATE INDEX idx_notification_events_owner_state
  ON notification_events(owner_id, state, created_at);

CREATE TABLE notification_event_transactions (
  owner_id TEXT NOT NULL,
  event_id TEXT NOT NULL,
  tx_id    TEXT NOT NULL,
  PRIMARY KEY (owner_id, event_id, tx_id),
  FOREIGN KEY (owner_id, event_id) REFERENCES notification_events(owner_id, id)
    ON DELETE CASCADE,
  FOREIGN KEY (owner_id, tx_id) REFERENCES transactions(owner_id, id)
    ON DELETE CASCADE
);
CREATE INDEX idx_notification_event_transactions_tx
  ON notification_event_transactions(owner_id, tx_id);

CREATE TABLE notification_deliveries (
  owner_id      TEXT NOT NULL,
  event_id      TEXT NOT NULL,
  device_id     TEXT NOT NULL,
  state         TEXT NOT NULL CHECK (state IN ('PENDING', 'SENT', 'FAILED', 'CANCELLED')),
  attempts      INTEGER NOT NULL DEFAULT 0 CHECK (attempts >= 0),
  next_retry_at TEXT,
  sent_at       TEXT,
  provider_ref  TEXT,
  PRIMARY KEY (owner_id, event_id, device_id),
  FOREIGN KEY (owner_id, event_id) REFERENCES notification_events(owner_id, id)
    ON DELETE CASCADE,
  FOREIGN KEY (owner_id, device_id) REFERENCES device_registrations(owner_id, id)
    ON DELETE CASCADE
);
CREATE INDEX idx_notification_deliveries_due
  ON notification_deliveries(state, next_retry_at);
