-- Finance Mobile v0.3 summaries gain an optional bank dimension.
--
-- Historical rows are preserved verbatim with bank_id NULL: no migration can infer which bank a
-- pre-v0.3 aggregate belonged to. The expression unique index keeps one legacy (NULL) summary per
-- owner/month while allowing one summary per selected bank alongside it.
CREATE TABLE summaries_new (
  id             TEXT PRIMARY KEY,
  owner_id       TEXT NOT NULL,
  month_id       TEXT NOT NULL,
  bank_id        TEXT,
  input_revision INTEGER NOT NULL,
  coverage       TEXT NOT NULL,
  ciphertext     BLOB NOT NULL,
  iv             BLOB NOT NULL,
  tag            BLOB NOT NULL,
  key_version    INTEGER NOT NULL,
  created_at     TEXT NOT NULL,
  updated_at     TEXT NOT NULL,
  FOREIGN KEY (owner_id, bank_id) REFERENCES user_banks(owner_id, bank_id)
);
INSERT INTO summaries_new
  (id, owner_id, month_id, bank_id, input_revision, coverage, ciphertext, iv, tag, key_version,
   created_at, updated_at)
SELECT id, owner_id, month_id, NULL, input_revision, coverage, ciphertext, iv, tag, key_version,
   created_at, updated_at
  FROM summaries;
DROP TABLE summaries;
ALTER TABLE summaries_new RENAME TO summaries;
CREATE UNIQUE INDEX ux_summaries_owner_bank_month
  ON summaries(owner_id, COALESCE(bank_id, ''), month_id);

-- Analysis rows inherit the same optional bank dimension. Legacy rows stay NULL and are not
-- rewritten.
ALTER TABLE analyses ADD COLUMN bank_id TEXT;
CREATE INDEX idx_analyses_owner_bank_month ON analyses(owner_id, bank_id, month_id);
