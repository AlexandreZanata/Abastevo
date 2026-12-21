-- 000326: Abastevo Commercial Data API foundation (ADR-030).
-- Additive and isolated from public free tables, Revendas and fleet pilot orgs.
-- Key terms are immutable; usage counters are sharded to avoid single-row locks;
-- billing follows the zero-API-key-in-pod Stripe Payment Link ledger.

CREATE TABLE commercial_api_plans (
    plan_code TEXT PRIMARY KEY CHECK (plan_code IN ('developer', 'starter', 'business', 'scale')),
    display_name TEXT NOT NULL CHECK (octet_length(display_name) BETWEEN 1 AND 80),
    monthly_calls BIGINT NOT NULL CHECK (monthly_calls > 0),
    price_centavos BIGINT NOT NULL CHECK (price_centavos >= 0),
    rate_limit_per_min INTEGER NOT NULL CHECK (rate_limit_per_min > 0),
    burst INTEGER NOT NULL CHECK (burst > 0),
    history_months INTEGER CHECK (history_months IS NULL OR history_months > 0),
    history_weeks INTEGER CHECK (history_weeks IS NULL OR history_weeks > 0),
    max_active_keys INTEGER NOT NULL CHECK (max_active_keys > 0),
    ip_allowlist_enabled BOOLEAN NOT NULL DEFAULT false,
    CHECK (history_months IS NULL OR history_weeks IS NULL)
);

INSERT INTO commercial_api_plans (
    plan_code, display_name, monthly_calls, price_centavos,
    rate_limit_per_min, burst, history_months, history_weeks,
    max_active_keys, ip_allowlist_enabled
) VALUES
    ('developer', 'Desenvolvedor',   1000,     0,   10,   5, NULL,    4,  2, false),
    ('starter',   'Starter',        25000,  9990,   60,  15,    6, NULL,  5, false),
    ('business',  'Business',      150000, 29990,  300,  60,   24, NULL, 15, true),
    ('scale',     'Scale',        1000000, 99990, 1200, 200, NULL, NULL, 50, true);

CREATE FUNCTION commercial_api_immutable() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog AS $$
BEGIN
    RAISE EXCEPTION USING ERRCODE = '55000', MESSAGE = 'commercial API immutable record';
END $$;

CREATE TRIGGER commercial_api_plans_immutable
    BEFORE UPDATE OR DELETE OR TRUNCATE ON commercial_api_plans
    FOR EACH STATEMENT EXECUTE FUNCTION commercial_api_immutable();

CREATE TABLE commercial_api_workspaces (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    account_id UUID NOT NULL REFERENCES accounts(id),
    name TEXT NOT NULL CHECK (octet_length(name) BETWEEN 2 AND 120 AND name = btrim(name)),
    cnpj TEXT CHECK (cnpj IS NULL OR cnpj ~ '^[0-9]{14}$'),
    use_case TEXT NOT NULL DEFAULT '' CHECK (octet_length(use_case) <= 64),
    state TEXT NOT NULL DEFAULT 'ACTIVE' CHECK (state IN ('ACTIVE', 'SUSPENDED', 'CLOSED')),
    pilot_plan_code TEXT REFERENCES commercial_api_plans(plan_code),
    pilot_until TIMESTAMPTZ,
    term_start TIMESTAMPTZ NOT NULL,
    term_end TIMESTAMPTZ NOT NULL CHECK (term_end > term_start),
    created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    CHECK ((pilot_plan_code IS NULL) = (pilot_until IS NULL))
);

CREATE UNIQUE INDEX commercial_api_one_active_workspace
    ON commercial_api_workspaces (account_id)
    WHERE state <> 'CLOSED';

CREATE TABLE commercial_api_terms_acceptances (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    account_id UUID NOT NULL REFERENCES accounts(id),
    workspace_id UUID NOT NULL REFERENCES commercial_api_workspaces(id),
    terms_version TEXT NOT NULL CHECK (octet_length(terms_version) BETWEEN 1 AND 64),
    terms_sha256 TEXT NOT NULL CHECK (terms_sha256 ~ '^[a-f0-9]{64}$'),
    accepted_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (workspace_id, terms_version)
);

CREATE TRIGGER commercial_api_terms_immutable
    BEFORE UPDATE OR DELETE OR TRUNCATE ON commercial_api_terms_acceptances
    FOR EACH STATEMENT EXECUTE FUNCTION commercial_api_immutable();

CREATE TABLE commercial_api_keys (
    id UUID PRIMARY KEY,
    workspace_id UUID NOT NULL REFERENCES commercial_api_workspaces(id),
    family_id UUID NOT NULL,
    label TEXT NOT NULL CHECK (octet_length(label) BETWEEN 1 AND 100 AND label = btrim(label)),
    scopes TEXT[] NOT NULL CHECK (
        cardinality(scopes) >= 1
        AND array_position(scopes, NULL) IS NULL
        AND scopes <@ ARRAY['stations.read','prices.read','history.read','usage.read','regional.read']::text[]
    ),
    verifier TEXT NOT NULL CHECK (verifier ~ '^[a-f0-9]{64}$'),
    ip_allowlist TEXT[] NOT NULL DEFAULT '{}' CHECK (array_position(ip_allowlist, NULL) IS NULL),
    state TEXT NOT NULL CHECK (state IN ('ACTIVE', 'ROTATING', 'REVOKED')),
    revision BIGINT NOT NULL DEFAULT 1 CHECK (revision > 0),
    issued_at TIMESTAMPTZ NOT NULL CHECK (isfinite(issued_at)),
    expires_at TIMESTAMPTZ NOT NULL CHECK (isfinite(expires_at) AND expires_at > issued_at),
    overlap_until TIMESTAMPTZ,
    replacement_id UUID REFERENCES commercial_api_keys(id),
    revoked_at TIMESTAMPTZ,
    CHECK (replacement_id IS NULL OR replacement_id <> id),
    CHECK (
        (overlap_until IS NULL AND replacement_id IS NULL)
        OR (overlap_until IS NOT NULL AND replacement_id IS NOT NULL AND overlap_until <= expires_at)
    ),
    CHECK ((state = 'REVOKED') = (revoked_at IS NOT NULL))
);

CREATE INDEX commercial_api_keys_workspace_idx
    ON commercial_api_keys (workspace_id, issued_at DESC);

CREATE UNIQUE INDEX commercial_api_keys_one_rotation_parent
    ON commercial_api_keys (workspace_id, replacement_id)
    WHERE replacement_id IS NOT NULL;

CREATE FUNCTION commercial_api_key_protect_terms() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog AS $$
BEGIN
    IF (NEW.id, NEW.workspace_id, NEW.family_id, NEW.label, NEW.scopes, NEW.verifier, NEW.issued_at, NEW.expires_at)
       IS DISTINCT FROM
       (OLD.id, OLD.workspace_id, OLD.family_id, OLD.label, OLD.scopes, OLD.verifier, OLD.issued_at, OLD.expires_at)
       OR NEW.revision <> OLD.revision + 1 THEN
        RAISE EXCEPTION USING ERRCODE = '23514', MESSAGE = 'immutable commercial API key terms';
    END IF;
    IF NOT (
        (OLD.state = 'ACTIVE' AND NEW.state = 'ACTIVE' AND NEW.ip_allowlist IS DISTINCT FROM OLD.ip_allowlist)
        OR (OLD.state = 'ACTIVE' AND NEW.state IN ('ROTATING', 'REVOKED'))
        OR (OLD.state = 'ROTATING' AND NEW.state = 'REVOKED'
            AND NEW.overlap_until = OLD.overlap_until
            AND NEW.replacement_id = OLD.replacement_id)
    ) THEN
        RAISE EXCEPTION USING ERRCODE = '23514', MESSAGE = 'invalid commercial API key transition';
    END IF;
    RETURN NEW;
END $$;

CREATE TRIGGER commercial_api_key_terms
    BEFORE UPDATE ON commercial_api_keys
    FOR EACH ROW EXECUTE FUNCTION commercial_api_key_protect_terms();

CREATE TRIGGER commercial_api_keys_no_delete
    BEFORE DELETE OR TRUNCATE ON commercial_api_keys
    FOR EACH STATEMENT EXECUTE FUNCTION commercial_api_immutable();

CREATE TABLE commercial_api_key_activity (
    key_id UUID PRIMARY KEY REFERENCES commercial_api_keys(id),
    last_used_at TIMESTAMPTZ NOT NULL CHECK (isfinite(last_used_at))
);

-- Sharded lock-free monthly counters (16 shards eliminate hot-row contention).
CREATE TABLE commercial_api_usage_buckets (
    workspace_id UUID NOT NULL REFERENCES commercial_api_workspaces(id),
    term_start TIMESTAMPTZ NOT NULL CHECK (isfinite(term_start)),
    shard SMALLINT NOT NULL CHECK (shard BETWEEN 0 AND 15),
    calls BIGINT NOT NULL DEFAULT 0 CHECK (calls >= 0),
    PRIMARY KEY (workspace_id, term_start, shard)
);

-- Daily aggregates with zero PII and zero coordinates.
CREATE TABLE commercial_api_usage_daily (
    workspace_id UUID NOT NULL REFERENCES commercial_api_workspaces(id),
    term_start TIMESTAMPTZ NOT NULL CHECK (isfinite(term_start)),
    day DATE NOT NULL,
    endpoint_group TEXT NOT NULL CHECK (octet_length(endpoint_group) BETWEEN 1 AND 32),
    status_class TEXT NOT NULL CHECK (status_class IN ('2xx', '304', '4xx', '429', '5xx')),
    calls BIGINT NOT NULL DEFAULT 0 CHECK (calls >= 0),
    PRIMARY KEY (workspace_id, term_start, day, endpoint_group, status_class)
);

CREATE TABLE commercial_api_alerts (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL REFERENCES commercial_api_workspaces(id),
    term_start TIMESTAMPTZ NOT NULL CHECK (isfinite(term_start)),
    kind TEXT NOT NULL CHECK (kind IN ('quota_80', 'quota_100', 'key_expiring_14d', 'key_expiring_3d', 'key_expiring_1d', 'anp_week_published')),
    reference_key TEXT NOT NULL CHECK (octet_length(reference_key) BETWEEN 1 AND 128),
    created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (workspace_id, term_start, kind, reference_key)
);

-- Stripe Payment Link billing ledger (zero API key inside pod, scoped commercial_api).
CREATE TABLE commercial_api_checkouts (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL REFERENCES commercial_api_workspaces(id),
    account_id UUID NOT NULL REFERENCES accounts(id),
    live BOOLEAN NOT NULL,
    plan_code TEXT NOT NULL CHECK (plan_code IN ('starter', 'business', 'scale')),
    price_id TEXT NOT NULL,
    payment_link TEXT NOT NULL,
    reserved_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    session_digest BYTEA UNIQUE,
    customer_digest BYTEA,
    subscription_digest BYTEA UNIQUE,
    initial_invoice_digest BYTEA UNIQUE,
    archived BOOLEAN NOT NULL DEFAULT false,
    CHECK (num_nonnulls(session_digest, customer_digest, subscription_digest, initial_invoice_digest) IN (0, 4))
);

CREATE UNIQUE INDEX commercial_api_one_open_checkout
    ON commercial_api_checkouts (workspace_id, live)
    WHERE NOT archived;

CREATE TABLE commercial_api_contracts (
    subscription_digest BYTEA PRIMARY KEY,
    customer_digest BYTEA NOT NULL,
    price_id TEXT NOT NULL,
    plan_code TEXT NOT NULL CHECK (plan_code IN ('starter', 'business', 'scale')),
    state TEXT NOT NULL CHECK (state IN ('active', 'past_due', 'cancelled', 'processing')),
    cancelling BOOLEAN NOT NULL,
    observed BIGINT NOT NULL,
    precedence INTEGER NOT NULL
);

CREATE TABLE commercial_api_invoices (
    invoice_digest BYTEA PRIMARY KEY,
    subscription_digest BYTEA NOT NULL,
    customer_digest BYTEA NOT NULL,
    price_id TEXT NOT NULL,
    initial BOOLEAN NOT NULL,
    starts_at TIMESTAMPTZ NOT NULL,
    ends_at TIMESTAMPTZ NOT NULL,
    paid_at TIMESTAMPTZ NOT NULL,
    CHECK (ends_at > starts_at AND ends_at - starts_at <= interval '32 days'),
    UNIQUE (subscription_digest, starts_at)
);

CREATE TABLE commercial_api_intents (
    intent_digest BYTEA PRIMARY KEY,
    invoice_digest BYTEA NOT NULL UNIQUE
);

CREATE TABLE commercial_api_reversals (
    intent_digest BYTEA PRIMARY KEY,
    refunded BIGINT NOT NULL DEFAULT 0 CHECK (refunded BETWEEN 0 AND 99990),
    disputed BOOLEAN NOT NULL DEFAULT false,
    dispute_observed BIGINT NOT NULL DEFAULT 0,
    dispute_closed BOOLEAN NOT NULL DEFAULT false
);

CREATE TABLE commercial_api_paid_terms (
    invoice_digest BYTEA PRIMARY KEY REFERENCES commercial_api_invoices(invoice_digest),
    checkout_id UUID NOT NULL REFERENCES commercial_api_checkouts(id),
    intent_digest BYTEA NOT NULL UNIQUE REFERENCES commercial_api_intents(intent_digest) ON UPDATE CASCADE,
    plan_code TEXT NOT NULL CHECK (plan_code IN ('starter', 'business', 'scale')),
    amount BIGINT NOT NULL CHECK (
        (plan_code = 'starter' AND amount = 9990)
        OR (plan_code = 'business' AND amount = 29990)
        OR (plan_code = 'scale' AND amount = 99990)
    ),
    refunded BIGINT NOT NULL DEFAULT 0 CHECK (refunded BETWEEN 0 AND amount)
);

CREATE INDEX commercial_api_terms_checkout ON commercial_api_paid_terms (checkout_id);

CREATE TABLE commercial_api_stripe_events (
    event_digest BYTEA PRIMARY KEY,
    payload_digest BYTEA NOT NULL,
    recorded_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);

CREATE TABLE commercial_api_link_exceptions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    live BOOLEAN NOT NULL,
    reason TEXT NOT NULL CHECK (reason IN (
        'MISSING_REFERENCE', 'UNBOUND_REFERENCE', 'DUPLICATE_PURCHASE', 'PROTECTED_BINDING', 'UNKNOWN_PRICE'
    )),
    session_digest BYTEA NOT NULL UNIQUE CHECK (octet_length(session_digest) = 32),
    subscription_digest BYTEA NOT NULL CHECK (octet_length(subscription_digest) = 32),
    customer_digest BYTEA NOT NULL CHECK (octet_length(customer_digest) = 32),
    invoice_digest BYTEA NOT NULL CHECK (octet_length(invoice_digest) = 32),
    event_digest BYTEA NOT NULL UNIQUE REFERENCES commercial_api_stripe_events(event_digest),
    occurred_at TIMESTAMPTZ NOT NULL,
    recorded_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);

-- Guard account deletion while a paid commercial API renewal stays active,
-- and close workspaces / revoke keys automatically when account deletion passes.
CREATE FUNCTION check_commercial_api_on_account_exit() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog AS $$
BEGIN
    IF EXISTS (
        SELECT 1
        FROM public.commercial_api_checkouts p
        LEFT JOIN public.commercial_api_contracts c
          ON c.subscription_digest = p.subscription_digest
         AND c.customer_digest = p.customer_digest
         AND c.price_id = p.price_id
        WHERE p.account_id = NEW.id
          AND NOT p.archived
          AND p.subscription_digest IS NOT NULL
          AND c.state IS DISTINCT FROM 'cancelled'
          AND c.cancelling IS NOT TRUE
    ) THEN
        RAISE EXCEPTION 'Cancel Abastevo API renewal before account closure'
            USING ERRCODE = '23514', CONSTRAINT = 'commercial_api_renewal_open';
    END IF;
    UPDATE public.commercial_api_keys k
       SET state = 'REVOKED', revision = k.revision + 1, revoked_at = clock_timestamp()
      FROM public.commercial_api_workspaces w
     WHERE k.workspace_id = w.id AND w.account_id = NEW.id AND k.state <> 'REVOKED';
    UPDATE public.commercial_api_workspaces
       SET state = 'CLOSED', updated_at = clock_timestamp()
     WHERE account_id = NEW.id AND state <> 'CLOSED';
    RETURN NEW;
END $$;

CREATE TRIGGER account_check_commercial_api_exit
    BEFORE UPDATE OF status ON accounts
    FOR EACH ROW
    WHEN (NEW.status = 'deleted' AND OLD.status IS DISTINCT FROM NEW.status)
    EXECUTE FUNCTION check_commercial_api_on_account_exit();

REVOKE ALL ON
    commercial_api_plans,
    commercial_api_workspaces,
    commercial_api_terms_acceptances,
    commercial_api_keys,
    commercial_api_key_activity,
    commercial_api_usage_buckets,
    commercial_api_usage_daily,
    commercial_api_alerts,
    commercial_api_checkouts,
    commercial_api_contracts,
    commercial_api_invoices,
    commercial_api_intents,
    commercial_api_reversals,
    commercial_api_paid_terms,
    commercial_api_stripe_events,
    commercial_api_link_exceptions
FROM PUBLIC;
