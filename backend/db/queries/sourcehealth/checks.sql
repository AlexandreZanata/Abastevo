-- Owned by platform/sourcehealth. B-BR-HEALTH-01 to 09.

-- name: NewestChecks :many
-- The newest check of every source. A source that left the catalogue stops being
-- shown after three days of checks, and one that this day's run did not reach yet
-- keeps the row of the day before.
SELECT DISTINCT ON (source) source, checked_on, state, reason, since, edition, edition_on, detail,
    failed_days, checked_at
FROM source_checks
WHERE checked_on > (SELECT max(checked_on) FROM source_checks) - 3
ORDER BY source, checked_on DESC;

-- name: ChecksToTell :many
-- What the alert evaluator reads: its login sees only these columns.
SELECT DISTINCT ON (source) source, state, reason, detail, checked_at
FROM source_checks
WHERE checked_on > (SELECT max(checked_on) FROM source_checks) - 3
ORDER BY source, checked_on DESC;

-- name: LastChecks :many
-- The check of a day, if there is one, and the newest before it.
SELECT source, checked_on, state, reason, since, edition, edition_on, detail, answer, failure,
    failed_days, checked_at
FROM source_checks
WHERE source = @source AND checked_on <= @day
ORDER BY checked_on DESC
LIMIT 2;

-- name: SaveCheck :exec
INSERT INTO source_checks (source, checked_on, state, reason, since, edition, edition_on, detail, answer,
    failure, failed_days, checked_at)
VALUES (@source, @checked_on, @state, @reason, @since, @edition, @edition_on, @detail, @answer, @failure,
    @failed_days, @checked_at)
ON CONFLICT (source, checked_on) DO UPDATE SET state = EXCLUDED.state, reason = EXCLUDED.reason,
    since = EXCLUDED.since, edition = EXCLUDED.edition, edition_on = EXCLUDED.edition_on,
    detail = EXCLUDED.detail, answer = EXCLUDED.answer, failure = EXCLUDED.failure,
    failed_days = EXCLUDED.failed_days, checked_at = EXCLUDED.checked_at;

-- name: DeleteOldChecks :execrows
DELETE FROM source_checks WHERE checked_on < @before;

-- name: SourceReport :one
SELECT outcome, reason, edition, checked_at FROM source_reports WHERE source = @source;
