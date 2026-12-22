-- name: ListPayables :many
-- What is not even goes by due day, the ones without a day last. The history
-- has every payable, newest first. supplier_open adds what each supplier has open.
WITH held AS (
 SELECT p.*,greatest(p.owed_centavos-p.paid_centavos,0) AS remaining_centavos,
  CASE WHEN sqlc.arg(history)::boolean THEN -extract(epoch FROM p.recorded_at) ELSE COALESCE(p.due_on-'2000-01-01'::date,100000) END AS place
 FROM org_payables p WHERE p.org_id=sqlc.arg(org_id)::text::uuid
),added AS (
 SELECT h.*,sum(h.remaining_centavos) OVER(PARTITION BY h.supplier_id) AS supplier_open FROM held h
)
SELECT a.payable_id::text AS payable_id,a.supplier_id::text AS supplier_id,s.name AS supplier_name,a.document_number::text AS document_number,
 COALESCE(a.due_on::text,'')::text AS due_on,(a.remaining_centavos>0 AND COALESCE(a.due_on<timezone(o.time_zone,clock_timestamp())::date,false))::boolean AS overdue,
 a.line_count::bigint AS expenses,a.owed_centavos::bigint AS owed_centavos,a.paid_centavos::bigint AS paid_centavos,a.cancelled::boolean AS cancelled,
 a.supplier_open::text AS supplier_open_centavos,a.entries::bigint AS revision
FROM added a JOIN organizations o ON o.org_id=a.org_id JOIN org_suppliers s ON (s.org_id,s.id)=(a.org_id,a.supplier_id)
WHERE (sqlc.arg(history)::boolean OR a.owed_centavos<>a.paid_centavos)
 AND (sqlc.arg(supplier_id)::text='' OR a.supplier_id=NULLIF(sqlc.arg(supplier_id)::text,'')::uuid)
 AND (sqlc.arg(after_id)::text='' OR (a.place,a.payable_id)>(SELECT b.place,b.payable_id FROM added b WHERE b.payable_id=NULLIF(sqlc.arg(after_id)::text,'')::uuid))
ORDER BY a.place,a.payable_id LIMIT sqlc.arg(row_limit)::int;

-- name: OpenPayables :one
SELECT count(*)::bigint AS records,COALESCE(sum(p.owed_centavos-p.paid_centavos),0)::text AS centavos,
 (count(*) FILTER(WHERE p.due_on<timezone(o.time_zone,clock_timestamp())::date))::bigint AS overdue_records,
 COALESCE(sum(p.owed_centavos-p.paid_centavos) FILTER(WHERE p.due_on<timezone(o.time_zone,clock_timestamp())::date),0)::text AS overdue_centavos
FROM org_payables p JOIN organizations o ON o.org_id=p.org_id
WHERE p.org_id=sqlc.arg(org_id)::text::uuid AND p.owed_centavos>p.paid_centavos
 AND (sqlc.arg(supplier_id)::text='' OR p.supplier_id=NULLIF(sqlc.arg(supplier_id)::text,'')::uuid);

-- name: ReadPayable :one
SELECT p.payable_id::text AS payable_id,p.supplier_id::text AS supplier_id,s.name AS supplier_name,p.document_number::text AS document_number,
 COALESCE(p.due_on::text,'')::text AS due_on,(p.owed_centavos>p.paid_centavos AND COALESCE(p.due_on<t.today,false))::boolean AS overdue,
 p.line_count::bigint AS expenses,p.owed_centavos::bigint AS owed_centavos,p.paid_centavos::bigint AS paid_centavos,p.cancelled::boolean AS cancelled,
 (SELECT COALESCE(sum(greatest(w.owed_centavos-w.paid_centavos,0)),0) FROM org_payables w WHERE (w.org_id,w.supplier_id)=(p.org_id,p.supplier_id))::text AS supplier_open_centavos,
 p.entries::bigint AS revision,p.first_day::text AS first_day,t.today::text AS today
FROM org_payables p JOIN organizations o ON o.org_id=p.org_id JOIN org_suppliers s ON (s.org_id,s.id)=(p.org_id,p.supplier_id)
CROSS JOIN LATERAL (SELECT timezone(o.time_zone,clock_timestamp())::date AS today) t
WHERE (p.org_id,p.payable_id)=(sqlc.arg(org_id)::text::uuid,sqlc.arg(payable_id)::text::uuid);

-- name: PayableLines :many
-- linked_supplier is the supplier of the place, only while it is another one.
SELECT k.expense_id::text AS expense_id,k.origin_kind,k.category::text AS category,k.asset_id::text AS asset_id,k.reporting_day::text AS reporting_day,
 k.cost_centavos::bigint AS cost_centavos,COALESCE(f.payment_method,'')::text AS payment_method,COALESCE(s.name,'')::text AS linked_supplier
FROM org_payable_lines l JOIN org_company_costs k ON (k.org_id,k.expense_id)=(l.org_id,l.expense_id)
JOIN org_payable_entries r ON (r.org_id,r.id)=(l.org_id,l.payable_id)
LEFT JOIN org_fuelings f ON (f.org_id,f.id)=(k.org_id,k.fueling_id)
LEFT JOIN LATERAL (SELECT n.supplier_id FROM org_fueling_place_links n WHERE (n.org_id,n.fueling_id)=(k.org_id,k.fueling_id) ORDER BY n.revision DESC LIMIT 1) n ON true
LEFT JOIN org_suppliers s ON (s.org_id,s.id)=(l.org_id,n.supplier_id) AND s.id<>r.supplier_id
WHERE (l.org_id,l.payable_id)=(sqlc.arg(org_id)::text::uuid,sqlc.arg(payable_id)::text::uuid) ORDER BY l.position;

-- name: PayableEntries :many
SELECT e.id::text AS id,e.kind,COALESCE(e.amount_centavos,0)::bigint AS amount_centavos,COALESCE(e.paid_on::text,'')::text AS paid_on,COALESCE(e.method,'')::text AS method,
 e.note,COALESCE(e.reversed_id::text,'')::text AS reversed_id,e.recorded_at
FROM org_payable_entries e
WHERE (e.org_id,e.payable_id)=(sqlc.arg(org_id)::text::uuid,sqlc.arg(payable_id)::text::uuid) ORDER BY e.sequence;

-- name: ListPayableExpenses :many
-- The company-paid costs without a payable, newest first, each with the supplier
-- in use that its fueling is linked to.
SELECT k.expense_id::text AS expense_id,k.origin_kind,k.category::text AS category,k.asset_id::text AS asset_id,k.reporting_day::text AS reporting_day,
 k.cost_centavos::bigint AS cost_centavos,COALESCE(f.payment_method,'')::text AS payment_method,COALESCE(s.id::text,'')::text AS supplier_id,COALESCE(s.name,'')::text AS supplier_name
FROM org_company_costs k
LEFT JOIN org_fuelings f ON (f.org_id,f.id)=(k.org_id,k.fueling_id)
LEFT JOIN LATERAL (SELECT n.supplier_id FROM org_fueling_place_links n WHERE (n.org_id,n.fueling_id)=(k.org_id,k.fueling_id) ORDER BY n.revision DESC LIMIT 1) n ON true
LEFT JOIN org_suppliers s ON (s.org_id,s.id)=(k.org_id,n.supplier_id) AND s.archived_at IS NULL
WHERE k.org_id=sqlc.arg(org_id)::text::uuid AND k.cost_centavos>0 AND k.payable_id IS NULL
 AND (NOT sqlc.arg(on_account)::boolean OR f.payment_method='SUPPLIER_ACCOUNT')
 AND (sqlc.arg(supplier_id)::text='' OR s.id=NULLIF(sqlc.arg(supplier_id)::text,'')::uuid)
 AND (sqlc.arg(after_id)::text='' OR (k.reporting_day,k.expense_id)<(SELECT e.reporting_day,e.id FROM org_expenses e
  WHERE (e.org_id,e.id)=(sqlc.arg(org_id)::text::uuid,NULLIF(sqlc.arg(after_id)::text,'')::uuid)))
ORDER BY k.reporting_day DESC,k.expense_id DESC LIMIT sqlc.arg(row_limit)::int;

-- name: PayableSources :one
-- What a new payable is judged by: whether the supplier can be chosen, how many
-- of the named expenses cost something now, how many are taken and their sum.
SELECT EXISTS(SELECT 1 FROM org_suppliers s WHERE (s.org_id,s.id)=(sqlc.arg(org_id)::text::uuid,sqlc.arg(supplier_id)::text::uuid) AND s.archived_at IS NULL)::boolean AS supplier,
 count(*)::bigint AS found,count(k.payable_id)::bigint AS taken,COALESCE(sum(k.cost_centavos),0)::bigint AS centavos
FROM org_company_costs k
WHERE k.org_id=sqlc.arg(org_id)::text::uuid AND k.expense_id=ANY(sqlc.arg(expenses)::text[]::uuid[]) AND k.cost_centavos>0;

-- name: InsertPayableEntry :exec
INSERT INTO org_payable_entries(org_id,payable_id,sequence,id,kind,supplier_id,document_number,due_on,line_count,amount_centavos,paid_on,method,note,reversed_id,actor_membership_id)
VALUES(sqlc.arg(org_id)::text::uuid,sqlc.arg(payable_id)::text::uuid,sqlc.arg(entry_sequence)::bigint,sqlc.arg(id)::text::uuid,sqlc.arg(kind)::text,
 NULLIF(sqlc.arg(supplier_id)::text,'')::uuid,sqlc.narg(document_number)::text,NULLIF(sqlc.arg(due_on)::text,'')::date,sqlc.narg(line_count)::smallint,
 sqlc.narg(amount_centavos)::bigint,NULLIF(sqlc.arg(paid_on)::text,'')::date,NULLIF(sqlc.arg(method)::text,''),sqlc.arg(note)::text,
 NULLIF(sqlc.arg(reversed_id)::text,'')::uuid,sqlc.arg(member)::text::uuid);

-- name: InsertPayableLines :exec
INSERT INTO org_payable_lines(org_id,payable_id,position,expense_id)
SELECT sqlc.arg(org_id)::text::uuid,sqlc.arg(payable_id)::text::uuid,x.position,x.id::uuid
FROM unnest(sqlc.arg(expenses)::text[]) WITH ORDINALITY AS x(id,position);

-- name: PayableEntryRevision :one
SELECT sequence AS revision FROM org_payable_entries
WHERE (org_id,payable_id,id)=(sqlc.arg(org_id)::text::uuid,sqlc.arg(payable_id)::text::uuid,sqlc.arg(id)::text::uuid);
