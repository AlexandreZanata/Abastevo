-- name: ListReimbursements :many
-- Every row is an approved expense that an employee paid, or one that lost its
-- approval after a payment. The employee is the current one after merges.
SELECT r.expense_id::text AS expense_id,r.origin_kind,r.category,r.asset_id::text AS asset_id,r.reporting_day::text AS reporting_day,
 COALESCE(c.id::text,'')::text AS employee_id,COALESCE(p.display_name,'')::text AS employee_name,
 r.due_centavos::bigint AS due_centavos,r.paid_centavos::bigint AS paid_centavos,(r.entries+1)::bigint AS revision
FROM org_reimbursements r
CROSS JOIN LATERAL (SELECT org_sync_review_employee_canonical(r.org_id,r.employee_id) AS id) c
LEFT JOIN org_employee_profiles p ON (p.org_id,p.employee_id)=(r.org_id,c.id)
WHERE r.org_id=sqlc.arg(org_id)::text::uuid AND (r.due_centavos>0 OR r.entries>0)
 AND (sqlc.arg(history)::boolean OR r.due_centavos<>r.paid_centavos)
 AND (sqlc.arg(after_id)::text='' OR r.expense_id>NULLIF(sqlc.arg(after_id)::text,'')::uuid)
 AND (NOT sqlc.arg(mine)::boolean OR c.id=(SELECT m.employee_id FROM org_memberships m
  WHERE (m.org_id,m.id)=(r.org_id,sqlc.arg(member)::text::uuid)))
ORDER BY r.expense_id LIMIT sqlc.arg(row_limit)::int;

-- name: OpenReimbursements :one
SELECT count(*)::bigint AS records,COALESCE(sum(r.due_centavos-r.paid_centavos),0)::text AS centavos
FROM org_reimbursements r
WHERE r.org_id=sqlc.arg(org_id)::text::uuid AND r.due_centavos>r.paid_centavos
 AND (NOT sqlc.arg(mine)::boolean OR org_sync_review_employee_canonical(r.org_id,r.employee_id)=(SELECT m.employee_id FROM org_memberships m
  WHERE (m.org_id,m.id)=(r.org_id,sqlc.arg(member)::text::uuid)));

-- name: ReadReimbursement :one
SELECT r.expense_id::text AS expense_id,r.origin_kind,r.category,r.asset_id::text AS asset_id,r.reporting_day::text AS reporting_day,
 COALESCE(c.id::text,'')::text AS employee_id,COALESCE(p.display_name,'')::text AS employee_name,
 r.due_centavos::bigint AS due_centavos,r.paid_centavos::bigint AS paid_centavos,(r.entries+1)::bigint AS revision,
 timezone(o.time_zone,clock_timestamp())::date::text AS today,
 COALESCE((SELECT m.id::text FROM org_memberships m WHERE (m.org_id,m.employee_id)=(r.org_id,c.id) AND m.state='ACTIVE' AND m.account_id IS NOT NULL
  ORDER BY m.id LIMIT 1),'')::text AS employee_member,
 EXISTS(SELECT 1 FROM org_memberships m WHERE m.org_id=r.org_id AND m.employee_id=c.id
  AND m.account_id=sqlc.arg(account_id)::text::uuid)::boolean AS own
FROM org_reimbursements r JOIN organizations o ON o.org_id=r.org_id
CROSS JOIN LATERAL (SELECT org_sync_review_employee_canonical(r.org_id,r.employee_id) AS id) c
LEFT JOIN org_employee_profiles p ON (p.org_id,p.employee_id)=(r.org_id,c.id)
WHERE (r.org_id,r.expense_id)=(sqlc.arg(org_id)::text::uuid,sqlc.arg(expense_id)::text::uuid)
 AND (r.due_centavos>0 OR r.entries>0);

-- name: ReimbursementEntries :many
-- advance_id names the advance that a payment, or the payment it reverses, settled.
SELECT r.sequence,r.id::text AS id,r.kind,r.amount_centavos,r.paid_on::text AS paid_on,r.method,r.note,COALESCE(r.reversed_id::text,'')::text AS reversed_id,
 COALESCE(a.advance_id::text,'')::text AS advance_id,r.recorded_at
FROM org_reimbursement_entries r LEFT JOIN org_advance_entries a ON (a.org_id,a.id)=(r.org_id,COALESCE(r.reversed_id,r.id)) AND a.payment_id IS NOT NULL
WHERE (r.org_id,r.expense_id)=(sqlc.arg(org_id)::text::uuid,sqlc.arg(expense_id)::text::uuid) ORDER BY r.sequence;

-- name: InsertReimbursementEntry :exec
INSERT INTO org_reimbursement_entries(org_id,expense_id,sequence,id,kind,amount_centavos,paid_on,method,note,reversed_id,actor_membership_id)
VALUES(sqlc.arg(org_id)::text::uuid,sqlc.arg(expense_id)::text::uuid,sqlc.arg(entry_sequence)::bigint,sqlc.arg(id)::text::uuid,sqlc.arg(kind)::text,
 sqlc.arg(amount_centavos)::bigint,sqlc.arg(paid_on)::text::date,sqlc.arg(method)::text,sqlc.arg(note)::text,
 NULLIF(sqlc.arg(reversed_id)::text,'')::uuid,sqlc.arg(member)::text::uuid);

-- name: ReimbursementEntryRevision :one
SELECT (sequence+1)::bigint AS revision FROM org_reimbursement_entries
WHERE (org_id,expense_id,id)=(sqlc.arg(org_id)::text::uuid,sqlc.arg(expense_id)::text::uuid,sqlc.arg(id)::text::uuid);
