-- name: ReturnedExpenseKeys :many
-- BR-IDN-028: the records of one member that wait for their correction, as
-- hand-over keys. The latest entry decides; a list of 40 never stops an exit.
SELECT ('EXPENSE_RETURNED:'||r.expense_id::text)::text AS key FROM org_expense_review_entries r JOIN org_expenses f ON (f.org_id,f.id)=(r.org_id,r.expense_id)
WHERE r.org_id=CAST(sqlc.arg(org_id)::text AS uuid) AND r.kind='RETURN' AND f.author_membership_id=CAST(sqlc.arg(membership_id)::text AS uuid)
 AND NOT EXISTS (SELECT 1 FROM org_expense_review_entries n WHERE (n.org_id,n.expense_id)=(r.org_id,r.expense_id) AND n.sequence>r.sequence)
ORDER BY r.expense_id LIMIT 40;
