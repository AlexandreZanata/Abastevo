-- name: FuelingAmendments :many
-- Every proposal of one fueling, the last one first. An approved one is ended
-- by the AMEND entry after the version it corrects (B-BR-EMP-761).
SELECT a.id::text AS id,a.sequence,a.quantity,a.paid_centavos,a.fill,a.reason,a.recorded_at,
       (org_sync_review_employee_canonical(a.org_id,a.employee_id)=(SELECT org_sync_review_employee_canonical(m.org_id,m.employee_id) FROM org_memberships m
         WHERE (m.org_id,m.id)=(a.org_id,sqlc.arg(member)::text::uuid)))::boolean AS mine,
       COALESCE(e.outcome,CASE WHEN r.sequence IS NOT NULL THEN 'APPROVED' ELSE 'PENDING' END)::text AS state,
       COALESCE(e.reason,r.reason,'')::text AS decision_reason,COALESCE(e.recorded_at,r.recorded_at) AS decided_at
FROM org_fueling_amendments a
LEFT JOIN org_fueling_amendment_ends e ON (e.org_id,e.amendment_id)=(a.org_id,a.id)
LEFT JOIN org_fueling_review_entries r ON e.amendment_id IS NULL AND (r.org_id,r.fueling_id,r.sequence,r.kind)=(a.org_id,a.fueling_id,a.sequence+1,'AMEND')
WHERE (a.org_id,a.fueling_id)=(sqlc.arg(org_id)::text::uuid,sqlc.arg(fueling_id)::text::uuid)
ORDER BY a.recorded_at DESC,a.id;

-- name: FuelingAmountLocked :one
SELECT org_fueling_amount_locked(sqlc.arg(org_id)::text::uuid,sqlc.arg(fueling_id)::text::uuid)::boolean AS locked;

-- name: FuelingAmendmentWarnings :many
SELECT unnest(org_fueling_amendment_warnings(sqlc.arg(org_id)::text::uuid,sqlc.arg(amendment_id)::text::uuid))::text AS code;

-- name: FuelingAmendmentSimilar :many
SELECT s.other_id::text AS other_id,s.other_revision::bigint AS other_revision,s.other_state::text AS state,s.other_quantity::bigint AS quantity,
       s.other_paid::bigint AS paid_centavos,f.occurred_at
FROM org_fueling_amendments a CROSS JOIN LATERAL org_fueling_similar(a.org_id,a.fueling_id,a.quantity,a.paid_centavos) s
JOIN org_fuelings f ON (f.org_id,f.id)=(a.org_id,s.other_id)
WHERE (a.org_id,a.id)=(sqlc.arg(org_id)::text::uuid,sqlc.arg(amendment_id)::text::uuid)
ORDER BY f.occurred_at,s.other_id LIMIT sqlc.arg(row_limit)::int;

-- name: FuelingAmendmentPeople :many
-- Who does not decide the proposal, alone or by a delegation (B-BR-EMP-762).
SELECT p.person::text AS person FROM org_fueling_amendments a CROSS JOIN LATERAL org_fueling_amendment_people(a.org_id,a.id) p(person)
WHERE (a.org_id,a.id,a.fueling_id)=(sqlc.arg(org_id)::text::uuid,sqlc.arg(amendment_id)::text::uuid,sqlc.arg(fueling_id)::text::uuid);

-- name: InsertFuelingAmendment :exec
INSERT INTO org_fueling_amendments(org_id,id,fueling_id,sequence,quantity,paid_centavos,fill,reason,actor_membership_id)
VALUES(sqlc.arg(org_id)::text::uuid,sqlc.arg(id)::text::uuid,sqlc.arg(fueling_id)::text::uuid,sqlc.arg(review_sequence)::bigint,sqlc.arg(quantity)::bigint,
 sqlc.arg(paid_centavos)::bigint,sqlc.arg(fill)::text,sqlc.arg(reason)::text,sqlc.arg(member)::text::uuid);

-- name: EndFuelingAmendment :exec
INSERT INTO org_fueling_amendment_ends(org_id,amendment_id,outcome,reason,actor_membership_id,operation_id)
VALUES(sqlc.arg(org_id)::text::uuid,sqlc.arg(amendment_id)::text::uuid,sqlc.arg(outcome)::text,sqlc.arg(reason)::text,sqlc.arg(member)::text::uuid,sqlc.arg(operation_id)::text::uuid);
