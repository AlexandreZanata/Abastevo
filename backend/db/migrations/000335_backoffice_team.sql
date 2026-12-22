-- 000335: people and roles of the backoffice (B-BR-BO-01..11).
-- A role names permissions of the catalog in code; a person holds roles and
-- one personal key. Only SHA-256 digests of 256-bit random values are stored.
-- A session of a person points at them, so every request reads their current
-- state. Additive: sessions without a person are the owner's.
CREATE TABLE backoffice_roles (
    id UUID PRIMARY KEY,
    name TEXT NOT NULL CHECK (char_length(name) BETWEEN 2 AND 60),
    permissions TEXT[] NOT NULL CHECK (cardinality(permissions) BETWEEN 1 AND 32
        AND array_position(permissions, NULL) IS NULL),
    revision INTEGER NOT NULL DEFAULT 1 CHECK (revision > 0),
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    archived_at TIMESTAMPTZ
);
CREATE UNIQUE INDEX backoffice_roles_name ON backoffice_roles (lower(name)) WHERE archived_at IS NULL;

CREATE TABLE backoffice_members (
    id UUID PRIMARY KEY,
    name TEXT NOT NULL CHECK (char_length(name) BETWEEN 2 AND 60),
    account_id UUID REFERENCES accounts (id) ON DELETE SET NULL,
    state TEXT NOT NULL CHECK (state IN ('INVITED', 'ACTIVE', 'SUSPENDED', 'REMOVED')),
    key_hash TEXT UNIQUE CHECK (key_hash ~ '^[0-9a-f]{64}$'),
    invite_hash TEXT UNIQUE CHECK (invite_hash ~ '^[0-9a-f]{64}$'),
    invite_expires_at TIMESTAMPTZ,
    access_until TIMESTAMPTZ,
    revision INTEGER NOT NULL DEFAULT 1 CHECK (revision > 0),
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    activated_at TIMESTAMPTZ,
    last_login_at TIMESTAMPTZ,
    CONSTRAINT backoffice_members_invite CHECK ((invite_hash IS NULL) = (invite_expires_at IS NULL)),
    CONSTRAINT backoffice_members_secrets CHECK (
        (state = 'INVITED' AND key_hash IS NULL AND invite_hash IS NOT NULL) OR
        (state IN ('ACTIVE', 'SUSPENDED') AND key_hash IS NOT NULL AND invite_hash IS NULL) OR
        (state = 'REMOVED' AND key_hash IS NULL AND invite_hash IS NULL)
    )
);
CREATE UNIQUE INDEX backoffice_members_account ON backoffice_members (account_id)
    WHERE account_id IS NOT NULL AND state <> 'REMOVED';

CREATE TABLE backoffice_member_roles (
    member_id UUID NOT NULL REFERENCES backoffice_members (id),
    role_id UUID NOT NULL REFERENCES backoffice_roles (id),
    PRIMARY KEY (member_id, role_id)
);
CREATE INDEX backoffice_member_roles_role ON backoffice_member_roles (role_id);

ALTER TABLE admin_sessions ADD COLUMN member_id UUID REFERENCES backoffice_members (id);
CREATE INDEX admin_sessions_member ON admin_sessions (member_id) WHERE member_id IS NOT NULL AND revoked_at IS NULL;
