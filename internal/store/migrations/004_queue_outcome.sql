ALTER TABLE outbound_queue ADD COLUMN IF NOT EXISTS outcome TEXT NOT NULL DEFAULT 'pending';
ALTER TABLE outbound_queue ADD COLUMN IF NOT EXISTS had_delivery BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE outbound_queue ADD COLUMN IF NOT EXISTS had_permanent_failure BOOLEAN NOT NULL DEFAULT false;

-- Classify rows written by older binaries. Historical successes keep their original
-- recipients for display, so the recipient count alone cannot identify their result.
UPDATE outbound_queue
SET outcome = CASE
        WHEN NOT done AND (attempts > 0 OR last_error <> '') THEN 'retrying'
        WHEN NOT done THEN 'pending'
        WHEN last_error = '' THEN 'delivered'
        WHEN cardinality(recipients) = 0 THEN 'failed'
        WHEN attempts < 10 THEN 'partial'
        ELSE 'unknown'
    END,
    had_delivery = CASE
        WHEN NOT done AND cardinality(original_recipients) > cardinality(recipients) THEN true
        WHEN NOT done THEN had_delivery
        WHEN last_error = '' THEN true
        WHEN cardinality(recipients) > 0 AND attempts < 10 THEN true
        ELSE had_delivery
    END,
    had_permanent_failure = CASE
        WHEN NOT done AND cardinality(original_recipients) > cardinality(recipients) THEN true
        WHEN done AND last_error <> '' AND (cardinality(recipients) = 0 OR attempts < 10) THEN true
        ELSE had_permanent_failure
    END
WHERE (done AND outcome NOT IN ('delivered', 'partial', 'failed', 'unknown'))
    OR (NOT done AND outcome NOT IN ('pending', 'retrying'))
    OR (outcome = 'pending' AND (attempts > 0 OR last_error <> ''));
