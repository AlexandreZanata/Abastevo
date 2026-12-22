-- Signed Stripe snapshots can arrive in any order. Only a Pauta Payment
-- Link completion binds their subscription to an authenticated account.
CREATE TABLE pauta_checkouts (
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
CREATE UNIQUE INDEX pauta_one_open_checkout ON pauta_checkouts (account_id,live)
    WHERE NOT archived;
CREATE TABLE pauta_contracts (
    subscription_digest bytea PRIMARY KEY,
    customer_digest bytea NOT NULL,
    price text NOT NULL,
    state text NOT NULL CHECK (state IN ('active','past_due','cancelled','processing')),
    cancelling boolean NOT NULL,
    observed bigint NOT NULL,
    precedence integer NOT NULL
);
CREATE TABLE pauta_invoices (
    invoice_digest bytea PRIMARY KEY,
    invoice text NOT NULL UNIQUE,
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
CREATE TABLE pauta_intents (
    intent_digest bytea PRIMARY KEY,
    invoice_digest bytea NOT NULL UNIQUE
);
CREATE TABLE pauta_reversals (
    intent_digest bytea PRIMARY KEY,
    refunded bigint NOT NULL DEFAULT 0 CHECK (refunded BETWEEN 0 AND 4990),
    disputed boolean NOT NULL DEFAULT false,
    dispute_observed bigint NOT NULL DEFAULT 0,
    dispute_closed boolean NOT NULL DEFAULT false
);
CREATE TABLE pauta_paid_terms (
    invoice_digest bytea PRIMARY KEY REFERENCES pauta_invoices (invoice_digest),
    checkout_id uuid NOT NULL REFERENCES pauta_checkouts (id),
    intent_digest bytea NOT NULL UNIQUE REFERENCES pauta_intents (intent_digest),
    amount bigint NOT NULL CHECK (amount = 4990),
    refunded bigint NOT NULL DEFAULT 0 CHECK (refunded BETWEEN 0 AND amount)
);
CREATE INDEX pauta_terms_checkout ON pauta_paid_terms (checkout_id);
CREATE TABLE pauta_stripe_events (
    event_digest bytea PRIMARY KEY,
    payload_digest bytea NOT NULL,
    recorded_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
