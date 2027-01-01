-- name: AddSample :exec
INSERT INTO module_samples (bucket, module, answered, failed, refused, slow)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (bucket, module) DO UPDATE SET
    answered = module_samples.answered + EXCLUDED.answered,
    failed = module_samples.failed + EXCLUDED.failed,
    refused = module_samples.refused + EXCLUDED.refused,
    slow = module_samples.slow + EXCLUDED.slow;

-- name: SamplesSince :many
SELECT module, sum(answered)::bigint AS answered, sum(failed)::bigint AS failed,
    sum(refused)::bigint AS refused, sum(slow)::bigint AS slow
FROM module_samples WHERE bucket >= $1 GROUP BY module;

-- name: JobsByKind :many
-- What a person would have to solve, by kind: work that gave up and that nobody
-- reviewed, work that keeps failing, and work that should have started long ago.
SELECT q.kind,
    count(*) FILTER (WHERE q.status = 'dead')::bigint AS dead,
    count(*) FILTER (WHERE q.status IN ('queued', 'failed') AND q.attempts >= 3)::bigint AS failing,
    count(*) FILTER (WHERE q.status IN ('queued', 'failed') AND q.not_before < sqlc.arg(late)::timestamptz)::bigint AS late
FROM job_queue q
WHERE q.status IN ('queued', 'failed')
    OR (q.status = 'dead' AND NOT EXISTS (
        SELECT 1 FROM job_dead_acknowledgements a WHERE a.job_id = q.id AND a.lease_token = q.lease_token))
GROUP BY q.kind;

-- name: Signals :many
SELECT * FROM module_signals ORDER BY module, signal;

-- name: LockLooks :one
-- One look at a time, also while two workers live side by side during a release.
SELECT pg_try_advisory_xact_lock(540001) AS locked;

-- name: SaveSignal :exec
INSERT INTO module_signals (module, signal, open, level, bad, clean, looked_at, look, detail, blind)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
ON CONFLICT (module, signal) DO UPDATE SET open = EXCLUDED.open, level = EXCLUDED.level, bad = EXCLUDED.bad,
    clean = EXCLUDED.clean, looked_at = EXCLUDED.looked_at, look = EXCLUDED.look, detail = EXCLUDED.detail,
    blind = EXCLUDED.blind;

-- name: OpenIncident :exec
INSERT INTO module_incidents (id, module, signal, level, detail, revision, opened_at)
VALUES (gen_random_uuid(), $1, $2, $3, $4, $5, $6);

-- name: WorsenIncident :execrows
UPDATE module_incidents SET level = $3, detail = $4 WHERE module = $1 AND signal = $2 AND closed_at IS NULL;

-- name: CloseIncident :execrows
UPDATE module_incidents SET closed_at = $3 WHERE module = $1 AND signal = $2 AND closed_at IS NULL;

-- name: ForgetSignals :execrows
-- A signal that no contract asks for any more closes with its last incident.
DELETE FROM module_signals WHERE looked_at < $1;

-- name: CloseForgotten :execrows
UPDATE module_incidents i SET closed_at = $1 WHERE i.closed_at IS NULL
    AND NOT EXISTS (SELECT 1 FROM module_signals s WHERE s.module = i.module AND s.signal = i.signal);

-- name: DeleteOldSamples :execrows
DELETE FROM module_samples WHERE bucket < $1;

-- name: DeleteOldIncidents :execrows
DELETE FROM module_incidents WHERE closed_at < $1;

-- name: OpenIncidents :many
SELECT * FROM module_incidents WHERE closed_at IS NULL ORDER BY level, module, signal;

-- name: RecentIncidents :many
-- Every open one, however old, with the last ones that closed.
SELECT * FROM module_incidents
WHERE closed_at IS NULL OR id IN (SELECT c.id FROM module_incidents c WHERE c.closed_at IS NOT NULL ORDER BY c.closed_at DESC LIMIT $1)
ORDER BY opened_at DESC;

-- name: LastLook :one
SELECT max(looked_at)::timestamptz AS looked_at FROM module_signals;

-- name: BlindSignals :many
SELECT module, signal FROM module_signals WHERE blind >= sqlc.arg(looks)::int ORDER BY module, signal;
