-- 000746: a management record names only an asset, a unit or a cost centre of
-- its own company (B-BR-EMP-591). Six tables of 000259 check it in their own
-- guard; the eight below only checked the company. No login of the application
-- reaches org_kpi_snapshots. The guard of the company runs first.
CREATE FUNCTION org_f6_reference_guard() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE named JSONB:=to_jsonb(NEW); stored JSONB:='{}';
BEGIN
 -- An update checks only a reference that changes: an old row stays editable.
 IF TG_OP='UPDATE' THEN stored:=to_jsonb(OLD); END IF;
 IF EXISTS(SELECT 1 FROM (VALUES
   ('ASSET',named->>'asset_id',stored->>'asset_id'),
   ('UNIT',named->>'unit_id',stored->>'unit_id'),
   ('COST_CENTRE',named->>'cost_centre_id',stored->>'cost_centre_id'),
   (named->>'subject_kind',named->>'subject_id',stored->>'subject_id')) r(kind,id,was)
  WHERE r.id IS NOT NULL AND r.id IS DISTINCT FROM r.was AND CASE r.kind
   WHEN 'ASSET' THEN NOT EXISTS(SELECT 1 FROM public.org_assets a WHERE a.org_id=NEW.org_id AND a.id=r.id::uuid)
   WHEN 'UNIT' THEN NOT EXISTS(SELECT 1 FROM public.org_units u WHERE u.org_id=NEW.org_id AND u.id=r.id::uuid)
   WHEN 'COST_CENTRE' THEN NOT EXISTS(SELECT 1 FROM public.org_cost_centres c WHERE c.org_id=NEW.org_id AND c.id=r.id::uuid)
   ELSE false END)
 OR named ? 'asset_ids_json' AND named->'asset_ids_json' IS DISTINCT FROM stored->'asset_ids_json'
  AND EXISTS(SELECT 1 FROM jsonb_array_elements_text(named->'asset_ids_json') i(id)
   WHERE NOT EXISTS(SELECT 1 FROM public.org_assets a WHERE a.org_id=NEW.org_id AND a.id::text=lower(i.id))) THEN
  RAISE EXCEPTION USING ERRCODE='23503',MESSAGE='private reference not found';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER org_operating_cost_scope_references BEFORE INSERT OR UPDATE ON org_operating_cost_entries FOR EACH ROW EXECUTE FUNCTION org_f6_reference_guard();
CREATE TRIGGER org_maint_occ_scope_references BEFORE INSERT OR UPDATE ON org_maintenance_occurrences FOR EACH ROW EXECUTE FUNCTION org_f6_reference_guard();
CREATE TRIGGER org_compliance_items_scope_references BEFORE INSERT OR UPDATE ON org_compliance_items FOR EACH ROW EXECUTE FUNCTION org_f6_reference_guard();
CREATE TRIGGER org_fleet_components_scope_references BEFORE INSERT OR UPDATE ON org_fleet_components FOR EACH ROW EXECUTE FUNCTION org_f6_reference_guard();
CREATE TRIGGER org_parts_stock_scope_references BEFORE INSERT OR UPDATE ON org_parts_stock_items FOR EACH ROW EXECUTE FUNCTION org_f6_reference_guard();
CREATE TRIGGER org_insurance_policies_scope_references BEFORE INSERT OR UPDATE ON org_insurance_policies FOR EACH ROW EXECUTE FUNCTION org_f6_reference_guard();
CREATE TRIGGER org_findings_scope_references BEFORE INSERT OR UPDATE ON org_findings FOR EACH ROW EXECUTE FUNCTION org_f6_reference_guard();
CREATE TRIGGER org_recurring_costs_scope_references BEFORE INSERT OR UPDATE ON org_recurring_and_fine_costs FOR EACH ROW EXECUTE FUNCTION org_f6_reference_guard();
