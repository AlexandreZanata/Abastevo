-- New settlement components and noncash discharges must be reversed on
-- exactly the same account, with the original amounts and reason.
CREATE FUNCTION org_fiscal_cash_compensation() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog AS $$
DECLARE
 src public.org_fiscal_cash%ROWTYPE;
BEGIN
 IF NEW.kind='WRITE_OFF' THEN
  IF NOT EXISTS (
   SELECT 1 FROM public.org_fiscal_entries e WHERE e.org_id=NEW.org_id AND e.operation_id=NEW.entry_id
    AND ((NEW.direction='IN' AND e.kind IN ('SALE','SERVICE','OPENING_RECEIVABLE'))
      OR (NEW.direction='OUT' AND e.kind IN ('PURCHASE','EXPENSE','OPENING_PAYABLE')))
  ) OR EXISTS (
   SELECT 1 FROM public.org_fiscal_cash c WHERE c.org_id=NEW.org_id AND c.entry_id=NEW.entry_id AND c.kind='WRITE_OFF'
    AND NOT EXISTS (SELECT 1 FROM public.org_fiscal_cash r WHERE r.org_id=c.org_id AND r.original_id=c.operation_id AND r.kind='REVERSE')
  ) THEN
   RAISE EXCEPTION USING ERRCODE='23514', MESSAGE='invalid fiscal write-off';
  END IF;
  RETURN NEW;
 END IF;
 SELECT * INTO src FROM public.org_fiscal_cash c
 WHERE c.org_id=NEW.org_id AND c.entry_id=NEW.entry_id AND c.operation_id=NEW.original_id;
 IF NOT FOUND THEN
  RETURN NEW; -- The scoped foreign key rejects a missing source.
 END IF;
 IF (NEW.kind='MATCH' AND src.kind='WRITE_OFF') OR
    (NEW.kind='REVERSE' AND (src.principal_centavos IS NOT NULL OR NEW.principal_centavos IS NOT NULL)
     AND (src.kind NOT IN ('SETTLE','WRITE_OFF') OR src.direction=NEW.direction OR src.method<>NEW.method
      OR src.amount_centavos<>NEW.amount_centavos OR src.principal_centavos IS DISTINCT FROM NEW.principal_centavos
      OR src.interest_centavos<>NEW.interest_centavos OR src.discount_centavos<>NEW.discount_centavos
      OR src.fee_centavos<>NEW.fee_centavos OR src.write_off_reason<>NEW.write_off_reason)) THEN
  RAISE EXCEPTION USING ERRCODE='23514', MESSAGE='inconsistent fiscal cash compensation';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER org_fiscal_cash_compensation BEFORE INSERT ON org_fiscal_cash
 FOR EACH ROW WHEN (NEW.kind IN ('WRITE_OFF','REVERSE','MATCH')) EXECUTE FUNCTION org_fiscal_cash_compensation();
