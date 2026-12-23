-- Work of other modules that waits for a person (BUC-BO-07). Each count uses
-- the index of the queue that shows it.

-- name: CountPendingContributors :one
SELECT count(*) FROM contributor_claims WHERE state = 'PENDING' AND expires_at > now();

-- name: CountPendingForumComments :one
SELECT count(*) FROM forum_comments WHERE publication_state = 'PENDING_REVIEW' AND visibility = 'VISIBLE';

-- name: CountWaitingPilots :one
SELECT count(*) FROM org_platform_index WHERE pilot AND NOT approved AND state = 'PENDING_SETUP';

-- name: CountForumAgendaProblems :one
-- A refused publication, or a date the worker should have met already.
SELECT count(*) FROM forum_post_schedules
WHERE state = 'FAILED' OR (state = 'SCHEDULED' AND publish_at < now() - interval '5 minutes');
