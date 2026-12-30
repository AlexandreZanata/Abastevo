-- Product-specific rows keep old Pauta and commercial queries safe on rollback.
CREATE TABLE market_pro_usage (
    account_id uuid PRIMARY KEY REFERENCES accounts(id),
    renews_at timestamptz NOT NULL,
    queries bytea[] NOT NULL CHECK (cardinality(queries) <= 10),
    burst_minute bigint NOT NULL,
    burst_count integer NOT NULL CHECK (burst_count BETWEEN 0 AND 30)
);
CREATE TABLE market_pro_orders (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    account_id uuid NOT NULL REFERENCES accounts(id),
    live boolean NOT NULL,
    price text NOT NULL,
    reserved_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    archived boolean NOT NULL DEFAULT false,
    session_digest bytea UNIQUE,
    customer_id text,
    subscription_digest bytea UNIQUE,
    invoice_digest bytea UNIQUE,
    CHECK ((customer_id IS NULL AND subscription_digest IS NULL AND invoice_digest IS NULL)
        OR (customer_id IS NOT NULL AND subscription_digest IS NOT NULL AND invoice_digest IS NOT NULL AND session_digest IS NOT NULL))
);
CREATE UNIQUE INDEX market_pro_current ON market_pro_orders (account_id,live) WHERE NOT archived;
CREATE TABLE market_pro_contracts (
    subscription_digest bytea PRIMARY KEY,
    customer_digest bytea NOT NULL,
    price text NOT NULL,
    state text NOT NULL CHECK (state IN ('processing','active','past_due','cancelled')),
    cancelling boolean NOT NULL,
    observed bigint NOT NULL,
    precedence integer NOT NULL
);
CREATE TABLE market_pro_invoices (
    invoice_digest bytea PRIMARY KEY,
    subscription_digest bytea NOT NULL,
    customer_digest bytea NOT NULL,
    price text NOT NULL,
    initial boolean NOT NULL,
    starts_at timestamptz NOT NULL,
    ends_at timestamptz NOT NULL CHECK (ends_at > starts_at)
);
CREATE INDEX market_pro_invoice_period ON market_pro_invoices(subscription_digest,starts_at DESC);
CREATE TABLE market_pro_intents (
    intent_digest bytea PRIMARY KEY,
    invoice_digest bytea NOT NULL UNIQUE
);
CREATE TABLE market_pro_adjustments (
    intent_digest bytea PRIMARY KEY,
    refunded bigint NOT NULL CHECK (refunded BETWEEN 0 AND 4990),
    disputed boolean NOT NULL,
    dispute_observed bigint NOT NULL,
    dispute_closed boolean NOT NULL
);
CREATE TABLE market_pro_events (
    event_digest bytea PRIMARY KEY,
    payload_digest bytea NOT NULL,
    received_at timestamptz NOT NULL DEFAULT now()
);

-- The subscription check in the account service precedes the erasure
-- transaction. Recheck under the account row lock to cover a racing purchase.
CREATE FUNCTION check_market_pro_on_exit() RETURNS trigger
LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM public.market_pro_orders o
        LEFT JOIN public.market_pro_contracts c ON c.subscription_digest=o.subscription_digest AND c.price=o.price
        WHERE o.account_id=NEW.id AND NOT o.archived AND o.session_digest IS NOT NULL
          AND c.state IS DISTINCT FROM 'cancelled' AND c.cancelling IS NOT TRUE
    ) THEN
        RAISE EXCEPTION 'Stop Mercado Pro renewal before account closure'
          USING ERRCODE='23514', CONSTRAINT='market_pro_renewal_open';
    END IF;
    DELETE FROM public.market_pro_usage WHERE account_id=NEW.id;
    RETURN NEW;
END;
$$;
CREATE TRIGGER account_check_market_pro BEFORE UPDATE OF status ON accounts
FOR EACH ROW WHEN (NEW.status='deleted' AND OLD.status IS DISTINCT FROM NEW.status)
EXECUTE FUNCTION check_market_pro_on_exit();
