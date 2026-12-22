-- EMP-IMPORT-004 (B-BR-EMP-830..839, EDR-448/449). What a company declares
-- about fuelings from before it used Abastevo: a batch, its accepted lines and
-- the undoing of the whole batch. These are never signed fuelings, readings,
-- expenses or reviews, so no table of those is touched. No stored row,
-- function, trigger or view is changed.
CREATE TABLE org_fueling_imports(
 org_id UUID NOT NULL REFERENCES organizations(org_id),
 id UUID NOT NULL CHECK(id<>'00000000-0000-0000-0000-000000000000'::uuid),
 source TEXT NOT NULL CHECK(source IN('FILE','PASTED')),
 -- What was read, so the company can recognize it. The file is never stored.
 content_digest TEXT NOT NULL CHECK(content_digest~'^[a-f0-9]{64}$'),
 -- The zone that turned the days and times of the lines into instants.
 entry_zone TEXT NOT NULL,
 actor_membership_id UUID NOT NULL,
 recorded_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(org_id,id),
 FOREIGN KEY(org_id,id) REFERENCES org_audit_events(org_id,operation_id),
 FOREIGN KEY(org_id,actor_membership_id) REFERENCES org_memberships(org_id,id)
);
CREATE INDEX org_fueling_imports_recent ON org_fueling_imports(org_id,recorded_at DESC,id DESC);

CREATE TABLE org_fueling_import_lines(
 org_id UUID NOT NULL,
 import_id UUID NOT NULL,
 line_number INTEGER NOT NULL CHECK(line_number BETWEEN 1 AND 1000000),
 -- The asset is proven by the guard: like the tenures of 000342, a foreign key
 -- would make the fail-closed usage sources of 000206 count history as use.
 asset_id UUID NOT NULL,
 happened_on DATE NOT NULL CHECK(happened_on>='2000-01-01'),
 happened_at TIME(0) CHECK(extract(second FROM happened_at)=0 AND happened_at<'24:00'),
 occurred_at TIMESTAMPTZ NOT NULL,
 product TEXT NOT NULL,
 unit TEXT NOT NULL DEFAULT 'L' CHECK(unit='L'),
 quantity BIGINT NOT NULL CHECK(quantity BETWEEN 1 AND 1000000000),
 paid_centavos BIGINT NOT NULL CHECK(paid_centavos BETWEEN 1 AND 1000000000000),
 fill TEXT NOT NULL CHECK(fill IN('FULL','PARTIAL','UNKNOWN')),
 meter_kind TEXT CHECK(meter_kind IN('ODOMETER','HOUR_METER')),
 reading BIGINT CHECK(reading BETWEEN 0 AND 1000000000000),
 reading_in_doubt BOOLEAN NOT NULL,
 supplier_name TEXT NOT NULL CHECK(supplier_name='' OR org_asset_text_valid(supplier_name,120,true)),
 note TEXT NOT NULL CHECK(note='' OR org_asset_text_valid(note,280,true)),
 PRIMARY KEY(org_id,import_id,line_number),
 FOREIGN KEY(org_id,import_id) REFERENCES org_fueling_imports(org_id,id),
 FOREIGN KEY(product,unit) REFERENCES org_fuel_products_v1(code,unit),
 CONSTRAINT org_fueling_import_reading CHECK((reading IS NULL)=(meter_kind IS NULL) AND(reading IS NOT NULL OR NOT reading_in_doubt))
);
CREATE INDEX org_fueling_import_lines_asset ON org_fueling_import_lines(org_id,asset_id,occurred_at);

CREATE TABLE org_fueling_import_reversals(
 org_id UUID NOT NULL,
 import_id UUID NOT NULL,
 operation_id UUID NOT NULL,
 reason TEXT NOT NULL CHECK(org_asset_text_valid(reason,280,true)),
 actor_membership_id UUID NOT NULL,
 recorded_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(org_id,import_id),
 FOREIGN KEY(org_id,import_id) REFERENCES org_fueling_imports(org_id,id),
 FOREIGN KEY(org_id,operation_id) REFERENCES org_audit_events(org_id,operation_id),
 FOREIGN KEY(org_id,actor_membership_id) REFERENCES org_memberships(org_id,id)
);

ALTER TABLE org_fueling_imports ENABLE ROW LEVEL SECURITY;ALTER TABLE org_fueling_imports FORCE ROW LEVEL SECURITY;
ALTER TABLE org_fueling_import_lines ENABLE ROW LEVEL SECURITY;ALTER TABLE org_fueling_import_lines FORCE ROW LEVEL SECURITY;
ALTER TABLE org_fueling_import_reversals ENABLE ROW LEVEL SECURITY;ALTER TABLE org_fueling_import_reversals FORCE ROW LEVEL SECURITY;
CREATE POLICY org_fueling_imports_scope ON org_fueling_imports USING(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid) WITH CHECK(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
CREATE POLICY org_fueling_import_lines_scope ON org_fueling_import_lines USING(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid) WITH CHECK(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
CREATE POLICY org_fueling_import_reversals_scope ON org_fueling_import_reversals USING(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid) WITH CHECK(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
REVOKE ALL ON org_fueling_imports,org_fueling_import_lines,org_fueling_import_reversals FROM PUBLIC;
CREATE TRIGGER org_fueling_imports_keep BEFORE UPDATE OR DELETE OR TRUNCATE ON org_fueling_imports FOR EACH STATEMENT EXECUTE FUNCTION org_asset_keep_history();
CREATE TRIGGER org_fueling_import_lines_keep BEFORE UPDATE OR DELETE OR TRUNCATE ON org_fueling_import_lines FOR EACH STATEMENT EXECUTE FUNCTION org_asset_keep_history();
CREATE TRIGGER org_fueling_import_reversals_keep BEFORE UPDATE OR DELETE OR TRUNCATE ON org_fueling_import_reversals FOR EACH STATEMENT EXECUTE FUNCTION org_asset_keep_history();

-- The lines in effect. Every read of history starts here, so the undoing of a
-- batch reaches all of them at once.
CREATE VIEW org_imported_fuelings WITH (security_invoker=true) AS
 SELECT l.* FROM org_fueling_import_lines l
 WHERE NOT EXISTS(SELECT 1 FROM org_fueling_import_reversals r WHERE (r.org_id,r.import_id)=(l.org_id,l.import_id));
REVOKE ALL ON org_imported_fuelings FROM PUBLIC;

-- The stretch of time in which readings of one kind can be compared: the meter
-- segment in service in [from_at,to_at), the time before the first one, or all
-- of it when the asset never had such a meter. No row means that no meter was
-- in service between two of them.
CREATE FUNCTION org_fueling_import_service(selected_org UUID,selected_asset UUID,selected_kind TEXT,from_at TIMESTAMPTZ,to_at TIMESTAMPTZ)
 RETURNS TABLE(meter_id UUID,segment_id UUID,starts_at TIMESTAMPTZ,ends_at TIMESTAMPTZ)
 LANGUAGE sql STABLE SET search_path=pg_catalog AS $$
 WITH served AS (
  SELECT g.meter_id,g.id,g.opened_at,COALESCE(g.closed_at,m.removed_at,'infinity'::timestamptz) AS closed_at
  FROM public.org_meters m JOIN public.org_meter_segments g ON (g.org_id,g.meter_id)=(m.org_id,m.id)
  WHERE (m.org_id,m.asset_id,m.kind)=(selected_org,selected_asset,selected_kind)
 )
 (SELECT s.meter_id,s.id,s.opened_at,s.closed_at FROM served s WHERE s.opened_at<to_at AND s.closed_at>from_at ORDER BY s.opened_at DESC LIMIT 1)
 UNION ALL
 SELECT NULL,NULL,'-infinity'::timestamptz,COALESCE((SELECT min(s.opened_at) FROM served s),'infinity'::timestamptz)
 WHERE NOT EXISTS(SELECT 1 FROM served s WHERE s.opened_at<to_at)
$$;
REVOKE ALL ON FUNCTION org_fueling_import_service(UUID,UUID,TEXT,TIMESTAMPTZ,TIMESTAMPTZ) FROM PUBLIC;

-- Who imports or undoes: an active member of an active organization, in the
-- transaction that wrote the audit event of this batch. The organization row is
-- the lock that signed fuelings and the closing of a month also take.
CREATE FUNCTION org_fueling_import_actor(selected_org UUID,selected_member UUID,operation UUID,batch UUID,selected_action TEXT) RETURNS TEXT
 LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE zone TEXT;
BEGIN
 IF selected_org IS DISTINCT FROM NULLIF(current_setting('anpfuel.org_id',true),'')::uuid THEN
  RAISE EXCEPTION USING ERRCODE='42501',MESSAGE='organization scope denied';
 END IF;
 SELECT time_zone INTO zone FROM public.organizations WHERE org_id=selected_org AND has_snapshot AND state='ACTIVE' FOR UPDATE;
 IF NOT FOUND THEN
  RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='organization does not accept imports';
 END IF;
 IF NOT EXISTS(SELECT 1 FROM public.org_memberships m JOIN public.org_audit_events a ON (a.org_id,a.actor_id)=(m.org_id,m.account_id)
   WHERE (m.org_id,m.id)=(selected_org,selected_member) AND m.state='ACTIVE'
    AND (a.operation_id,a.action,a.target_type,a.target_id)=(operation,selected_action,'fueling.import',batch)) THEN
  RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='import actor or audit unavailable';
 END IF;
 RETURN zone;
END $$;
REVOKE ALL ON FUNCTION org_fueling_import_actor(UUID,UUID,UUID,UUID,TEXT) FROM PUBLIC;

CREATE FUNCTION org_fueling_import_source() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
 NEW.entry_zone=public.org_fueling_import_actor(NEW.org_id,NEW.actor_membership_id,NEW.id,NEW.id,'fueling.import.confirmed');
 NEW.recorded_at=clock_timestamp();
 RETURN NEW;
END $$;
CREATE TRIGGER org_fueling_import_source BEFORE INSERT ON org_fueling_imports FOR EACH ROW EXECUTE FUNCTION org_fueling_import_source();

-- A line belongs to the batch being written now, to an asset of the company on
-- a day of its life, and to a day that already happened in an open month.
CREATE FUNCTION org_fueling_import_line_source() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE zone TEXT;asset public.org_assets%ROWTYPE;
BEGIN
 IF NEW.org_id IS DISTINCT FROM NULLIF(current_setting('anpfuel.org_id',true),'')::uuid THEN
  RAISE EXCEPTION USING ERRCODE='42501',MESSAGE='organization scope denied';
 END IF;
 SELECT entry_zone INTO zone FROM public.org_fueling_imports WHERE (org_id,id)=(NEW.org_id,NEW.import_id) AND recorded_at>=transaction_timestamp();
 IF NOT FOUND THEN
  RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='import batch is not open';
 END IF;
 SELECT * INTO asset FROM public.org_assets WHERE (org_id,id)=(NEW.org_id,NEW.asset_id) FOR SHARE;
 IF NOT FOUND THEN
  RAISE EXCEPTION USING ERRCODE='23503',MESSAGE='private reference not found';
 END IF;
 IF asset.state='DRAFT' OR asset.kind='IMPLEMENT' OR NEW.happened_on<timezone(zone,asset.acquired_at)::date OR NEW.happened_on>timezone(zone,asset.disposed_at)::date THEN
  RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='asset does not accept this history';
 END IF;
 NEW.occurred_at=timezone(zone,NEW.happened_on+COALESCE(NEW.happened_at,'00:00'::time));
 IF NEW.occurred_at>clock_timestamp() THEN
  RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='history is in the future';
 END IF;
 IF EXISTS(SELECT 1 FROM public.org_finance_periods p WHERE (p.org_id,p.period_month,p.state)=(NEW.org_id,date_trunc('month',NEW.happened_on)::date,'LOCKED')) THEN
  RAISE EXCEPTION USING ERRCODE='23514',CONSTRAINT='org_fueling_import_period',MESSAGE='accounting month is closed';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER org_fueling_import_line_source BEFORE INSERT ON org_fueling_import_lines FOR EACH ROW EXECUTE FUNCTION org_fueling_import_line_source();

CREATE FUNCTION org_fueling_import_reversal_source() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
 PERFORM public.org_fueling_import_actor(NEW.org_id,NEW.actor_membership_id,NEW.operation_id,NEW.import_id,'fueling.import.reversed');
 IF EXISTS(SELECT 1 FROM public.org_fueling_import_lines l JOIN public.org_finance_periods p
   ON (p.org_id,p.period_month)=(l.org_id,date_trunc('month',l.happened_on)::date) AND p.state='LOCKED'
   WHERE (l.org_id,l.import_id)=(NEW.org_id,NEW.import_id)) THEN
  RAISE EXCEPTION USING ERRCODE='23514',CONSTRAINT='org_fueling_import_period',MESSAGE='accounting month is closed';
 END IF;
 NEW.recorded_at=clock_timestamp();
 RETURN NEW;
END $$;
CREATE TRIGGER org_fueling_import_reversal_source BEFORE INSERT ON org_fueling_import_reversals FOR EACH ROW EXECUTE FUNCTION org_fueling_import_reversal_source();
