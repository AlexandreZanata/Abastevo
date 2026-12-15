-- JRN-13. A reviewed platform operator provisions the binding separately.
-- The ordinary service can read a binding but never create or alter it.
CREATE TABLE org_support_operator_grants (
 org_id uuid NOT NULL REFERENCES organizations(org_id),
 id uuid NOT NULL CHECK(id<>'00000000-0000-0000-0000-000000000000'::uuid),
 admin_session_id uuid NOT NULL REFERENCES admin_sessions(id),
 staff_assignment_id uuid NOT NULL REFERENCES staff_assignments(id),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp() CHECK(isfinite(created_at)),
 revoked_at timestamptz CHECK(revoked_at IS NULL OR (isfinite(revoked_at) AND revoked_at >= created_at)),
 PRIMARY KEY(org_id,id),
 UNIQUE(org_id,admin_session_id)
);
CREATE FUNCTION org_support_binding_guard() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
 -- Consent changes and diagnostic reads lock the same company before checking
 -- this row. Revocation cannot interleave with an authorized read.
 PERFORM 1 FROM public.organizations WHERE org_id=NEW.org_id FOR UPDATE;
 IF NOT FOUND OR (TG_OP='UPDATE' AND (OLD.revoked_at IS NOT NULL OR NEW.revoked_at IS NULL OR
  (NEW.org_id,NEW.id,NEW.admin_session_id,NEW.staff_assignment_id,NEW.created_at) IS DISTINCT FROM
  (OLD.org_id,OLD.id,OLD.admin_session_id,OLD.staff_assignment_id,OLD.created_at))) THEN
  RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='invalid support binding transition';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER org_support_binding_guard BEFORE INSERT OR UPDATE ON org_support_operator_grants
 FOR EACH ROW EXECUTE FUNCTION org_support_binding_guard();
CREATE TRIGGER org_support_binding_keep BEFORE DELETE OR TRUNCATE ON org_support_operator_grants
 FOR EACH STATEMENT EXECUTE FUNCTION enterprise_plan_catalog_immutable();

-- Only the request, the company decision and optional early end are appended.
-- Access counts and last-view timestamps come from the organization audit.
CREATE TABLE org_support_events (
 org_id uuid NOT NULL,
 request_id uuid NOT NULL,
 operation_id uuid NOT NULL,
 grant_id uuid NOT NULL,
 revision bigint NOT NULL,
 state text NOT NULL,
 category text NOT NULL CHECK(category='FUEL_CARD_IMPORT'),
 batch_id uuid,
 recorded_at timestamptz NOT NULL CHECK(isfinite(recorded_at)),
 expires_at timestamptz NOT NULL CHECK(isfinite(expires_at)),
 PRIMARY KEY(org_id,request_id,revision),
 UNIQUE(org_id,operation_id),
 FOREIGN KEY(org_id,grant_id) REFERENCES org_support_operator_grants(org_id,id),
 FOREIGN KEY(org_id,operation_id) REFERENCES org_audit_events(org_id,operation_id),
 FOREIGN KEY(org_id,batch_id) REFERENCES org_audit_events(org_id,operation_id),
 CHECK((state='REQUESTED' AND revision=1 AND request_id=operation_id) OR
       (state IN ('APPROVED','DENIED') AND revision=2) OR
       (state='ENDED' AND revision=3)),
 CHECK((state IN ('APPROVED','ENDED'))=(batch_id IS NOT NULL)),
 CHECK(expires_at>recorded_at AND expires_at<=recorded_at+interval '2 hours')
);
CREATE FUNCTION org_support_transition() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE
 previous public.org_support_events%ROWTYPE;
BEGIN
 PERFORM 1 FROM public.organizations WHERE org_id=NEW.org_id AND state='ACTIVE' AND has_snapshot FOR UPDATE;
 IF NOT FOUND OR NOT EXISTS (
   SELECT 1 FROM public.org_audit_events a WHERE (a.org_id,a.operation_id)=(NEW.org_id,NEW.operation_id)
   AND a.target_type='support.request' AND a.target_id=NEW.request_id AND a.action='support.import.'||lower(NEW.state)
 ) THEN
  RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='support action unavailable';
 END IF;
 IF NEW.revision>1 THEN
  SELECT * INTO previous FROM public.org_support_events
    WHERE org_id=NEW.org_id AND request_id=NEW.request_id ORDER BY revision DESC LIMIT 1;
  IF NOT FOUND OR previous.grant_id<>NEW.grant_id OR previous.revision<>NEW.revision-1 OR
    previous.expires_at<=clock_timestamp() OR previous.recorded_at>NEW.recorded_at OR
    (NEW.revision=3 AND (previous.state<>'APPROVED' OR previous.batch_id IS DISTINCT FROM NEW.batch_id)) THEN
    RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='invalid support transition';
  END IF;
 END IF;
 IF NEW.state='APPROVED' AND NOT EXISTS (SELECT 1 FROM public.org_card_statement_lines
    WHERE (org_id,operation_id)=(NEW.org_id,NEW.batch_id) AND fueling_id IS NULL) THEN
  RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='batch unavailable';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER org_support_transition BEFORE INSERT ON org_support_events
 FOR EACH ROW EXECUTE FUNCTION org_support_transition();
CREATE INDEX org_support_events_latest ON org_support_events(org_id,recorded_at DESC,request_id);
CREATE INDEX org_card_statement_batch ON org_card_statement_lines(org_id,operation_id);
CREATE TRIGGER org_support_events_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON org_support_events
 FOR EACH STATEMENT EXECUTE FUNCTION enterprise_plan_catalog_immutable();
ALTER TABLE org_support_operator_grants ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_support_operator_grants FORCE ROW LEVEL SECURITY;
ALTER TABLE org_support_events ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_support_events FORCE ROW LEVEL SECURITY;
CREATE POLICY org_support_operator_scope ON org_support_operator_grants
 USING (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid)
 WITH CHECK (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
CREATE POLICY org_support_event_scope ON org_support_events
 USING (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid)
 WITH CHECK (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
REVOKE ALL ON org_support_operator_grants,org_support_events FROM PUBLIC;
