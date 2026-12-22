-- The portal check and the final account update are separate transactions.
-- Recheck under the account row lock. LinkCheckout needs a shared lock on
-- that same active account, so a late payment goes to the exception queue.
CREATE FUNCTION check_pauta_renewal_on_exit() RETURNS trigger
LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
    IF EXISTS (
        SELECT 1
        FROM public.pauta_checkouts p
        LEFT JOIN public.pauta_contracts c
          ON c.subscription_digest = p.subscription_digest
         AND c.customer_digest = p.customer_digest AND c.price = p.price
        WHERE p.account_id = NEW.id AND NOT p.archived
          AND p.subscription_digest IS NOT NULL
          AND c.state IS DISTINCT FROM 'cancelled' AND c.cancelling IS NOT TRUE
    ) THEN
        RAISE EXCEPTION 'Stop Pauta renewal before account closure'
          USING ERRCODE = '23514', CONSTRAINT = 'pauta_renewal_open';
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER account_check_pauta_renewal BEFORE UPDATE OF status ON accounts
FOR EACH ROW WHEN (NEW.status = 'deleted' AND OLD.status IS DISTINCT FROM NEW.status)
EXECUTE FUNCTION check_pauta_renewal_on_exit();
