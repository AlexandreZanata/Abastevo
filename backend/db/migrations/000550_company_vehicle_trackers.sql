-- A registration is useful before its specific provider review is ready.
-- It never grants authority by itself. Existing receipts stay unassociated.
CREATE TABLE org_vehicle_trackers (
    org_id uuid NOT NULL REFERENCES organizations(org_id),
    id uuid NOT NULL CHECK (id <> '00000000-0000-0000-0000-000000000000'::uuid),
    asset_id uuid NOT NULL,
    connection_id uuid,
    replaced_by uuid CHECK (replaced_by IS NULL OR (connection_id IS NOT NULL AND replaced_by<>id)),
    label text NOT NULL CHECK (octet_length(label) BETWEEN 1 AND 100 AND label=btrim(label) AND label !~ '[[:cntrl:]]'),
    provider_code text NOT NULL CHECK (octet_length(provider_code) BETWEEN 1 AND 64 AND provider_code ~ '^[a-z][a-z0-9]*(-[a-z0-9]+)*$'),
    device_code text NOT NULL CHECK (device_code COLLATE "C" ~ '^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$'),
    expected_seconds integer NOT NULL CHECK (expected_seconds BETWEEN 3 AND 3600),
    revision bigint NOT NULL CHECK (revision>0),
    changed_at timestamptz NOT NULL CHECK (isfinite(changed_at)),
    PRIMARY KEY(org_id,id),
    UNIQUE(org_id,provider_code,device_code),
    UNIQUE(org_id,replaced_by),
    FOREIGN KEY(org_id,replaced_by) REFERENCES org_vehicle_trackers(org_id,id) DEFERRABLE INITIALLY DEFERRED,
    FOREIGN KEY(org_id,asset_id) REFERENCES org_assets(org_id,id),
    FOREIGN KEY(org_id,connection_id) REFERENCES org_connections(org_id,id)
);
CREATE UNIQUE INDEX org_current_tracker_vehicle ON org_vehicle_trackers(org_id,asset_id)
    WHERE replaced_by IS NULL;
CREATE UNIQUE INDEX org_current_tracker_connection ON org_vehicle_trackers(org_id,connection_id)
    WHERE replaced_by IS NULL;
ALTER TABLE org_vehicle_trackers ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_vehicle_trackers FORCE ROW LEVEL SECURITY;
CREATE POLICY org_vehicle_trackers_scope ON org_vehicle_trackers
    USING (org_id = NULLIF(current_setting('anpfuel.org_id',true),'')::uuid)
    WITH CHECK (org_id = NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);

CREATE FUNCTION org_tracker_retain_binding() RETURNS trigger
LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
    IF TG_OP='UPDATE' AND (
        OLD.replaced_by IS NOT NULL OR (NEW.org_id,NEW.id) IS DISTINCT FROM (OLD.org_id,OLD.id)
        OR NEW.revision<>OLD.revision+1 OR NEW.changed_at<OLD.changed_at
        OR (OLD.connection_id IS NOT NULL AND (NEW.connection_id IS NULL OR
            (NEW.asset_id,NEW.provider_code,NEW.device_code)
                IS DISTINCT FROM (OLD.asset_id,OLD.provider_code,OLD.device_code)))) THEN
        RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='invalid vehicle tracker change';
    END IF;
    IF NEW.replaced_by IS NOT NULL AND (TG_OP='INSERT' OR OLD.connection_id IS DISTINCT FROM NEW.connection_id OR
        NOT EXISTS (SELECT FROM public.org_connections c
                    WHERE c.org_id=NEW.org_id AND c.id=NEW.connection_id AND c.state='DISABLED')) THEN
        RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='invalid tracker replacement';
    END IF;
    IF NEW.connection_id IS NOT NULL AND NOT EXISTS (
        SELECT 1 FROM public.org_connections c JOIN public.org_connector_approvals a
          ON (a.org_id,a.id,a.revision)=(c.org_id,c.approval_id,c.approval_revision)
        WHERE c.org_id=NEW.org_id AND c.id=NEW.connection_id AND a.kind='TELEMATICS'
          AND a.resource_id=NEW.asset_id AND a.provider_code=NEW.provider_code
    ) THEN
        RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='tracker scope mismatch';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER org_vehicle_trackers_retain_binding BEFORE INSERT OR UPDATE ON org_vehicle_trackers
    FOR EACH ROW EXECUTE FUNCTION org_tracker_retain_binding();
CREATE TRIGGER org_vehicle_trackers_keep_history BEFORE DELETE OR TRUNCATE ON org_vehicle_trackers
    FOR EACH STATEMENT EXECUTE FUNCTION enterprise_plan_catalog_immutable();
REVOKE ALL ON org_vehicle_trackers FROM PUBLIC;

ALTER TABLE org_telematics_evidence ADD COLUMN tracker_id uuid,
    ADD FOREIGN KEY(org_id,tracker_id) REFERENCES org_vehicle_trackers(org_id,id);
CREATE INDEX org_telematics_tracker_received ON org_telematics_evidence(org_id,tracker_id,connection_id,received_at DESC)
    WHERE tracker_id IS NOT NULL;
CREATE INDEX org_tracker_approval_candidates ON org_connector_approvals(org_id,resource_id,provider_code,id)
    WHERE kind='TELEMATICS' AND decision='APPROVED';
