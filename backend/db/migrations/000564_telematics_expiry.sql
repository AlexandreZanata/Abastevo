-- External telematics reviews may carry an exclusive service deadline.
-- No deadline is inferred for a previously admitted review.
ALTER TABLE org_connector_approvals ADD COLUMN expires_at timestamptz
 CHECK (expires_at IS NULL OR (kind='TELEMATICS' AND decision='APPROVED' AND ready_at IS NOT NULL
    AND isfinite(expires_at) AND expires_at > ready_at));

-- Snapshot the bound revision's deadline in each service window. Using the
-- current connection for old windows would rewrite historical coverage.
ALTER TABLE org_tracker_signal_windows ADD COLUMN expires_at timestamptz;
CREATE FUNCTION org_tracker_service_expiry() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
 IF NEW.active THEN
   SELECT a.expires_at INTO STRICT NEW.expires_at
    FROM public.org_vehicle_trackers t
    JOIN public.org_connections c ON (c.org_id,c.id)=(t.org_id,t.connection_id)
    JOIN public.org_connector_approvals a ON (a.org_id,a.id,a.revision)=(c.org_id,c.approval_id,c.approval_revision)
    WHERE t.org_id=NEW.org_id AND t.id=NEW.tracker_id;
 END IF;
 RETURN NEW;
END $$;
REVOKE ALL ON FUNCTION org_tracker_service_expiry() FROM PUBLIC;
CREATE TRIGGER org_tracker_service_deadline BEFORE INSERT ON org_tracker_signal_windows
 FOR EACH ROW EXECUTE FUNCTION org_tracker_service_expiry();

-- Enforce the admission time even if an older process or a long wait for
-- a lock would otherwise activate an expired connection or ingest evidence.
CREATE FUNCTION org_check_telematics_deadline() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE deadline timestamptz;
BEGIN
 IF TG_TABLE_NAME='org_connections' THEN
   IF NEW.state IN ('DEGRADED','DISABLED') THEN RETURN NEW; END IF;
   SELECT a.expires_at INTO STRICT deadline FROM public.org_connector_approvals a
    WHERE (a.org_id,a.id,a.revision)=(NEW.org_id,NEW.approval_id,NEW.approval_revision);
 ELSE
   IF NEW.connection_id IS NULL THEN RETURN NEW; END IF;
   IF TG_TABLE_NAME='org_vehicle_trackers' AND TG_OP='UPDATE' THEN
     IF NEW.connection_id IS NOT DISTINCT FROM OLD.connection_id THEN RETURN NEW; END IF;
   END IF;
   SELECT a.expires_at INTO STRICT deadline FROM public.org_connections c
    JOIN public.org_connector_approvals a ON (a.org_id,a.id,a.revision)=(c.org_id,c.approval_id,c.approval_revision)
    WHERE (c.org_id,c.id)=(NEW.org_id,NEW.connection_id);
 END IF;
 IF deadline<=clock_timestamp() THEN
    RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='expired telematics review';
 END IF;
 RETURN NEW;
END $$;
REVOKE ALL ON FUNCTION org_check_telematics_deadline() FROM PUBLIC;
CREATE TRIGGER org_connection_deadline BEFORE INSERT OR UPDATE OF state ON org_connections
 FOR EACH ROW EXECUTE FUNCTION org_check_telematics_deadline();
CREATE TRIGGER org_tracker_deadline BEFORE INSERT OR UPDATE OF connection_id ON org_vehicle_trackers
 FOR EACH ROW EXECUTE FUNCTION org_check_telematics_deadline();
CREATE TRIGGER org_telemetry_deadline BEFORE INSERT ON org_telematics_evidence
 FOR EACH ROW EXECUTE FUNCTION org_check_telematics_deadline();
