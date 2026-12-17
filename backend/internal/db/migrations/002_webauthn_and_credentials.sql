PRAGMA foreign_keys = ON;

ALTER TABLE users ADD COLUMN webauthn_handle BLOB;

ALTER TABLE passkey_credentials ADD COLUMN credential_json TEXT NOT NULL DEFAULT '';

CREATE TABLE IF NOT EXISTS webauthn_challenges (
    token_hash TEXT PRIMARY KEY,
    user_id INTEGER REFERENCES users(id) ON DELETE CASCADE,
    kind TEXT NOT NULL CHECK (kind IN ('register', 'login')),
    session_json TEXT NOT NULL,
    expires_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_wa_challenges_exp ON webauthn_challenges(expires_at);
