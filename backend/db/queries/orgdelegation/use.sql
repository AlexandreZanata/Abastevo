-- name: NoteDelegations :exec
-- Names, for this transaction only, the account that acts and the delegations
-- that allow it (B-BR-EMP-726). The audit insert reads it for that account.
SELECT set_config('anpfuel.delegation',sqlc.arg(account_id)::text||'|'||array_to_string(sqlc.arg(ids)::text[],','),true);

-- name: NotedDelegations :one
SELECT COALESCE(current_setting('anpfuel.delegation',true),'')::text AS noted;

-- name: RestoreDelegations :exec
-- Puts back what this transaction had noted before a second right was settled.
SELECT set_config('anpfuel.delegation',sqlc.arg(noted)::text,true);

-- name: DelegationsFreeOfRecord :many
-- B-BR-EMP-725: of the delegations in use, the ones whose giver has no part in
-- the record. A part is an author, driver, person responsible, reporter or
-- requester, compared by membership, account and current employee, so a second
-- membership or a joined employee hides nothing. people are further
-- memberships or employees that only the owner of the record knows.
WITH used AS (
 SELECT g.org_id,g.id,m.id AS member,m.account_id AS account,org_sync_review_employee_canonical(m.org_id,m.employee_id) AS employee
 FROM org_delegations g JOIN org_memberships m ON (m.org_id,m.id)=(g.org_id,g.delegator_membership_id)
 WHERE g.org_id=sqlc.arg(org_id)::text::uuid AND g.id=ANY(sqlc.arg(ids)::text[]::uuid[])
),party(member,employee) AS (
 SELECT t.author_membership_id,t.author_employee_id FROM org_trips t WHERE t.org_id=sqlc.arg(org_id)::text::uuid AND t.id=sqlc.arg(record_id)::text::uuid
 UNION ALL SELECT NULL::uuid,t.driver_employee_id FROM org_trips t WHERE t.org_id=sqlc.arg(org_id)::text::uuid AND t.id=sqlc.arg(record_id)::text::uuid
 UNION ALL SELECT h.to_membership_id,h.to_employee_id FROM org_trip_handovers h WHERE h.org_id=sqlc.arg(org_id)::text::uuid AND h.trip_id=sqlc.arg(record_id)::text::uuid
 UNION ALL SELECT f.author_membership_id,f.author_employee_id FROM org_fuelings f WHERE f.org_id=sqlc.arg(org_id)::text::uuid AND f.id=sqlc.arg(record_id)::text::uuid
 UNION ALL SELECT NULL::uuid,f.responsible_employee_id FROM org_fuelings f WHERE f.org_id=sqlc.arg(org_id)::text::uuid AND f.id=sqlc.arg(record_id)::text::uuid
 UNION ALL SELECT e.author_membership_id,e.author_employee_id FROM org_expenses e WHERE e.org_id=sqlc.arg(org_id)::text::uuid AND e.id=sqlc.arg(record_id)::text::uuid
 UNION ALL SELECT NULL::uuid,i.author_employee_id FROM org_sync_review_items i WHERE i.org_id=sqlc.arg(org_id)::text::uuid AND i.id=sqlc.arg(record_id)::text::uuid
 UNION ALL SELECT r.reporter_membership_id,r.reporter_employee_id FROM org_incident_reports r WHERE r.org_id=sqlc.arg(org_id)::text::uuid AND r.id=sqlc.arg(record_id)::text::uuid
 UNION ALL SELECT c.author_membership_id,c.author_employee_id FROM org_checklist_runs c WHERE c.org_id=sqlc.arg(org_id)::text::uuid AND c.id=sqlc.arg(record_id)::text::uuid
 UNION ALL SELECT w.requester_membership_id,NULL::uuid FROM org_work_orders w WHERE w.org_id=sqlc.arg(org_id)::text::uuid AND w.id=sqlc.arg(record_id)::text::uuid
 UNION ALL SELECT n.author_membership_id,NULL::uuid FROM org_findings n WHERE n.org_id=sqlc.arg(org_id)::text::uuid AND n.id=sqlc.arg(record_id)::text::uuid
 UNION ALL SELECT x.id::uuid,x.id::uuid FROM unnest(sqlc.arg(people)::text[]) AS x(id)
)
SELECT u.id::text AS id FROM used u
WHERE u.employee IS NOT NULL AND NOT EXISTS(
 SELECT 1 FROM party p LEFT JOIN org_memberships pm ON (pm.org_id,pm.id)=(u.org_id,p.member)
 WHERE p.member=u.member OR pm.account_id=u.account OR org_sync_review_employee_canonical(u.org_id,p.employee)=u.employee
  OR org_sync_review_employee_canonical(u.org_id,pm.employee_id)=u.employee)
ORDER BY array_position(sqlc.arg(ids)::text[],u.id::text);
