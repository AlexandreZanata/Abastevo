-- Owned by forum. The agenda of publications (B-BR-FOR-20). Every writer locks
-- posts first, then the schedule, then the feed, so two of them never deadlock.

-- name: UpsertPostSchedule :exec
INSERT INTO forum_post_schedules (
    post_id, publish_at, approved_revision, format, state, failure_code, admin_audit_ref, created_at, updated_at
) VALUES (
    @post_id, @publish_at, @approved_revision, @format, 'SCHEDULED', NULL, @admin_audit_ref, @now, @now
)
ON CONFLICT (post_id) DO UPDATE SET
    publish_at = EXCLUDED.publish_at,
    approved_revision = EXCLUDED.approved_revision,
    format = EXCLUDED.format,
    state = 'SCHEDULED',
    failure_code = NULL,
    admin_audit_ref = EXCLUDED.admin_audit_ref,
    updated_at = EXCLUDED.updated_at;

-- name: GetPostScheduleForUpdate :one
SELECT * FROM forum_post_schedules WHERE post_id = @post_id FOR UPDATE;

-- name: DeleteOpenPostSchedule :execrows
DELETE FROM forum_post_schedules WHERE post_id = @post_id AND state <> 'PUBLISHED';

-- name: FinishPostSchedule :execrows
UPDATE forum_post_schedules
SET state = @state, failure_code = @failure_code, updated_at = @now
WHERE post_id = @post_id AND state <> 'PUBLISHED';

-- name: CountOpenPostSchedules :one
SELECT count(*) FROM forum_post_schedules WHERE state <> 'PUBLISHED' AND post_id <> @except_post_id;

-- name: ListDuePostSchedules :many
SELECT post_id FROM forum_post_schedules
WHERE state = 'SCHEDULED' AND publish_at <= @now
ORDER BY publish_at, post_id
LIMIT @page_limit;

-- name: ListPostSchedules :many
SELECT
    s.post_id, s.publish_at, s.approved_revision, s.format, s.state, s.failure_code, s.updated_at,
    p.kind, p.category, p.title, p.landing_route, p.publication_state, p.visibility, p.revision, p.first_published_at
FROM forum_post_schedules s
JOIN forum_posts p ON p.id = s.post_id
WHERE (s.state = 'PUBLISHED') = @published::boolean
ORDER BY
    CASE WHEN @published::boolean THEN s.publish_at END DESC,
    s.publish_at, s.post_id
LIMIT @page_limit;
