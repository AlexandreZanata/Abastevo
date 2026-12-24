-- People and roles of the backoffice (B-BR-BO-01..11). Only digests of the
-- invitation and of the personal key are read or written.

-- name: MutationActor :one
SELECT member_id FROM admin_sessions WHERE id = @session_id AND revoked_at IS NULL;

-- Holds the person until the mutation ends, so a removal that committed first
-- is seen and a later one waits (B-BR-BO-03).
-- name: ShareLiveMember :one
SELECT id FROM backoffice_members
WHERE id = @id AND state = 'ACTIVE' AND (access_until IS NULL OR access_until > clock_timestamp())
FOR SHARE;

-- The same for the roles: an edit that committed first is seen.
-- name: ShareMemberRoles :many
SELECT r.id FROM backoffice_member_roles mr JOIN backoffice_roles r ON r.id = mr.role_id
WHERE mr.member_id = @member_id ORDER BY r.id FOR SHARE OF r;

-- name: LockMember :one
SELECT * FROM backoffice_members WHERE id = @id FOR UPDATE;

-- name: MemberPermissions :many
SELECT DISTINCT p::text AS permission
FROM backoffice_member_roles mr
JOIN backoffice_roles r ON r.id = mr.role_id AND r.archived_at IS NULL,
unnest(r.permissions) AS p
WHERE mr.member_id = @member_id;

-- name: MemberByKey :one
SELECT id, name FROM backoffice_members
WHERE key_hash = @key_hash AND state = 'ACTIVE' AND (access_until IS NULL OR access_until > @now)
FOR UPDATE;

-- name: MemberByInvite :one
SELECT id, name FROM backoffice_members
WHERE invite_hash = @invite_hash AND state = 'INVITED' AND invite_expires_at > @now
  AND (access_until IS NULL OR access_until > @now)
FOR UPDATE;

-- name: RecordMemberLogin :exec
UPDATE backoffice_members SET last_login_at = @now WHERE id = @id;

-- name: ActivateMember :exec
UPDATE backoffice_members
SET state = 'ACTIVE', key_hash = @key_hash, invite_hash = NULL, invite_expires_at = NULL,
    activated_at = @now, updated_at = @now, revision = revision + 1
WHERE id = @id AND state = 'INVITED';

-- name: ListRoles :many
SELECT r.id, r.name, r.permissions, r.revision, r.updated_at,
    (SELECT count(*) FROM backoffice_member_roles mr
     JOIN backoffice_members m ON m.id = mr.member_id AND m.state <> 'REMOVED'
     WHERE mr.role_id = r.id)::int AS people
FROM backoffice_roles r
WHERE r.archived_at IS NULL
ORDER BY lower(r.name), r.id;

-- name: ListMembers :many
SELECT m.id, m.name, m.account_id, m.state, m.invite_expires_at, m.access_until, m.revision,
    m.created_at, m.activated_at, m.last_login_at,
    ARRAY(SELECT mr.role_id FROM backoffice_member_roles mr
          JOIN backoffice_roles r ON r.id = mr.role_id AND r.archived_at IS NULL
          WHERE mr.member_id = m.id ORDER BY lower(r.name))::uuid[] AS role_ids
FROM backoffice_members m
WHERE m.state <> 'REMOVED' OR m.updated_at > @removed_since::timestamptz
ORDER BY (m.state = 'REMOVED'), lower(m.name), m.id
LIMIT 400;

-- Team changes are rare and belong to one owner, so they take turns.
-- name: LockTeam :exec
SELECT pg_advisory_xact_lock(hashtextextended('backoffice-team', 0));

-- name: CountMembers :one
SELECT count(*)::int FROM backoffice_members WHERE state <> 'REMOVED';

-- name: CountRoles :one
SELECT count(*)::int FROM backoffice_roles WHERE archived_at IS NULL;

-- name: InsertRole :exec
INSERT INTO backoffice_roles (id, name, permissions, created_at, updated_at)
VALUES (@id, @name, @permissions, @now, @now);

-- name: LockRole :one
SELECT * FROM backoffice_roles WHERE id = @id AND archived_at IS NULL FOR UPDATE;

-- name: UpdateRole :exec
UPDATE backoffice_roles SET name = @name, permissions = @permissions, updated_at = @now, revision = revision + 1
WHERE id = @id;

-- name: ArchiveRole :exec
UPDATE backoffice_roles SET archived_at = @now, updated_at = @now, revision = revision + 1 WHERE id = @id;

-- name: InsertMember :exec
INSERT INTO backoffice_members (id, name, account_id, state, invite_hash, invite_expires_at, access_until, created_at, updated_at)
VALUES (@id, @name, sqlc.narg('account_id')::uuid, 'INVITED', @invite_hash, @invite_expires_at, sqlc.narg('access_until')::timestamptz, @now, @now);

-- name: UpdateMember :exec
UPDATE backoffice_members
SET name = @name, account_id = sqlc.narg('account_id')::uuid, access_until = sqlc.narg('access_until')::timestamptz,
    updated_at = @now, revision = revision + 1
WHERE id = @id;

-- name: SetMemberState :exec
UPDATE backoffice_members
SET state = @state, updated_at = @now, revision = revision + 1,
    key_hash = CASE WHEN @state::text = 'REMOVED' THEN NULL ELSE key_hash END,
    invite_hash = CASE WHEN @state::text = 'REMOVED' THEN NULL ELSE invite_hash END,
    invite_expires_at = CASE WHEN @state::text = 'REMOVED' THEN NULL ELSE invite_expires_at END
WHERE id = @id;

-- name: ReinviteMember :exec
UPDATE backoffice_members
SET state = 'INVITED', key_hash = NULL, invite_hash = @invite_hash, invite_expires_at = @invite_expires_at,
    updated_at = @now, revision = revision + 1
WHERE id = @id;

-- name: RevokeMemberSessions :exec
UPDATE admin_sessions SET revoked_at = @now WHERE member_id = @member_id AND revoked_at IS NULL;

-- name: ClearMemberRoles :many
DELETE FROM backoffice_member_roles WHERE member_id = @member_id RETURNING role_id;

-- name: AddMemberRoles :execrows
INSERT INTO backoffice_member_roles (member_id, role_id)
SELECT @member_id, r.id FROM backoffice_roles r WHERE r.id = ANY(@role_ids::uuid[]) AND r.archived_at IS NULL;

-- name: AccountIsActive :one
SELECT EXISTS (SELECT 1 FROM accounts WHERE id = @id AND status = 'active');
