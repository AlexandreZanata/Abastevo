-- EMP-FUEL-004 (B-BR-EMP-744..745). The driver types where the fueling
-- happened. The company may later say which of its suppliers that is. Each
-- change is one more row, and the last one is in effect; without a supplier it
-- removes the link. The signed fueling and the public catalog never change.
CREATE TABLE org_fueling_place_links(
 org_id UUID NOT NULL,fueling_id UUID NOT NULL,
 revision BIGINT NOT NULL CHECK(revision>=1),
 supplier_id UUID,
 operation_id UUID NOT NULL,
 linked_by UUID NOT NULL,
 linked_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp() CHECK(isfinite(linked_at)),
 PRIMARY KEY(org_id,fueling_id,revision),
 FOREIGN KEY(org_id,fueling_id) REFERENCES org_fuelings(org_id,id),
 FOREIGN KEY(org_id,supplier_id) REFERENCES org_suppliers(org_id,id),
 FOREIGN KEY(org_id,operation_id) REFERENCES org_audit_events(org_id,operation_id),
 FOREIGN KEY(org_id,linked_by) REFERENCES org_memberships(org_id,id)
);
ALTER TABLE org_fueling_place_links ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_fueling_place_links FORCE ROW LEVEL SECURITY;
CREATE POLICY org_fueling_place_links_scope ON org_fueling_place_links
 USING(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid)
 WITH CHECK(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
REVOKE ALL ON org_fueling_place_links FROM PUBLIC;

CREATE FUNCTION org_fueling_place_guard() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE last public.org_fueling_place_links%ROWTYPE;
BEGIN
 IF NEW.org_id IS DISTINCT FROM NULLIF(current_setting('anpfuel.org_id',true),'')::uuid THEN RAISE EXCEPTION USING ERRCODE='42501',MESSAGE='organization scope denied';END IF;
 PERFORM 1 FROM public.organizations WHERE org_id=NEW.org_id AND has_snapshot AND state='ACTIVE' FOR SHARE;
 IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='organization does not accept changes';END IF;
 SELECT * INTO last FROM public.org_fueling_place_links WHERE org_id=NEW.org_id AND fueling_id=NEW.fueling_id ORDER BY revision DESC LIMIT 1;
 IF NEW.revision<>COALESCE(last.revision,0)+1 OR NEW.supplier_id IS NOT DISTINCT FROM last.supplier_id
 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='the place link does not follow the last one';END IF;
 NEW.linked_at=clock_timestamp();
 RETURN NEW;
END $$;
CREATE TRIGGER org_fueling_place_guard BEFORE INSERT ON org_fueling_place_links FOR EACH ROW EXECUTE FUNCTION org_fueling_place_guard();
CREATE TRIGGER org_supplier_choice BEFORE INSERT ON org_fueling_place_links FOR EACH ROW EXECUTE FUNCTION org_supplier_choice();
CREATE FUNCTION org_fueling_place_keep() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
 RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='place links are append-only';
END $$;
CREATE TRIGGER org_fueling_place_keep BEFORE UPDATE OR DELETE OR TRUNCATE ON org_fueling_place_links FOR EACH STATEMENT EXECUTE FUNCTION org_fueling_place_keep();
