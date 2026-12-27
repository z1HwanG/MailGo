ALTER TABLE mailboxes ADD COLUMN IF NOT EXISTS last_uid BIGINT NOT NULL DEFAULT 0;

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
        UPDATE mailboxes AS m
           SET last_uid = folder_max.max_uid
          FROM folder_max
         WHERE m.owner_email = folder_max.owner_email
           AND m.name = folder_max.folder
           AND m.last_uid < folder_max.max_uid;
    END IF;
END;
$$;
