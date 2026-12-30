-- B-BR-FIS-278 and 281. An immediate payment settles the order in
-- full. The bank amount checked in 697 must also be pure principal.
CREATE FUNCTION org_fiscal_order_principal() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog AS $$
BEGIN
 IF NOT EXISTS (
  SELECT 1 FROM public.org_fiscal_cash c WHERE c.org_id=NEW.org_id AND c.entry_id=NEW.order_id AND c.operation_id=NEW.cash_id
   AND COALESCE(c.principal_centavos,c.amount_centavos)=NEW.amount_centavos
   AND c.interest_centavos=0 AND c.discount_centavos=0 AND c.fee_centavos=0
 ) THEN
  RAISE EXCEPTION USING ERRCODE='23514', MESSAGE='inconsistent fiscal order principal';
 END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER org_fiscal_order_principal AFTER INSERT ON org_fiscal_order_payments
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION org_fiscal_order_principal();
