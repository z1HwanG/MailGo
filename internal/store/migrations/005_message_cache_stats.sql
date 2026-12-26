ALTER TABLE messages ADD COLUMN IF NOT EXISTS summary TEXT NOT NULL DEFAULT '';
ALTER TABLE messages ADD COLUMN IF NOT EXISTS has_attachment BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE messages ADD COLUMN IF NOT EXISTS summary_cached_at TIMESTAMPTZ;
ALTER TABLE messages ADD COLUMN IF NOT EXISTS header_cached_at TIMESTAMPTZ;

ALTER TABLE users ADD COLUMN IF NOT EXISTS used_bytes BIGINT NOT NULL DEFAULT 0;
ALTER TABLE users ADD COLUMN IF NOT EXISTS message_count BIGINT NOT NULL DEFAULT 0;

CREATE TABLE IF NOT EXISTS schema_migrations (
    name TEXT PRIMARY KEY,
    applied_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_messages_owner_folder_id
    ON messages (owner_email, folder, id DESC);
CREATE INDEX IF NOT EXISTS idx_messages_summary_pending
    ON messages (owner_email, id) WHERE summary_cached_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_messages_header_pending
    ON messages (owner_email, folder, id) WHERE header_cached_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_users_domain
    ON users ((lower(split_part(email, '@', 2))));
CREATE INDEX IF NOT EXISTS idx_queue_admin_order
    ON outbound_queue (done, next_attempt_at, id DESC);
CREATE INDEX IF NOT EXISTS idx_queue_stats
    ON outbound_queue (done, outcome, claimed_until);

CREATE OR REPLACE FUNCTION mailgo_update_user_message_stats() RETURNS TRIGGER AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        UPDATE users
           SET used_bytes = used_bytes + NEW.size_bytes,
               message_count = message_count + 1
         WHERE email = NEW.owner_email;
        RETURN NEW;
    ELSIF TG_OP = 'DELETE' THEN
        UPDATE users
           SET used_bytes = GREATEST(used_bytes - OLD.size_bytes, 0),
               message_count = GREATEST(message_count - 1, 0)
         WHERE email = OLD.owner_email;
        RETURN OLD;
    END IF;

    IF OLD.owner_email = NEW.owner_email THEN
        IF OLD.size_bytes IS DISTINCT FROM NEW.size_bytes THEN
            UPDATE users
               SET used_bytes = GREATEST(used_bytes + NEW.size_bytes - OLD.size_bytes, 0)
             WHERE email = NEW.owner_email;
        END IF;
    ELSE
        UPDATE users
           SET used_bytes = GREATEST(used_bytes - OLD.size_bytes, 0),
               message_count = GREATEST(message_count - 1, 0)
         WHERE email = OLD.owner_email;
        UPDATE users
           SET used_bytes = used_bytes + NEW.size_bytes,
               message_count = message_count + 1
         WHERE email = NEW.owner_email;
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION mailgo_invalidate_message_summary() RETURNS TRIGGER AS $$
BEGIN
    IF (OLD.summary_cached_at IS NOT NULL OR OLD.header_cached_at IS NOT NULL)
       AND NEW.summary_cached_at IS NOT DISTINCT FROM OLD.summary_cached_at
       AND NEW.header_cached_at IS NOT DISTINCT FROM OLD.header_cached_at
       AND (OLD.size_bytes IS DISTINCT FROM NEW.size_bytes
            OR OLD.sender IS DISTINCT FROM NEW.sender
            OR OLD.subject IS DISTINCT FROM NEW.subject) THEN
        NEW.summary := '';
        NEW.has_attachment := false;
        NEW.summary_cached_at := NULL;
        NEW.header_cached_at := NULL;
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_trigger
        WHERE tgname = 'mailgo_messages_user_stats_io'
          AND tgrelid = 'messages'::regclass
    ) THEN
        EXECUTE 'CREATE TRIGGER mailgo_messages_user_stats_io
            AFTER INSERT OR DELETE ON messages
            FOR EACH ROW EXECUTE FUNCTION mailgo_update_user_message_stats()';
    END IF;
    IF NOT EXISTS (
        SELECT 1 FROM pg_trigger
        WHERE tgname = 'mailgo_messages_user_stats_update'
          AND tgrelid = 'messages'::regclass
    ) THEN
        EXECUTE 'CREATE TRIGGER mailgo_messages_user_stats_update
            AFTER UPDATE OF owner_email, size_bytes ON messages
            FOR EACH ROW EXECUTE FUNCTION mailgo_update_user_message_stats()';
    END IF;
    IF NOT EXISTS (
        SELECT 1 FROM pg_trigger
        WHERE tgname = 'mailgo_messages_invalidate_summary'
          AND tgrelid = 'messages'::regclass
    ) THEN
        EXECUTE 'CREATE TRIGGER mailgo_messages_invalidate_summary
            BEFORE UPDATE ON messages
            FOR EACH ROW EXECUTE FUNCTION mailgo_invalidate_message_summary()';
    END IF;
END;
$$;

DO $$
DECLARE
    claimed BOOLEAN;
BEGIN
    INSERT INTO schema_migrations (name)
    VALUES ('005_message_cache_stats')
    ON CONFLICT (name) DO NOTHING
    RETURNING true INTO claimed;
    IF COALESCE(claimed, false) THEN
        WITH totals AS (
            SELECT owner_email,
                   SUM(size_bytes)::BIGINT AS used_bytes,
                   COUNT(*)::BIGINT AS message_count
              FROM messages
             GROUP BY owner_email
        )
        UPDATE users AS u
           SET used_bytes = COALESCE(source.used_bytes, 0),
               message_count = COALESCE(source.message_count, 0)
          FROM (
              SELECT u2.email,
                     totals.used_bytes,
                     totals.message_count
                FROM users AS u2
                LEFT JOIN totals ON totals.owner_email = u2.email
          ) AS source
         WHERE u.email = source.email;
        UPDATE messages
           SET header_cached_at = now()
         WHERE header_cached_at IS NULL
           AND sender <> ''
           AND subject <> '';
    END IF;
END;
$$;

DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'pg_trgm') THEN
        BEGIN
            EXECUTE 'CREATE EXTENSION pg_trgm';
        EXCEPTION WHEN OTHERS THEN
            RAISE NOTICE 'pg_trgm unavailable; message search keeps the SQL fallback: %', SQLERRM;
        END;
    END IF;
    IF EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'pg_trgm') THEN
        BEGIN
            EXECUTE 'CREATE INDEX IF NOT EXISTS idx_messages_subject_trgm ON messages USING gin (subject gin_trgm_ops)';
            EXECUTE 'CREATE INDEX IF NOT EXISTS idx_messages_sender_trgm ON messages USING gin (sender gin_trgm_ops)';
        EXCEPTION WHEN OTHERS THEN
            RAISE NOTICE 'pg_trgm extension is installed but unusable; message search keeps the SQL fallback: %', SQLERRM;
        END;
    END IF;
END;
$$;
