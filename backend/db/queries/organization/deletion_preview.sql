-- name: AccountExitMemberships :many
-- The bootstrap policies expose only current memberships of this personal account.
SELECT org_id::text AS org_id, id::text AS membership_id
FROM org_memberships
WHERE account_id=CAST(@account_id::text AS uuid) AND access_model='EXISTING_ACCOUNT'
 AND state IN ('ACTIVE','SUSPENDED')
 AND (NULLIF(@after_org_id::text,'') IS NULL OR org_id>CAST(NULLIF(@after_org_id::text,'') AS uuid))
ORDER BY org_id LIMIT @row_limit::int;

-- name: AccountExitNotice :one
-- Advisory equivalent of the REDUCE branch in 000288. The authoritative
-- account-exit trigger locks and rechecks every organization at deletion.
SELECT COALESCE(o.display_name,'')::text AS display_name,
 (EXISTS(SELECT 1 FROM org_role_assignments r
    WHERE r.org_id=m.org_id AND r.membership_id=m.id AND r.role='OWNER')
  AND NOT (o.state='CLOSED' AND EXISTS(SELECT 1 FROM org_closure_requests c
    WHERE c.org_id=o.org_id AND c.state='COMPLETED'))
  AND NOT org_access_owner_coverage(m.org_id,m.id,NULL,NULL))::boolean AS last_owner
FROM org_memberships m JOIN organizations o ON o.org_id=m.org_id
WHERE m.org_id=CAST(@org_id::text AS uuid) AND m.id=CAST(@membership_id::text AS uuid)
 AND m.account_id=CAST(@account_id::text AS uuid) AND m.access_model='EXISTING_ACCOUNT'
 AND m.state IN ('ACTIVE','SUSPENDED');
