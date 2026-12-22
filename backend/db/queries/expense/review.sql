-- name: ExpenseReviewQueue :many
-- The first entry is the immutable signed DIRECT receipt. Never list
-- FUELING projections here, even in the author's history. The author reaches
-- every own cost; a reviewer only the reach (B-BR-EMP-700). A state lists that
-- latest state alone and a trip its linked costs alone (B-BR-EMP-707..708).
-- An approval stores the amount it accepted, which may be lower than the share
-- that the entry before it submitted (B-BR-EMP-751).
SELECT e.id::text AS expense_id,e.asset_id::text AS asset_id,e.reporting_day::text AS reporting_day,
 COALESCE(h.sequence,1)::bigint AS sequence,COALESCE(h.revision,e.revision)::bigint AS revision,
 COALESCE(h.state,e.review_state)::text AS state,COALESCE(h.category,e.category)::text AS category,
 COALESCE(h.payer,e.payer)::text AS payer,COALESCE(h.paid_centavos,e.paid_centavos)::text AS paid_centavos,
 COALESCE(s.company_centavos,h.company_centavos,e.company_centavos)::text AS company_centavos,
 (CASE WHEN h.company_centavos<s.company_centavos THEN h.company_centavos::text ELSE '' END)::text AS approved_centavos
FROM org_expenses e LEFT JOIN LATERAL (
 SELECT r.sequence,r.revision,r.kind,r.state,r.category,r.payer,r.paid_centavos,r.company_centavos
 FROM org_expense_review_entries r WHERE (r.org_id,r.expense_id)=(e.org_id,e.id)
 ORDER BY r.sequence DESC LIMIT 1
) h ON true LEFT JOIN org_expense_review_entries s
 ON h.kind='APPROVE' AND (s.org_id,s.expense_id,s.sequence)=(e.org_id,e.id,h.sequence-1)
WHERE e.org_id=sqlc.arg(org_id)::text::uuid AND e.origin_kind='DIRECT'
 AND (sqlc.arg(after_id)::text='' OR e.id>NULLIF(sqlc.arg(after_id)::text,'')::uuid)
 AND (NOT sqlc.arg(mine)::boolean OR e.author_membership_id=sqlc.arg(member)::text::uuid)
 AND CASE WHEN sqlc.arg(state)::text<>'' THEN COALESCE(h.state,e.review_state)=sqlc.arg(state)::text
      WHEN sqlc.arg(history)::boolean THEN true
      WHEN sqlc.arg(mine)::boolean THEN COALESCE(h.state='RETURNED',false)
      ELSE COALESCE(h.state,e.review_state) IN ('SUBMITTED','IN_REVIEW') END
 AND (sqlc.arg(trip_id)::text='' OR e.operation_id=ANY(ARRAY(SELECT l.operation_id FROM org_trip_cost_links l
      WHERE l.org_id=sqlc.arg(org_id)::text::uuid AND l.trip_id=NULLIF(sqlc.arg(trip_id)::text,'')::uuid)))
 AND (sqlc.arg(reach_all)::boolean OR e.unit_id=ANY(sqlc.arg(reach_units)::text[]::uuid[]) OR e.cost_centre_id=ANY(sqlc.arg(reach_cost_centres)::text[]::uuid[])
  OR e.asset_id=ANY(sqlc.arg(reach_assets)::text[]::uuid[]) OR EXISTS(SELECT 1 FROM org_team_links l WHERE l.org_id=e.org_id AND l.team_id=ANY(sqlc.arg(reach_teams)::text[]::uuid[]) AND l.employee_id IN(e.author_employee_id)
   AND l.started_at<=e.received_at AND(l.ended_at IS NULL OR l.ended_at>e.received_at)))
ORDER BY e.id LIMIT sqlc.arg(row_limit)::int;

-- name: ExpenseReviewSource :one
SELECT e.asset_id::text AS asset_id,e.reporting_day::text AS reporting_day,
 e.category,e.payer,e.paid_centavos::text AS paid_centavos,e.company_centavos::text AS company_centavos,
 e.received_at,e.author_membership_id::text AS author_membership,
 COALESCE(org_sync_review_employee_canonical(e.org_id,e.author_employee_id)::text,'')::text AS author_employee,
 o.owner_account_id::text AS author_account,m.employee_id::text AS actor_employee
FROM org_expenses e JOIN org_sync_operations o ON (o.org_id,o.operation_id)=(e.org_id,e.operation_id)
JOIN org_memberships m ON m.org_id=e.org_id AND m.id=sqlc.arg(member)::text::uuid
 AND m.account_id=sqlc.arg(account_id)::text::uuid AND m.state='ACTIVE'
JOIN org_employee_identities p ON (p.org_id,p.id)=(m.org_id,m.employee_id)
 AND p.state='ACTIVE' AND p.merged_into IS NULL
WHERE (e.org_id,e.id)=(sqlc.arg(org_id)::text::uuid,sqlc.arg(expense_id)::text::uuid)
 AND e.origin_kind='DIRECT' AND (NOT sqlc.arg(mine)::boolean OR e.author_membership_id=m.id);

-- name: ExpenseReviewHistory :many
SELECT sequence,revision,kind,state,reason,recorded_at,category,payer,
 paid_centavos::text AS paid_centavos,company_centavos::text AS company_centavos
FROM org_expense_review_entries
WHERE (org_id,expense_id)=(sqlc.arg(org_id)::text::uuid,sqlc.arg(expense_id)::text::uuid)
ORDER BY sequence;

-- name: ExpenseReviewAttachments :many
SELECT l.document_id::text AS document_id,d.storage_state
FROM org_document_links l JOIN org_documents d ON (d.org_id,d.id)=(l.org_id,l.document_id)
WHERE (l.org_id,l.target_kind,l.target_id)=(sqlc.arg(org_id)::text::uuid,'EXPENSE',sqlc.arg(expense_id)::text::uuid)
ORDER BY l.document_id;

-- name: InsertExpenseReview :exec
INSERT INTO org_expense_review_entries(org_id,expense_id,sequence,revision,kind,state,reason,
 actor_membership_id,operation_id,category,payer,paid_centavos,company_centavos)
VALUES(sqlc.arg(org_id)::text::uuid,sqlc.arg(expense_id)::text::uuid,sqlc.arg(review_sequence)::bigint,
 sqlc.arg(revision)::bigint,sqlc.arg(kind)::text,sqlc.arg(state)::text,sqlc.arg(reason)::text,
 sqlc.arg(member)::text::uuid,sqlc.arg(operation_id)::text::uuid,sqlc.arg(category)::text,sqlc.arg(payer)::text,
 sqlc.arg(paid_centavos)::text::bigint,sqlc.arg(company_centavos)::text::bigint);

-- name: ReadExpenseDecision :one
SELECT sequence,revision,state FROM org_expense_review_entries
WHERE (org_id,expense_id,operation_id)=(sqlc.arg(org_id)::text::uuid,sqlc.arg(expense_id)::text::uuid,sqlc.arg(operation_id)::text::uuid);

-- name: ExpenseReceiptMatches :many
-- The caller bounds the page and learns whether more costs exist.
SELECT m.kind::text AS kind,m.cost_id::text AS cost_id,COALESCE(m.reporting_day::text,'')::text AS reporting_day,m.state::text AS state,
 m.paid_centavos::bigint AS paid_centavos,m.same_document::boolean AS same_document
FROM org_receipt_matches(sqlc.arg(org_id)::text::uuid,'EXPENSE',sqlc.arg(expense_id)::text::uuid) m
ORDER BY m.reporting_day DESC NULLS FIRST,m.kind,m.cost_id LIMIT sqlc.arg(row_limit)::int;
