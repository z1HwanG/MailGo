ALTER TABLE mailboxes ADD COLUMN IF NOT EXISTS last_uid BIGINT NOT NULL DEFAULT 0;

CREATE OR REPLACE FUNCTION mailgo_advance_mailbox_uid() RETURNS TRIGGER AS $$
BEGIN
    IF TG_OP = 'UPDATE' THEN
        IF NEW.folder IS NOT DISTINCT FROM OLD.folder THEN
            RETURN NEW;
        END IF;
    END IF;
    INSERT INTO mailboxes (owner_email, name, uidvalidity, last_uid)
    VALUES (
        NEW.owner_email,
        NEW.folder,
        (floor(random() * 2000000000)::BIGINT + 1),
        NEW.id
    )
    ON CONFLICT (owner_email, name) DO UPDATE
       SET last_uid = GREATEST(mailboxes.last_uid, EXCLUDED.last_uid);
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_trigger
        WHERE tgname = 'mailgo_messages_advance_mailbox_uid'
          AND tgrelid = 'messages'::regclass
    ) THEN
        EXECUTE 'CREATE TRIGGER mailgo_messages_advance_mailbox_uid
            AFTER INSERT OR UPDATE OF folder ON messages
            FOR EACH ROW EXECUTE FUNCTION mailgo_advance_mailbox_uid()';
    END IF;
END;
$$;

DO $$
DECLARE
    claimed BOOLEAN;
BEGIN
    INSERT INTO schema_migrations (name)
    VALUES ('006_mailbox_uidnext')
    ON CONFLICT (name) DO NOTHING
    RETURNING true INTO claimed;
    IF COALESCE(claimed, false) THEN
        WITH folder_max AS (
            SELECT owner_email, folder, MAX(id) AS max_uid
              FROM messages
             GROUP BY owner_email, folder
        )
        INSERT INTO mailboxes (owner_email, name, uidvalidity, last_uid)
        SELECT owner_email,
               folder,
               (floor(random() * 2000000000)::BIGINT + 1),
               max_uid
          FROM folder_max
        ON CONFLICT (owner_email, name) DO UPDATE
           SET last_uid = GREATEST(mailboxes.last_uid, EXCLUDED.last_uid);
    END IF;
END;
$$;
