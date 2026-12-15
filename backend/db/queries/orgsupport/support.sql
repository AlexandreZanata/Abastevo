-- name: LockSupportCompany :one
SELECT org_id::text FROM organizations WHERE org_id=sqlc.arg(org_id)::text::uuid
 AND state='ACTIVE' AND has_snapshot FOR UPDATE;

-- name: SupportBinding :one
SELECT g.id::text AS grant_id,g.admin_session_id::text AS session_id,g.staff_assignment_id::text AS assignment_id
FROM org_support_operator_grants g
WHERE g.org_id=sqlc.arg(org_id)::text::uuid AND g.revoked_at IS NULL AND g.created_at<=clock_timestamp()
 AND (g.admin_session_id=NULLIF(sqlc.arg(session_id)::text,'')::uuid OR sqlc.arg(session_id)::text='')
 AND (g.id=NULLIF(sqlc.arg(grant_id)::text,'')::uuid OR sqlc.arg(grant_id)::text='')
 AND (sqlc.arg(session_id)::text<>'' OR sqlc.arg(grant_id)::text<>'');

-- name: LiveOperator :one
SELECT a.id::text AS actor_id
FROM admin_sessions s
JOIN staff_assignments t ON t.id=sqlc.arg(assignment_id)::text::uuid
JOIN accounts a ON a.id=t.account_id
WHERE s.id=sqlc.arg(session_id)::text::uuid
 AND s.revoked_at IS NULL AND s.created_at<=clock_timestamp() AND s.expires_at>clock_timestamp()
 AND s.last_seen_at>clock_timestamp()-interval '30 minutes'
 AND t.role='support_agent' AND t.state='ACTIVE' AND t.revoked_at IS NULL
 AND t.start_at<=clock_timestamp() AND (t.end_at IS NULL OR t.end_at>clock_timestamp()) AND a.status='active'
 FOR SHARE OF s,t,a;

-- name: SupportNow :one
SELECT clock_timestamp()::timestamptz AS current_time_utc;

-- name: AppendConsent :exec
INSERT INTO org_support_events(org_id,request_id,operation_id,grant_id,revision,state,category,batch_id,recorded_at,expires_at)
VALUES (sqlc.arg(org_id)::text::uuid,sqlc.arg(request_id)::text::uuid,sqlc.arg(operation_id)::text::uuid,
 sqlc.arg(grant_id)::text::uuid,sqlc.arg(revision)::bigint,sqlc.arg(state)::text,'FUEL_CARD_IMPORT',
 NULLIF(sqlc.arg(batch_id)::text,'')::uuid,sqlc.arg(recorded_at),sqlc.arg(expires_at));

-- name: CurrentConsent :many
WITH current_consent AS (
 SELECT DISTINCT ON (request_id) request_id,org_id,grant_id,revision,state,batch_id,recorded_at,expires_at
 FROM org_support_events
 WHERE org_id=sqlc.arg(org_id)::text::uuid AND (sqlc.arg(request_id)::text='' OR request_id=NULLIF(sqlc.arg(request_id)::text,'')::uuid)
 ORDER BY request_id,revision DESC
)
SELECT e.request_id::text AS request_id,e.grant_id::text AS grant_id,e.revision,e.state,
 COALESCE(e.batch_id::text,'')::text AS batch_id,e.recorded_at,e.expires_at,
 (SELECT count(*) FROM org_audit_events a WHERE a.org_id=e.org_id AND a.target_id=e.request_id
 AND a.action='support.import.view')::bigint AS views
FROM current_consent e ORDER BY e.recorded_at DESC,e.request_id LIMIT 100;

-- name: StatementExceptions :many
SELECT operation_id::text AS batch_id, count(*)::bigint AS total,
 count(*) FILTER(WHERE fueling_id IS NULL)::bigint AS unmatched,
 max(confirmed_at)::timestamptz AS confirmed_at
FROM org_card_statement_lines
WHERE org_id=sqlc.arg(org_id)::text::uuid
 AND (sqlc.arg(batch_id)::text='' OR operation_id=NULLIF(sqlc.arg(batch_id)::text,'')::uuid)
GROUP BY operation_id HAVING count(*) FILTER(WHERE fueling_id IS NULL)>0
ORDER BY max(confirmed_at) DESC,operation_id LIMIT 100;
