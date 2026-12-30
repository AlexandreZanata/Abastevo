-- Store collection instants only for reviewed, bound vehicle GPS equipment.
-- A historical receipt has no inferred sampling instants.
ALTER TABLE org_telematics_evidence ADD COLUMN observed_at timestamptz[] CHECK (
    observed_at IS NULL OR (tracker_id IS NOT NULL AND cardinality(observed_at)=precise
    AND array_position(observed_at,NULL) IS NULL AND received_at >= ALL(observed_at)));
CREATE INDEX org_tracker_quality_received ON org_telematics_evidence(org_id,tracker_id,received_at)
 WHERE observed_at IS NOT NULL;

-- Each event starts a new service window. A later cadence, revocation or
-- replacement never changes what the earlier installation was expected to do.
CREATE TABLE org_tracker_signal_windows (
    org_id uuid NOT NULL,
    tracker_id uuid NOT NULL,
    seq bigint GENERATED ALWAYS AS IDENTITY,
    starts_at timestamptz NOT NULL DEFAULT clock_timestamp() CHECK(isfinite(starts_at)),
    active boolean NOT NULL,
    expected_seconds integer NOT NULL CHECK(expected_seconds BETWEEN 3 AND 3600),
    PRIMARY KEY(org_id,tracker_id,seq),
    FOREIGN KEY(org_id,tracker_id) REFERENCES org_vehicle_trackers(org_id,id)
);
ALTER TABLE org_tracker_signal_windows ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_tracker_signal_windows FORCE ROW LEVEL SECURITY;
CREATE POLICY org_tracker_signal_windows_scope ON org_tracker_signal_windows
    USING(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid)
    WITH CHECK(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
CREATE TRIGGER org_tracker_signal_windows_history BEFORE UPDATE OR DELETE OR TRUNCATE ON org_tracker_signal_windows
 FOR EACH STATEMENT EXECUTE FUNCTION enterprise_plan_catalog_immutable();
REVOKE ALL ON org_tracker_signal_windows FROM PUBLIC;

CREATE FUNCTION org_signal_installation() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog AS $$
DECLARE device uuid; connection uuid; approval uuid; prior text=current_setting('anpfuel.org_id',true);
BEGIN
 IF TG_TABLE_NAME='org_vehicle_trackers' THEN
   IF TG_OP='UPDATE' AND (NEW.connection_id,NEW.expected_seconds,NEW.replaced_by) IS NOT DISTINCT FROM
                          (OLD.connection_id,OLD.expected_seconds,OLD.replaced_by) THEN RETURN NULL;END IF;
   device=NEW.id;
 ELSIF TG_TABLE_NAME='org_connections' THEN
   IF NEW.state=OLD.state THEN RETURN NULL;END IF;
   connection=NEW.id;
 ELSE
   IF NEW.kind<>'TELEMATICS' OR NEW.revision=1 THEN RETURN NULL;END IF;
   approval=NEW.id;
   -- An approval provisioner can insert directly under its administrative
   -- role. Only a row already admitted by the approval RLS policy gets here.
   IF NULLIF(prior,'') IS NULL THEN PERFORM set_config('anpfuel.org_id',NEW.org_id::text,true);END IF;
 END IF;
 IF NEW.org_id IS DISTINCT FROM NULLIF(current_setting('anpfuel.org_id',true),'')::uuid THEN
   RAISE EXCEPTION USING ERRCODE='42501',MESSAGE='organization scope denied';
 END IF;
 INSERT INTO public.org_tracker_signal_windows(org_id,tracker_id,active,expected_seconds)
 SELECT t.org_id,t.id,t.replaced_by IS NULL AND c.state='ACTIVE' AND NOT EXISTS(
   SELECT 1 FROM public.org_connector_approvals a WHERE a.org_id=c.org_id AND a.id=c.approval_id AND a.revision>c.approval_revision
 ),t.expected_seconds
 FROM public.org_vehicle_trackers t JOIN public.org_connections c ON(c.org_id,c.id)=(t.org_id,t.connection_id)
 WHERE t.org_id=NEW.org_id AND (t.id=device OR c.id=connection OR c.approval_id=approval);
 IF approval IS NOT NULL THEN PERFORM set_config('anpfuel.org_id',coalesce(prior,''),true);END IF;
 RETURN NULL;
END $$;
REVOKE ALL ON FUNCTION org_signal_installation() FROM PUBLIC;
CREATE TRIGGER org_signal_tracker AFTER INSERT OR UPDATE OF connection_id,replaced_by,expected_seconds ON org_vehicle_trackers
 FOR EACH ROW EXECUTE FUNCTION org_signal_installation();
CREATE TRIGGER org_signal_connection AFTER UPDATE OF state ON org_connections
 FOR EACH ROW EXECUTE FUNCTION org_signal_installation();
CREATE TRIGGER org_signal_approval AFTER INSERT ON org_connector_approvals
 FOR EACH ROW EXECUTE FUNCTION org_signal_installation();

-- Start at rollout. Earlier intervals have no observation evidence.
DO $$
DECLARE tenant uuid; prior text=current_setting('anpfuel.org_id',true);
BEGIN
 FOR tenant IN SELECT org_id FROM org_platform_index LOOP
  PERFORM set_config('anpfuel.org_id',tenant::text,true);
  INSERT INTO org_tracker_signal_windows(org_id,tracker_id,active,expected_seconds)
  SELECT t.org_id,t.id,true,t.expected_seconds
  FROM org_vehicle_trackers t JOIN org_connections c ON(c.org_id,c.id)=(t.org_id,t.connection_id)
  WHERE t.org_id=tenant AND t.replaced_by IS NULL AND c.state='ACTIVE'
   AND NOT EXISTS(SELECT FROM org_connector_approvals a WHERE a.org_id=c.org_id AND a.id=c.approval_id AND a.revision>c.approval_revision);
 END LOOP;
 PERFORM set_config('anpfuel.org_id',coalesce(prior,''),true);
END $$;
