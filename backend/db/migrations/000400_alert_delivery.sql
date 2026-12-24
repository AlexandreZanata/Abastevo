-- 000400: delivery of alert inbox items (B-BR-PR33, B-BR-PR34). due_at is when a
-- candidate is looked at next, so one that must wait never holds back the
-- others; dispatched_at is where the cooldown of its rule counts from. The
-- defaults keep the previous binary writing.
ALTER TABLE alert_inbox
    ADD COLUMN due_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    ADD COLUMN dispatched_at TIMESTAMPTZ;

UPDATE alert_inbox SET dispatched_at = created_at WHERE status IN ('dispatched', 'sent');

-- Waiting candidates, oldest due first.
CREATE INDEX alert_inbox_due_idx ON alert_inbox (due_at, inbox_id) WHERE status = 'evaluated';
-- The last dispatch of a rule.
CREATE INDEX alert_inbox_dispatched_idx ON alert_inbox (account_id, rule_id, dispatched_at)
    WHERE dispatched_at IS NOT NULL;
-- The delivered inbox of an account, newest first.
CREATE INDEX alert_inbox_recent_idx ON alert_inbox (account_id, dispatched_at, inbox_id)
    WHERE dispatched_at IS NOT NULL;
-- Retention, oldest first.
CREATE INDEX alert_inbox_created_idx ON alert_inbox (created_at);
