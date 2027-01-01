-- 000744: licence data ends 90 days after the access of the person
-- (BR-IDN-040, schedule 10.1). One definition serves the reads and the purge.

-- Every membership of the person ended, the last one 90 days ago. Facts that
-- were first registered after that end have 90 days of their own. A person who
-- never had an access keeps them. A legal hold on the person, or on no exact
-- target, keeps everything until that same hold is released.
CREATE FUNCTION org_driver_licence_expired(selected_org UUID,selected_employee UUID,registered TIMESTAMPTZ,selected TIMESTAMPTZ) RETURNS BOOLEAN
 LANGUAGE sql STABLE SET search_path=pg_catalog AS $$
 SELECT COALESCE((SELECT bool_and(m.state='ENDED') AND GREATEST(max(m.ended_at),registered)+interval '2160 hours'<=selected
   FROM public.org_memberships m WHERE m.org_id=selected_org AND m.employee_id=selected_employee),false)
  AND NOT EXISTS(SELECT 1 FROM public.org_retention_and_holds h WHERE h.org_id=selected_org AND h.record_kind='LEGAL_HOLD' AND h.hold_active
   AND(h.target_id IS NULL OR h.target_id=selected_employee OR h.target_id IN(SELECT m.id FROM public.org_memberships m WHERE m.org_id=selected_org AND m.employee_id=selected_employee))
   AND NOT EXISTS(SELECT 1 FROM public.org_retention_and_holds r WHERE r.org_id=h.org_id AND r.record_kind='LEGAL_HOLD'
    AND r.category=h.category AND r.target_id IS NOT DISTINCT FROM h.target_id AND NOT r.hold_active AND(r.created_at,r.id)>(h.created_at,h.id)))
$$;

-- Nothing else deletes a profile. TRUNCATE stays refused.
CREATE FUNCTION org_driver_profile_expire() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
 IF NOT public.org_driver_licence_expired(OLD.org_id,OLD.employee_id,OLD.created_at,clock_timestamp()) THEN
  RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='licence data is inside its period or held';END IF;
 RETURN OLD;
END $$;
DROP TRIGGER org_driver_profile_keep ON org_driver_profiles;
CREATE TRIGGER org_driver_profile_keep BEFORE TRUNCATE ON org_driver_profiles FOR EACH STATEMENT EXECUTE FUNCTION org_identity_keep_history();
CREATE TRIGGER org_driver_profile_expire BEFORE DELETE ON org_driver_profiles FOR EACH ROW EXECUTE FUNCTION org_driver_profile_expire();
