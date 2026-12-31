-- Work of other modules that waits for a person (BUC-BO-07). Each count uses
-- the index of the queue that shows it, unless it says why not.

-- name: CountPendingContributors :one
SELECT count(*) FROM contributor_claims WHERE state = 'PENDING' AND expires_at > now();

-- name: CountPendingForumComments :one
SELECT count(*) FROM forum_comments WHERE publication_state = 'PENDING_REVIEW' AND visibility = 'VISIBLE';

-- name: CountPendingForumTopics :one
-- No index serves this state: the table holds the posts of the team and the
-- topics of people, and the list of the panel reads it the same way.
SELECT count(*) FROM forum_posts
WHERE kind = 'TOPIC' AND publication_state = 'PENDING_REVIEW' AND visibility = 'VISIBLE';

-- name: CountWaitingPilots :one
SELECT count(*) FROM org_platform_index WHERE pilot AND NOT approved AND state = 'PENDING_SETUP';

-- name: CountForumAgendaProblems :one
-- What the agenda asks a person to solve: a refused publication, a text that
-- changed after its approval, or a date the worker should have met already.
SELECT count(*) FROM forum_post_schedules s
JOIN forum_posts p ON p.id = s.post_id
WHERE s.state = 'FAILED' OR (s.state = 'SCHEDULED'
    AND (s.approved_revision <> p.revision OR s.publish_at < now() - interval '5 minutes'));
