-- Owned by platform (job queue). Claim paths use SKIP LOCKED so workers
-- never block each other; completion paths bind the fencing token.

-- name: EnqueueJob :one
INSERT INTO job_queue (id, kind, payload, dedupe_key, max_attempts, not_before)
VALUES (@id, @kind, @payload::jsonb, @dedupe_key, @max_attempts, @not_before)
ON CONFLICT (dedupe_key) WHERE dedupe_key IS NOT NULL DO NOTHING
RETURNING id;

-- name: ClaimJob :one
-- A running handler renews its lease, so an expired one belongs to a worker
-- that died. If that was the last attempt, the job runs once more: a handler
-- may settle its own records on that run. If the worker dies again the job
-- parks here, because it never reaches FailJob and would crash forever.
WITH exhausted AS (
    UPDATE job_queue AS e SET
        status = 'dead',
        lease_expires_at = NULL,
        worker_id = '',
        last_error = left('lease expired on the last attempt'
            || CASE WHEN e.last_error = '' THEN '' ELSE '; before that: ' || e.last_error END, 2000)
    WHERE e.id IN (
        SELECT x.id FROM job_queue AS x
        WHERE x.status = 'leased' AND x.lease_expires_at < now()
            AND x.attempts > x.max_attempts
            AND (@kind = '' OR x.kind = @kind)
            AND NOT (x.kind = ANY(@excluded_kinds::text[]))
        FOR UPDATE SKIP LOCKED
        LIMIT 100
    )
)
UPDATE job_queue AS j SET
    status = 'leased',
    lease_token = j.lease_token + 1,
    lease_expires_at = now() + (@lease_ttl::text)::interval,
    worker_id = @worker_id,
    attempts = j.attempts + 1
WHERE j.id = (
    SELECT id FROM job_queue
    WHERE (status = 'queued' OR (status = 'leased' AND lease_expires_at < now() AND attempts <= max_attempts))
        AND not_before <= now()
        AND (@kind = '' OR kind = @kind)
        AND NOT (kind = ANY(@excluded_kinds::text[]))
    ORDER BY created_at ASC, id ASC
    FOR UPDATE SKIP LOCKED
    LIMIT 1
)
RETURNING id, kind, payload, dedupe_key, status, attempts, max_attempts,
    lease_token, lease_expires_at, worker_id, not_before, last_error, created_at;

-- name: RenewJobLease :execrows
UPDATE job_queue
SET lease_expires_at = now() + (@lease_ttl::text)::interval
WHERE id = @id AND lease_token = @lease_token AND status = 'leased';

-- name: CompleteJob :execrows
UPDATE job_queue
SET status = 'done', lease_expires_at = NULL
WHERE id = @id AND lease_token = @lease_token AND status = 'leased';

-- name: FailJob :one
UPDATE job_queue AS j SET
    status = CASE WHEN j.attempts >= j.max_attempts THEN 'dead' ELSE 'queued' END,
    lease_expires_at = NULL,
    worker_id = '',
    not_before = CASE WHEN j.attempts >= j.max_attempts THEN j.not_before ELSE now() + (@retry_delay::text)::interval END,
    last_error = @last_error
WHERE j.id = @id AND j.lease_token = @lease_token AND j.status = 'leased'
RETURNING status;

-- name: PostponeJob :execrows
-- Returns the job with its attempt: the handler stopped for a reason that
-- says nothing about the job, like a shutdown or a busy resource.
UPDATE job_queue
SET status = 'queued', attempts = GREATEST(attempts - 1, 0),
    lease_expires_at = NULL, worker_id = '',
    not_before = now() + (@delay::text)::interval, last_error = @reason
WHERE id = @id AND lease_token = @lease_token AND status = 'leased';

-- name: HasLiveJob :one
SELECT EXISTS (
    SELECT 1 FROM job_queue WHERE kind = @kind AND status IN ('queued','leased')
) AS live;

-- name: ReplayDeadJob :execrows
UPDATE job_queue
SET status = 'queued', attempts = 0, last_error = @reason,
    not_before = now(), lease_expires_at = NULL, worker_id = ''
WHERE id = @id AND status = 'dead';

-- name: GetJob :one
SELECT id, kind, payload, dedupe_key, status, attempts, max_attempts,
    lease_token, lease_expires_at, worker_id, not_before, last_error, created_at
FROM job_queue
WHERE id = @id;

-- name: LockJob :one
-- Holds the row while an operator replay is decided, so one death is
-- replayed once.
SELECT id, kind, payload, dedupe_key, status, attempts, max_attempts,
    lease_token, lease_expires_at, worker_id, not_before, last_error, created_at
FROM job_queue
WHERE id = @id
FOR UPDATE;

-- name: GetJobByDedupe :one
SELECT id, status FROM job_queue WHERE dedupe_key = @dedupe_key;

-- Monitoring (P08-T05): queue depth, dead-letter count and oldest
-- queued job for backlog alerts. No payload reads. A dead job counts until
-- an operator acknowledges its current death (lease token); a replayed job
-- that dies again counts again.

-- name: JobBacklog :one
-- Each figure reads only its own status through the claim index: finished
-- jobs outnumber waiting ones by far and never count here.
SELECT (SELECT COUNT(*) FROM job_queue WHERE status = 'queued')::bigint AS queued,
    (SELECT COUNT(*) FROM job_queue AS j
     WHERE j.status = 'dead' AND NOT EXISTS (
        SELECT 1 FROM job_dead_acknowledgements AS a
        WHERE a.job_id = j.id AND a.lease_token = j.lease_token))::bigint AS dead,
    (SELECT MIN(created_at) FROM job_queue WHERE status = 'queued')::timestamptz AS oldest_queued;

-- name: CountRetryingJobs :one
-- Jobs of one kind that failed at least so many times and wait for the next
-- try. The alert evaluator runs it with a login that reads only the kind, the
-- status and the attempts.
SELECT COUNT(*) FROM job_queue
WHERE kind = @kind AND status = 'queued' AND attempts >= @min_attempts::integer;

-- name: PurgeFinishedSchedules :execrows
-- Bounded retention of finished scheduled runs. Their period has passed, so
-- the scheduler can never enqueue the same key again.
DELETE FROM job_queue
WHERE id IN (
    SELECT j.id FROM job_queue AS j
    WHERE j.status = 'done' AND starts_with(j.dedupe_key, 'schedule:') AND j.created_at < @finished_before
    ORDER BY j.created_at
    LIMIT @batch
    FOR UPDATE SKIP LOCKED
);

-- name: ListUnacknowledgedDeadJobs :many
-- org_id is filled only for the two kinds an operator replays per company.
SELECT j.id, j.kind, j.attempts, j.last_error, j.created_at,
    COALESCE(CASE j.kind WHEN 'org.lifecycle.close' THEN j.payload->>'org_id'
        WHEN 'org_data_watch' THEN j.payload->>'organization_id' END, '')::text AS org_id
FROM job_queue AS j
WHERE j.status = 'dead' AND NOT EXISTS (
    SELECT 1 FROM job_dead_acknowledgements AS a
    WHERE a.job_id = j.id AND a.lease_token = j.lease_token)
ORDER BY j.created_at ASC, j.id ASC
LIMIT @row_limit;

-- Acknowledging records the current death only; the job row is untouched.
-- name: AcknowledgeDeadJob :execrows
INSERT INTO job_dead_acknowledgements (job_id, lease_token, kind, reason, operator_id)
SELECT j.id, j.lease_token, j.kind, @reason::text, @operator_id::text
FROM job_queue AS j
WHERE j.id = @id AND j.status = 'dead'
ON CONFLICT (job_id, lease_token) DO NOTHING;

-- name: DeadJobAcknowledgementState :one
SELECT j.status, EXISTS (
    SELECT 1 FROM job_dead_acknowledgements AS a
    WHERE a.job_id = j.id AND a.lease_token = j.lease_token) AS acknowledged
FROM job_queue AS j
WHERE j.id = @id;

-- name: JobDedupePrefixStats :many
SELECT status,count(*)::bigint AS total FROM job_queue
WHERE starts_with(dedupe_key,@prefix::text) GROUP BY status ORDER BY status;

-- name: NotifyReadPressure :exec
SELECT pg_notify('anpfuel_jobs', 'busy');
