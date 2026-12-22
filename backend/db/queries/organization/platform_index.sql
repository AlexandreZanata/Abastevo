-- name: ListWaitingPilots :many
SELECT org_id::text AS org_id, requested_at FROM org_platform_index
WHERE pilot AND NOT approved AND state = 'PENDING_SETUP'
ORDER BY requested_at, org_id LIMIT @row_limit::int;

-- name: CountWaitingPilots :one
SELECT count(*) FROM org_platform_index
WHERE pilot AND NOT approved AND state = 'PENDING_SETUP' AND requested_at > @requested_after;

-- name: WaitingPilotName :one
SELECT display_name::text AS display_name, revision FROM organizations
WHERE org_id = CAST(sqlc.arg('org_id')::text AS uuid) AND state = 'PENDING_SETUP';

-- name: LockWaitingPilot :one
SELECT o.revision FROM organizations o
JOIN org_onboarding_commands c ON c.org_id = o.org_id AND c.kind = 'CREATED' AND c.terms_kind = 'PILOT'
WHERE o.org_id = CAST(sqlc.arg('org_id')::text AS uuid) AND o.state = 'PENDING_SETUP'
FOR UPDATE OF o;

-- name: ListPlatformOrganizations :many
SELECT org_id::text AS org_id FROM org_platform_index
WHERE org_id > CAST(sqlc.arg('after_id')::text AS uuid)
ORDER BY org_id LIMIT @row_limit::int;
