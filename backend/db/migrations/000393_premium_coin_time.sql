-- 000393: Premium time bought with Abastevo Coins (B-BR-COIN-16,
-- docs/product/community/coins.md), a source of the same PRO bundle next to
-- premium_ad_balances. The row holds only the coin-earned end of one account.
-- Account deletion erases it in the deleting transaction, as the owner of the
-- table like the coins of 000391. Additive and append-only.
CREATE TABLE premium_coin_balances (
    account_id UUID PRIMARY KEY REFERENCES accounts (id),
    valid_until TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL
);
CREATE FUNCTION premium_coin_erase_deleted_owner() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $$
BEGIN
    DELETE FROM public.premium_coin_balances WHERE account_id = NEW.id;
    RETURN NEW;
END $$;
REVOKE ALL ON FUNCTION premium_coin_erase_deleted_owner() FROM PUBLIC;
CREATE TRIGGER premium_coin_time_erasure AFTER UPDATE OF status ON accounts
FOR EACH ROW WHEN (NEW.status = 'deleted' AND OLD.status IS DISTINCT FROM NEW.status)
EXECUTE FUNCTION premium_coin_erase_deleted_owner();
