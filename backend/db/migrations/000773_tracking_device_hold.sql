-- B-BR-EMP-554. Until the interruption matrix is accepted, only an
-- explicit synthetic onboarding declaration can enable location collection.
-- Do not change issued policies, operational approvals or historical fixes.
CREATE FUNCTION org_tracking_validation_allowed(p_org uuid) RETURNS boolean
 LANGUAGE sql STABLE SET search_path=pg_catalog AS $$
 SELECT EXISTS (SELECT 1 FROM public.org_onboarding_commands
  WHERE org_id=p_org AND kind='CREATED' AND terms_kind='SYNTHETIC')
$$;

CREATE OR REPLACE FUNCTION org_tracking_policy_in_force(p_org uuid,p_at timestamptz)
 RETURNS TABLE(policy text,revision bigint) LANGUAGE sql STABLE SET search_path=pg_catalog AS $$
 SELECT CASE WHEN p.policy<>'OFF' AND p.notice_in_force_at<=p_at
  AND public.org_tracking_validation_allowed(p_org) THEN p.policy ELSE 'OFF' END,p.revision
 FROM public.org_tracking_policies p WHERE p.org_id=p_org AND p.effective_at<=p_at
 ORDER BY p.revision DESC LIMIT 1
$$;

CREATE FUNCTION org_tracking_device_hold() RETURNS trigger
 LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
 IF NOT public.org_tracking_validation_allowed(NEW.org_id) THEN
  RAISE EXCEPTION USING ERRCODE='42501',MESSAGE='tracking unavailable';
 END IF;
 RETURN NEW;
END $$;

-- The current policy already guards new sessions. Guard the intake tables
-- as well: earlier releases may have opened a session before this upgrade.
CREATE TRIGGER org_device_hold BEFORE INSERT ON org_tracking_policies
 FOR EACH ROW WHEN (NEW.policy<>'OFF') EXECUTE FUNCTION org_tracking_device_hold();
CREATE TRIGGER org_device_hold BEFORE INSERT ON org_tracking_segments
 FOR EACH ROW EXECUTE FUNCTION org_tracking_device_hold();
CREATE TRIGGER org_device_hold BEFORE INSERT ON org_telematics_evidence
 FOR EACH ROW EXECUTE FUNCTION org_tracking_device_hold();
CREATE TRIGGER org_device_hold BEFORE INSERT OR UPDATE OF lat_e7,lon_e7,collected_at ON org_tracking_live_positions
 FOR EACH ROW WHEN (NEW.lat_e7 IS NOT NULL OR NEW.lon_e7 IS NOT NULL) EXECUTE FUNCTION org_tracking_device_hold();
