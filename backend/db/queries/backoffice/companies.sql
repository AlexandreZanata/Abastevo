-- The company list of the panel (B-BR-EMP-686..689). The first two queries read
-- the platform index, which has no name. The others need the scope of the one
-- company they read: row security answers nothing without it.

-- name: Companies :many
SELECT org_id, state, pilot, approved, requested_at FROM org_platform_index
WHERE state <> 'UNINITIALIZED' AND (requested_at, org_id) < (@before_at::timestamptz, @before_id::uuid)
ORDER BY requested_at DESC, org_id DESC
LIMIT @page_limit;

-- name: CompaniesInState :many
SELECT org_id, state, pilot, approved, requested_at FROM org_platform_index
WHERE state = @state AND state <> 'UNINITIALIZED' AND (requested_at, org_id) < (@before_at::timestamptz, @before_id::uuid)
ORDER BY requested_at DESC, org_id DESC
LIMIT @page_limit;

-- name: Company :one
SELECT display_name::text AS display_name, suspension_reason::text AS suspension_reason, revision, created_at
FROM organizations WHERE org_id = @org_id AND has_snapshot;

-- name: CompanySize :one
SELECT (SELECT count(*) FROM org_memberships m WHERE m.org_id = @org_id AND m.state = 'ACTIVE') AS active_members,
    (SELECT count(*) FROM org_assets a WHERE a.org_id = @org_id AND a.state = 'ACTIVE') AS assets_in_use;
