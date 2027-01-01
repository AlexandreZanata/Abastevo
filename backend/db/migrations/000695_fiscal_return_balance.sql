-- Old clients know only a full compensation. At the database boundary,
-- serialize with the same stock sequence and reject double compensation.
CREATE FUNCTION org_fiscal_return_balance() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog AS $$
DECLARE
 src public.org_fiscal_entries%ROWTYPE;
 prior public.org_fiscal_entries%ROWTYPE;
 q bigint;
 face bigint;
BEGIN
 IF NEW.kind NOT IN ('CUSTOMER_RETURN','SUPPLIER_RETURN') THEN
  IF EXISTS (SELECT 1 FROM public.org_fiscal_entries a WHERE a.org_id=NEW.org_id
    AND a.corrects_id IN (NEW.original_id, NEW.corrects_id) AND a.kind IN ('CUSTOMER_RETURN','SUPPLIER_RETURN')) THEN
   RAISE EXCEPTION USING ERRCODE='23514', MESSAGE='fiscal return already recorded';
  END IF;
  RETURN NULL;
 END IF;
 SELECT * INTO src FROM public.org_fiscal_entries e WHERE e.org_id=NEW.org_id AND e.operation_id=NEW.corrects_id
  AND e.establishment_id=NEW.establishment_id AND e.sku=NEW.sku AND e.unit=NEW.unit AND e.sequence_no<NEW.sequence_no
  AND e.kind=CASE WHEN NEW.kind='CUSTOMER_RETURN' THEN 'SALE' ELSE 'PURCHASE' END;
 IF NOT FOUND OR EXISTS (SELECT 1 FROM public.org_fiscal_entries r WHERE r.org_id=NEW.org_id AND r.original_id=NEW.corrects_id) THEN
  RAISE EXCEPTION USING ERRCODE='23514', MESSAGE='invalid fiscal return source';
 END IF;
 SELECT * INTO prior FROM public.org_fiscal_entries a WHERE a.org_id=NEW.org_id AND a.corrects_id=NEW.corrects_id
  AND a.sequence_no<NEW.sequence_no ORDER BY a.sequence_no DESC LIMIT 1;
 q := COALESCE(prior.acquired_quantity,abs(src.quantity_after-src.quantity_before));
 face := COALESCE(prior.acquired_value,CASE WHEN src.kind='SALE' THEN src.revenue ELSE src.value_after-src.value_before END);
 IF NEW.acquired_quantity<>q-abs(NEW.quantity_after-NEW.quantity_before)
   OR NEW.acquired_value<>face+(CASE WHEN src.kind='SALE' THEN NEW.revenue ELSE NEW.value_after-NEW.value_before-NEW.adjustment END) THEN
  RAISE EXCEPTION USING ERRCODE='23514', MESSAGE='inconsistent fiscal return balance';
 END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER org_fiscal_return_balance AFTER INSERT ON org_fiscal_entries
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW WHEN (NEW.original_id IS NOT NULL OR NEW.corrects_id IS NOT NULL)
 EXECUTE FUNCTION org_fiscal_return_balance();
