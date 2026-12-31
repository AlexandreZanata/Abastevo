-- name: OwnAdvanceEmployee :one
SELECT EXISTS(SELECT 1 FROM org_memberships m WHERE (m.org_id,m.id)=(sqlc.arg(org_id)::text::uuid,sqlc.arg(member_id)::text::uuid)
 AND m.state='ACTIVE' AND m.account_id=sqlc.arg(account_id)::text::uuid
 AND org_sync_review_employee_canonical(m.org_id,m.employee_id)=sqlc.arg(employee_id)::text::uuid) AS own;

-- name: AdvanceProposals :many
SELECT p.id::text AS id,p.expense_id::text AS expense_id,p.amount_centavos::text AS amount,
 p.expense_revision,p.advance_revision,
 CASE WHEN d.settlement_id IS NOT NULL THEN CASE WHEN EXISTS(
   SELECT 1 FROM org_reimbursement_entries e WHERE (e.org_id,e.reversed_id)=(d.org_id,d.settlement_id)
  ) THEN 'REVERSED' ELSE 'ACCEPTED' END
 WHEN d.id IS NOT NULL THEN 'DECLINED'
 WHEN a.entries<>p.advance_revision OR r.expense_id IS NULL OR r.entries+1<>p.expense_revision OR r.due_centavos-r.paid_centavos<p.amount_centavos THEN 'STALE'
 ELSE 'PENDING' END::text AS status
FROM org_advance_proposals p
JOIN org_advances a ON (a.org_id,a.advance_id)=(p.org_id,p.advance_id)
LEFT JOIN org_reimbursements r ON (r.org_id,r.expense_id)=(p.org_id,p.expense_id)
LEFT JOIN org_advance_proposal_decisions d ON (d.org_id,d.proposal_id)=(p.org_id,p.id)
WHERE (p.org_id,p.advance_id)=(sqlc.arg(org_id)::text::uuid,sqlc.arg(advance_id)::text::uuid)
ORDER BY p.created_at DESC,p.id DESC LIMIT 100;

-- name: PendingAdvanceExpense :one
SELECT EXISTS(SELECT 1 FROM org_advance_proposals p
 JOIN org_advances a ON (a.org_id,a.advance_id,a.entries)=(p.org_id,p.advance_id,p.advance_revision)
 WHERE (p.org_id,p.expense_id,p.expense_revision)=(sqlc.arg(org_id)::text::uuid,sqlc.arg(expense_id)::text::uuid,sqlc.arg(expense_revision)::bigint)
 AND NOT EXISTS(SELECT 1 FROM org_advance_proposal_decisions d WHERE (d.org_id,d.proposal_id)=(p.org_id,p.id))) AS pending;

-- name: InsertAdvanceProposal :exec
INSERT INTO org_advance_proposals(org_id,id,advance_id,expense_id,amount_centavos,advance_revision,expense_revision,proposer)
VALUES(sqlc.arg(org_id)::text::uuid,sqlc.arg(id)::text::uuid,sqlc.arg(advance_id)::text::uuid,sqlc.arg(expense_id)::text::uuid,
 sqlc.arg(amount_centavos)::bigint,sqlc.arg(advance_revision)::bigint,sqlc.arg(expense_revision)::bigint,sqlc.arg(proposer)::text::uuid);

-- name: DecideAdvanceProposal :execrows
INSERT INTO org_advance_proposal_decisions(org_id,id,proposal_id,reviewer,settlement_id)
SELECT p.org_id,sqlc.arg(operation)::text::uuid,p.id,sqlc.arg(member_id)::text::uuid,
 CASE WHEN sqlc.arg(accept)::boolean THEN sqlc.arg(operation)::text::uuid END
FROM org_advance_proposals p WHERE (p.org_id,p.id,p.advance_id,p.advance_revision)=(sqlc.arg(org_id)::text::uuid,
 sqlc.arg(proposal_id)::text::uuid,sqlc.arg(advance_id)::text::uuid,sqlc.arg(advance_revision)::bigint)
 AND p.proposer<>sqlc.arg(member_id)::text::uuid
 AND (NOT sqlc.arg(accept)::boolean OR (p.expense_id,p.expense_revision,p.amount_centavos)=(NULLIF(sqlc.arg(expense_id)::text,'')::uuid,
 sqlc.arg(expense_revision)::bigint,sqlc.arg(amount_centavos)::bigint))
ON CONFLICT(org_id,proposal_id) DO NOTHING;
