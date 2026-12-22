-- name: ExpensePlaces :one
-- The vehicle and the cost centre recorded with the expense, by name. An
-- archived one keeps its name.
SELECT e.asset_id::text AS asset_id,a.name AS asset_name,COALESCE(NULLIF(a.plate,''),a.fleet_number)::text AS asset_code,
 COALESCE(e.cost_centre_id::text,'')::text AS cost_centre_id,COALESCE(c.name,'')::text AS cost_centre_name,COALESCE(c.code,'')::text AS cost_centre_code
FROM org_expenses e JOIN org_assets a ON (a.org_id,a.id)=(e.org_id,e.asset_id)
LEFT JOIN org_cost_centres c ON (c.org_id,c.id)=(e.org_id,e.cost_centre_id)
WHERE (e.org_id,e.id)=(sqlc.arg(org_id)::text::uuid,sqlc.arg(expense_id)::text::uuid) AND e.origin_kind='DIRECT';

-- name: ExpenseSplits :many
SELECT version,review_sequence,dimension,company_centavos::text AS company_centavos,reason,recorded_at
FROM org_expense_splits
WHERE (org_id,expense_id)=(sqlc.arg(org_id)::text::uuid,sqlc.arg(expense_id)::text::uuid)
ORDER BY version;

-- name: ExpenseSplitParts :many
SELECT p.version,COALESCE(p.asset_id,p.cost_centre_id)::text AS target_id,COALESCE(a.name,c.name)::text AS name,
 COALESCE(NULLIF(a.plate,''),NULLIF(a.fleet_number,''),c.code,'')::text AS code,p.company_centavos::text AS company_centavos
FROM org_expense_split_parts p
LEFT JOIN org_assets a ON (a.org_id,a.id)=(p.org_id,p.asset_id)
LEFT JOIN org_cost_centres c ON (c.org_id,c.id)=(p.org_id,p.cost_centre_id)
WHERE (p.org_id,p.expense_id)=(sqlc.arg(org_id)::text::uuid,sqlc.arg(expense_id)::text::uuid)
ORDER BY p.version,p.line;

-- name: InsertExpenseSplit :exec
INSERT INTO org_expense_splits(org_id,expense_id,version,review_sequence,dimension,company_centavos,reason,operation_id,actor_membership_id)
VALUES(sqlc.arg(org_id)::text::uuid,sqlc.arg(expense_id)::text::uuid,sqlc.arg(split_version)::bigint,sqlc.arg(review_sequence)::bigint,
 sqlc.arg(dimension)::text,sqlc.arg(company_centavos)::bigint,sqlc.arg(reason)::text,sqlc.arg(operation_id)::text::uuid,sqlc.arg(member)::text::uuid);

-- name: InsertExpenseSplitParts :exec
INSERT INTO org_expense_split_parts(org_id,expense_id,version,line,cost_centre_id,asset_id,company_centavos)
SELECT sqlc.arg(org_id)::text::uuid,sqlc.arg(expense_id)::text::uuid,sqlc.arg(split_version)::bigint,p.line::smallint,
 CASE WHEN sqlc.arg(dimension)::text='COST_CENTRE' THEN p.target::uuid END,CASE WHEN sqlc.arg(dimension)::text='ASSET' THEN p.target::uuid END,(sqlc.arg(amounts)::bigint[])[p.line]
FROM unnest(sqlc.arg(targets)::text[]) WITH ORDINALITY AS p(target,line);

-- name: ExpenseSplitByOperation :one
SELECT version FROM org_expense_splits
WHERE (org_id,expense_id,operation_id)=(sqlc.arg(org_id)::text::uuid,sqlc.arg(expense_id)::text::uuid,sqlc.arg(operation_id)::text::uuid);
