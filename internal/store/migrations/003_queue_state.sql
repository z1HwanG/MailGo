ALTER TABLE outbound_queue ADD COLUMN IF NOT EXISTS original_recipients TEXT[] NOT NULL DEFAULT '{}';
ALTER TABLE outbound_queue ADD COLUMN IF NOT EXISTS claim_token TEXT NOT NULL DEFAULT '';
ALTER TABLE outbound_queue ADD COLUMN IF NOT EXISTS claimed_until TIMESTAMPTZ;

UPDATE outbound_queue
SET original_recipients = recipients
WHERE cardinality(original_recipients) = 0 AND cardinality(recipients) > 0;
