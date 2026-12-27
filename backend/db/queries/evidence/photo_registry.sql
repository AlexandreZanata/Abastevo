-- The registry of repeated photos ends (B-BR-C03). One batch of records whose
-- copy is confirmed gone, oldest first. The period counts from created_at, the
-- reservation of the first submission: it never moves, while purged_at depends
-- on the cleanup. A record that an object row still names stays, because the
-- purge of the perceptual hash and the reads of the coins review join on it.
-- A submission holds the lock of its key: its record waits for the next run, so
-- the same bytes are either repeated or new and never an error.
-- name: PurgePhotoRegistry :one
WITH due AS MATERIALIZED (
    SELECT f.final_key FROM evidence_final_outputs f
    WHERE f.state = 'PURGED' AND f.purged_at IS NOT NULL AND f.created_at < @cutoff::timestamptz
      AND NOT EXISTS (SELECT 1 FROM evidence_objects o WHERE o.final_key = f.final_key)
    ORDER BY f.created_at, f.final_key LIMIT @batch::int
    FOR UPDATE OF f SKIP LOCKED
), unclaimed AS MATERIALIZED (
    SELECT due.final_key FROM due
    WHERE pg_try_advisory_xact_lock(hashtextextended(due.final_key, 68001))
), gone AS (
    DELETE FROM evidence_final_outputs f USING unclaimed u WHERE f.final_key = u.final_key
    RETURNING f.final_key, f.created_at
), repeated AS (
    -- The finished uploads of the same bytes lose their code with the record: the
    -- period counts from the first submission. An upload still to be checked
    -- keeps the code that its bytes must match.
    UPDATE evidence_sessions s SET claimed_sha256 = '' FROM gone
    WHERE 'f/' || lower(s.claimed_sha256) = gone.final_key
      AND s.status IN ('READY', 'REJECTED', 'EXPIRED')
)
SELECT count(*) AS purged, min(gone.created_at)::timestamptz AS oldest FROM gone;

-- The code of the photo leaves the upload record after the same period, also
-- where no copy was ever kept. The record stays without it (B-BR-C03).
-- name: ClearPhotoClaims :one
WITH due AS MATERIALIZED (
    SELECT s.id FROM evidence_sessions s
    WHERE s.created_at < @cutoff::timestamptz AND s.claimed_sha256 <> ''
      AND s.status IN ('READY', 'REJECTED', 'EXPIRED')
    ORDER BY s.created_at, s.id LIMIT @batch::int
    FOR UPDATE SKIP LOCKED
), cleared AS (
    UPDATE evidence_sessions s SET claimed_sha256 = '' FROM due WHERE s.id = due.id
    RETURNING s.created_at
)
SELECT count(*) AS purged, min(cleared.created_at)::timestamptz AS oldest FROM cleared;
