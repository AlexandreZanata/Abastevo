-- 000420: account data export (B-BR-EXP-01…10). One request per row and the
-- document in parts, so neither the builder nor a download holds it whole.
-- Deleting the account removes both in the deleting transaction. Additive.
CREATE TABLE account_export_requests (
    id UUID PRIMARY KEY,
    account_id UUID NOT NULL REFERENCES accounts (id),
    status TEXT NOT NULL CONSTRAINT account_export_requests_status_check
        CHECK (status IN ('REQUESTED', 'READY', 'FAILED')),
    attempt UUID,
    sha256 TEXT NOT NULL DEFAULT '',
    size_bytes BIGINT NOT NULL DEFAULT 0,
    chunk_count INTEGER NOT NULL DEFAULT 0,
    requested_at TIMESTAMPTZ NOT NULL,
    ready_at TIMESTAMPTZ,
    expires_at TIMESTAMPTZ
);
CREATE UNIQUE INDEX account_export_requests_open_idx
    ON account_export_requests (account_id) WHERE status = 'REQUESTED';
CREATE INDEX account_export_requests_owner_idx
    ON account_export_requests (account_id, requested_at DESC, id DESC);
CREATE INDEX account_export_requests_age_idx
    ON account_export_requests (requested_at);
CREATE INDEX account_export_requests_expiry_idx
    ON account_export_requests (expires_at) WHERE status = 'READY' AND chunk_count > 0;
CREATE TABLE account_export_chunks (
    request_id UUID NOT NULL REFERENCES account_export_requests (id) ON DELETE CASCADE,
    attempt UUID NOT NULL,
    seq INTEGER NOT NULL CONSTRAINT account_export_chunks_seq_check CHECK (seq >= 0),
    body BYTEA NOT NULL CONSTRAINT account_export_chunks_body_check
        CHECK (octet_length(body) BETWEEN 1 AND 262144),
    PRIMARY KEY (request_id, attempt, seq)
);
-- The export reads recovery audit by owner.
CREATE INDEX account_recovery_audit_owner_idx
    ON account_recovery_audit (account_id, occurred_at, id);
-- and, to tell whether a contributor identity changed hands, the binding audit
-- by contributor.
CREATE INDEX account_binding_audit_contributor_idx
    ON account_binding_audit (contributor_id);
-- Definer rights: every path that deletes an account removes the export,
-- whatever its role may touch.
CREATE FUNCTION account_export_erase_deleted_owner() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $$
BEGIN
    DELETE FROM public.account_export_requests WHERE account_id = NEW.id;
    RETURN NEW;
END $$;
REVOKE ALL ON FUNCTION account_export_erase_deleted_owner() FROM PUBLIC;
CREATE TRIGGER account_export_owner_erasure AFTER UPDATE OF status ON accounts
FOR EACH ROW WHEN (NEW.status = 'deleted' AND OLD.status IS DISTINCT FROM NEW.status)
EXECUTE FUNCTION account_export_erase_deleted_owner();
