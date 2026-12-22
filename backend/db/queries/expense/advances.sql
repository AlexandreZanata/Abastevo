-- name: ListAdvances :many
-- Newest first. The employee is the current one after merges, and
-- employee_open_centavos adds everything that employee has open.
WITH held AS (
 SELECT v.*,org_sync_review_employee_canonical(v.org_id,v.employee_id) AS person FROM org_advances v WHERE v.org_id=sqlc.arg(org_id)::text::uuid
),added AS (
 SELECT h.*,sum(h.open_centavos) OVER(PARTITION BY h.person) AS person_open FROM held h
)
SELECT a.advance_id::text AS advance_id,COALESCE(a.person::text,'')::text AS employee_id,COALESCE(p.display_name,'')::text AS employee_name,
 a.given_on::text AS given_on,a.given_centavos::bigint AS given_centavos,a.settled_centavos::bigint AS settled_centavos,
 a.returned_centavos::bigint AS returned_centavos,a.open_centavos::bigint AS open_centavos,a.person_open::text AS employee_open_centavos,
 a.entries::bigint AS revision
FROM added a LEFT JOIN org_employee_profiles p ON (p.org_id,p.employee_id)=(a.org_id,a.person)
WHERE (sqlc.arg(history)::boolean OR a.open_centavos>0)
 AND (NOT sqlc.arg(mine)::boolean OR a.person=(SELECT org_sync_review_employee_canonical(m.org_id,m.employee_id) FROM org_memberships m
  WHERE (m.org_id,m.id)=(sqlc.arg(org_id)::text::uuid,sqlc.arg(member)::text::uuid)))
 AND (sqlc.arg(after_id)::text='' OR (a.given_on,a.advance_id)<(SELECT g.happened_on,g.id FROM org_advance_entries g
  WHERE (g.org_id,g.id)=(sqlc.arg(org_id)::text::uuid,NULLIF(sqlc.arg(after_id)::text,'')::uuid)))
ORDER BY a.given_on DESC,a.advance_id DESC LIMIT sqlc.arg(row_limit)::int;

-- name: OpenAdvances :one
SELECT count(*)::bigint AS records,COALESCE(sum(v.open_centavos),0)::text AS centavos
FROM org_advances v
WHERE v.org_id=sqlc.arg(org_id)::text::uuid AND v.open_centavos>0
 AND (NOT sqlc.arg(mine)::boolean OR org_sync_review_employee_canonical(v.org_id,v.employee_id)=(SELECT org_sync_review_employee_canonical(m.org_id,m.employee_id)
  FROM org_memberships m WHERE (m.org_id,m.id)=(sqlc.arg(org_id)::text::uuid,sqlc.arg(member)::text::uuid)));

-- name: ReadAdvance :one
SELECT v.advance_id::text AS advance_id,COALESCE(c.id::text,'')::text AS employee_id,COALESCE(p.display_name,'')::text AS employee_name,
 v.given_on::text AS given_on,v.given_centavos::bigint AS given_centavos,v.settled_centavos::bigint AS settled_centavos,
 v.returned_centavos::bigint AS returned_centavos,v.open_centavos::bigint AS open_centavos,
 (SELECT COALESCE(sum(w.open_centavos),0) FROM org_advances w
  WHERE w.org_id=v.org_id AND org_sync_review_employee_canonical(w.org_id,w.employee_id)=c.id)::text AS employee_open_centavos,
 v.entries::bigint AS revision
FROM org_advances v
CROSS JOIN LATERAL (SELECT org_sync_review_employee_canonical(v.org_id,v.employee_id) AS id) c
LEFT JOIN org_employee_profiles p ON (p.org_id,p.employee_id)=(v.org_id,c.id)
WHERE (v.org_id,v.advance_id)=(sqlc.arg(org_id)::text::uuid,sqlc.arg(advance_id)::text::uuid);

-- name: AdvanceEntries :many
-- The history of some advances with the cost that each settlement paid. A
-- settlement has no means: no money changed hands on that day.
SELECT m.advance_id::text AS advance_id,m.id::text AS id,m.kind,m.part,m.amount_centavos,m.happened_on::text AS happened_on,
 CASE m.part WHEN 'SETTLEMENT' THEN '' ELSE m.method END::text AS method,m.note,COALESCE(m.reversed_id::text,'')::text AS reversed_id,
 COALESCE(m.expense_id::text,'')::text AS expense_id,COALESCE(r.category,e.category,'')::text AS category,
 COALESCE(e.reporting_day::text,'')::text AS reporting_day,m.recorded_at::timestamptz AS recorded_at
FROM org_advance_movements m
LEFT JOIN org_expenses e ON (e.org_id,e.id)=(m.org_id,m.expense_id)
LEFT JOIN org_reimbursements r ON (r.org_id,r.expense_id)=(m.org_id,m.expense_id)
WHERE m.org_id=sqlc.arg(org_id)::text::uuid AND m.advance_id=ANY(sqlc.arg(advances)::text[]::uuid[])
ORDER BY m.advance_id,m.recorded_at,m.id;

-- name: AdvanceCosts :many
-- What the company still owes to the employee of an advance, oldest first.
SELECT r.expense_id::text AS expense_id,r.category,r.reporting_day::text AS reporting_day,(r.due_centavos-r.paid_centavos)::bigint AS remaining_centavos,
 (r.entries+1)::bigint AS revision
FROM org_reimbursements r
WHERE r.org_id=sqlc.arg(org_id)::text::uuid AND r.due_centavos>r.paid_centavos
 AND org_sync_review_employee_canonical(r.org_id,r.employee_id)=sqlc.arg(employee_id)::text::uuid
ORDER BY r.reporting_day,r.expense_id LIMIT sqlc.arg(row_limit)::int;

-- name: AdvanceEmployee :one
-- The person of an advance as they are now: whether they can receive one, who
-- reads the notice and whether it is the actor.
SELECT i.id::text AS employee_id,(i.state='ACTIVE')::boolean AS active,timezone(o.time_zone,clock_timestamp())::date::text AS today,
 COALESCE((SELECT m.id::text FROM org_memberships m WHERE (m.org_id,m.employee_id)=(i.org_id,i.id) AND m.state='ACTIVE' AND m.account_id IS NOT NULL
  ORDER BY m.id LIMIT 1),'')::text AS employee_member,
 EXISTS(SELECT 1 FROM org_memberships m WHERE m.org_id=i.org_id AND org_sync_review_employee_canonical(m.org_id,m.employee_id)=i.id
  AND m.account_id=sqlc.arg(account_id)::text::uuid)::boolean AS own
FROM (SELECT org_sync_review_employee_canonical(sqlc.arg(org_id)::text::uuid,sqlc.arg(employee_id)::text::uuid) AS id) c
JOIN org_employee_identities i ON (i.org_id,i.id)=(sqlc.arg(org_id)::text::uuid,c.id) JOIN organizations o ON o.org_id=i.org_id;

-- name: InsertAdvanceEntry :exec
INSERT INTO org_advance_entries(org_id,id,advance_id,kind,employee_id,payment_id,reversed_id,amount_centavos,happened_on,method,note,actor_membership_id)
VALUES(sqlc.arg(org_id)::text::uuid,sqlc.arg(id)::text::uuid,sqlc.arg(advance_id)::text::uuid,sqlc.arg(kind)::text,NULLIF(sqlc.arg(employee_id)::text,'')::uuid,
 NULLIF(sqlc.arg(payment_id)::text,'')::uuid,NULLIF(sqlc.arg(reversed_id)::text,'')::uuid,sqlc.arg(amount_centavos)::bigint,sqlc.arg(happened_on)::text::date,
 sqlc.arg(method)::text,sqlc.arg(note)::text,sqlc.arg(member)::text::uuid);

-- name: AdvanceEntryRevision :one
-- The revision that one entry produced, the same on every replay.
SELECT count(*)::bigint AS revision FROM org_advance_movements m
JOIN org_advance_movements x ON (x.org_id,x.advance_id)=(m.org_id,m.advance_id)
WHERE (x.org_id,x.advance_id,x.id)=(sqlc.arg(org_id)::text::uuid,sqlc.arg(advance_id)::text::uuid,sqlc.arg(id)::text::uuid)
 AND (m.recorded_at,m.id)<=(x.recorded_at,x.id);
