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
    RETURNING f.created_at
)
SELECT count(*) AS purged, min(gone.created_at)::timestamptz AS oldest FROM gone;
