-- name: CreateBudgetLine :exec
INSERT INTO org_budget_lines(org_id,id,actor_membership_id,period_start,period_end,dimension,
 unit_id,cost_centre_id,asset_id,employee_id,category,limit_centavos)
VALUES(sqlc.arg(org_id)::text::uuid,sqlc.arg(line_id)::text::uuid,sqlc.arg(member)::text::uuid,
 sqlc.arg(period_start)::text::date,sqlc.arg(period_end)::text::date,sqlc.arg(dimension)::text,
 CASE WHEN sqlc.arg(dimension)::text='UNIT' THEN NULLIF(sqlc.arg(target_id)::text,'')::uuid END,
 CASE WHEN sqlc.arg(dimension)::text='COST_CENTRE' THEN NULLIF(sqlc.arg(target_id)::text,'')::uuid END,
 CASE WHEN sqlc.arg(dimension)::text='ASSET' THEN NULLIF(sqlc.arg(target_id)::text,'')::uuid END,
 CASE WHEN sqlc.arg(dimension)::text='EMPLOYEE' THEN NULLIF(sqlc.arg(target_id)::text,'')::uuid END,
 NULLIF(sqlc.arg(category)::text,''),sqlc.arg(limit_centavos)::bigint);

-- name: ListBudgetLines :many
SELECT l.id::text AS line_id,l.period_start::text AS period_start,l.period_end::text AS period_end,l.dimension,
 COALESCE(l.unit_id::text,l.cost_centre_id::text,l.asset_id::text,l.employee_id::text,'')::text AS target_id,
 COALESCE(l.category,'')::text AS category,l.limit_centavos::text AS limit_centavos,
 COALESCE(s.approved,0)::text AS consumed_centavos,
 COALESCE(s.pending,0)::text AS pending_centavos,
 (l.limit_centavos-COALESCE(s.approved,0))::text AS available_centavos,
 (l.limit_centavos<COALESCE(s.approved,0))::boolean AS over_committed,
 (SELECT count(*) FROM org_budget_exception_lines x WHERE (x.org_id,x.line_id)=(l.org_id,l.id))::bigint AS exceptions
FROM org_budget_lines l LEFT JOIN LATERAL (
 SELECT sum(f.company_centavos) FILTER (WHERE f.review_state='APPROVED') AS approved,
        sum(f.company_centavos) FILTER (WHERE f.review_state IN ('SUBMITTED','IN_REVIEW')) AS pending
 FROM org_budget_facts f WHERE (f.org_id,f.line_id)=(l.org_id,l.id)
) s ON true
WHERE l.org_id=sqlc.arg(org_id)::text::uuid AND (sqlc.arg(after_id)::text='' OR l.id>NULLIF(sqlc.arg(after_id)::text,'')::uuid)
ORDER BY l.id LIMIT sqlc.arg(row_limit)::integer;
