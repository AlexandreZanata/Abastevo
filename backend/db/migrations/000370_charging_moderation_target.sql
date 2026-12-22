-- 000370: charging observations enter the moderation queue (B-BR-EV-13).
-- Append-only: every accepted target type stays accepted.
ALTER TABLE moderation_cases DROP CONSTRAINT moderation_cases_target_check;
ALTER TABLE moderation_cases ADD CONSTRAINT moderation_cases_target_check CHECK (target_type IN (
    'OBSERVATION',
    'DISPUTE',
    'CONTRIBUTOR',
    'EVIDENCE',
    'COMMENT',
    'CONTRIBUTION',
    'STATION_CLAIM',
    'QUALITY_REPORT',
    'FORUM_POST',
    'FORUM_COMMENT',
    'COMMUNITY_ACCOUNT',
    'DRIVER_PHOTO',
    'CHARGING_OBSERVATION'
));

-- Existing notes and unanswered reports get the case that new ones open.
INSERT INTO moderation_cases (id, target_type, target_id, status, priority, reason, detail, opened_at, policy_version)
SELECT gen_random_uuid(), 'CHARGING_OBSERVATION', o.id::text, 'OPEN',
    CASE WHEN r.reason IS NULL THEN 'P3' ELSE 'P2' END,
    COALESCE(r.reason, 'NOTE_REVIEW'), 'charging observation', now(), 'moderation-v1'
FROM charging_observations o
LEFT JOIN LATERAL (
    SELECT reason FROM charging_observation_reports
    WHERE observation_id = o.id AND status = 'OPEN'
    ORDER BY created_at, id LIMIT 1
) r ON true
WHERE NOT o.deleted AND o.hidden_at IS NULL
  AND (btrim(o.note) <> '' OR r.reason IS NOT NULL);
