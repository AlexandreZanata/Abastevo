-- name: ExpenseCategories :many
-- The last version of each category of the company: the active ones, then the
-- ones retired last. The caller bounds both.
SELECT c.id::text AS id,c.version,c.category,c.name,c.state,c.recorded_at FROM (
 SELECT DISTINCT ON (x.id) x.* FROM org_expense_categories x WHERE x.org_id=sqlc.arg(org_id)::text::uuid ORDER BY x.id,x.version DESC
) c
WHERE (sqlc.arg(category)::text='' OR c.state='ACTIVE' AND c.category=sqlc.arg(category)::text)
ORDER BY c.state,CASE WHEN c.state='RETIRED' THEN c.recorded_at END DESC,lower(c.name),c.id
LIMIT sqlc.arg(row_limit)::integer;

-- name: ExpenseCategory :one
SELECT version,category,name,state FROM org_expense_categories
WHERE (org_id,id)=(sqlc.arg(org_id)::text::uuid,sqlc.arg(id)::text::uuid) ORDER BY version DESC LIMIT 1;

-- name: InsertExpenseCategory :exec
INSERT INTO org_expense_categories(org_id,id,version,category,name,state,operation_id,actor_membership_id)
VALUES(sqlc.arg(org_id)::text::uuid,sqlc.arg(id)::text::uuid,sqlc.arg(category_version)::bigint,sqlc.arg(category)::text,sqlc.arg(name)::text,
 sqlc.arg(state)::text,sqlc.arg(operation_id)::text::uuid,sqlc.arg(member)::text::uuid);

-- name: ExpenseCategoryByOperation :one
SELECT version FROM org_expense_categories
WHERE (org_id,id,operation_id)=(sqlc.arg(org_id)::text::uuid,sqlc.arg(id)::text::uuid,sqlc.arg(operation_id)::text::uuid);

-- name: ExpenseCategoryChoices :many
-- Each choice with the name of the version chosen, not the current one.
SELECT h.revision,h.review_sequence,h.category,COALESCE(h.category_id::text,'')::text AS category_id,COALESCE(h.category_version,0)::bigint AS category_version,
 COALESCE(c.name,'')::text AS name,h.recorded_at
FROM org_expense_category_choices h
LEFT JOIN org_expense_categories c ON (c.org_id,c.id,c.version)=(h.org_id,h.category_id,h.category_version)
WHERE (h.org_id,h.expense_id)=(sqlc.arg(org_id)::text::uuid,sqlc.arg(expense_id)::text::uuid)
ORDER BY h.revision;

-- name: InsertExpenseCategoryChoice :exec
INSERT INTO org_expense_category_choices(org_id,expense_id,revision,review_sequence,category,category_id,category_version,operation_id,actor_membership_id)
VALUES(sqlc.arg(org_id)::text::uuid,sqlc.arg(expense_id)::text::uuid,sqlc.arg(choice_revision)::bigint,sqlc.arg(review_sequence)::bigint,sqlc.arg(category)::text,
 NULLIF(sqlc.arg(category_id)::text,'')::uuid,NULLIF(sqlc.arg(category_version)::bigint,0),sqlc.arg(operation_id)::text::uuid,sqlc.arg(member)::text::uuid);

-- name: ExpenseCategoryChoiceByOperation :one
SELECT revision FROM org_expense_category_choices
WHERE (org_id,expense_id,operation_id)=(sqlc.arg(org_id)::text::uuid,sqlc.arg(expense_id)::text::uuid,sqlc.arg(operation_id)::text::uuid);
