-- 000322: rewarded ads earn time-limited Premium (B-BR-ADS-01..11,
-- docs/product/payments/rewarded-ads.md). A signed-in account receives a
-- one-time ticket before an ad; a verified AdMob server-side verification
-- callback credits it at most once. The AdMob transaction ID is kept only as
-- a SHA-256 digest, so a repeated callback never credits twice. The balance
-- holds the account's ad-earned end. Nothing here identifies a device or a
-- place. Account deletion erases both tables in the deleting transaction.
-- Additive and append-only.
CREATE TABLE premium_ad_tickets (
    id UUID PRIMARY KEY,
    account_id UUID NOT NULL REFERENCES accounts (id),
    operation_id UUID NOT NULL,
    issued_at TIMESTAMPTZ NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    state TEXT NOT NULL CONSTRAINT premium_ad_tickets_state_check
        CHECK (state IN ('open', 'credited', 'refused')),
    transaction_digest TEXT CONSTRAINT premium_ad_tickets_digest_check
        CHECK (transaction_digest ~ '^[0-9a-f]{64}$'),
    settled_at TIMESTAMPTZ,
    credited_day DATE,
    credited_minutes INTEGER NOT NULL DEFAULT 0 CONSTRAINT premium_ad_tickets_minutes_check
        CHECK (credited_minutes BETWEEN 0 AND 1440),
    CONSTRAINT premium_ad_tickets_operation_unique UNIQUE (account_id, operation_id),
    CONSTRAINT premium_ad_tickets_transaction_unique UNIQUE (transaction_digest),
    CONSTRAINT premium_ad_tickets_lifetime_check CHECK (expires_at > issued_at),
    CONSTRAINT premium_ad_tickets_settled_check CHECK (
        (state = 'open') = (settled_at IS NULL) AND (state = 'open') = (transaction_digest IS NULL)),
    CONSTRAINT premium_ad_tickets_credit_check CHECK (
        (state = 'credited') = (credited_day IS NOT NULL) AND (state = 'credited') = (credited_minutes > 0))
);
CREATE INDEX premium_ad_tickets_account_idx ON premium_ad_tickets (account_id, issued_at);
CREATE TABLE premium_ad_balances (
    account_id UUID PRIMARY KEY REFERENCES accounts (id),
    valid_until TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL
);
-- Deletion erases ad rewards in the deleting transaction itself, the same
-- way subscription_erase_deleted_owner purges purchase tokens.
CREATE FUNCTION premium_ad_erase_deleted_owner() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    DELETE FROM premium_ad_tickets WHERE account_id = NEW.id;
    DELETE FROM premium_ad_balances WHERE account_id = NEW.id;
    RETURN NEW;
END $$;
CREATE TRIGGER premium_ad_rewards_erasure AFTER UPDATE OF status ON accounts
FOR EACH ROW WHEN (NEW.status = 'deleted' AND OLD.status IS DISTINCT FROM NEW.status)
EXECUTE FUNCTION premium_ad_erase_deleted_owner();
