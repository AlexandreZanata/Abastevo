-- name: SaveReport :exec
-- The last word of a program that loads a source outside of the worker. The runtime
-- role has no right to write here, so this query stays out of the API and the worker.
INSERT INTO source_reports (source, outcome, reason, edition, checked_at)
VALUES (@source, @outcome, @reason, @edition, now())
ON CONFLICT (source) DO UPDATE SET outcome = EXCLUDED.outcome, reason = EXCLUDED.reason,
    edition = EXCLUDED.edition, checked_at = EXCLUDED.checked_at;
