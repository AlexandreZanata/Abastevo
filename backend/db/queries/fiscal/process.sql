-- name: FiscalDueNFe :many
-- B-BR-FIS-241. References only, for the operator process. A cursor by
-- identity visits every open attempt, so one that keeps failing cannot hide
-- the others. An attempt in review waits for a person.
-- Only the model 55 operator runs here. Filter before taking the page.
SELECT j.operation_id::text AS operation_id,j.actor_membership_id::text AS member_id,a.actor_id::text AS actor_id,
 e.stage,e.checks,e.recorded_at,clock_timestamp()::timestamptz AS db_now
FROM org_fiscal_nfe_jobs j
JOIN org_fiscal_nfe_issuers i USING(org_id,issuer_key)
JOIN org_audit_events a USING(org_id,operation_id)
JOIN LATERAL (SELECT s.stage,s.checks,s.recorded_at FROM org_fiscal_nfe_steps s
 WHERE s.org_id=j.org_id AND s.operation_id=j.operation_id ORDER BY s.revision DESC LIMIT 1) e ON true
WHERE j.org_id=sqlc.arg(org_id)::text::uuid AND i.model='55' AND e.stage NOT IN ('MATCHED','REJECTED','ABANDONED','REVIEW')
 AND (sqlc.arg(after_id)::text='' OR j.operation_id>NULLIF(sqlc.arg(after_id)::text,'')::uuid)
ORDER BY j.operation_id LIMIT sqlc.arg(row_limit);

-- name: FiscalDueDPS :many
SELECT j.operation_id::text AS operation_id,j.actor_membership_id::text AS member_id,a.actor_id::text AS actor_id,
 e.stage,e.checks,e.recorded_at,clock_timestamp()::timestamptz AS db_now
FROM org_fiscal_dps_jobs j
JOIN org_audit_events a USING(org_id,operation_id)
JOIN LATERAL (SELECT s.stage,s.checks,s.recorded_at FROM org_fiscal_dps_steps s
 WHERE s.org_id=j.org_id AND s.operation_id=j.operation_id ORDER BY s.revision DESC LIMIT 1) e ON true
WHERE j.org_id=sqlc.arg(org_id)::text::uuid AND e.stage NOT IN ('MATCHED','REJECTED','ABANDONED','REVIEW')
 AND (sqlc.arg(after_id)::text='' OR j.operation_id>NULLIF(sqlc.arg(after_id)::text,'')::uuid)
ORDER BY j.operation_id LIMIT sqlc.arg(row_limit);

-- name: TakeFiscalLease :one
-- A session lock. A lost connection or a killed process frees it.
SELECT pg_try_advisory_lock(hashtextextended(sqlc.arg(name)::text,0))::boolean AS taken;

-- name: DropFiscalLease :one
SELECT pg_advisory_unlock(hashtextextended(sqlc.arg(name)::text,0))::boolean AS dropped;
