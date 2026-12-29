-- Expand-only migration: authentication audit trail and send rate tracking.
CREATE TABLE IF NOT EXISTS login_attempts (
    id BIGSERIAL PRIMARY KEY,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    ip TEXT NOT NULL DEFAULT '',
    email TEXT NOT NULL DEFAULT '',
    result TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS login_attempts_ip_created_idx
    ON login_attempts (ip, created_at) WHERE result = 'failed';

CREATE INDEX IF NOT EXISTS login_attempts_email_created_idx
    ON login_attempts (email, created_at) WHERE result = 'failed';

CREATE INDEX IF NOT EXISTS login_attempts_created_at_idx
    ON login_attempts (created_at);

CREATE TABLE IF NOT EXISTS send_events (
    id BIGSERIAL PRIMARY KEY,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    account TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS send_events_account_created_idx
    ON send_events (account, created_at);

CREATE INDEX IF NOT EXISTS send_events_created_at_idx
    ON send_events (created_at);
