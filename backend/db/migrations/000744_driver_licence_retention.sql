-- 000744: licence data ends 90 days after the access of the person
-- (BR-IDN-040, schedule 10.1). One definition serves the reads and the purge.

-- The person had an access, every membership ended, and the last one ended 90
-- days ago. An invitation that nobody used is a membership without a start: it
-- begins no period alone, and it moves the end of one that an access began.
-- Facts that were first registered after that end have 90 days of their own. A
-- person who never had an access keeps them. Records that a merge joined
-- (BR-IDN-035) are one person: up finds the record that stayed, and person all
-- of its records. A legal hold on any of them or of their memberships, or on no
-- exact target, keeps everything until that same hold is released.
CREATE FUNCTION org_driver_licence_expired(selected_org UUID,selected_employee UUID,registered TIMESTAMPTZ,selected TIMESTAMPTZ) RETURNS BOOLEAN
 LANGUAGE sql STABLE SET search_path=pg_catalog AS $$
 WITH RECURSIVE up(id,next) AS(
   SELECT e.id,e.merged_into FROM public.org_employee_identities e WHERE e.org_id=selected_org AND e.id=selected_employee
   UNION SELECT e.id,e.merged_into FROM up JOIN public.org_employee_identities e ON e.org_id=selected_org AND e.id=up.next),
  person(id) AS(
   SELECT id FROM up WHERE next IS NULL
   UNION SELECT e.id FROM person p JOIN public.org_employee_identities e ON e.org_id=selected_org AND e.merged_into=p.id),
  access AS(SELECT m.id,m.state,m.started_at,m.ended_at FROM person p JOIN public.org_memberships m ON m.org_id=selected_org AND m.employee_id=p.id)
 SELECT COALESCE((SELECT bool_and(a.state='ENDED') AND bool_or(a.started_at IS NOT NULL) AND GREATEST(max(a.ended_at),registered)+interval '2160 hours'<=selected FROM access a),false)
  AND NOT EXISTS(SELECT 1 FROM public.org_retention_and_holds h WHERE h.org_id=selected_org AND h.record_kind='LEGAL_HOLD' AND h.hold_active
   AND(h.target_id IS NULL OR h.target_id IN(SELECT id FROM person UNION ALL SELECT id FROM access))
   AND NOT EXISTS(SELECT 1 FROM public.org_retention_and_holds r WHERE r.org_id=h.org_id AND r.record_kind='LEGAL_HOLD'
    AND r.category=h.category AND r.target_id IS NOT DISTINCT FROM h.target_id AND NOT r.hold_active AND(r.created_at,r.id)>(h.created_at,h.id)))
$$;

-- The purge holds the company while it asks for each person, and the indexes of
-- before reach only an access that lasts.
CREATE INDEX org_memberships_employee ON org_memberships(org_id,employee_id);

-- Nothing else deletes a profile. TRUNCATE stays refused. Every command that
-- writes a hold, a membership or a merge first takes the row of the company, so
-- the check after that lock sees all of them.
CREATE FUNCTION org_driver_profile_expire() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
 PERFORM 1 FROM public.organizations WHERE org_id=OLD.org_id FOR UPDATE;
 IF NOT public.org_driver_licence_expired(OLD.org_id,OLD.employee_id,OLD.created_at,clock_timestamp()) THEN
  RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='licence data is inside its period or held';END IF;
 RETURN OLD;
END $$;
DROP TRIGGER org_driver_profile_keep ON org_driver_profiles;
CREATE TRIGGER org_driver_profile_keep BEFORE TRUNCATE ON org_driver_profiles FOR EACH STATEMENT EXECUTE FUNCTION org_identity_keep_history();
CREATE TRIGGER org_driver_profile_expire BEFORE DELETE ON org_driver_profiles FOR EACH ROW EXECUTE FUNCTION org_driver_profile_expire();

-- B-BR-EMP-693. Each successful write reserves one immutable audit event
-- before saving the profile. Reuse that count across expiry without retaining
-- licence facts. This also protects writes by the previous server. The
-- existing write trigger first checks revision 1 and locks the organization.
CREATE INDEX org_driver_profile_events ON org_audit_events(org_id,target_id)
 WHERE target_type='employee' AND action IN ('idn.driver_profile.changed','idn.driver_profile.removed');
CREATE FUNCTION org_next_driver_profile_revision() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
 SELECT greatest(NEW.revision,count(*)) INTO NEW.revision
 FROM public.org_audit_events a WHERE (a.org_id,a.target_id)=(NEW.org_id,NEW.employee_id)
 AND a.target_type='employee' AND a.action IN ('idn.driver_profile.changed','idn.driver_profile.removed');
 RETURN NEW;
END $$;
CREATE TRIGGER org_driver_profile_write_revision BEFORE INSERT ON org_driver_profiles
 FOR EACH ROW EXECUTE FUNCTION org_next_driver_profile_revision();
