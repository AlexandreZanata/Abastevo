-- name: ListScopedAuditEvents :many
-- A sensitive access is the same operation as its audit row, never an
-- extra event. Do not return access identifiers or capability information.
-- The page is cut first and each of its accounts is named once (B-BR-EMP-869):
-- the current name in this company's register, of the record that survived a
-- merge, through a membership the company confirmed. An erased account keeps no
-- membership link, so it has no name.
WITH page AS (
SELECT a.operation_id,a.action,a.actor_id,a.target_type,a.target_id,a.reason_code,a.recorded_at,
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
LIMIT sqlc.arg(row_limit)::integer
), people AS (
SELECT l.account_id,org_sync_review_employee_canonical(l.org_id,l.employee_id) AS employee_id
FROM (SELECT DISTINCT ON(m.account_id) m.account_id,m.org_id,m.employee_id
 FROM org_memberships m
 WHERE m.org_id=sqlc.arg(org_id)::text::uuid AND m.started_at IS NOT NULL AND m.account_id IN(SELECT actor_id FROM page)
 ORDER BY m.account_id,m.started_at DESC,m.id DESC) l
)
SELECT p.operation_id::text AS id,p.action,p.actor_id::text AS actor_id,COALESCE(e.display_name,'')::text AS actor_name,
 p.target_type,p.target_id::text AS target_id,p.reason_code,p.recorded_at,p.category
FROM page p
LEFT JOIN people w ON w.account_id=p.actor_id
LEFT JOIN org_employee_profiles e ON(e.org_id,e.employee_id)=(sqlc.arg(org_id)::text::uuid,w.employee_id)
ORDER BY p.recorded_at DESC,p.operation_id DESC;
