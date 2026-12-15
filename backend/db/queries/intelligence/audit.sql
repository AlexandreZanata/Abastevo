-- name: ListScopedAuditEvents :many
-- A sensitive access is the same operation as its audit row, never an
-- extra event. Do not return access identifiers or capability information.
SELECT a.operation_id::text AS id,a.action,a.actor_id::text AS actor_id,
 a.target_type,a.target_id::text AS target_id,a.reason_code,a.recorded_at,
 CASE WHEN s.operation_id IS NULL THEN 'AUDIT' ELSE 'SENSITIVE_ACCESS' END::text AS category
FROM org_audit_events a
LEFT JOIN org_sensitive_access_events s ON (s.org_id,s.operation_id)=(a.org_id,a.operation_id)
WHERE a.org_id=sqlc.arg(org_id)::text::uuid
 AND (sqlc.arg(actor_id)::text='' OR a.actor_id=NULLIF(sqlc.arg(actor_id)::text,'')::uuid)
 AND (sqlc.arg(action)::text='' OR a.action=sqlc.arg(action)::text)
 AND (sqlc.arg(target_type)::text='' OR a.target_type=sqlc.arg(target_type)::text)
 AND (sqlc.arg(target_id)::text='' OR a.target_id=NULLIF(sqlc.arg(target_id)::text,'')::uuid)
 AND (sqlc.arg(category)::text='' OR (sqlc.arg(category)::text='AUDIT' AND s.operation_id IS NULL)
      OR (sqlc.arg(category)::text='SENSITIVE_ACCESS' AND s.operation_id IS NOT NULL))
 AND (sqlc.narg(recorded_from)::timestamptz IS NULL OR a.recorded_at>=sqlc.narg(recorded_from)::timestamptz)
 AND (sqlc.narg(recorded_before)::timestamptz IS NULL OR a.recorded_at<sqlc.narg(recorded_before)::timestamptz)
ORDER BY a.recorded_at DESC,a.operation_id DESC
LIMIT sqlc.arg(row_limit)::integer;
