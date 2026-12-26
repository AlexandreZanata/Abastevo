-- 000490: optional one-time code of the backoffice (B-BR-BO-60..68). One row
-- per person who started an enrolment; no member means the owner. The secret is
-- sealed with a key that only the server configuration holds, and recovery
-- codes are stored only as SHA-256 of 80 random bits. Additive. Without the key
-- no login reads these tables, but removing a person and the operator's reset
-- still delete from them: the tables and their grants must exist before the
-- release that uses them.
CREATE TABLE admin_second_factors (
    id UUID PRIMARY KEY,
    member_id UUID REFERENCES backoffice_members (id),
    sealed_secret BYTEA NOT NULL CHECK (octet_length(sealed_secret) BETWEEN 29 AND 128),
    created_at TIMESTAMPTZ NOT NULL,
    confirmed_at TIMESTAMPTZ,
    last_used_step BIGINT NOT NULL DEFAULT 0 CHECK (last_used_step >= 0),
    -- Times of the refused codes that still count, at most the limit: at login
    -- and confirmation, and apart from them at disable, so that a session alone
    -- cannot lock the person out of login.
    failed_at TIMESTAMPTZ[] NOT NULL DEFAULT '{}' CHECK (cardinality(failed_at) <= 5),
    disable_failed_at TIMESTAMPTZ[] NOT NULL DEFAULT '{}' CHECK (cardinality(disable_failed_at) <= 5)
);
CREATE UNIQUE INDEX admin_second_factors_person ON admin_second_factors (member_id) NULLS NOT DISTINCT;

CREATE TABLE admin_recovery_codes (
    factor_id UUID NOT NULL REFERENCES admin_second_factors (id) ON DELETE CASCADE,
    code_hash TEXT NOT NULL CHECK (code_hash ~ '^[0-9a-f]{64}$'),
    used_at TIMESTAMPTZ,
    PRIMARY KEY (factor_id, code_hash)
);
