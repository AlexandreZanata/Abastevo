-- Owned by evidence. Sessions mutate only through guarded conditional
-- updates on the expected state (callers reload and converge on zero
-- matched rows); objects are insert-only, and binding claims exactly one
-- observation with set-if-unbound-or-same semantics. No UPDATE or DELETE
-- against evidence_objects except the single-column bind claim, and no
-- DELETE anywhere in this file.

-- name: InsertSession :one
INSERT INTO evidence_sessions
    (id, contributor_ref, client_session_id, mime, declared_bytes,
     claimed_sha256, quarantine_key, status, created_at, expires_at,
     policy_version, photo_capture_id, ocr_evaluation_consent_revision)
VALUES (@id, @contributor_ref, @client_session_id, @mime, @declared_bytes,
    @claimed_sha256, @quarantine_key, @status, @created_at, @expires_at,
    @policy_version, @photo_capture_id, sqlc.narg(ocr_evaluation_consent_revision))
ON CONFLICT (contributor_ref, client_session_id) DO NOTHING
RETURNING id;

-- name: GetSessionByNaturalKey :one
SELECT id, contributor_ref, client_session_id, mime, declared_bytes,
    claimed_sha256, quarantine_key, status, status_reason, created_at,
    expires_at, updated_at, policy_version, photo_capture_id, ocr_evaluation_consent_revision
FROM evidence_sessions
WHERE contributor_ref = @contributor_ref AND client_session_id = @client_session_id;

-- A signed retry may withdraw the photo's selection. The original reservation
-- controls enrollment, so a retry can never add or replace a selection.
-- name: ClearSessionOCREvaluationConsent :exec
UPDATE evidence_sessions SET ocr_evaluation_consent_revision = NULL
WHERE id = @id AND ocr_evaluation_consent_revision IS NOT NULL;

-- name: GetSession :one
SELECT id, contributor_ref, client_session_id, mime, declared_bytes,
    claimed_sha256, quarantine_key, status, status_reason, created_at,
    expires_at, updated_at, policy_version, photo_capture_id
FROM evidence_sessions
WHERE id = @id;

-- name: GetUploadTransfer :one
SELECT received_at FROM evidence_upload_transfers WHERE session_id = @session_id;

-- name: ClaimUploadTransfer :execrows
INSERT INTO evidence_upload_transfers (session_id, lease_nonce, lease_until)
SELECT id, @lease_nonce, @lease_until FROM evidence_sessions
WHERE id = @session_id AND status = 'ISSUED' AND expires_at > @at
 AND quarantine_deleted_at IS NULL
ON CONFLICT (session_id) DO UPDATE
SET attempts = evidence_upload_transfers.attempts + 1,
 lease_nonce = EXCLUDED.lease_nonce, lease_until = EXCLUDED.lease_until
WHERE evidence_upload_transfers.received_at IS NULL
 AND evidence_upload_transfers.attempts < 5
 AND (evidence_upload_transfers.lease_until IS NULL OR evidence_upload_transfers.lease_until <= @at);

-- name: FinishUploadTransfer :execrows
UPDATE evidence_upload_transfers SET lease_until = NULL, lease_nonce = '',
 received_at = CASE WHEN @completed::boolean THEN now() ELSE received_at END,
 actual_bytes = CASE WHEN @completed::boolean THEN @actual_bytes::bigint ELSE actual_bytes END
WHERE session_id = @session_id AND lease_nonce = @lease_nonce
 AND received_at IS NULL AND lease_until > now();

-- name: ClaimVerifying :execrows
UPDATE evidence_sessions
SET status = 'VERIFYING', updated_at = now()
WHERE id = @id AND status = 'ISSUED' AND (photo_capture_id IS NULL OR expires_at > now());

-- name: MarkSessionReady :execrows
UPDATE evidence_sessions
SET status = 'READY', updated_at = now()
WHERE id = @id AND status = 'VERIFYING';

-- name: MarkSessionRejected :execrows
UPDATE evidence_sessions
SET status = 'REJECTED', status_reason = @reason_codes, updated_at = now()
WHERE id = @id AND status = 'VERIFYING';

-- name: MarkSessionExpired :execrows
UPDATE evidence_sessions
SET status = 'EXPIRED', updated_at = now()
WHERE id = @id AND status = 'ISSUED';

-- name: ExpireStuckSession :execrows
UPDATE evidence_sessions
SET status = 'EXPIRED', updated_at = now()
WHERE id = @id AND status = 'VERIFYING' AND created_at <= @cutoff;

-- name: CountSessionsSince :one
SELECT count(*) FROM evidence_sessions
WHERE contributor_ref = @contributor_ref AND created_at >= @since;

-- SEC03-A live-byte reservation accounting: declared bytes held by
-- unexpired in-flight sessions (expired and terminal sessions
-- release their bytes; created-today rows keep counting above).
-- name: SumLiveBytesSince :one
SELECT COALESCE(SUM(declared_bytes), 0)::bigint FROM evidence_sessions
WHERE contributor_ref = @contributor_ref AND created_at >= @since
  AND expires_at > @now AND status IN ('ISSUED', 'VERIFYING');

-- Sweep inventory (P05-T05). State transitions stay conditional; every
-- deletion marker is set-if-unset so repeated runs converge. Postgres
-- UPDATE takes no LIMIT, so batched transitions select their keys in a
-- subquery instead.

-- name: ExpireIdleSessions :many
UPDATE evidence_sessions AS s
SET status = 'EXPIRED', updated_at = now()
WHERE s.id IN (
    SELECT inner_s.id FROM evidence_sessions AS inner_s
    WHERE inner_s.status = 'ISSUED'
      AND (inner_s.expires_at <= @now OR inner_s.created_at <= @cleanup_cutoff)
    ORDER BY inner_s.created_at ASC, inner_s.id ASC
    LIMIT @batch
)
RETURNING s.id, s.quarantine_key;

-- A reservation that never started a transfer has no bytes: every byte path
-- records its transfer first (ClaimUploadTransfer) and needs an ISSUED row.
-- Expiry closes that admission; the confirmation below is a separate statement
-- so its fresh snapshot sees a transfer admitted just before the expiry.
-- name: ExpireUnusedReservations :many
UPDATE evidence_sessions AS s
SET status = 'EXPIRED', updated_at = now()
WHERE s.status = 'ISSUED' AND s.id IN (
    SELECT inner_s.id FROM evidence_sessions AS inner_s
    WHERE inner_s.status = 'ISSUED' AND inner_s.quarantine_deleted_at IS NULL
      AND (inner_s.expires_at <= @now OR inner_s.created_at <= @cleanup_cutoff)
      AND NOT EXISTS (SELECT 1 FROM evidence_upload_transfers t WHERE t.session_id = inner_s.id)
    ORDER BY inner_s.created_at ASC, inner_s.id ASC
    LIMIT @batch
)
RETURNING s.id;

-- name: ConfirmUnusedReservations :execrows
UPDATE evidence_sessions AS s SET quarantine_deleted_at = now()
WHERE s.id = ANY(@ids::uuid[]) AND s.status = 'EXPIRED' AND s.quarantine_deleted_at IS NULL
 AND NOT EXISTS (SELECT 1 FROM evidence_upload_transfers t WHERE t.session_id = s.id);

-- name: ListStuckVerifying :many
SELECT id, quarantine_key, created_at FROM evidence_sessions
WHERE status = 'VERIFYING' AND created_at <= @cutoff
ORDER BY created_at ASC
LIMIT @batch;

-- name: ListYoungVerifying :many
SELECT id, quarantine_key, created_at FROM evidence_sessions
WHERE status = 'VERIFYING' AND created_at > @cutoff
ORDER BY created_at ASC
LIMIT @batch;

-- name: MarkQuarantineDeleted :execrows
UPDATE evidence_sessions
SET quarantine_deleted_at = now()
WHERE id = @id AND quarantine_deleted_at IS NULL;

-- name: QuarantineCandidates :many
SELECT id, quarantine_key, status, created_at FROM evidence_sessions
WHERE quarantine_deleted_at IS NULL
    AND (status IN ('READY', 'REJECTED', 'EXPIRED') OR created_at <= @old_cutoff)
    AND NOT EXISTS (SELECT 1 FROM evidence_upload_transfers t
                    WHERE t.session_id = evidence_sessions.id AND t.lease_until > now())
ORDER BY created_at ASC, id ASC
LIMIT @batch;

-- name: StaleFinalCandidates :many
SELECT id, final_key, created_at, received_at, retention_extended_until
FROM evidence_objects
WHERE final_deleted_at IS NULL
    AND COALESCE(received_at, created_at) <= @young_cutoff
ORDER BY COALESCE(received_at, created_at) ASC
LIMIT @batch;

-- OverdueFinals lists copies past their 24 h deadline whose bytes may
-- still be present: the failing-policy signal for the intake circuit
-- breaker and the overdue audit. Bounded, newest
-- deadline first is unnecessary; oldest first surfaces the worst lag.

-- name: OverdueFinals :many
SELECT o.id, o.final_key, o.created_at,
 LEAST(COALESCE(o.received_at,o.created_at),f.deadline_at - interval '24 hours')::timestamptz AS received_at
FROM evidence_objects o LEFT JOIN evidence_final_outputs f ON f.final_key = o.final_key
WHERE o.final_deleted_at IS NULL
 AND LEAST(COALESCE(o.received_at,o.created_at),f.deadline_at - interval '24 hours') <= @cutoff
ORDER BY LEAST(COALESCE(o.received_at,o.created_at),f.deadline_at - interval '24 hours'),o.final_key
LIMIT @batch;

-- SEC05-A overdue originals: quarantine originals past their 24 h
-- deadline whose bytes may still be present (no deletion marker).
-- Strict deadline anchor (created_at): terminal status, live jobs
-- and stuck validation do not excuse overdue bytes — an overrun is
-- itself a lag signal. Bounded oldest-first for the breaker/audit.
-- name: OverdueOriginals :many
SELECT id, quarantine_key, status, created_at
FROM evidence_sessions
WHERE quarantine_deleted_at IS NULL
    AND created_at <= @cutoff
ORDER BY created_at ASC
LIMIT @batch;

-- name: MarkFinalDeleted :execrows
UPDATE evidence_objects
SET final_deleted_at = now()
WHERE id = @id AND final_deleted_at IS NULL;

-- name: PurgeObjectsBefore :execrows
WITH confirmed AS (
    SELECT o.id FROM evidence_objects o
    JOIN evidence_final_outputs f ON f.final_key = o.final_key
    WHERE o.created_at < @cutoff AND o.final_deleted_at IS NOT NULL
      AND f.state = 'PURGED' AND f.purged_at IS NOT NULL
    ORDER BY o.created_at, o.id
    LIMIT 100
    FOR UPDATE OF o SKIP LOCKED
)
DELETE FROM evidence_objects o USING confirmed c WHERE o.id = c.id;

-- SEC03-D intake-health accounting (bounded aggregates only: counts,
-- declared-byte sums and one timestamp — never keys, hashes or
-- payloads). Reserved = live in-flight sessions; decided splits
-- READY vs REJECTED created today; oldest incomplete names the lag.

-- name: SumReservedSessions :one
SELECT count(*)::bigint AS n, COALESCE(SUM(declared_bytes), 0)::bigint AS bytes
FROM evidence_sessions
WHERE expires_at > @now AND status IN ('ISSUED', 'VERIFYING');

-- name: SumDecidedSessions :many
SELECT status, count(*)::bigint AS n, COALESCE(SUM(declared_bytes), 0)::bigint AS bytes
FROM evidence_sessions
WHERE created_at >= @since AND status IN ('READY', 'REJECTED')
GROUP BY status;

-- name: OldestIncompleteSession :one
SELECT COALESCE(MIN(created_at), now())::timestamptz AS oldest FROM evidence_sessions
WHERE status IN ('ISSUED', 'VERIFYING');

-- name: FindByDHash :many
SELECT id, session_id, final_key, dhash, created_at
FROM evidence_objects
WHERE dhash = @dhash AND created_at >= @since
ORDER BY created_at ASC;

-- name: InsertObject :one
INSERT INTO evidence_objects
    (id, session_id, final_key, source_sha256, sanitized_sha256,
     width, height, dhash, created_at, received_at)
VALUES (@id, @session_id, @final_key, @source_sha256, @sanitized_sha256,
    @width, @height, @dhash, @created_at, @received_at)
RETURNING id;

-- name: GetObject :one
SELECT o.id, o.session_id, o.final_key, o.source_sha256,
    o.sanitized_sha256, o.width, o.height, o.dhash,
    o.bound_capture_id, o.bound_observation_id, o.created_at, o.received_at, o.final_deleted_at,
    s.contributor_ref, s.status, s.expires_at, s.photo_capture_id
FROM evidence_objects o
JOIN evidence_sessions s ON s.id = o.session_id
WHERE o.id = @id;

-- name: GetObjectByFinalKey :one
SELECT id, session_id, final_key, source_sha256, sanitized_sha256,
    width, height, dhash, created_at
FROM evidence_objects
WHERE final_key = @final_key;

-- name: GetObjectBySession :one
SELECT o.id, o.session_id, o.final_key, o.source_sha256,
    o.sanitized_sha256, o.width, o.height, o.dhash,
    o.bound_capture_id, o.bound_observation_id, o.created_at, o.final_deleted_at,
    s.contributor_ref, s.status, s.expires_at, s.photo_capture_id
FROM evidence_objects o
JOIN evidence_sessions s ON s.id = o.session_id
WHERE o.session_id = @session_id;

-- Both binding claims repeat every condition of availability, so a photo that
-- expired after the check of its reader is not bound.
-- name: ClaimObjectBinding :execrows
UPDATE evidence_objects o SET bound_observation_id = @observation_id
FROM evidence_sessions s
WHERE o.id = @id AND s.id = o.session_id AND s.contributor_ref = @contributor_ref
AND s.photo_capture_id IS NULL AND s.status = 'READY' AND s.expires_at > @now_at
AND o.final_deleted_at IS NULL
AND bound_capture_id IS NULL AND (bound_observation_id IS NULL OR bound_observation_id = @observation_id);

-- Erasure inventory (P07-T04, B-BR-016): owner sessions and objects for
-- purge. Keys travel only into the storage-delete port, never into
-- exports or logs.

-- name: ListSessionsByContributor :many
SELECT id, quarantine_key, status, created_at
FROM evidence_sessions
WHERE contributor_ref = @contributor_ref
ORDER BY created_at ASC
LIMIT @page_limit;

-- name: ListObjectsByContributor :many
SELECT o.id, o.session_id, o.final_key, o.created_at
FROM evidence_objects o
JOIN evidence_sessions s ON s.id = o.session_id
WHERE s.contributor_ref = @contributor_ref
ORDER BY o.created_at ASC
LIMIT @page_limit;

-- name: ExpireSessionsByContributor :execrows
UPDATE evidence_sessions
SET status = 'EXPIRED', updated_at = now()
WHERE contributor_ref = @contributor_ref AND status != 'EXPIRED';

-- name: ClaimPhotoObjectBinding :execrows
UPDATE evidence_objects o SET bound_capture_id = @capture_id
FROM evidence_sessions s
WHERE o.id = @id AND s.id = o.session_id AND s.contributor_ref = @contributor_ref
AND s.photo_capture_id = @capture_id AND s.status = 'READY' AND s.expires_at > @now_at
AND o.final_deleted_at IS NULL AND o.bound_observation_id IS NULL
AND (o.bound_capture_id IS NULL OR o.bound_capture_id = @capture_id);

-- name: PendingErasureSessions :many
SELECT id, quarantine_key, quarantine_deleted_at FROM evidence_sessions
WHERE contributor_ref = @contributor_ref AND (quarantine_deleted_at IS NULL
 OR EXISTS(SELECT 1 FROM evidence_final_outputs f WHERE f.session_id = evidence_sessions.id AND f.state != 'PURGED'))
ORDER BY created_at, id LIMIT 32;

-- name: PendingErasureObjects :many
SELECT o.id, o.final_key FROM evidence_objects o
JOIN evidence_sessions s ON s.id = o.session_id
WHERE s.contributor_ref = @contributor_ref AND o.final_deleted_at IS NULL
ORDER BY o.created_at, o.id LIMIT 32;

-- name: ExpireErasureSession :exec
UPDATE evidence_sessions SET status = 'EXPIRED', updated_at = now()
WHERE id = @id AND status != 'EXPIRED';

-- name: HasPendingEvidenceErasure :one
SELECT EXISTS(SELECT 1 FROM evidence_sessions s WHERE s.contributor_ref = @contributor_ref AND s.quarantine_deleted_at IS NULL)
OR EXISTS(SELECT 1 FROM evidence_objects o JOIN evidence_sessions r ON r.id=o.session_id WHERE r.contributor_ref = @contributor_ref AND o.final_deleted_at IS NULL)
OR EXISTS(SELECT 1 FROM evidence_final_outputs f JOIN evidence_sessions r ON r.id=f.session_id WHERE r.contributor_ref = @contributor_ref AND f.state != 'PURGED') AS pending;

-- Ingress serializes with expiry/erasure, never with network I/O.
-- name: GetUploadSessionForUpdate :one
SELECT * FROM evidence_sessions WHERE id = @id FOR UPDATE;

-- Expiry must already have closed new admission. A separate fresh statement
-- observes any writer admitted before the terminal-state transition.
-- name: CanDeleteQuarantine :one
SELECT EXISTS(SELECT 1 FROM evidence_sessions s WHERE s.id = @id
 AND s.status IN ('READY','REJECTED','EXPIRED')
 AND NOT EXISTS(SELECT 1 FROM evidence_upload_transfers t
 WHERE t.session_id = s.id AND t.lease_until > @at)) AS allowed;

-- name: LockFinalOutputKey :exec
SELECT pg_advisory_xact_lock(hashtextextended(@final_key::text, 68001));

-- name: InventoryFinalOutput :exec
INSERT INTO evidence_final_outputs
 (final_key, session_id, sanitized_sha256, state, deadline_at, created_at)
VALUES (@final_key, @session_id, @sanitized_sha256, 'PENDING', @deadline_at, @created_at)
ON CONFLICT (final_key) DO NOTHING;

-- name: GetFinalOutputForUpdate :one
SELECT * FROM evidence_final_outputs WHERE final_key = @final_key FOR UPDATE;

-- name: BeginFinalOutputWrite :execrows
UPDATE evidence_final_outputs SET state = 'WRITING', attempts = attempts + 1,
 sanitized_sha256 = @sanitized_sha256, lease_nonce = @lease_nonce, lease_until = @lease_until
WHERE final_key = @final_key AND session_id = @session_id
 AND state = 'PENDING' AND attempts < 5 AND deadline_at > @lease_until;

-- name: FinishFinalOutputWrite :execrows
UPDATE evidence_final_outputs SET state = 'READY', lease_nonce = NULL, lease_until = NULL
WHERE final_key = @final_key AND session_id = @session_id AND state = 'WRITING'
 AND lease_nonce = @lease_nonce AND lease_until > now() AND deadline_at > now();

-- name: InsertGuardedObject :execrows
INSERT INTO evidence_objects
 (id, session_id, final_key, source_sha256, sanitized_sha256, width, height, dhash, created_at, received_at)
VALUES (@id, @session_id, @final_key, @source_sha256, @sanitized_sha256,
 @width, @height, @dhash, @created_at, @received_at)
ON CONFLICT DO NOTHING;

-- name: GetLiveFinalObject :one
SELECT id, session_id, source_sha256, sanitized_sha256 FROM evidence_objects
WHERE final_key = @final_key AND final_deleted_at IS NULL;

-- Metadata compatibility also inventories rows created by old workers or
-- fixture helpers, without accepting a new untracked PUT from production.
-- name: InventoryExistingFinalOutput :exec
INSERT INTO evidence_final_outputs
 (final_key, session_id, sanitized_sha256, state, deadline_at, created_at, purged_at)
SELECT o.final_key, o.session_id, o.sanitized_sha256,
 CASE WHEN o.final_deleted_at IS NULL THEN 'READY' ELSE 'PURGED' END,
 LEAST(COALESCE(o.received_at, o.created_at), s.created_at) + interval '24 hours',
 LEAST(o.created_at, s.created_at), o.final_deleted_at
FROM evidence_objects o JOIN evidence_sessions s ON s.id = o.session_id
WHERE o.final_key = @final_key
ON CONFLICT (final_key) DO NOTHING;

-- @skipped holds the keys that this pass already found in use, never NULL.
-- name: NextFinalOutputCleanup :one
SELECT f.final_key FROM evidence_final_outputs f
JOIN evidence_sessions s ON s.id = f.session_id
WHERE f.state != 'PURGED'
 AND (f.lease_until IS NULL OR f.lease_until <= @at)
 AND (f.state IN ('WRITING','PURGING') OR f.attempts >= 5
      OR f.deadline_at <= @due_cutoff OR s.status IN ('EXPIRED','REJECTED'))
 AND f.final_key != ALL(@skipped::text[])
ORDER BY COALESCE(f.lease_until,f.deadline_at),f.final_key LIMIT 1;

-- name: NextOwnerFinalOutputCleanup :one
SELECT f.final_key FROM evidence_final_outputs f
JOIN evidence_sessions s ON s.id = f.session_id
WHERE s.contributor_ref = @contributor_ref AND f.state != 'PURGED'
 AND (f.lease_until IS NULL OR f.lease_until <= @at)
 AND f.final_key != ALL(@skipped::text[])
ORDER BY COALESCE(f.lease_until,f.deadline_at),f.final_key LIMIT 1;

-- name: ClaimFinalOutputCleanup :execrows
UPDATE evidence_final_outputs SET state='PURGING',lease_nonce= @lease_nonce,lease_until= @lease_until
WHERE final_key= @final_key AND state != 'PURGED'
 AND (lease_until IS NULL OR lease_until <= @at);

-- name: FinishFinalOutputCleanup :execrows
UPDATE evidence_final_outputs SET state= @next_state,
 lease_nonce=NULL,lease_until=NULL,
 purged_at=CASE WHEN @next_state::text='PURGED' THEN now() ELSE purged_at END
WHERE final_key= @final_key AND state='PURGING' AND lease_nonce= @lease_nonce
 AND lease_until > now();

-- name: MarkFinalKeyDeleted :exec
UPDATE evidence_objects SET final_deleted_at=now()
WHERE final_key= @final_key AND final_deleted_at IS NULL;

-- name: TryLockFinalOutputKey :one
SELECT pg_try_advisory_xact_lock(hashtextextended(@final_key::text, 68001)) AS acquired;

-- name: OverdueUnconfirmedFinalOutputs :many
SELECT f.session_id AS id, f.final_key, f.created_at,
       (f.deadline_at - interval '24 hours')::timestamptz AS received_at
FROM evidence_final_outputs f
WHERE f.state != 'PURGED' AND f.deadline_at <= @deadline
 AND NOT EXISTS(SELECT 1 FROM evidence_objects o
                WHERE o.final_key = f.final_key AND o.final_deleted_at IS NULL)
ORDER BY f.deadline_at,f.final_key LIMIT @batch;

-- A closed-traffic database restore can bring a live object marker back
-- beside a newer terminal output receipt. Reopen only this contradictory
-- known object; never treat a retained PURGED receipt as authority to write.
-- name: ReopenRestoredFinalOutput :execrows
UPDATE evidence_final_outputs f SET state='PENDING',purged_at=NULL
WHERE f.final_key = @final_key AND f.state='PURGED'
 AND EXISTS(SELECT 1 FROM evidence_objects o
            WHERE o.final_key=f.final_key AND o.final_deleted_at IS NULL);

-- name: LockIntakeAdmission :exec
SELECT pg_advisory_xact_lock(73001);

-- name: BeginSweepObservation :one
INSERT INTO evidence_sweep_observation(singleton,epoch,started_at)
VALUES (true,1,now())
ON CONFLICT(singleton) DO UPDATE
SET epoch=evidence_sweep_observation.epoch+1,started_at=now(),finished_at=NULL,healthy=false
RETURNING epoch;

-- A failed pass clears last_success_at: it is the success that still authorizes
-- intake, not a history field.
-- name: FinishSweepObservation :execrows
UPDATE evidence_sweep_observation
SET finished_at=now(),healthy= @healthy,
 last_success_at=CASE WHEN @healthy::boolean THEN now() END
WHERE singleton AND epoch= @epoch AND finished_at IS NULL
 AND (NOT @healthy::boolean OR started_at > now()-interval '1 minute');

-- Failed and missing passes stay closed until a fenced success. While a pass
-- runs, the healthy pass before it still answers, for three minutes at most.
-- The caller may have waited for the admission lock, so its transaction time
-- can be older than the pass: compare with the time of this statement.
-- name: IntakeObservationHealthy :one
SELECT ((healthy AND finished_at >= started_at) OR finished_at IS NULL)
 AND last_success_at > statement_timestamp()-interval '3 minutes'
 AND last_success_at <= statement_timestamp() AND started_at <= statement_timestamp()
 AND started_at > statement_timestamp()-interval '3 minutes' AS healthy
FROM evidence_sweep_observation WHERE singleton;

-- Stored copies: sessions whose original or sanitized bytes may still exist.
-- A reservation that never started a transfer has none. Each ordered distinct
-- branch is capped before the cross-branch count;
-- duplicate keys/session never hide additional pending photo sessions.
-- name: CountPendingPhotoSessions :one
WITH originals AS MATERIALIZED (
 SELECT s.id FROM evidence_sessions s
 LEFT JOIN evidence_upload_transfers t ON t.session_id = s.id
 WHERE s.quarantine_deleted_at IS NULL
  AND (s.status IN ('VERIFYING','READY','REJECTED') OR t.session_id IS NOT NULL)
 ORDER BY s.created_at,s.id LIMIT @scan_limit
), finals AS MATERIALIZED (
 SELECT DISTINCT session_id AS id FROM evidence_final_outputs WHERE state != 'PURGED'
 ORDER BY session_id LIMIT @scan_limit
), legacy AS MATERIALIZED (
 SELECT DISTINCT session_id AS id FROM evidence_objects WHERE final_deleted_at IS NULL
 ORDER BY session_id LIMIT @scan_limit
)
SELECT count(DISTINCT pending.id) FROM (
 SELECT id FROM originals UNION ALL SELECT id FROM finals UNION ALL SELECT id FROM legacy
) pending;

-- Photos in progress: a live transfer, a received photo whose completion is
-- still expected, or a verification whose job may still run. Older rows are no
-- longer work; they only count as stored copies. A session completed without a
-- received photo is no work either, or a few contributors could close intake
-- without sending a byte. LIMIT 1 keeps the lookup on the transfer key: a plain
-- join may start from the history of all transfers.
-- name: CountPhotosInProgress :one
SELECT count(*) FROM (
 SELECT s.id FROM evidence_sessions s
 CROSS JOIN LATERAL (SELECT u.lease_until, u.received_at FROM evidence_upload_transfers u
  WHERE u.session_id = s.id LIMIT 1) t
 WHERE s.status IN ('ISSUED','VERIFYING') AND s.expires_at > now()
  AND ((s.status = 'VERIFYING' AND t.received_at IS NOT NULL AND s.updated_at > now()-interval '1 hour')
   OR (s.status = 'ISSUED' AND (t.lease_until > now() OR t.received_at > now()-interval '10 minutes')))
 LIMIT @scan_limit
) in_progress;

-- One contributor's places: open reservations plus stored copies. Copies live
-- less than a day, so the owner index bounds this scan.
-- name: CountContributorPhotoPlaces :one
SELECT count(*) FROM evidence_sessions s
LEFT JOIN evidence_upload_transfers t ON t.session_id = s.id
WHERE s.contributor_ref = @contributor_ref AND s.created_at > now()-interval '25 hours'
 AND ((s.status = 'ISSUED' AND s.expires_at > now())
  OR (s.quarantine_deleted_at IS NULL AND (s.status IN ('VERIFYING','READY','REJECTED') OR t.session_id IS NOT NULL))
  OR EXISTS(SELECT 1 FROM evidence_final_outputs f WHERE f.session_id = s.id AND f.state != 'PURGED')
  OR EXISTS(SELECT 1 FROM evidence_objects o WHERE o.session_id = s.id AND o.final_deleted_at IS NULL));
