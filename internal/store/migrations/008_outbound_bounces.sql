-- Expand-only migration: durable per-queue bounce snapshots.
CREATE TABLE IF NOT EXISTS outbound_bounces (
    queue_id BIGINT PRIMARY KEY REFERENCES outbound_queue(id) ON DELETE CASCADE,
    status TEXT NOT NULL DEFAULT 'open',
    failures JSONB NOT NULL DEFAULT '[]'::jsonb,
    outcome TEXT NOT NULL DEFAULT '',
    legacy BOOLEAN NOT NULL DEFAULT false,
    sender TEXT NOT NULL DEFAULT '',
    subject TEXT NOT NULL DEFAULT '',
    message_id TEXT NOT NULL DEFAULT '',
    bounce_id TEXT NOT NULL DEFAULT '',
    render_host TEXT NOT NULL DEFAULT '',
    claim_token TEXT NOT NULL DEFAULT '',
    claimed_until TIMESTAMPTZ,
    file_relpath TEXT NOT NULL DEFAULT '',
    delivered_relpath TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    delivered_at TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS outbound_bounces_pending_idx
    ON outbound_bounces (queue_id) WHERE status = 'pending';
