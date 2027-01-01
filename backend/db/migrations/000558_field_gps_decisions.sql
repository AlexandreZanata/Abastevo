-- Operational clearance is external to the company's own tracking policy.
-- Only the provisioning role can add a decision. A NULL expiry revokes it.
CREATE TABLE org_field_gps_decisions (
 org_id uuid NOT NULL,
 revision bigint NOT NULL CHECK (revision > 0),
 policy_revision bigint NOT NULL,
 approval_ref uuid NOT NULL CHECK (approval_ref <> '00000000-0000-0000-0000-000000000000'),
 issued_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 expires_at timestamptz,
 PRIMARY KEY (org_id,revision),
 UNIQUE (org_id,approval_ref),
 FOREIGN KEY (org_id,policy_revision) REFERENCES org_tracking_policies(org_id,revision),
 CHECK (expires_at IS NULL OR (isfinite(expires_at) AND expires_at > issued_at))
);
ALTER TABLE org_field_gps_decisions ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_field_gps_decisions FORCE ROW LEVEL SECURITY;
REVOKE ALL ON org_field_gps_decisions FROM PUBLIC;
CREATE POLICY org_field_gps_decisions_scope ON org_field_gps_decisions
 USING (org_id = NULLIF(current_setting('anpfuel.org_id',true),'')::uuid)
 WITH CHECK (org_id = NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
CREATE TRIGGER org_field_gps_decisions_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON org_field_gps_decisions
 FOR EACH STATEMENT EXECUTE FUNCTION org_tracking_keep_history();
CREATE FUNCTION org_field_gps_authorize() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
 IF NEW.org_id IS DISTINCT FROM NULLIF(current_setting('anpfuel.org_id',true),'')::uuid
 THEN RAISE EXCEPTION USING ERRCODE='42501',MESSAGE='invalid organization'; END IF;
 PERFORM 1 FROM public.organizations WHERE org_id=NEW.org_id AND has_snapshot FOR UPDATE;
 IF NOT FOUND OR NEW.revision <> 1 + COALESCE((SELECT max(d.revision) FROM public.org_field_gps_decisions d WHERE d.org_id=NEW.org_id),0)
 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='field decision conflict'; END IF;
 NEW.issued_at=clock_timestamp();
 IF NEW.expires_at IS NOT NULL AND (
   EXISTS(SELECT 1 FROM public.org_onboarding_commands WHERE org_id=NEW.org_id AND kind='CREATED' AND terms_kind='PILOT')
   OR NOT EXISTS(SELECT 1 FROM public.org_tracking_policy_in_force(NEW.org_id,NEW.issued_at)
     WHERE policy<>'OFF' AND revision=NEW.policy_revision))
 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='field decision unavailable'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER org_field_gps_decisions_authority BEFORE INSERT ON org_field_gps_decisions
 FOR EACH ROW EXECUTE FUNCTION org_field_gps_authorize();
