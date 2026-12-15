-- BR-FUEL-015. A fueling keeps the tank limit that was in force when the
-- server stored it, so a later change of the vehicle never moves the warning.
-- Fuelings stored before this migration have no limit and no new warning.
ALTER TABLE org_fuelings ADD COLUMN tank_limit BIGINT CHECK(tank_limit>0);
ALTER TABLE org_fueling_warnings DROP CONSTRAINT org_fueling_warnings_code_check,
 ADD CONSTRAINT org_fueling_warnings_code_check CHECK(code IN('ARITHMETIC_MISMATCH','PRODUCT_NOT_ACCEPTED','OVER_CAPACITY'));

-- The limit is always derived here: a caller cannot supply one. Every tank
-- that accepts the product counts, because one fueling may fill them all.
CREATE FUNCTION org_fueling_tank_limit() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
 SELECT floor(sum(t.capacity)*(100+COALESCE((SELECT s.tank_tolerance_percent FROM public.org_finding_settings s WHERE s.org_id=NEW.org_id),5))/100)
  INTO NEW.tank_limit FROM public.org_asset_tanks t
  WHERE (t.org_id,t.asset_id,t.unit)=(NEW.org_id,NEW.asset_id,NEW.unit) AND EXISTS(SELECT 1 FROM public.org_asset_tank_products p
   WHERE (p.org_id,p.asset_id,p.tank_position,p.product)=(t.org_id,t.asset_id,t.position,NEW.product));
 RETURN NEW;
END $$;
-- Runs after org_fueling_source, which checks the organization scope and
-- locks the asset.
CREATE TRIGGER org_fueling_tank_limit BEFORE INSERT ON org_fuelings FOR EACH ROW EXECUTE FUNCTION org_fueling_tank_limit();

-- The database records the warning, so the application image that is still
-- running while this migration is applied keeps storing fuelings.
CREATE FUNCTION org_fueling_capacity_warning() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
 INSERT INTO public.org_fueling_warnings(org_id,fueling_id,revision,code) VALUES(NEW.org_id,NEW.id,1,'OVER_CAPACITY');
 RETURN NULL;
END $$;
CREATE TRIGGER org_fueling_capacity_warning AFTER INSERT ON org_fuelings FOR EACH ROW WHEN (NEW.quantity>NEW.tank_limit) EXECUTE FUNCTION org_fueling_capacity_warning();

-- A correction is measured against the same stored limit with its own quantity.
CREATE OR REPLACE FUNCTION org_fueling_warning_codes(selected_org uuid,selected_fueling uuid,selected_revision bigint)
RETURNS text[] LANGUAGE sql STABLE SET search_path=pg_catalog AS $$
 SELECT ARRAY(
   SELECT code FROM public.org_fueling_warnings w
    WHERE (w.org_id,w.fueling_id,w.revision)=(selected_org,selected_fueling,1)
      AND (selected_revision=1 OR w.code NOT IN ('ARITHMETIC_MISMATCH','OVER_CAPACITY'))
   UNION ALL
   SELECT c.code FROM public.org_fuelings f
    JOIN public.org_fueling_review_entries r ON (r.org_id,r.fueling_id)=(f.org_id,f.id)
    CROSS JOIN LATERAL (VALUES
     ('ARITHMETIC_MISMATCH',f.unit_price_milli_brl IS NOT NULL AND abs(r.corrected_paid_centavos+COALESCE(f.discount_centavos,0)
        -(r.corrected_quantity*f.unit_price_milli_brl+5000)/10000)>1),
     ('OVER_CAPACITY',COALESCE(r.corrected_quantity>f.tank_limit,false))) c(code,raised)
    WHERE (f.org_id,f.id,r.revision)=(selected_org,selected_fueling,selected_revision) AND r.kind='RESUBMIT' AND c.raised
   ORDER BY code)
$$;
