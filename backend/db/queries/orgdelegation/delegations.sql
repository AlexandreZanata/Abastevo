-- name: InsertDelegation :exec
INSERT INTO org_delegations(org_id,id,source_assignment_id,delegator_membership_id,delegate_membership_id,role,scope_type,scope_target,valid_from,valid_to,reason,request_hash)
VALUES(sqlc.arg(org_id)::text::uuid,sqlc.arg(id)::text::uuid,sqlc.arg(source_assignment_id)::text::uuid,sqlc.arg(delegator)::text::uuid,sqlc.arg(delegate)::text::uuid,
 sqlc.arg(role)::text,sqlc.arg(scope_type)::text,sqlc.arg(scope_target)::text::uuid,sqlc.arg(valid_from)::timestamptz,sqlc.arg(valid_to)::timestamptz,
 sqlc.arg(reason)::text,sqlc.arg(request_hash)::text);

-- name: EndDelegation :execrows
UPDATE org_delegations SET revision=revision+1,ended_at=clock_timestamp(),ended_by=sqlc.arg(member)::text::uuid,end_operation_id=sqlc.arg(operation_id)::text::uuid
WHERE org_id=sqlc.arg(org_id)::text::uuid AND id=sqlc.arg(id)::text::uuid AND revision=sqlc.arg(expected)::bigint AND ended_at IS NULL AND valid_to>clock_timestamp();

-- name: LockDelegation :one
SELECT delegator_membership_id::text AS delegator,delegate_membership_id::text AS delegate,role,revision FROM org_delegations
WHERE org_id=sqlc.arg(org_id)::text::uuid AND id=sqlc.arg(id)::text::uuid FOR UPDATE;

-- name: Delegations :many
-- One delegation (id given) or a page, newest first. standing repeats the
-- conditions of the authority queries without the delegation's own period: a
-- delegation that is not standing gives nothing now.
SELECT g.id::text AS id,g.role,g.scope_type,g.scope_target::text AS scope_target,g.valid_from,g.valid_to,g.reason,g.revision,g.created_at,g.ended_at,
 g.delegator_membership_id::text AS delegator,g.delegate_membership_id::text AS delegate,COALESCE(g.ended_by::text,'')::text AS ended_by,
 COALESCE(dp.display_name,'')::text AS delegator_name,COALESCE(tp.display_name,'')::text AS delegate_name,
 COALESCE(u.name,c.name,t.name,v.name,'')::text AS scope_name,
 s.role AS source_role,s.scope_type AS source_scope,s.scope_target::text AS source_target,clock_timestamp()::timestamptz AS now,
 (s.ended_at IS NULL AND s.valid_from<=clock_timestamp() AND (s.valid_to IS NULL OR s.valid_to>clock_timestamp())
  AND dm.state='ACTIVE' AND de.state='ACTIVE' AND COALESCE(da.status='active',false) AND tm.state='ACTIVE' AND te.state='ACTIVE' AND COALESCE(ta.status='active',false)
  AND NOT EXISTS(SELECT 1 FROM payment_billing_exits x WHERE x.account_id IN(dm.account_id,tm.account_id) AND x.reason='ACCOUNT_DELETION'))::boolean AS standing
FROM org_delegations g
JOIN org_role_assignments s ON (s.org_id,s.id)=(g.org_id,g.source_assignment_id)
JOIN org_memberships dm ON (dm.org_id,dm.id)=(g.org_id,g.delegator_membership_id)
JOIN org_employee_identities de ON (de.org_id,de.id)=(dm.org_id,dm.employee_id)
JOIN org_memberships tm ON (tm.org_id,tm.id)=(g.org_id,g.delegate_membership_id)
JOIN org_employee_identities te ON (te.org_id,te.id)=(tm.org_id,tm.employee_id)
LEFT JOIN accounts da ON da.id=dm.account_id
LEFT JOIN accounts ta ON ta.id=tm.account_id
LEFT JOIN org_employee_profiles dp ON (dp.org_id,dp.employee_id)=(dm.org_id,dm.employee_id)
LEFT JOIN org_employee_profiles tp ON (tp.org_id,tp.employee_id)=(tm.org_id,tm.employee_id)
LEFT JOIN org_units u ON g.scope_type='UNIT' AND (u.org_id,u.id)=(g.org_id,g.scope_target)
LEFT JOIN org_cost_centres c ON g.scope_type='COST_CENTRE' AND (c.org_id,c.id)=(g.org_id,g.scope_target)
LEFT JOIN org_teams t ON g.scope_type='TEAM' AND (t.org_id,t.id)=(g.org_id,g.scope_target)
LEFT JOIN org_assets v ON g.scope_type='ASSET' AND (v.org_id,v.id)=(g.org_id,g.scope_target)
WHERE g.org_id=sqlc.arg(org_id)::text::uuid
 AND (sqlc.arg(everyone)::boolean OR sqlc.arg(member)::text::uuid IN(g.delegator_membership_id,g.delegate_membership_id))
 AND (sqlc.arg(id)::text='' OR g.id=NULLIF(sqlc.arg(id)::text,'')::uuid)
 AND (sqlc.arg(history)::boolean OR g.ended_at IS NULL AND g.valid_to>clock_timestamp())
 AND (sqlc.arg(after_id)::text='' OR (g.created_at,g.id)<(SELECT b.created_at,b.id FROM org_delegations b WHERE b.org_id=g.org_id AND b.id=NULLIF(sqlc.arg(after_id)::text,'')::uuid))
ORDER BY g.created_at DESC,g.id DESC LIMIT sqlc.arg(row_limit)::int;

-- name: DelegationSubstitutes :many
-- Active members a manager may choose, by name; never the manager. Only the
-- name is shown (B-BR-EMP-728).
SELECT m.id::text AS id,p.display_name::text AS name FROM org_memberships m
JOIN org_employee_identities e ON (e.org_id,e.id)=(m.org_id,m.employee_id) AND e.state='ACTIVE'
JOIN accounts a ON a.id=m.account_id AND a.status='active'
JOIN org_employee_profiles p ON (p.org_id,p.employee_id)=(m.org_id,m.employee_id)
WHERE m.org_id=sqlc.arg(org_id)::text::uuid AND m.state='ACTIVE' AND m.id<>sqlc.arg(member)::text::uuid
 AND NOT EXISTS(SELECT 1 FROM payment_billing_exits x WHERE x.account_id=m.account_id AND x.reason='ACCOUNT_DELETION')
 AND (sqlc.arg(search)::text='' OR strpos(lower(p.display_name),lower(sqlc.arg(search)::text))>0)
ORDER BY lower(p.display_name),m.id LIMIT sqlc.arg(row_limit)::int;

-- name: DelegationPlaces :many
-- Names of the places the manager's own assignments cover, and the active
-- units when one of them covers the whole company.
SELECT 'UNIT'::text AS kind,u.id::text AS id,u.name::text AS name FROM org_units u
 WHERE u.org_id=sqlc.arg(org_id)::text::uuid AND u.state='ACTIVE' AND (sqlc.arg(every_unit)::boolean OR u.id=ANY(sqlc.arg(targets)::text[]::uuid[]))
UNION ALL SELECT 'COST_CENTRE',c.id::text,c.name FROM org_cost_centres c WHERE c.org_id=sqlc.arg(org_id)::text::uuid AND c.id=ANY(sqlc.arg(targets)::text[]::uuid[])
UNION ALL SELECT 'TEAM',t.id::text,t.name FROM org_teams t WHERE t.org_id=sqlc.arg(org_id)::text::uuid AND t.id=ANY(sqlc.arg(targets)::text[]::uuid[])
UNION ALL SELECT 'ASSET',v.id::text,v.name FROM org_assets v WHERE v.org_id=sqlc.arg(org_id)::text::uuid AND v.id=ANY(sqlc.arg(targets)::text[]::uuid[])
ORDER BY 1,3,2 LIMIT sqlc.arg(row_limit)::int;

-- name: DelegationTarget :one
-- Whether the substitute can receive now, read under the root lock.
SELECT (m.state='ACTIVE' AND e.state='ACTIVE' AND COALESCE(a.status='active',false)
 AND NOT EXISTS(SELECT 1 FROM payment_billing_exits x WHERE x.account_id=m.account_id AND x.reason='ACCOUNT_DELETION'))::boolean AS active
FROM org_memberships m JOIN org_employee_identities e ON (e.org_id,e.id)=(m.org_id,m.employee_id) LEFT JOIN accounts a ON a.id=m.account_id
WHERE m.org_id=sqlc.arg(org_id)::text::uuid AND m.id=sqlc.arg(member)::text::uuid;
