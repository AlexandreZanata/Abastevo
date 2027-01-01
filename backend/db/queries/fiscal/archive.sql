-- name: FiscalArchiveMonth :many
-- B-BR-FIS-251. One row more than a page says that there is another page.
SELECT a.document_id::text AS document_id,a.model,a.series,a.document_no,to_char(a.starts_on,'YYYY-MM-DD')::text AS starts_on,
 a.content_sha256,a.content_bytes,
 COALESCE((SELECT max(h.revision) FROM org_fiscal_archive_holds h WHERE h.org_id=a.org_id AND h.document_id=a.document_id),0)::integer AS hold_revision
FROM org_fiscal_archive a
WHERE a.org_id=sqlc.arg(org_id)::text::uuid AND a.starts_on>=sqlc.arg(since)::date AND a.starts_on<sqlc.arg(until_at)::date
 AND a.recorded_at<=sqlc.arg(as_of)::timestamptz
 AND (sqlc.arg(after_day)::text='' OR (a.starts_on,a.document_id)>(NULLIF(sqlc.arg(after_day)::text,'')::date,NULLIF(sqlc.arg(after_id)::text,'')::uuid))
ORDER BY a.starts_on,a.document_id LIMIT sqlc.arg(row_limit);

-- name: FiscalArchived :one
SELECT a.document_id::text AS document_id,a.model,a.series,a.document_no,to_char(a.starts_on,'YYYY-MM-DD')::text AS starts_on,
 a.content_sha256,a.content_bytes,
 COALESCE((SELECT max(h.revision) FROM org_fiscal_archive_holds h WHERE h.org_id=a.org_id AND h.document_id=a.document_id),0)::integer AS hold_revision
FROM org_fiscal_archive a
WHERE a.org_id=sqlc.arg(org_id)::text::uuid AND a.document_id=sqlc.arg(document_id)::text::uuid;

-- name: FiscalArchiveHold :exec
-- The revision is part of the key, so two people cannot place one hold twice.
INSERT INTO org_fiscal_archive_holds(org_id,operation_id,document_id,revision,action,reason,actor_membership_id)
VALUES(sqlc.arg(org_id)::text::uuid,sqlc.arg(operation_id)::text::uuid,sqlc.arg(document_id)::text::uuid,sqlc.arg(revision),
 sqlc.arg(action),sqlc.arg(reason),sqlc.arg(member)::text::uuid);

-- name: FiscalArchiveNFe :execrows
-- Restricted operator only. The row copies its step, so nobody archives a
-- document that the journal does not hold as MATCHED.
INSERT INTO org_fiscal_archive(org_id,document_id,command_id,actor_membership_id,model,environment,series,document_no,nfe_operation_id,
 matched_revision,matched_stage,matched_checks,content_sha256,content_bytes,received_at,starts_on)
SELECT j.org_id,j.operation_id,sqlc.arg(command_id)::text::uuid,sqlc.arg(member)::text::uuid,sqlc.arg(model),2,j.series,j.nfe_no,j.operation_id,
 e.revision,e.stage,e.checks,sqlc.arg(content_sha256),sqlc.arg(content_bytes),sqlc.arg(received_at)::timestamptz,sqlc.arg(starts_on)::text::date
FROM org_fiscal_nfe_jobs j JOIN org_fiscal_nfe_steps e USING(org_id,operation_id)
WHERE j.org_id=sqlc.arg(org_id)::text::uuid AND j.operation_id=sqlc.arg(document_id)::text::uuid AND e.stage='MATCHED';

-- name: FiscalArchiveDPS :execrows
INSERT INTO org_fiscal_archive(org_id,document_id,command_id,actor_membership_id,model,environment,series,document_no,dps_operation_id,
 matched_revision,matched_stage,matched_checks,content_sha256,content_bytes,received_at,starts_on)
SELECT j.org_id,j.operation_id,sqlc.arg(command_id)::text::uuid,sqlc.arg(member)::text::uuid,'NFSE',2,s.series,j.dps_no,j.operation_id,
 e.revision,e.stage,e.checks,sqlc.arg(content_sha256),sqlc.arg(content_bytes),sqlc.arg(received_at)::timestamptz,sqlc.arg(starts_on)::text::date
FROM org_fiscal_dps_jobs j JOIN org_fiscal_dps_series s USING(org_id,space_key) JOIN org_fiscal_dps_steps e USING(org_id,operation_id)
WHERE j.org_id=sqlc.arg(org_id)::text::uuid AND j.operation_id=sqlc.arg(document_id)::text::uuid AND e.stage='MATCHED';
