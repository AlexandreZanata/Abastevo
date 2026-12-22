-- name: AssignmentAccount :one
SELECT COALESCE(account_id::text,'')::text AS account_id FROM org_memberships
WHERE org_id=CAST(@org_id::text AS uuid) AND id=CAST(@membership_id::text AS uuid);

-- name: LockAssignmentAccount :exec
SELECT id FROM accounts WHERE id=CAST(@account_id::text AS uuid) FOR SHARE;

-- name: LockAssignmentRoot :one
SELECT org_id::text AS org_id FROM organizations WHERE org_id=CAST(@org_id::text AS uuid) FOR UPDATE;

-- name: LockOwnerAccount :exec
SELECT id FROM accounts WHERE id=CAST(@account_id::text AS uuid) FOR UPDATE;

-- name: GetAssignment :one
SELECT id::text AS id,membership_id::text AS membership_id,role,scope_type,scope_target::text AS scope_target,
 valid_from,valid_to,assigned_by::text AS assigned_by,reason,revision,ended_at
FROM org_role_assignments WHERE org_id=CAST(@org_id::text AS uuid) AND id=CAST(@id::text AS uuid);

-- name: InsertAssignment :execrows
INSERT INTO org_role_assignments(org_id,id,membership_id,role,scope_type,scope_target,valid_from,valid_to,assigned_by,reason)
VALUES(CAST(@org_id::text AS uuid),CAST(@id::text AS uuid),CAST(@membership_id::text AS uuid),@role::text,@scope_type::text,
 CAST(@scope_target::text AS uuid),@valid_from::timestamptz,sqlc.narg(valid_to)::timestamptz,CAST(@assigned_by::text AS uuid),@reason::text)
ON CONFLICT(org_id,id) DO NOTHING;

-- name: EndAssignment :execrows
UPDATE org_role_assignments SET ended_at=clock_timestamp(),revision=revision+1
WHERE org_id=CAST(@org_id::text AS uuid) AND id=CAST(@id::text AS uuid) AND revision = @expected_revision::bigint AND ended_at IS NULL;

-- name: CandidateAssignments :many
SELECT r.id::text AS id,m.id::text AS membership_id,r.role::text AS role,r.scope_type::text AS scope_type,r.scope_target::text AS scope_target,
 r.valid_from::timestamptz AS valid_from,r.valid_to,r.assigned_by::text AS assigned_by,r.reason::text AS reason,r.revision::bigint AS revision,r.ended_at,
 r.source_role::text AS source_role,r.source_scope::text AS source_scope,r.source_target::text AS source_target
FROM org_memberships m
JOIN org_employee_identities e ON (e.org_id,e.id)=(m.org_id,m.employee_id) AND e.state='ACTIVE'
JOIN accounts a ON a.id=m.account_id AND a.status='active'
JOIN LATERAL (
 SELECT h.id,h.role,h.scope_type,h.scope_target,h.valid_from,h.valid_to,h.assigned_by,h.reason,h.revision,h.ended_at,
  ''::text AS source_role,''::text AS source_scope,''::text AS source_target
 FROM org_role_assignments h
 WHERE (h.org_id,h.membership_id)=(m.org_id,m.id)
  AND h.valid_from<=clock_timestamp() AND (h.valid_to IS NULL OR h.valid_to>clock_timestamp())
  AND (h.ended_at IS NULL OR h.ended_at>clock_timestamp())
 UNION ALL
 -- B-BR-EMP-723: a delegation is a grant only while its giver holds the
 -- source and could use it. Keep this branch equal in both authority reads.
 SELECT g.id,g.role,g.scope_type,g.scope_target,GREATEST(g.valid_from,s.valid_from),LEAST(g.valid_to,s.valid_to),g.delegator_membership_id,g.reason,1::bigint,NULL::timestamptz,
  s.role,s.scope_type,s.scope_target::text
 FROM org_delegations g
 JOIN org_role_assignments s ON (s.org_id,s.id,s.membership_id)=(g.org_id,g.source_assignment_id,g.delegator_membership_id) AND s.ended_at IS NULL
  AND s.valid_from<=clock_timestamp() AND (s.valid_to IS NULL OR s.valid_to>clock_timestamp())
 JOIN org_memberships dm ON (dm.org_id,dm.id)=(g.org_id,g.delegator_membership_id) AND dm.state='ACTIVE'
 JOIN org_employee_identities de ON (de.org_id,de.id)=(dm.org_id,dm.employee_id) AND de.state='ACTIVE'
 JOIN accounts da ON da.id=dm.account_id AND da.status='active'
 WHERE (g.org_id,g.delegate_membership_id)=(m.org_id,m.id) AND m.state='ACTIVE' AND e.state='ACTIVE' AND g.ended_at IS NULL
  AND g.valid_from<=clock_timestamp() AND g.valid_to>clock_timestamp()
  AND NOT EXISTS(SELECT 1 FROM payment_billing_exits dx WHERE dx.account_id=dm.account_id AND dx.reason='ACCOUNT_DELETION')
) r ON true
WHERE m.org_id=CAST(@org_id::text AS uuid) AND m.id=CAST(@membership_id::text AS uuid) AND m.state='ACTIVE'
 AND NOT EXISTS(SELECT 1 FROM payment_billing_exits x WHERE x.account_id=m.account_id AND x.reason='ACCOUNT_DELETION')
ORDER BY r.id;

-- name: ListAssignments :many
SELECT id::text AS id,membership_id::text AS membership_id,role,scope_type,scope_target::text AS scope_target,
 valid_from,valid_to,assigned_by::text AS assigned_by,reason,revision,ended_at
FROM org_role_assignments
WHERE org_id = CAST(@org_id::text AS uuid)
 AND (NULLIF(@membership_filter::text,'') IS NULL OR membership_id = CAST(NULLIF(@membership_filter::text,'') AS uuid))
 AND (@role_filter::text = '' OR role = @role_filter::text)
 AND (
   @state_filter::text = 'ALL'
   OR (@state_filter::text = 'ACTIVE' AND ended_at IS NULL AND valid_from <= clock_timestamp() AND (valid_to IS NULL OR valid_to > clock_timestamp()))
   OR (@state_filter::text = 'ENDED' AND (ended_at IS NOT NULL OR (valid_to IS NOT NULL AND valid_to <= clock_timestamp())))
 )
 AND (NULLIF(@after_id::text,'') IS NULL OR id > CAST(NULLIF(@after_id::text,'') AS uuid))
ORDER BY id LIMIT @row_limit::int;

-- name: CheckTargetMembership :one
SELECT m.id::text AS id,COALESCE(m.account_id::text,'')::text AS account_id,m.state AS membership_state,
 e.state AS employee_state,m.access_model,
 COALESCE(a.status,'')::text AS account_status,
 EXISTS(SELECT 1 FROM payment_billing_exits x WHERE x.account_id=m.account_id AND x.reason='ACCOUNT_DELETION') AS deletion_pending
FROM org_memberships m
JOIN org_employee_identities e ON (e.org_id,e.id)=(m.org_id,m.employee_id)
LEFT JOIN accounts a ON a.id=m.account_id
WHERE m.org_id=CAST(@org_id::text AS uuid) AND m.id=CAST(@membership_id::text AS uuid);

-- name: GetOrganizationStateForUpdate :one
SELECT state,has_snapshot FROM organizations WHERE org_id=CAST(@org_id::text AS uuid) FOR UPDATE;

-- name: GetOrganizationStateForShare :one
SELECT state,has_snapshot FROM organizations WHERE org_id=CAST(@org_id::text AS uuid) FOR SHARE;

-- name: GetRoleCommand :one
SELECT actor_id::text AS actor_id,kind,request_hash,result FROM org_role_commands
WHERE org_id=CAST(@org_id::text AS uuid) AND operation_id=CAST(@operation_id::text AS uuid);

-- name: InsertRoleCommand :exec
INSERT INTO org_role_commands(org_id,operation_id,actor_id,kind,request_hash,result)
VALUES(CAST(@org_id::text AS uuid),CAST(@operation_id::text AS uuid),CAST(@actor_id::text AS uuid),@kind::text,@request_hash::text,@result::jsonb);

-- name: RoleManagementClock :one
SELECT clock_timestamp()::timestamptz AS now;

-- name: RemainingOwnershipAssignments :many
-- Ownership consent uses retained OWNER/ADMIN periods to remove scheduled
-- ownership and bridge a scheduled ADMIN grant without overlap. This is
-- history management, never current authorization.
SELECT id::text AS id,membership_id::text AS membership_id,role,scope_type,scope_target::text AS scope_target,
 valid_from,valid_to,assigned_by::text AS assigned_by,reason,revision,ended_at
FROM org_role_assignments
WHERE org_id=CAST(@org_id::text AS uuid) AND membership_id=CAST(@membership_id::text AS uuid)
 AND role IN ('OWNER','ADMIN') AND scope_type='ORG' AND scope_target=org_id AND ended_at IS NULL
 AND (valid_to IS NULL OR valid_to>clock_timestamp())
ORDER BY id;
