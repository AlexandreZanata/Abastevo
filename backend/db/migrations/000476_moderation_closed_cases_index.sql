-- 000476: the daily purge of closed cases counts their 12 months from the
-- closing action. It walks the closed cases by opening date and looks up the
-- last action of each one.
CREATE INDEX moderation_cases_closed_idx ON moderation_cases (opened_at, id)
    WHERE status IN ('RESOLVED', 'REJECTED');
