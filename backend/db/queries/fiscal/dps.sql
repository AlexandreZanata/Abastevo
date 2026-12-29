-- name: ClaimFiscalDPSSeries :exec
INSERT INTO org_fiscal_dps_series (org_id,space_key,establishment_id,series,first_no)
VALUES (sqlc.arg(org_id)::text::uuid,sqlc.arg(space_key),sqlc.arg(establishment_id)::text::uuid,
 sqlc.arg(series),sqlc.arg(first_no))
ON CONFLICT DO NOTHING;

-- name: NextFiscalDPSNumber :one
-- Serialize under the caller's exclusive organization root lock.
SELECT COALESCE((SELECT j.dps_no+1 FROM org_fiscal_dps_jobs j
 WHERE j.org_id=s.org_id AND j.space_key=s.space_key ORDER BY j.dps_no DESC LIMIT 1),s.first_no)::bigint AS next_no
FROM org_fiscal_dps_series s
WHERE s.org_id=sqlc.arg(org_id)::text::uuid AND s.space_key=sqlc.arg(space_key)
 AND s.establishment_id=sqlc.arg(establishment_id)::text::uuid
 AND s.series=sqlc.arg(series) AND s.first_no=sqlc.arg(first_no);

-- name: ReserveFiscalDPS :exec
INSERT INTO org_fiscal_dps_jobs (org_id,operation_id,draft_id,actor_membership_id,space_key,dps_no,source_box)
VALUES (sqlc.arg(org_id)::text::uuid,sqlc.arg(operation_id)::text::uuid,
 sqlc.arg(draft_id)::text::uuid,sqlc.arg(member_id)::text::uuid,
 sqlc.arg(space_key),sqlc.arg(dps_no),sqlc.arg(source_box));

-- name: BeginFiscalDPS :one
INSERT INTO org_fiscal_dps_steps(org_id,operation_id,revision,actor_membership_id,stage,checks)
SELECT sqlc.arg(org_id)::text::uuid,sqlc.arg(operation_id)::text::uuid,1,
 sqlc.arg(member_id)::text::uuid,'RESERVED',0
WHERE clock_timestamp() < to_timestamp(sqlc.arg(expiry)::bigint)
RETURNING revision;

-- name: ReadFiscalDPS :one
SELECT j.source_box,j.draft_id::text AS draft_id,j.space_key,j.dps_no,
 j.actor_membership_id::text AS member_id,a.actor_id::text AS actor_id,a.request_hash,
 e.revision,e.stage,e.checks,e.recorded_at,e.evidence_box,
 s.evidence_box AS signed_box,clock_timestamp()::timestamptz AS db_now
FROM org_fiscal_dps_jobs j
JOIN org_audit_events a USING(org_id,operation_id)
JOIN org_fiscal_dps_steps e USING(org_id,operation_id)
LEFT JOIN org_fiscal_dps_steps s ON s.org_id=j.org_id AND s.operation_id=j.operation_id AND s.stage='SIGNED'
WHERE j.org_id=sqlc.arg(org_id)::text::uuid AND j.operation_id=sqlc.arg(operation_id)::text::uuid
ORDER BY e.revision DESC LIMIT 1;

-- name: AppendFiscalDPSStep :one
INSERT INTO org_fiscal_dps_steps(org_id,operation_id,revision,actor_membership_id,
 stage,checks,prior_revision,prior_stage,prior_checks,evidence_box)
SELECT p.org_id,p.operation_id,p.revision+1,sqlc.arg(member_id)::text::uuid,
 sqlc.arg(stage)::text,sqlc.arg(checks)::integer,p.revision,p.stage,p.checks,sqlc.narg(evidence_box)::bytea
FROM org_fiscal_dps_steps p WHERE p.org_id=sqlc.arg(org_id)::text::uuid
 AND p.operation_id=sqlc.arg(operation_id)::text::uuid AND p.revision=sqlc.arg(prior_revision)
 AND p.recorded_at <= clock_timestamp()
 AND (sqlc.arg(stage)::text <> 'SIGNED' OR clock_timestamp() < p.recorded_at + interval '1 minute')
 AND (sqlc.arg(stage)::text NOT IN ('SIGNING','SIGNED','SENDING')
      OR clock_timestamp() < to_timestamp(sqlc.arg(expiry)::bigint))
RETURNING recorded_at;
