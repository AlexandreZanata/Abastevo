-- name: OverrunPolicy :one
-- The rule in force. Revision 0 is a company that never set one.
SELECT COALESCE(p.revision,0)::bigint AS revision,COALESCE(p.allowed,false)::boolean AS allowed,COALESCE(p.maximum_centavos,0)::bigint AS maximum_centavos,p.changed_at
FROM organizations o LEFT JOIN org_budget_overrun_policies p ON p.org_id=o.org_id AND p.revision=(SELECT max(x.revision) FROM org_budget_overrun_policies x WHERE x.org_id=o.org_id)
WHERE o.org_id=sqlc.arg(org_id)::text::uuid;

-- name: SaveOverrunPolicy :exec
INSERT INTO org_budget_overrun_policies(org_id,revision,allowed,maximum_centavos,operation_id,changed_by)
VALUES(sqlc.arg(org_id)::text::uuid,sqlc.arg(revision)::bigint,sqlc.arg(allowed)::boolean,NULLIF(sqlc.arg(maximum_centavos)::bigint,0),sqlc.arg(operation_id)::text::uuid,sqlc.arg(member)::text::uuid);

-- name: OverrunPolicyByOperation :one
SELECT revision FROM org_budget_overrun_policies WHERE(org_id,operation_id)=(sqlc.arg(org_id)::text::uuid,sqlc.arg(operation_id)::text::uuid);

-- name: BudgetExceptionPeople :many
SELECT p::text AS person FROM org_budget_exception_people(sqlc.arg(org_id)::text::uuid,sqlc.arg(source_kind)::text,sqlc.arg(source_id)::text::uuid) p;

-- name: RecordBudgetException :exec
INSERT INTO org_budget_exceptions(org_id,operation_id,source_kind,source_id,sequence,policy_revision,reason,actor_membership_id,delegation_id)
VALUES(sqlc.arg(org_id)::text::uuid,sqlc.arg(operation_id)::text::uuid,sqlc.arg(source_kind)::text,sqlc.arg(source_id)::text::uuid,sqlc.arg(review_sequence)::bigint,sqlc.arg(policy_revision)::bigint,sqlc.arg(reason)::text,sqlc.arg(member)::text::uuid,NULLIF(sqlc.arg(delegation_id)::text,'')::uuid);

-- name: RecordBudgetExceptionLine :exec
INSERT INTO org_budget_exception_lines(org_id,operation_id,line_id,over_centavos)
VALUES(sqlc.arg(org_id)::text::uuid,sqlc.arg(operation_id)::text::uuid,sqlc.arg(line_id)::text::uuid,sqlc.arg(over_centavos)::bigint);

-- name: BudgetLinesNamed :many
SELECT l.id::text AS line_id,l.period_start::text AS period_start,l.period_end::text AS period_end,l.dimension,
 COALESCE(l.unit_id::text,l.cost_centre_id::text,l.asset_id::text,l.employee_id::text,'')::text AS target_id,
 COALESCE(l.category,'')::text AS category,l.limit_centavos::text AS limit_centavos
FROM org_budget_lines l WHERE l.org_id=sqlc.arg(org_id)::text::uuid AND l.id=ANY(sqlc.arg(line_ids)::text[]::uuid[])
ORDER BY l.id;

-- name: BudgetLineExists :one
SELECT EXISTS(SELECT 1 FROM org_budget_lines WHERE(org_id,id)=(sqlc.arg(org_id)::text::uuid,sqlc.arg(line_id)::text::uuid))::boolean AS found;

-- name: BudgetLineExceptions :many
-- The approvals that passed one line, the last one first.
SELECT x.operation_id::text AS operation_id,x.source_kind,x.source_id::text AS source_id,x.sequence,x.reason,v.over_centavos::text AS over_centavos,x.recorded_at
FROM org_budget_exception_lines v JOIN org_budget_exceptions x ON(x.org_id,x.operation_id)=(v.org_id,v.operation_id)
WHERE(v.org_id,v.line_id)=(sqlc.arg(org_id)::text::uuid,sqlc.arg(line_id)::text::uuid)
 AND(sqlc.arg(after_id)::text='' OR(x.recorded_at,x.operation_id)<(SELECT a.recorded_at,a.operation_id FROM org_budget_exceptions a WHERE(a.org_id,a.operation_id)=(v.org_id,NULLIF(sqlc.arg(after_id)::text,'')::uuid)))
ORDER BY x.recorded_at DESC,x.operation_id DESC LIMIT sqlc.arg(row_limit)::integer;
