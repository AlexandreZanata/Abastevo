-- name: LockFuelingAuthorRoot :one
SELECT org_id::text AS org_id FROM organizations
 WHERE org_id=sqlc.arg(org_id)::text::uuid AND has_snapshot AND state='ACTIVE' FOR UPDATE;

-- name: FuelingAuthorStatus :one
SELECT f.asset_id::text AS asset_id,COALESCE(f.unit_id::text,'')::text AS unit_id,
 COALESCE(f.cost_centre_id::text,'')::text AS cost_centre_id,m.employee_id::text AS employee_id,
 EXISTS (SELECT 1 FROM org_finance_periods p WHERE p.org_id=e.org_id
   AND p.period_month=date_trunc('month',e.reporting_day)::date AND p.state='LOCKED') AS period_locked
FROM org_fuelings f
JOIN org_expenses e ON (e.org_id,e.fueling_id)=(f.org_id,f.id)
JOIN org_sync_operations o ON (o.org_id,o.operation_id)=(f.org_id,f.operation_id)
JOIN org_memberships m ON (m.org_id,m.id,m.account_id)=(f.org_id,f.author_membership_id,o.owner_account_id)
JOIN org_employee_identities a ON (a.org_id,a.id)=(m.org_id,m.employee_id) AND a.state='ACTIVE' AND a.merged_into IS NULL
WHERE (f.org_id,f.id,m.id,m.account_id)=(sqlc.arg(org_id)::text::uuid,sqlc.arg(fueling_id)::text::uuid,
 sqlc.arg(membership_id)::text::uuid,sqlc.arg(account_id)::text::uuid)
 AND m.state='ACTIVE' AND m.employee_id=org_sync_review_employee_canonical(f.org_id,f.author_employee_id);

-- name: AuthorReceiptLinked :one
SELECT EXISTS (
 SELECT 1 FROM org_documents d JOIN org_document_links l ON (l.org_id,l.document_id)=(d.org_id,d.id)
 WHERE (d.org_id,d.id,d.created_by,l.target_kind,l.target_id)=(sqlc.arg(org_id)::text::uuid,
   sqlc.arg(document_id)::text::uuid,sqlc.arg(member)::text::uuid,'FUELING',sqlc.arg(fueling_id)::text::uuid)
   AND d.storage_state='STORED'
);

-- name: AppendFuelingChange :exec
INSERT INTO org_fueling_review_entries(org_id,fueling_id,sequence,kind,revision,state,reason,actor_membership_id,
 operation_id,corrected_quantity,corrected_paid_centavos,corrected_fill,receipt_document_id)
VALUES(sqlc.arg(org_id)::text::uuid,sqlc.arg(fueling_id)::text::uuid,sqlc.arg(seq)::bigint,
 sqlc.arg(kind)::text,sqlc.arg(revision)::bigint,sqlc.arg(state)::text,sqlc.arg(reason)::text,
 sqlc.arg(member)::text::uuid,sqlc.arg(operation_id)::text::uuid,
 CASE WHEN sqlc.arg(kind)::text='RESUBMIT' THEN sqlc.arg(quantity)::bigint END,
 CASE WHEN sqlc.arg(kind)::text='RESUBMIT' THEN sqlc.arg(paid)::bigint END,
 NULLIF(sqlc.arg(fill)::text,''),NULLIF(sqlc.arg(document_id)::text,'')::uuid);

-- name: FuelingChangeMatches :one
SELECT EXISTS (
 SELECT 1 FROM org_fueling_review_entries r
 WHERE (r.org_id,r.fueling_id,r.operation_id,r.actor_membership_id,r.kind,r.revision,r.reason)=
  (sqlc.arg(org_id)::text::uuid,sqlc.arg(fueling_id)::text::uuid,sqlc.arg(operation_id)::text::uuid,
   sqlc.arg(member)::text::uuid,sqlc.arg(kind)::text,sqlc.arg(revision)::bigint,sqlc.arg(reason)::text)
 AND (r.kind='CANCEL' OR ((r.corrected_quantity,r.corrected_paid_centavos,r.corrected_fill)=
  (sqlc.arg(quantity)::bigint,sqlc.arg(paid)::bigint,sqlc.arg(fill)::text)
  AND (sqlc.arg(document_id)::text='' OR r.receipt_document_id::text=sqlc.arg(document_id)::text)))
);

-- name: CreateFuelingChangeReview :execrows
INSERT INTO org_sync_review_items(org_id,id,operation_id,operation_type,operation_schema,payload_digest,code,author_employee_id)
SELECT o.org_id,sqlc.arg(review_id)::text::uuid,o.operation_id,o.operation_type,o.operation_schema,
 o.payload_digest,sqlc.arg(code)::text,m.employee_id
FROM org_sync_operations o JOIN org_memberships m ON (m.org_id,m.id,m.account_id)=(o.org_id,o.membership_id,o.owner_account_id)
WHERE (o.org_id,o.operation_id)=(sqlc.arg(org_id)::text::uuid,sqlc.arg(operation_id)::text::uuid)
 AND o.operation_type IN ('fueling.correct','fueling.cancel') AND o.operation_schema=1 AND m.state='ACTIVE';

-- name: StoreFuelingChangeHold :exec
INSERT INTO org_fueling_change_holds(org_id,review_item_id,operation_id,fueling_id,expected_revision,observed_sequence,canonical_operation)
VALUES(sqlc.arg(org_id)::text::uuid,sqlc.arg(review_id)::text::uuid,sqlc.arg(operation_id)::text::uuid,
 sqlc.arg(fueling_id)::text::uuid,sqlc.arg(revision)::bigint,sqlc.arg(seq)::bigint,sqlc.arg(canonical_operation)::bytea);

-- name: ReadFuelingChangeHold :one
SELECT h.review_item_id::text AS review_id,i.code,h.canonical_operation,COALESCE(a.canonical_ack,''::bytea)::bytea AS canonical_ack
FROM org_fueling_change_holds h JOIN org_sync_operations o USING(org_id,operation_id)
JOIN org_sync_review_items i ON (i.org_id,i.id,i.operation_id)=(h.org_id,h.review_item_id,h.operation_id)
LEFT JOIN org_sync_acknowledgements a ON (a.org_id,a.operation_id)=(h.org_id,h.operation_id)
WHERE (h.org_id,h.operation_id,o.membership_id,o.owner_account_id,o.enrollment_id,o.api_origin)
  =(sqlc.arg(org_id)::text::uuid,sqlc.arg(operation_id)::text::uuid,sqlc.arg(membership_id)::text::uuid,
    sqlc.arg(account_id)::text::uuid,sqlc.arg(enrollment_id)::text::uuid,sqlc.arg(origin)::text);
