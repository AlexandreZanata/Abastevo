-- Signed Stripe snapshots can arrive in any order. Only a Revendas Payment
-- Link completion binds their subscription to an authenticated account.
CREATE TABLE revendas_checkouts (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    account_id uuid NOT NULL REFERENCES accounts (id),
    live boolean NOT NULL,
    price text NOT NULL,
    payment_link text NOT NULL,
    reserved_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    session_digest bytea UNIQUE,
    customer_digest bytea,
    subscription_digest bytea UNIQUE,
    initial_invoice_digest bytea UNIQUE,
    archived boolean NOT NULL DEFAULT false,
    CHECK (num_nonnulls(session_digest,customer_digest,subscription_digest,initial_invoice_digest) IN (0,4))
);
CREATE UNIQUE INDEX revendas_one_open_checkout ON revendas_checkouts (account_id,live)
    WHERE NOT archived;
CREATE TABLE revendas_contracts (
    subscription_digest bytea PRIMARY KEY,
    customer_digest bytea NOT NULL,
    price text NOT NULL,
    state text NOT NULL CHECK (state IN ('active','past_due','cancelled','processing')),
    cancelling boolean NOT NULL,
    observed bigint NOT NULL,
    precedence integer NOT NULL
);
CREATE TABLE revendas_invoices (
    invoice_digest bytea PRIMARY KEY,
    subscription_digest bytea NOT NULL,
    customer_digest bytea NOT NULL,
    price text NOT NULL,
    initial boolean NOT NULL,
    starts_at timestamptz NOT NULL,
    ends_at timestamptz NOT NULL,
    paid_at timestamptz NOT NULL,
    CHECK (ends_at > starts_at AND ends_at - starts_at <= interval '32 days'),
    UNIQUE (subscription_digest, starts_at)
);
-- These two facts can precede every scoped event. Persist only
-- domain-separated hashes for high-entropy Stripe identifiers.
CREATE TABLE revendas_intents (
    intent_digest bytea PRIMARY KEY,
    invoice_digest bytea NOT NULL UNIQUE
);
CREATE TABLE revendas_reversals (
    intent_digest bytea PRIMARY KEY,
    refunded bigint NOT NULL DEFAULT 0 CHECK (refunded BETWEEN 0 AND 7990),
    disputed boolean NOT NULL DEFAULT false,
    dispute_observed bigint NOT NULL DEFAULT 0,
    dispute_closed boolean NOT NULL DEFAULT false
);
CREATE TABLE revendas_paid_terms (
    invoice_digest bytea PRIMARY KEY REFERENCES revendas_invoices (invoice_digest),
    checkout_id uuid NOT NULL REFERENCES revendas_checkouts (id),
    intent_digest bytea NOT NULL UNIQUE REFERENCES revendas_intents (intent_digest),
    amount bigint NOT NULL CHECK (amount = 7990),
    refunded bigint NOT NULL DEFAULT 0 CHECK (refunded BETWEEN 0 AND amount)
);
CREATE INDEX revendas_terms_checkout ON revendas_paid_terms (checkout_id);
CREATE TABLE revendas_stripe_events (
    event_digest bytea PRIMARY KEY,
    payload_digest bytea NOT NULL,
    recorded_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
-- Opaque records for real Revendas payments that could not be assigned.
-- Immutable case evidence. Resolution is derived from signed Stripe facts.
CREATE TABLE revendas_link_exceptions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    live boolean NOT NULL,
    reason text NOT NULL CHECK (reason IN
        ('MISSING_REFERENCE','UNBOUND_REFERENCE','DUPLICATE_PURCHASE','PROTECTED_BINDING')),
    session_digest bytea NOT NULL UNIQUE CHECK (octet_length(session_digest) = 32),
    subscription_digest bytea NOT NULL CHECK (octet_length(subscription_digest) = 32),
    customer_digest bytea NOT NULL CHECK (octet_length(customer_digest) = 32),
    invoice_digest bytea NOT NULL CHECK (octet_length(invoice_digest) = 32),
    event_digest bytea NOT NULL UNIQUE REFERENCES revendas_stripe_events(event_digest),
    occurred_at timestamptz NOT NULL,
    recorded_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
REVOKE ALL ON revendas_link_exceptions FROM PUBLIC;
-- The portal check and the final account update are separate transactions.
-- Recheck under the account row lock. LinkCheckout needs a shared lock on
-- that same active account, so a late payment goes to the exception queue.
CREATE FUNCTION check_revendas_renewal_on_exit() RETURNS trigger
LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
    IF EXISTS (
        SELECT 1
        FROM public.revendas_checkouts p
        LEFT JOIN public.revendas_contracts c
          ON c.subscription_digest = p.subscription_digest
         AND c.customer_digest = p.customer_digest AND c.price = p.price
        WHERE p.account_id = NEW.id AND NOT p.archived
          AND p.subscription_digest IS NOT NULL
          AND c.state IS DISTINCT FROM 'cancelled' AND c.cancelling IS NOT TRUE
    ) THEN
        RAISE EXCEPTION 'Stop Revendas renewal before account closure'
          USING ERRCODE = '23514', CONSTRAINT = 'revendas_renewal_open';
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER account_check_revendas_renewal BEFORE UPDATE OF status ON accounts
FOR EACH ROW WHEN (NEW.status = 'deleted' AND OLD.status IS DISTINCT FROM NEW.status)
EXECUTE FUNCTION check_revendas_renewal_on_exit();
