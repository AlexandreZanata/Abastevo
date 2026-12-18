-- Owned by official. B-BR-NOTIF-07 new ANP week notices.

-- name: LockWeekNotices :exec
SELECT pg_catalog.pg_advisory_xact_lock(pg_catalog.hashtextextended('anp-week-notices', 0));

-- name: LatestCurrentPublishedWeek :one
SELECT r.survey_start, r.survey_end
FROM official_current_revisions AS c
JOIN official_revisions AS r ON r.id = c.revision_id
WHERE r.status = 'published'
ORDER BY r.survey_end DESC, r.survey_start DESC
LIMIT 1;

-- name: GetWeekNotice :one
SELECT survey_start, survey_end, state, claimed_at
FROM anp_week_notices WHERE survey_end = sqlc.arg(survey_end)::date;

-- name: NewestWeekNotice :one
SELECT survey_start, survey_end FROM anp_week_notices ORDER BY survey_end DESC LIMIT 1;

-- name: InsertWeekNotice :exec
INSERT INTO anp_week_notices (survey_end, survey_start, state, claimed_at, updated_at)
VALUES (sqlc.arg(survey_end)::date, sqlc.arg(survey_start)::date, sqlc.arg(state)::text,
    sqlc.narg(claimed_at)::timestamptz, sqlc.arg(now)::timestamptz);

-- name: ClaimWeekNotice :execrows
UPDATE anp_week_notices
SET state = 'sending', claimed_at = sqlc.arg(now)::timestamptz, updated_at = sqlc.arg(now)::timestamptz
WHERE survey_end = sqlc.arg(survey_end)::date
  AND (state = 'pending' OR (state = 'sending' AND claimed_at < sqlc.arg(stale_before)::timestamptz));

-- name: MarkWeekNoticeSent :execrows
UPDATE anp_week_notices
SET state = 'sent', claimed_at = NULL, sent_at = sqlc.arg(now)::timestamptz, updated_at = sqlc.arg(now)::timestamptz
WHERE survey_end = sqlc.arg(survey_end)::date AND state = 'sending';

-- name: ReleaseWeekNotice :execrows
UPDATE anp_week_notices
SET state = 'pending', claimed_at = NULL, updated_at = sqlc.arg(now)::timestamptz
WHERE survey_end = sqlc.arg(survey_end)::date AND state = 'sending';
