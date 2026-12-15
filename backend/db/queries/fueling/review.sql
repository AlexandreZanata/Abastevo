-- name: FuelingReviewPeople :one
SELECT o.owner_account_id::text AS author_account,
       f.author_membership_id::text AS author_membership,
       COALESCE(org_sync_review_employee_canonical(f.org_id,f.author_employee_id)::text,'')::text AS author_employee,
       COALESCE(org_sync_review_employee_canonical(f.org_id,f.responsible_employee_id)::text,'')::text AS responsible_employee,
       reviewer.employee_id::text AS reviewer_employee
FROM org_fuelings f JOIN org_sync_operations o ON (o.org_id,o.operation_id)=(f.org_id,f.operation_id)
JOIN org_memberships reviewer ON reviewer.org_id=f.org_id
  AND reviewer.id=sqlc.arg('membership_id')::text::uuid
  AND reviewer.account_id=sqlc.arg('account_id')::text::uuid AND reviewer.state='ACTIVE'
JOIN org_employee_identities person ON (person.org_id,person.id)=(reviewer.org_id,reviewer.employee_id)
  AND person.state='ACTIVE' AND person.merged_into IS NULL
WHERE (f.org_id,f.id)=(sqlc.arg('org_id')::text::uuid,sqlc.arg('fueling_id')::text::uuid);

-- name: ListFuelingReviewEntries :many
SELECT r.sequence,r.kind,r.revision,r.state,r.reason,r.recorded_at,r.warning_notes,r.fuel_entered_tank,
       f.asset_id::text AS asset_id,f.product,f.unit,COALESCE(r.corrected_quantity,f.quantity)::bigint AS quantity,
       COALESCE(r.corrected_paid_centavos,f.paid_centavos)::bigint AS paid_centavos,
       COALESCE(r.corrected_fill,f.fill)::text AS fill,COALESCE(r.receipt_document_id::text,'')::text AS receipt_document_id,
       r.reading_needs_check,f.payer,f.payment_method,
       COALESCE(e.reporting_day::text,'')::text AS reporting_day
FROM org_fueling_review_entries r
JOIN org_fuelings f ON (f.org_id,f.id)=(r.org_id,r.fueling_id)
LEFT JOIN org_expenses e ON (e.org_id,e.fueling_id)=(f.org_id,f.id)
WHERE (r.org_id,r.fueling_id)=(sqlc.arg('org_id')::text::uuid,sqlc.arg('fueling_id')::text::uuid)
ORDER BY r.sequence;

-- name: FuelingReviewAttachments :many
-- Link metadata only. Document bytes require the separate audited content route.
SELECT l.document_id::text AS document_id,d.storage_state
FROM org_document_links l JOIN org_documents d ON (d.org_id,d.id)=(l.org_id,l.document_id)
WHERE (l.org_id,l.target_kind,l.target_id)=(sqlc.arg('org_id')::text::uuid,'FUELING',sqlc.arg('fueling_id')::text::uuid)
ORDER BY l.document_id;

-- name: FuelingReviewQueue :many
-- The signed fact stays SUBMITTED forever. Only its latest review entry
-- reflects the decision. The primary key keeps the page stable as it changes.
SELECT f.id::text AS fueling_id,f.asset_id::text AS asset_id,f.product,f.unit,COALESCE(r.corrected_quantity,f.quantity)::bigint AS quantity,
       COALESCE(r.corrected_paid_centavos,f.paid_centavos)::bigint AS paid_centavos,
       COALESCE(e.reporting_day::text,'')::text AS reporting_day,r.sequence,r.state
FROM org_fuelings f
JOIN LATERAL (
    SELECT h.sequence,h.state,h.corrected_quantity,h.corrected_paid_centavos FROM org_fueling_review_entries h
    WHERE (h.org_id,h.fueling_id)=(f.org_id,f.id)
    ORDER BY h.sequence DESC LIMIT 1
) r ON true
LEFT JOIN org_expenses e ON (e.org_id,e.fueling_id)=(f.org_id,f.id)
WHERE f.org_id=sqlc.arg('org_id')::text::uuid
  AND (sqlc.arg('after_id')::text='' OR f.id>NULLIF(sqlc.arg('after_id')::text,'')::uuid)
  AND (sqlc.arg('history')::boolean OR r.state IN ('SUBMITTED','IN_REVIEW'))
ORDER BY f.id LIMIT sqlc.arg('row_limit')::int;

-- name: ReadFuelingDecision :one
SELECT sequence,state FROM org_fueling_review_entries
WHERE (org_id,fueling_id,operation_id)=(sqlc.arg('org_id')::text::uuid,sqlc.arg('fueling_id')::text::uuid,sqlc.arg('operation_id')::text::uuid);

-- name: ListFuelingReviewWarnings :many
SELECT unnest(org_fueling_warning_codes(sqlc.arg(org_id)::text::uuid,sqlc.arg(fueling_id)::text::uuid,
  sqlc.arg(revision)::bigint))::text AS code ORDER BY code;

-- name: FuelingReviewDuplicatePending :one
SELECT org_fueling_duplicate_pending(sqlc.arg('org_id')::text::uuid,sqlc.arg('fueling_id')::text::uuid)::boolean AS pending;

-- name: InsertFuelingReviewDecision :exec
INSERT INTO org_fueling_review_entries(
    org_id,fueling_id,sequence,kind,revision,state,reason,actor_membership_id,operation_id,warning_notes,fuel_entered_tank
) VALUES(
    sqlc.arg('org_id')::text::uuid,sqlc.arg('fueling_id')::text::uuid,sqlc.arg('review_sequence')::bigint,sqlc.arg('kind')::text,sqlc.arg('revision')::bigint,
    sqlc.arg('state')::text,sqlc.arg('reason')::text,sqlc.arg('member')::text::uuid,sqlc.arg('operation_id')::text::uuid,
    sqlc.arg('warning_notes')::jsonb,sqlc.narg('fuel_entered_tank')::boolean
);
