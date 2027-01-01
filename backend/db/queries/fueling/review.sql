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
       r.reading_needs_check,f.payer,f.payment_method,f.tank_number,f.tank_reason,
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
-- Only the fuelings within the reviewer's reach are listed (B-BR-EMP-700).
-- A trip lists only its linked fuelings (B-BR-EMP-707). An approved fueling
-- with an open proposal waits for a decision too (B-BR-EMP-765).
-- The optional summary shares the row scope and snapshot. Ordinary queues
-- can still use the keyset index without building the trip aggregation.
WITH visible AS NOT MATERIALIZED (
SELECT f.id AS fueling_id,f.asset_id::text AS asset_id,f.product,f.unit,COALESCE(r.corrected_quantity,f.quantity)::bigint AS quantity,
       COALESCE(r.corrected_paid_centavos,f.paid_centavos)::bigint AS paid_centavos,
       COALESCE(e.reporting_day::text,'')::text AS reporting_day,r.sequence,r.state,p.waits::boolean AS amendment_pending
FROM org_fuelings f
JOIN LATERAL (
    SELECT h.sequence,h.state,h.corrected_quantity,h.corrected_paid_centavos FROM org_fueling_review_entries h
    WHERE (h.org_id,h.fueling_id)=(f.org_id,f.id)
    ORDER BY h.sequence DESC LIMIT 1
) r ON true
CROSS JOIN LATERAL (
    SELECT EXISTS(SELECT 1 FROM org_fueling_amendments a WHERE (a.org_id,a.fueling_id,a.sequence)=(f.org_id,f.id,r.sequence)
      AND NOT EXISTS(SELECT 1 FROM org_fueling_amendment_ends n WHERE (n.org_id,n.amendment_id)=(a.org_id,a.id))) AS waits
) p
LEFT JOIN org_expenses e ON (e.org_id,e.fueling_id)=(f.org_id,f.id)
WHERE f.org_id=sqlc.arg('org_id')::text::uuid
  AND (sqlc.arg('after_id')::text='' OR f.id>NULLIF(sqlc.arg('after_id')::text,'')::uuid)
  AND (sqlc.arg('history')::boolean OR r.state IN ('SUBMITTED','IN_REVIEW') OR p.waits)
  AND (sqlc.arg('trip_id')::text='' OR f.operation_id=ANY(ARRAY(SELECT l.operation_id FROM org_trip_cost_links l
       WHERE l.org_id=sqlc.arg('org_id')::text::uuid AND l.trip_id=NULLIF(sqlc.arg('trip_id')::text,'')::uuid)))
  AND (sqlc.arg(reach_all)::boolean OR f.unit_id=ANY(sqlc.arg(reach_units)::text[]::uuid[]) OR f.cost_centre_id=ANY(sqlc.arg(reach_cost_centres)::text[]::uuid[])
  OR f.asset_id=ANY(sqlc.arg(reach_assets)::text[]::uuid[]) OR EXISTS(SELECT 1 FROM org_team_links l WHERE l.org_id=f.org_id AND l.team_id=ANY(sqlc.arg(reach_teams)::text[]::uuid[]) AND l.employee_id IN(f.author_employee_id,f.responsible_employee_id)
   AND l.started_at<=f.received_at AND(l.ended_at IS NULL OR l.ended_at>f.received_at)))
), purchases AS (
 SELECT product,unit,sum(quantity)::text AS quantity,sum(paid_centavos)::text AS paid_centavos,count(*) AS count
 FROM visible
 WHERE sqlc.arg('trip_id')::text<>'' AND sqlc.arg('history')::boolean
   AND sqlc.arg('after_id')::text='' AND state='APPROVED'
 GROUP BY product,unit
)
SELECT v.fueling_id::text AS fueling_id,v.asset_id,v.product,v.unit,v.quantity,v.paid_centavos,
       v.reporting_day,v.sequence,v.state,v.amendment_pending,
       CASE WHEN sqlc.arg('trip_id')::text<>'' AND sqlc.arg('history')::boolean AND sqlc.arg('after_id')::text=''
            THEN COALESCE((SELECT jsonb_agg(p ORDER BY p.product,p.unit) FROM purchases p),'[]'::jsonb)
            ELSE '[]'::jsonb END::jsonb AS trip_purchases
FROM visible v
ORDER BY v.fueling_id LIMIT sqlc.arg('row_limit')::int;

-- name: ReadFuelingDecision :one
SELECT sequence,state FROM org_fueling_review_entries
WHERE (org_id,fueling_id,operation_id)=(sqlc.arg('org_id')::text::uuid,sqlc.arg('fueling_id')::text::uuid,sqlc.arg('operation_id')::text::uuid);

-- name: ListFuelingReviewWarnings :many
SELECT unnest(org_fueling_warning_codes(sqlc.arg(org_id)::text::uuid,sqlc.arg(fueling_id)::text::uuid,
  sqlc.arg(revision)::bigint))::text AS code ORDER BY code;

-- name: FuelingReviewDuplicatePending :one
SELECT org_fueling_duplicate_pending(sqlc.arg('org_id')::text::uuid,sqlc.arg('fueling_id')::text::uuid)::boolean AS pending;

-- name: FuelingReviewDuplicates :many
-- The caller bounds the page and learns whether more pairs exist.
SELECT p.other_id::text AS other_id,p.revision::bigint AS revision,p.other_revision::bigint AS other_revision,p.other_state::text AS state,
       p.other_quantity::bigint AS quantity,p.other_paid::bigint AS paid_centavos,COALESCE(p.decided_reason,'')::text AS reason,f.occurred_at
FROM org_fueling_duplicates(sqlc.arg('org_id')::text::uuid,sqlc.arg('fueling_id')::text::uuid) p
JOIN org_fuelings f ON (f.org_id,f.id)=(sqlc.arg('org_id')::text::uuid,p.other_id)
ORDER BY (p.decided_reason IS NOT NULL),f.occurred_at,p.other_id LIMIT sqlc.arg('row_limit')::int;

-- name: InsertFuelingDuplicateDecision :execrows
INSERT INTO org_fueling_duplicate_decisions(
    org_id,fueling_id,other_id,revision,other_revision,opened_id,opened_sequence,operation_id,actor_membership_id,reason
) SELECT sqlc.arg('org_id')::text::uuid,LEAST(v.opened,v.other),GREATEST(v.opened,v.other),
    CASE WHEN v.opened<v.other THEN p.revision ELSE p.other_revision END,
    CASE WHEN v.opened<v.other THEN p.other_revision ELSE p.revision END,
    v.opened,sqlc.arg('opened_sequence')::bigint,sqlc.arg('operation_id')::text::uuid,sqlc.arg('member')::text::uuid,sqlc.arg('reason')::text
FROM (SELECT sqlc.arg('fueling_id')::text::uuid AS opened,sqlc.arg('other_id')::text::uuid AS other) v
JOIN org_fueling_duplicates(sqlc.arg('org_id')::text::uuid,v.opened) p ON p.other_id=v.other
WHERE p.decided_reason IS NULL AND p.other_revision=sqlc.arg('other_revision')::bigint;

-- name: ReadFuelingDuplicateDecision :one
SELECT d.opened_sequence AS sequence,r.state FROM org_fueling_duplicate_decisions d
JOIN org_fueling_review_entries r ON (r.org_id,r.fueling_id,r.sequence)=(d.org_id,d.opened_id,d.opened_sequence)
WHERE (d.org_id,d.opened_id,d.operation_id)=(sqlc.arg('org_id')::text::uuid,sqlc.arg('fueling_id')::text::uuid,sqlc.arg('operation_id')::text::uuid);

-- name: InsertFuelingReviewDecision :exec
INSERT INTO org_fueling_review_entries(
    org_id,fueling_id,sequence,kind,revision,state,reason,actor_membership_id,operation_id,warning_notes,fuel_entered_tank
) VALUES(
    sqlc.arg('org_id')::text::uuid,sqlc.arg('fueling_id')::text::uuid,sqlc.arg('review_sequence')::bigint,sqlc.arg('kind')::text,sqlc.arg('revision')::bigint,
    sqlc.arg('state')::text,sqlc.arg('reason')::text,sqlc.arg('member')::text::uuid,sqlc.arg('operation_id')::text::uuid,
    sqlc.arg('warning_notes')::jsonb,sqlc.narg('fuel_entered_tank')::boolean
);

-- name: FuelingReceiptMatches :many
-- The caller bounds the page and learns whether more costs exist.
SELECT m.kind::text AS kind,m.cost_id::text AS cost_id,COALESCE(m.reporting_day::text,'')::text AS reporting_day,m.state::text AS state,
 m.paid_centavos::bigint AS paid_centavos,m.same_document::boolean AS same_document
FROM org_receipt_matches(sqlc.arg(org_id)::text::uuid,'FUELING',sqlc.arg(fueling_id)::text::uuid) m
ORDER BY m.reporting_day DESC NULLS FIRST,m.kind,m.cost_id LIMIT sqlc.arg(row_limit)::int;
