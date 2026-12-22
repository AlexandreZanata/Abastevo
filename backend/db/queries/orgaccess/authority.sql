-- name: CurrentAuthority :many
SELECT m.account_id::text AS account_id,m.id::text AS membership_id,m.employee_id::text AS employee_id,
 m.state AS membership_state,m.access_model,e.state AS employee_state,o.state AS organization_state,
 COALESCE(r.id::text,'')::text AS assignment_id,COALESCE(r.role,'')::text AS role,
 COALESCE(r.scope_type,'')::text AS scope_type,COALESCE(r.scope_target::text,'')::text AS scope_target,
 r.valid_from,r.valid_to,COALESCE(r.assigned_by::text,'')::text AS assigned_by,
 COALESCE(r.reason,'')::text AS reason,COALESCE(r.revision,0)::bigint AS revision,r.ended_at,
 COALESCE(r.source_role,'')::text AS source_role,COALESCE(r.source_scope,'')::text AS source_scope,COALESCE(r.source_target,'')::text AS source_target
FROM org_memberships m
JOIN organizations o ON o.org_id=m.org_id AND o.has_snapshot
JOIN org_employee_identities e ON (e.org_id,e.id)=(m.org_id,m.employee_id)
JOIN accounts a ON a.id=m.account_id AND a.status='active'
LEFT JOIN LATERAL (
 SELECT h.id,h.role,h.scope_type,h.scope_target,h.valid_from,h.valid_to,h.assigned_by,h.reason,h.revision,h.ended_at,
  ''::text AS source_role,''::text AS source_scope,''::text AS source_target
 FROM org_role_assignments h
 WHERE (h.org_id,h.membership_id)=(m.org_id,m.id)
  AND h.valid_from<=statement_timestamp() AND (h.valid_to IS NULL OR h.valid_to>statement_timestamp())
  AND (h.ended_at IS NULL OR h.ended_at>statement_timestamp())
 UNION ALL
 -- B-BR-EMP-723: a delegation is a grant only while its giver holds the
 -- source and could use it. Keep this branch equal in both authority reads.
 SELECT g.id,g.role,g.scope_type,g.scope_target,GREATEST(g.valid_from,s.valid_from),LEAST(g.valid_to,s.valid_to),g.delegator_membership_id,g.reason,1::bigint,NULL::timestamptz,
  s.role,s.scope_type,s.scope_target::text
 FROM org_delegations g
 JOIN org_role_assignments s ON (s.org_id,s.id,s.membership_id)=(g.org_id,g.source_assignment_id,g.delegator_membership_id) AND s.ended_at IS NULL
  AND s.valid_from<=statement_timestamp() AND (s.valid_to IS NULL OR s.valid_to>statement_timestamp())
 JOIN org_memberships dm ON (dm.org_id,dm.id)=(g.org_id,g.delegator_membership_id) AND dm.state='ACTIVE'
 JOIN org_employee_identities de ON (de.org_id,de.id)=(dm.org_id,dm.employee_id) AND de.state='ACTIVE'
 JOIN accounts da ON da.id=dm.account_id AND da.status='active'
 WHERE (g.org_id,g.delegate_membership_id)=(m.org_id,m.id) AND m.state='ACTIVE' AND e.state='ACTIVE' AND g.ended_at IS NULL
  AND g.valid_from<=statement_timestamp() AND g.valid_to>statement_timestamp()
  AND NOT EXISTS(SELECT 1 FROM payment_billing_exits dx WHERE dx.account_id=dm.account_id AND dx.reason='ACCOUNT_DELETION')
) r ON true
WHERE m.org_id=CAST(@org_id::text AS uuid) AND m.account_id=CAST(@account_id::text AS uuid) AND m.state<>'ENDED'
 AND NOT EXISTS(SELECT 1 FROM payment_billing_exits x WHERE x.account_id=m.account_id AND x.reason='ACCOUNT_DELETION')
ORDER BY r.id;

-- name: ArchivedOrganizationClosureElapsed :one
SELECT EXISTS (SELECT 1 FROM org_closure_requests WHERE org_id=sqlc.arg('org_id')::text::uuid
               AND state='PENDING' AND closes_at<=statement_timestamp())::boolean AS elapsed;
