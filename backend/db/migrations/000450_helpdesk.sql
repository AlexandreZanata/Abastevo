-- 000450: helpdesk reports (B-BR-HELP-01…10, ADR-035). A signed account
-- reports a problem and support answers. File bytes live in object storage;
-- a file row that loses its stored object queues the key for removal in the
-- same transaction. Deleting the account removes everything. Additive.
CREATE SEQUENCE helpdesk_report_number;
CREATE TABLE helpdesk_reports (
    id UUID PRIMARY KEY,
    number BIGINT NOT NULL DEFAULT nextval('helpdesk_report_number') UNIQUE,
    account_id UUID NOT NULL REFERENCES accounts (id),
    client_token UUID NOT NULL,
    request_sha256 BYTEA NOT NULL CHECK (octet_length(request_sha256) = 32),
    category TEXT NOT NULL CHECK (category IN
        ('APP_ERROR', 'MAP', 'PRICES', 'ACCOUNT', 'PAYMENT', 'OTHER')),
    subject TEXT NOT NULL CHECK (char_length(subject) BETWEEN 4 AND 120),
    status TEXT NOT NULL CHECK (status IN
        ('WAITING_SUPPORT', 'WAITING_USER', 'RESOLVED', 'CLOSED')),
    app_version TEXT NOT NULL DEFAULT '' CHECK (char_length(app_version) <= 40),
    os_version TEXT NOT NULL DEFAULT '' CHECK (char_length(os_version) <= 40),
    device_model TEXT NOT NULL DEFAULT '' CHECK (char_length(device_model) <= 80),
    message_count INTEGER NOT NULL DEFAULT 0 CHECK (message_count BETWEEN 0 AND 200),
    owner_unread BOOLEAN NOT NULL DEFAULT false,
    created_at TIMESTAMPTZ NOT NULL,
    status_changed_at TIMESTAMPTZ NOT NULL,
    last_message_at TIMESTAMPTZ NOT NULL,
    -- The last message as summaries show it, written with it: a list or a
    -- queue reads no message. Every report starts with its owner's.
    last_message_author TEXT NOT NULL DEFAULT 'OWNER' CHECK (last_message_author IN ('OWNER', 'SUPPORT')),
    last_message_preview TEXT NOT NULL DEFAULT '' CHECK (char_length(last_message_preview) <= 120),
    closed_at TIMESTAMPTZ,
    UNIQUE (id, account_id),
    UNIQUE (account_id, client_token),
    CHECK ((status = 'CLOSED') = (closed_at IS NOT NULL))
);
ALTER SEQUENCE helpdesk_report_number OWNED BY helpdesk_reports.number;
CREATE INDEX helpdesk_reports_owner_idx
    ON helpdesk_reports (account_id, last_message_at DESC, id DESC);
CREATE INDEX helpdesk_reports_created_idx
    ON helpdesk_reports (account_id, created_at);
CREATE INDEX helpdesk_reports_queue_idx
    ON helpdesk_reports (status, status_changed_at, id);
CREATE INDEX helpdesk_reports_quiet_idx
    ON helpdesk_reports (status_changed_at) WHERE status IN ('RESOLVED', 'WAITING_USER');
CREATE INDEX helpdesk_reports_closed_idx
    ON helpdesk_reports (closed_at) WHERE closed_at IS NOT NULL;

CREATE TABLE helpdesk_messages (
    id UUID PRIMARY KEY,
    report_id UUID NOT NULL,
    account_id UUID NOT NULL,
    author TEXT NOT NULL CHECK (author IN ('OWNER', 'SUPPORT')),
    support_subject TEXT NOT NULL DEFAULT '',
    client_token UUID NOT NULL,
    request_sha256 BYTEA NOT NULL CHECK (octet_length(request_sha256) = 32),
    body TEXT NOT NULL CHECK (char_length(body) BETWEEN 1 AND 4000),
    created_at TIMESTAMPTZ NOT NULL,
    FOREIGN KEY (report_id, account_id)
        REFERENCES helpdesk_reports (id, account_id) ON DELETE CASCADE,
    UNIQUE (report_id, author, client_token),
    UNIQUE (id, report_id)
);
CREATE INDEX helpdesk_messages_report_idx ON helpdesk_messages (report_id, created_at, id);
CREATE INDEX helpdesk_messages_owner_idx ON helpdesk_messages (account_id, created_at);
-- A token names one send of its account, on whatever report it was used.
CREATE UNIQUE INDEX helpdesk_messages_token_idx
    ON helpdesk_messages (account_id, client_token) WHERE author = 'OWNER';

CREATE TABLE helpdesk_files (
    id UUID PRIMARY KEY,
    account_id UUID NOT NULL REFERENCES accounts (id),
    report_id UUID,
    message_id UUID,
    client_token UUID NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('PICTURE', 'RECORDING')),
    declared_bytes BIGINT NOT NULL CHECK (declared_bytes BETWEEN 1 AND 20971520),
    declared_sha256 TEXT NOT NULL CHECK (declared_sha256 ~ '^[0-9a-f]{64}$'),
    received_mask BIGINT NOT NULL DEFAULT 0,
    state TEXT NOT NULL CHECK (state IN ('RESERVED', 'UPLOADED', 'READY', 'REFUSED', 'REMOVED')),
    final_key TEXT UNIQUE,
    final_bytes BIGINT NOT NULL DEFAULT 0,
    -- The small copy of a READY picture, stored beside it; NULL without one.
    thumbnail_key TEXT UNIQUE,
    thumbnail_bytes BIGINT NOT NULL DEFAULT 0 CHECK (thumbnail_bytes BETWEEN 0 AND 65536),
    width INTEGER NOT NULL DEFAULT 0,
    height INTEGER NOT NULL DEFAULT 0,
    duration_ms BIGINT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL,
    -- Until when a RESERVED file holds room in the limits of bytes.
    held_until TIMESTAMPTZ NOT NULL,
    UNIQUE (account_id, client_token),
    FOREIGN KEY (report_id, account_id)
        REFERENCES helpdesk_reports (id, account_id) ON DELETE CASCADE,
    FOREIGN KEY (message_id, report_id)
        REFERENCES helpdesk_messages (id, report_id) ON DELETE CASCADE,
    CHECK (message_id IS NULL OR report_id IS NOT NULL),
    CHECK ((state = 'READY') = (final_key IS NOT NULL)),
    CHECK (thumbnail_key IS NULL OR state = 'READY'),
    CHECK ((thumbnail_key IS NULL) = (thumbnail_bytes = 0))
);
CREATE INDEX helpdesk_files_owner_idx ON helpdesk_files (account_id, created_at);
CREATE INDEX helpdesk_files_report_idx ON helpdesk_files (report_id) WHERE report_id IS NOT NULL;
CREATE INDEX helpdesk_files_message_idx ON helpdesk_files (message_id) WHERE message_id IS NOT NULL;
CREATE INDEX helpdesk_files_unused_idx ON helpdesk_files (created_at) WHERE message_id IS NULL;
CREATE INDEX helpdesk_files_age_idx ON helpdesk_files (created_at) WHERE state = 'READY';
-- Parts in the storage that no longer count in any limit.
CREATE INDEX helpdesk_files_lapsed_idx ON helpdesk_files (held_until)
    WHERE message_id IS NULL AND received_mask <> 0 AND state IN ('RESERVED', 'REMOVED');
-- The bytes that count against the budget of all reports.
CREATE INDEX helpdesk_files_held_idx
    ON helpdesk_files (state) INCLUDE (kind, declared_bytes, final_bytes, thumbnail_bytes, held_until)
    WHERE state IN ('RESERVED', 'UPLOADED', 'READY');

-- Stored objects still to be removed. A row carries no account. due_at lies in
-- the future while a job is still writing the object it names.
CREATE TABLE helpdesk_purge (
    object_key TEXT PRIMARY KEY,
    due_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX helpdesk_purge_due_idx ON helpdesk_purge (due_at);

CREATE FUNCTION helpdesk_queue_purge() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $$
BEGIN
    IF OLD.final_key IS NOT NULL
       AND (TG_OP = 'DELETE' OR NEW.final_key IS DISTINCT FROM OLD.final_key) THEN
        INSERT INTO public.helpdesk_purge (object_key) VALUES (OLD.final_key)
        ON CONFLICT (object_key) DO NOTHING;
    END IF;
    IF OLD.thumbnail_key IS NOT NULL
       AND (TG_OP = 'DELETE' OR NEW.thumbnail_key IS DISTINCT FROM OLD.thumbnail_key) THEN
        INSERT INTO public.helpdesk_purge (object_key) VALUES (OLD.thumbnail_key)
        ON CONFLICT (object_key) DO NOTHING;
    END IF;
    RETURN COALESCE(NEW, OLD);
END $$;
REVOKE ALL ON FUNCTION helpdesk_queue_purge() FROM PUBLIC;
CREATE TRIGGER helpdesk_files_purge AFTER UPDATE OF final_key, thumbnail_key OR DELETE ON helpdesk_files
FOR EACH ROW EXECUTE FUNCTION helpdesk_queue_purge();

-- Computer access (B-BR-HELP-08). These are their own credentials: no route
-- outside the helpdesk reads them.
CREATE TABLE helpdesk_web_codes (
    code_sha256 TEXT PRIMARY KEY CHECK (code_sha256 ~ '^[0-9a-f]{64}$'),
    account_id UUID NOT NULL REFERENCES accounts (id),
    created_at TIMESTAMPTZ NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL
);
CREATE UNIQUE INDEX helpdesk_web_codes_owner_idx ON helpdesk_web_codes (account_id);
CREATE INDEX helpdesk_web_codes_expiry_idx ON helpdesk_web_codes (expires_at);
CREATE TABLE helpdesk_web_sessions (
    token_sha256 TEXT PRIMARY KEY CHECK (token_sha256 ~ '^[0-9a-f]{64}$'),
    account_id UUID NOT NULL REFERENCES accounts (id),
    created_at TIMESTAMPTZ NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX helpdesk_web_sessions_owner_idx ON helpdesk_web_sessions (account_id);
CREATE INDEX helpdesk_web_sessions_expiry_idx ON helpdesk_web_sessions (expires_at);

-- Runs as the owner of the tables, so deleting an account needs no privilege
-- on them. Suspension ends computer access; deletion also removes the reports.
CREATE FUNCTION helpdesk_close_owner() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $$
BEGIN
    DELETE FROM public.helpdesk_web_codes WHERE account_id = NEW.id;
    DELETE FROM public.helpdesk_web_sessions WHERE account_id = NEW.id;
    IF NEW.status = 'deleted' THEN
        DELETE FROM public.helpdesk_files WHERE account_id = NEW.id;
        DELETE FROM public.helpdesk_reports WHERE account_id = NEW.id;
    END IF;
    RETURN NEW;
END $$;
REVOKE ALL ON FUNCTION helpdesk_close_owner() FROM PUBLIC;
CREATE TRIGGER helpdesk_accounts_close AFTER UPDATE OF status ON accounts
FOR EACH ROW WHEN (NEW.status <> 'active' AND OLD.status IS DISTINCT FROM NEW.status)
EXECUTE FUNCTION helpdesk_close_owner();

-- Signing out everywhere leaves no live session family; computer access ends
-- with it, whichever path revoked the last one (B-BR-HELP-08).
CREATE FUNCTION helpdesk_signed_out() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM public.account_session_families f
                   WHERE f.account_id = NEW.account_id AND f.revoked_at IS NULL) THEN
        DELETE FROM public.helpdesk_web_codes WHERE account_id = NEW.account_id;
        DELETE FROM public.helpdesk_web_sessions WHERE account_id = NEW.account_id;
    END IF;
    RETURN NULL;
END $$;
REVOKE ALL ON FUNCTION helpdesk_signed_out() FROM PUBLIC;
CREATE TRIGGER helpdesk_families_signed_out AFTER UPDATE OF revoked_at ON account_session_families
FOR EACH ROW WHEN (OLD.revoked_at IS NULL AND NEW.revoked_at IS NOT NULL)
EXECUTE FUNCTION helpdesk_signed_out();
