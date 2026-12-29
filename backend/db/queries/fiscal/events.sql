-- name: FiscalDocumentEvents :many
-- B-BR-FIS-218. Every event of one document with its latest step, in chain
-- order. The caller holds the organization root lock.
SELECT j.operation_id::text AS operation_id,j.kind,j.slot::text AS slot,j.sequence,j.attempt,e.stage
FROM org_fiscal_event_jobs j
JOIN LATERAL (SELECT s.stage FROM org_fiscal_event_steps s
 WHERE s.org_id=j.org_id AND s.operation_id=j.operation_id ORDER BY s.revision DESC LIMIT 1) e ON true
WHERE j.org_id=sqlc.arg(org_id)::text::uuid AND j.document_operation_id=sqlc.arg(document_id)::text::uuid
ORDER BY j.slot,j.sequence,j.attempt;

-- name: NextFiscalEventLot :one
-- The issuer key belongs to one organization, so its rows are all visible.
SELECT (COALESCE(max(lot_no),0)+1)::bigint AS next_lot FROM org_fiscal_event_jobs
WHERE org_id=sqlc.arg(org_id)::text::uuid AND issuer_key=sqlc.arg(issuer_key);

-- name: ReserveFiscalEvent :execrows
-- Copy both references from the stored steps. The constraints refuse a
-- document without a match and a predecessor in another stage or chain.
INSERT INTO org_fiscal_event_jobs (org_id,operation_id,actor_membership_id,document_operation_id,document_revision,document_stage,document_checks,
 issuer_key,model,kind,sequence,attempt,lot_no,source_box,
 prior_operation_id,prior_sequence,prior_attempt,prior_revision,prior_stage,prior_checks)
SELECT d.org_id,sqlc.arg(operation_id)::text::uuid,sqlc.arg(member_id)::text::uuid,d.operation_id,d.revision,d.stage,d.checks,
 n.issuer_key,i.model,sqlc.arg(kind)::text,sqlc.arg(sequence)::integer,sqlc.arg(attempt)::integer,sqlc.arg(lot_no)::bigint,sqlc.arg(source_box)::bytea,
 p.operation_id,q.sequence,q.attempt,p.revision,p.stage,p.checks
FROM org_fiscal_nfe_steps d
JOIN org_fiscal_nfe_jobs n USING(org_id,operation_id)
JOIN org_fiscal_nfe_issuers i USING(org_id,issuer_key)
LEFT JOIN org_fiscal_event_steps p ON p.org_id=d.org_id AND p.operation_id=NULLIF(sqlc.arg(prior_id)::text,'')::uuid
 AND p.stage IN ('MATCHED','REJECTED','ABANDONED')
LEFT JOIN org_fiscal_event_jobs q ON q.org_id=p.org_id AND q.operation_id=p.operation_id
WHERE d.org_id=sqlc.arg(org_id)::text::uuid AND d.operation_id=sqlc.arg(document_id)::text::uuid AND d.stage='MATCHED';

-- name: BeginFiscalEvent :one
INSERT INTO org_fiscal_event_steps(org_id,operation_id,revision,actor_membership_id,stage,checks)
SELECT sqlc.arg(org_id)::text::uuid,sqlc.arg(operation_id)::text::uuid,1,
 sqlc.arg(member_id)::text::uuid,'RESERVED',0
WHERE clock_timestamp() < to_timestamp(sqlc.arg(expiry)::bigint)
RETURNING revision;

-- name: ReadFiscalEvent :one
SELECT j.source_box,j.document_operation_id::text AS document_id,j.document_revision,j.document_checks,j.issuer_key,j.model,j.kind,
 j.sequence,j.attempt,j.lot_no,COALESCE(j.prior_operation_id::text,'')::text AS prior_id,
 j.actor_membership_id::text AS member_id,a.actor_id::text AS actor_id,a.request_hash,
 e.revision,e.stage,e.checks,e.recorded_at,e.evidence_box,
 s.evidence_box AS signed_box,clock_timestamp()::timestamptz AS db_now
FROM org_fiscal_event_jobs j
JOIN org_audit_events a USING(org_id,operation_id)
JOIN org_fiscal_event_steps e USING(org_id,operation_id)
LEFT JOIN org_fiscal_event_steps s ON s.org_id=j.org_id AND s.operation_id=j.operation_id AND s.stage='SIGNED'
WHERE j.org_id=sqlc.arg(org_id)::text::uuid AND j.operation_id=sqlc.arg(operation_id)::text::uuid
ORDER BY e.revision DESC LIMIT 1;

-- name: AppendFiscalEventStep :one
INSERT INTO org_fiscal_event_steps(org_id,operation_id,revision,actor_membership_id,
 stage,checks,prior_revision,prior_stage,prior_checks,evidence_box)
SELECT p.org_id,p.operation_id,p.revision+1,sqlc.arg(member_id)::text::uuid,
 sqlc.arg(stage)::text,sqlc.arg(checks)::integer,p.revision,p.stage,p.checks,sqlc.narg(evidence_box)::bytea
FROM org_fiscal_event_steps p WHERE p.org_id=sqlc.arg(org_id)::text::uuid
 AND p.operation_id=sqlc.arg(operation_id)::text::uuid AND p.revision=sqlc.arg(prior_revision)
 AND p.recorded_at <= clock_timestamp()
 AND (sqlc.arg(stage)::text <> 'SIGNED' OR clock_timestamp() < p.recorded_at + interval '1 minute')
 AND (sqlc.arg(stage)::text NOT IN ('SIGNING','SIGNED','SENDING')
      OR clock_timestamp() < to_timestamp(sqlc.arg(expiry)::bigint))
RETURNING recorded_at;

-- name: CommandFiscalEventStep :one
-- The unique successor revision decides a race against a send or another
-- command.
INSERT INTO org_fiscal_event_steps(org_id,operation_id,revision,actor_membership_id,
 stage,checks,prior_revision,prior_stage,prior_checks,command_id)
SELECT p.org_id,p.operation_id,p.revision+1,sqlc.arg(member_id)::text::uuid,
 sqlc.arg(stage)::text,sqlc.arg(checks)::integer,p.revision,p.stage,p.checks,sqlc.arg(command_id)::text::uuid
FROM org_fiscal_event_steps p WHERE p.org_id=sqlc.arg(org_id)::text::uuid
 AND p.operation_id=sqlc.arg(operation_id)::text::uuid AND p.revision=sqlc.arg(prior_revision)
 AND p.recorded_at <= clock_timestamp()
RETURNING recorded_at;

-- name: FiscalEventReplies :many
SELECT revision,stage,checks,recorded_at,evidence_box
FROM org_fiscal_event_steps
WHERE org_id=sqlc.arg(org_id)::text::uuid AND operation_id=sqlc.arg(operation_id)::text::uuid
 AND stage<>'SIGNED' AND evidence_box IS NOT NULL
ORDER BY revision;

-- name: FiscalOpenEvents :many
-- Oldest step first. One extra row tells the caller to stop.
SELECT j.operation_id::text AS operation_id,j.document_operation_id::text AS document_id,j.model,j.kind,
 j.sequence,j.attempt,j.lot_no,e.stage,e.revision,e.checks,e.recorded_at
FROM org_fiscal_event_jobs j
JOIN LATERAL (SELECT s.stage,s.revision,s.checks,s.recorded_at FROM org_fiscal_event_steps s
 WHERE s.org_id=j.org_id AND s.operation_id=j.operation_id ORDER BY s.revision DESC LIMIT 1) e ON true
WHERE j.org_id=sqlc.arg(org_id)::text::uuid AND e.stage NOT IN ('MATCHED','REJECTED','ABANDONED')
ORDER BY e.recorded_at,j.operation_id LIMIT sqlc.arg(row_limit);

-- name: LinkFiscalEventReturn :execrows
-- B-BR-FIS-221. Only the return of the sale behind this document, and only
-- after the authority registered its end. Nothing is posted here.
INSERT INTO org_fiscal_event_returns(org_id,operation_id,actor_membership_id,event_operation_id,event_revision,event_stage,event_checks,entry_id)
SELECT e.org_id,sqlc.arg(operation_id)::text::uuid,sqlc.arg(member_id)::text::uuid,e.operation_id,e.revision,e.stage,e.checks,r.operation_id
FROM org_fiscal_event_steps e
JOIN org_fiscal_event_jobs j USING(org_id,operation_id)
JOIN org_fiscal_nfe_jobs n ON n.org_id=j.org_id AND n.operation_id=j.document_operation_id
JOIN org_fiscal_drafts d ON d.org_id=n.org_id AND d.operation_id=n.draft_id
JOIN org_fiscal_entries r ON r.org_id=d.org_id AND r.original_id=d.sale_id AND r.kind='RETURN'
WHERE e.org_id=sqlc.arg(org_id)::text::uuid AND e.operation_id=sqlc.arg(event_id)::text::uuid AND e.stage='MATCHED'
 AND j.slot='END' AND r.operation_id=sqlc.arg(entry_id)::text::uuid;
