-- The sanitized photo of one receipt, only while its copy exists and its
-- deadline has not passed (B-BR-COIN-11). The key serves the server's own read.
-- name: CapturePhoto :one
SELECT o.final_key, o.sanitized_sha256
FROM evidence_objects o
JOIN evidence_final_outputs f ON f.final_key = o.final_key AND f.state = 'READY'
WHERE o.bound_capture_id = @capture_id::uuid AND o.final_deleted_at IS NULL AND f.deadline_at > @now::timestamptz
ORDER BY o.created_at, o.id LIMIT 1;
