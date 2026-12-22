-- EMP-FLEET-004 (B-BR-EMP-683..685). How the organization holds an asset:
-- owned, or leased, rented, borrowed or held for a third party, from whom and
-- until when. Each row opens a period that lasts until the next one starts, so
-- a gap or an overlap cannot be written. An asset with no row is owned: that
-- was the only case before, and no existing row is written.
CREATE TABLE org_asset_tenures(
 org_id UUID NOT NULL,
 id UUID NOT NULL CHECK(id<>'00000000-0000-0000-0000-000000000000'::uuid),
 asset_id UUID NOT NULL,
 sequence BIGINT NOT NULL CHECK(sequence>=1),
 kind TEXT NOT NULL CHECK(kind IN('OWNED','LEASED','RENTED','THIRD_PARTY','LOANED')),
 supplier_id UUID,
 contract_reference TEXT NOT NULL DEFAULT '' CHECK(contract_reference='' OR org_asset_text_valid(contract_reference,80,true)),
 starts_at TIMESTAMPTZ NOT NULL CHECK(isfinite(starts_at) AND starts_at>='0001-01-01 00:00:00+00'::timestamptz),
 expected_end DATE CHECK(isfinite(expected_end) AND expected_end<'10000-01-01'::date),
 request_hash TEXT NOT NULL CHECK(request_hash~'^[a-f0-9]{64}$'),
 actor_membership_id UUID NOT NULL,
 recorded_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(org_id,id),
 CONSTRAINT org_asset_tenures_order UNIQUE(org_id,asset_id,sequence),
 CONSTRAINT org_asset_tenures_start UNIQUE(org_id,asset_id,starts_at),
 -- The asset is proven by the guard: like the transfers of 000339, a foreign
 -- key would make the fail-closed usage sources of 000206 count it as use.
 FOREIGN KEY(org_id,id) REFERENCES org_audit_events(org_id,operation_id),
 FOREIGN KEY(org_id,supplier_id) REFERENCES org_suppliers(org_id,id),
 FOREIGN KEY(org_id,actor_membership_id) REFERENCES org_memberships(org_id,id),
 CONSTRAINT org_asset_tenures_counterpart CHECK((kind='OWNED')=(supplier_id IS NULL) AND(kind<>'OWNED' OR contract_reference='' AND expected_end IS NULL)),
 CONSTRAINT org_asset_tenures_end CHECK(expected_end IS NULL OR expected_end>=(starts_at AT TIME ZONE 'UTC')::date)
);
CREATE INDEX org_asset_tenures_supplier ON org_asset_tenures(org_id,supplier_id) WHERE supplier_id IS NOT NULL;
ALTER TABLE org_asset_tenures ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_asset_tenures FORCE ROW LEVEL SECURITY;
CREATE POLICY org_asset_tenures_scope ON org_asset_tenures
 USING(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid)
 WITH CHECK(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
REVOKE ALL ON org_asset_tenures FROM PUBLIC;

-- Next in order and later than the last start, never ahead of the clock and
-- never before the recorded acquisition. The history is never rewritten.
CREATE FUNCTION org_asset_tenure_guard() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE held RECORD;last_sequence BIGINT;last_start TIMESTAMPTZ;
BEGIN
 IF NEW.org_id IS DISTINCT FROM NULLIF(current_setting('anpfuel.org_id',true),'')::uuid THEN RAISE EXCEPTION USING ERRCODE='42501',MESSAGE='organization scope denied';END IF;
 PERFORM 1 FROM public.organizations WHERE org_id=NEW.org_id AND has_snapshot AND state='ACTIVE' FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='organization does not accept tenure changes';END IF;
 SELECT state,acquired_at INTO held FROM public.org_assets WHERE org_id=NEW.org_id AND id=NEW.asset_id FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='23503',MESSAGE='private reference not found';END IF;
 IF held.state NOT IN('DRAFT','ACTIVE','INACTIVE') THEN RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='asset does not accept a tenure change';END IF;
 SELECT COALESCE(max(sequence),0),max(starts_at) INTO last_sequence,last_start FROM public.org_asset_tenures WHERE org_id=NEW.org_id AND asset_id=NEW.asset_id;
 IF NEW.sequence<>last_sequence+1 THEN RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='another tenure was recorded';END IF;
 IF NEW.starts_at<=last_start OR NEW.starts_at>clock_timestamp() OR NEW.starts_at<held.acquired_at THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='tenure start is not available';END IF;
 NEW.recorded_at=clock_timestamp();
 RETURN NEW;
END $$;
CREATE TRIGGER org_asset_tenure_write BEFORE INSERT ON org_asset_tenures FOR EACH ROW EXECUTE FUNCTION org_asset_tenure_guard();
CREATE TRIGGER org_supplier_choice BEFORE INSERT ON org_asset_tenures FOR EACH ROW EXECUTE FUNCTION org_supplier_choice();
CREATE TRIGGER org_asset_tenures_keep BEFORE UPDATE OR DELETE OR TRUNCATE ON org_asset_tenures FOR EACH STATEMENT EXECUTE FUNCTION org_asset_keep_history();
