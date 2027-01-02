-- Expand-only migration: persistent Webmail sessions keyed by token digest.
CREATE TABLE IF NOT EXISTS web_sessions (
    token_hash BYTEA PRIMARY KEY CHECK (octet_length(token_hash) = 32),
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    selected_user_id INTEGER REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at TIMESTAMPTZ NOT NULL,
    revoked_at TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS web_sessions_user_idx ON web_sessions (user_id);
CREATE INDEX IF NOT EXISTS web_sessions_selected_user_idx ON web_sessions (selected_user_id) WHERE selected_user_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS web_sessions_expires_idx ON web_sessions (expires_at);
CREATE INDEX IF NOT EXISTS web_sessions_revoked_idx ON web_sessions (revoked_at) WHERE revoked_at IS NOT NULL;
