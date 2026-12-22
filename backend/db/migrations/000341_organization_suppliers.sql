-- EMP-FLEET-009 (B-BR-EMP-679..682). The organization's own suppliers: one
-- record per station, workshop, lessor or other business it buys from. Private
-- to the organization. The optional catalog station is an identifier resolved
-- at read time, so nothing here depends on or changes the public catalog.
CREATE TABLE org_suppliers(
 org_id UUID NOT NULL REFERENCES organizations(org_id),
 id UUID NOT NULL CHECK(id<>'00000000-0000-0000-0000-000000000000'::uuid),
 revision BIGINT NOT NULL DEFAULT 1 CHECK(revision>=1),
 kinds TEXT[] NOT NULL CHECK(cardinality(kinds) BETWEEN 1 AND 6 AND array_position(kinds,NULL) IS NULL
  AND kinds<@ARRAY['STATION','WORKSHOP','LESSOR','PARTS','INSURER','OTHER']),
 name TEXT NOT NULL CHECK(org_asset_text_valid(name,120,true)),
 legal_name TEXT NOT NULL DEFAULT '' CHECK(legal_name='' OR org_asset_text_valid(legal_name,160,true)),
 document_kind TEXT NOT NULL DEFAULT '' CHECK(document_kind IN('','CNPJ','CPF')),
 document TEXT NOT NULL DEFAULT '',
 municipality TEXT NOT NULL DEFAULT '' CHECK(municipality='' OR org_asset_text_valid(municipality,120,true)),
 state TEXT NOT NULL DEFAULT '' CHECK(state='' OR state~'^[A-Z]{2}$'),
 contact TEXT NOT NULL DEFAULT '' CHECK(contact='' OR org_asset_text_valid(contact,160,true)),
 station_id UUID,
 created_by UUID NOT NULL,
 created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
 archived_at TIMESTAMPTZ,
 PRIMARY KEY(org_id,id),
 FOREIGN KEY(org_id,id) REFERENCES org_audit_events(org_id,operation_id),
 FOREIGN KEY(org_id,created_by) REFERENCES org_memberships(org_id,id),
 CONSTRAINT org_suppliers_document_shape CHECK(CASE document_kind WHEN 'CNPJ' THEN document~'^[0-9A-Z]{12}[0-9]{2}$' WHEN 'CPF' THEN document~'^[0-9]{11}$' ELSE document='' END),
 CONSTRAINT org_suppliers_station_kind CHECK(station_id IS NULL OR 'STATION'=ANY(kinds))
);
-- One document per supplier in use. An archived supplier frees it.
CREATE UNIQUE INDEX org_suppliers_document ON org_suppliers(org_id,document) WHERE archived_at IS NULL AND document<>'';
CREATE INDEX org_suppliers_by_name ON org_suppliers(org_id,lower(name),id);
ALTER TABLE org_suppliers ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_suppliers FORCE ROW LEVEL SECURITY;
CREATE POLICY org_suppliers_scope ON org_suppliers
 USING(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid)
 WITH CHECK(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
REVOKE ALL ON org_suppliers FROM PUBLIC;

-- Edited in place by revision, archived once and never deleted.
CREATE FUNCTION org_supplier_guard() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
 IF NEW.org_id IS DISTINCT FROM NULLIF(current_setting('anpfuel.org_id',true),'')::uuid THEN RAISE EXCEPTION USING ERRCODE='42501',MESSAGE='organization scope denied';END IF;
 PERFORM 1 FROM public.organizations WHERE org_id=NEW.org_id AND has_snapshot AND state='ACTIVE' FOR SHARE;
 IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='organization does not accept suppliers';END IF;
 IF TG_OP='INSERT' THEN
  IF NEW.revision<>1 OR NEW.archived_at IS NOT NULL THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='invalid initial supplier';END IF;
  NEW.created_at=clock_timestamp();NEW.updated_at=NEW.created_at;
  RETURN NEW;
 END IF;
 IF OLD.archived_at IS NOT NULL OR NEW.revision<>OLD.revision+1
  OR ROW(NEW.org_id,NEW.id,NEW.created_by,NEW.created_at) IS DISTINCT FROM ROW(OLD.org_id,OLD.id,OLD.created_by,OLD.created_at)
 THEN RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='supplier is archived or stale';END IF;
 NEW.updated_at=clock_timestamp();
 IF NEW.archived_at IS NOT NULL THEN NEW.archived_at=NEW.updated_at;END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER org_supplier_guard BEFORE INSERT OR UPDATE ON org_suppliers FOR EACH ROW EXECUTE FUNCTION org_supplier_guard();
CREATE FUNCTION org_supplier_keep() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
 RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='suppliers are archived, never deleted';
END $$;
CREATE TRIGGER org_supplier_keep BEFORE DELETE OR TRUNCATE ON org_suppliers FOR EACH STATEMENT EXECUTE FUNCTION org_supplier_keep();

-- Four records already carried a supplier identifier with nothing to point
-- to. From here a new choice names a supplier in use of the same organization.
-- Stored rows are not read again: an archived supplier stays on them.
CREATE FUNCTION org_supplier_choice() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
 IF NEW.supplier_id IS NULL OR TG_OP='UPDATE' AND NEW.supplier_id IS NOT DISTINCT FROM OLD.supplier_id THEN RETURN NEW;END IF;
 PERFORM 1 FROM public.org_suppliers WHERE org_id=NEW.org_id AND id=NEW.supplier_id AND archived_at IS NULL FOR SHARE;
 IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='supplier is not available';END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER org_supplier_choice BEFORE INSERT OR UPDATE OF supplier_id ON org_work_orders FOR EACH ROW EXECUTE FUNCTION org_supplier_choice();
CREATE TRIGGER org_supplier_choice BEFORE INSERT ON org_fuel_tank_movements FOR EACH ROW EXECUTE FUNCTION org_supplier_choice();
CREATE TRIGGER org_supplier_choice BEFORE INSERT ON org_operating_cost_entries FOR EACH ROW EXECUTE FUNCTION org_supplier_choice();
CREATE TRIGGER org_supplier_choice BEFORE INSERT ON org_payable_statements FOR EACH ROW EXECUTE FUNCTION org_supplier_choice();
