-- name: ClaimFiscalNFeIssuer :exec
INSERT INTO org_fiscal_nfe_issuers (org_id,issuer_key,establishment_id,first_lot)
VALUES (sqlc.arg(org_id)::text::uuid,sqlc.arg(issuer_key),
 sqlc.arg(establishment_id)::text::uuid,sqlc.arg(first_lot))
ON CONFLICT DO NOTHING;

-- name: ClaimFiscalNFeSeries :exec
-- A conflicting issuer claim must not create a series in another organization.
INSERT INTO org_fiscal_nfe_series (org_id,issuer_key,series,first_no)
SELECT i.org_id,i.issuer_key,sqlc.arg(series)::integer,sqlc.arg(first_no)::bigint
FROM org_fiscal_nfe_issuers i
WHERE i.org_id=sqlc.arg(org_id)::text::uuid AND i.issuer_key=sqlc.arg(issuer_key)
ON CONFLICT DO NOTHING;

-- name: NextFiscalNFeNumbers :one
-- Serialize both counters under the caller's exclusive organization root lock.
-- Missing or changed pins return no row. Exhaustion returns the successor
-- above the permitted range so a caller cannot wrap back to the first value.
SELECT COALESCE((SELECT j.nfe_no+1 FROM org_fiscal_nfe_jobs j
 WHERE j.org_id=s.org_id AND j.issuer_key=s.issuer_key AND j.series=s.series
 ORDER BY j.nfe_no DESC LIMIT 1),s.first_no)::bigint AS next_no,
 COALESCE((SELECT j.lot_no+1 FROM org_fiscal_nfe_jobs j
 WHERE j.org_id=i.org_id AND j.issuer_key=i.issuer_key
 ORDER BY j.lot_no DESC LIMIT 1),i.first_lot)::bigint AS next_lot
FROM org_fiscal_nfe_issuers i
JOIN org_fiscal_nfe_series s USING(org_id,issuer_key)
WHERE i.org_id=sqlc.arg(org_id)::text::uuid AND i.issuer_key=sqlc.arg(issuer_key)
 AND i.establishment_id=sqlc.arg(establishment_id)::text::uuid AND i.first_lot=sqlc.arg(first_lot)
 AND s.series=sqlc.arg(series) AND s.first_no=sqlc.arg(first_no);

-- name: ReserveFiscalNFe :exec
INSERT INTO org_fiscal_nfe_jobs (org_id,operation_id,draft_id,actor_membership_id,issuer_key,series,nfe_no,lot_no,source_box)
VALUES (sqlc.arg(org_id)::text::uuid,sqlc.arg(operation_id)::text::uuid,
 sqlc.arg(draft_id)::text::uuid,sqlc.arg(member_id)::text::uuid,
 sqlc.arg(issuer_key),sqlc.arg(series),sqlc.arg(nfe_no),sqlc.arg(lot_no),sqlc.arg(source_box));

-- name: BeginFiscalNFe :one
INSERT INTO org_fiscal_nfe_steps(org_id,operation_id,revision,actor_membership_id,stage,checks)
SELECT sqlc.arg(org_id)::text::uuid,sqlc.arg(operation_id)::text::uuid,1,
 sqlc.arg(member_id)::text::uuid,'RESERVED',0
WHERE clock_timestamp() < to_timestamp(sqlc.arg(expiry)::bigint)
RETURNING revision;

-- name: ReadFiscalNFe :one
SELECT j.source_box,j.draft_id::text AS draft_id,j.issuer_key,j.series,j.nfe_no,j.lot_no,
 n.first_no,i.first_lot,i.establishment_id::text AS establishment_id,
 j.actor_membership_id::text AS member_id,a.actor_id::text AS actor_id,a.request_hash,
 e.revision,e.stage,e.checks,e.recorded_at,e.evidence_box,
 s.evidence_box AS signed_box,clock_timestamp()::timestamptz AS db_now
FROM org_fiscal_nfe_jobs j
JOIN org_fiscal_nfe_series n USING(org_id,issuer_key,series)
JOIN org_fiscal_nfe_issuers i USING(org_id,issuer_key)
JOIN org_audit_events a USING(org_id,operation_id)
JOIN org_fiscal_nfe_steps e USING(org_id,operation_id)
LEFT JOIN org_fiscal_nfe_steps s ON s.org_id=j.org_id AND s.operation_id=j.operation_id AND s.stage='SIGNED'
WHERE j.org_id=sqlc.arg(org_id)::text::uuid AND j.operation_id=sqlc.arg(operation_id)::text::uuid
ORDER BY e.revision DESC LIMIT 1;

-- name: AppendFiscalNFeStep :one
INSERT INTO org_fiscal_nfe_steps(org_id,operation_id,revision,actor_membership_id,
 stage,checks,prior_revision,prior_stage,prior_checks,evidence_box)
SELECT p.org_id,p.operation_id,p.revision+1,sqlc.arg(member_id)::text::uuid,
 sqlc.arg(stage)::text,sqlc.arg(checks)::integer,p.revision,p.stage,p.checks,sqlc.narg(evidence_box)::bytea
FROM org_fiscal_nfe_steps p WHERE p.org_id=sqlc.arg(org_id)::text::uuid
 AND p.operation_id=sqlc.arg(operation_id)::text::uuid AND p.revision=sqlc.arg(prior_revision)
 AND p.recorded_at <= clock_timestamp()
 AND (sqlc.arg(stage)::text <> 'SIGNED' OR clock_timestamp() < p.recorded_at + interval '1 minute')
 AND (sqlc.arg(stage)::text NOT IN ('SIGNING','SIGNED','SENDING')
      OR clock_timestamp() < to_timestamp(sqlc.arg(expiry)::bigint))
RETURNING recorded_at;
