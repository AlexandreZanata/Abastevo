-- Opaque records for real Pauta payments that could not be assigned.
-- Immutable case evidence. Resolution is derived from signed Stripe facts.
CREATE TABLE pauta_link_exceptions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    live boolean NOT NULL,
    reason text NOT NULL CHECK (reason IN
        ('MISSING_REFERENCE','UNBOUND_REFERENCE','DUPLICATE_PURCHASE','PROTECTED_BINDING')),
    session_digest bytea NOT NULL UNIQUE CHECK (octet_length(session_digest) = 32),
    subscription_digest bytea NOT NULL CHECK (octet_length(subscription_digest) = 32),
    customer_digest bytea NOT NULL CHECK (octet_length(customer_digest) = 32),
    invoice_digest bytea NOT NULL CHECK (octet_length(invoice_digest) = 32),
    event_digest bytea NOT NULL UNIQUE REFERENCES pauta_stripe_events(event_digest),
    occurred_at timestamptz NOT NULL,
    recorded_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
REVOKE ALL ON pauta_link_exceptions FROM PUBLIC;
