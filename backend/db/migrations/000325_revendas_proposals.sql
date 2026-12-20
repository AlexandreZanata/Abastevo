-- A brand identifies a paid period, never a buyer. Link IDs are random
-- capabilities and separate from the account and Stripe identifiers.
CREATE TABLE revendas_brands (
    account_id uuid NOT NULL REFERENCES accounts(id),
    live boolean NOT NULL,
    starts_at timestamptz NOT NULL,
    brand text NOT NULL CHECK (char_length(brand) BETWEEN 2 AND 50),
    PRIMARY KEY(account_id, live, starts_at)
);

CREATE TABLE revendas_proposals (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    account_id uuid NOT NULL,
    live boolean NOT NULL,
    starts_at timestamptz NOT NULL,
    comparison jsonb NOT NULL CHECK (jsonb_typeof(comparison) = 'object'
        AND octet_length(comparison::text) <= 4096),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    expires_at timestamptz NOT NULL DEFAULT (clock_timestamp() + interval '2160 hours'),
    FOREIGN KEY (account_id, live, starts_at)
        REFERENCES revendas_brands(account_id, live, starts_at) ON DELETE CASCADE,
    CHECK (expires_at > created_at)
);
CREATE INDEX revendas_recent ON revendas_proposals(account_id,live,created_at DESC,id);
CREATE INDEX revendas_expiry ON revendas_proposals(expires_at);
CREATE FUNCTION revendas_delete_publications() RETURNS trigger
LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
    DELETE FROM public.revendas_brands WHERE account_id=NEW.id;
    RETURN NEW;
END $$;
CREATE TRIGGER revendas_erase AFTER UPDATE OF status ON accounts
FOR EACH ROW WHEN (NEW.status='deleted') EXECUTE FUNCTION revendas_delete_publications();
