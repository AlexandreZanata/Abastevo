-- EMP-IDN-014 (B-BR-EMP-690..694). The optional driver profile of an employee:
-- the licence categories and the last valid day, and no other column. There is
-- one current row per employee. Replaced facts are not kept, because licence
-- data must be removable; the audit event that each change names is kept.
-- Eligibility is computed when asked and has no column. No existing row is
-- written.

-- One definition of the switch of BR-MAINT-040: off until it is turned on.
CREATE FUNCTION org_driver_licence_control(selected_org UUID) RETURNS BOOLEAN
 LANGUAGE sql STABLE SET search_path=pg_catalog AS $$
 SELECT COALESCE((SELECT hold_active FROM public.org_retention_and_holds
  WHERE org_id=selected_org AND record_kind='POLICY' AND category='DRIVER_LICENCE_CONTROL' ORDER BY created_at DESC LIMIT 1),false)
$$;

-- Known categories, each once and in one order, so equal facts are equal rows.
CREATE FUNCTION org_driver_categories_valid(value TEXT[]) RETURNS BOOLEAN
 LANGUAGE sql IMMUTABLE PARALLEL SAFE SET search_path=pg_catalog AS $$
 SELECT COALESCE(value=ARRAY(SELECT c FROM unnest(value) AS c WHERE c IN('A','ACC','B','C','D','E') GROUP BY c ORDER BY c COLLATE "C"),false)
$$;

CREATE TABLE org_driver_profiles(
 org_id UUID NOT NULL,
 employee_id UUID NOT NULL,
 licence_categories TEXT[] NOT NULL DEFAULT '{}' CHECK(org_driver_categories_valid(licence_categories)),
 licence_expiry_day DATE CHECK(isfinite(licence_expiry_day) AND licence_expiry_day BETWEEN '0001-01-01'::date AND '9999-12-31'::date),
 revision BIGINT NOT NULL CHECK(revision>0),
 operation_id UUID NOT NULL,
 created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(org_id,employee_id),
 FOREIGN KEY(org_id,employee_id) REFERENCES org_employee_identities(org_id,id),
 FOREIGN KEY(org_id,operation_id) REFERENCES org_audit_events(org_id,operation_id)
);
ALTER TABLE org_driver_profiles ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_driver_profiles FORCE ROW LEVEL SECURITY;
CREATE POLICY org_driver_profiles_scope ON org_driver_profiles
 USING(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid)
 WITH CHECK(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
REVOKE ALL ON org_driver_profiles FROM PUBLIC;

-- Facts enter only with the control on and for somebody who has not left.
-- Removing them needs neither, so nobody is stuck with stored licence data.
CREATE FUNCTION org_driver_profile_guard() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE person RECORD;
BEGIN
 IF NEW.org_id IS DISTINCT FROM NULLIF(current_setting('anpfuel.org_id',true),'')::uuid THEN RAISE EXCEPTION USING ERRCODE='42501',MESSAGE='organization scope denied';END IF;
 PERFORM 1 FROM public.organizations WHERE org_id=NEW.org_id AND has_snapshot AND state IN('PENDING_SETUP','ACTIVE') FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='organization does not accept employee changes';END IF;
 SELECT state,merged_into INTO person FROM public.org_employee_identities WHERE org_id=NEW.org_id AND id=NEW.employee_id;
 IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='23503',MESSAGE='private reference not found';END IF;
 IF NEW.licence_categories<>'{}' OR NEW.licence_expiry_day IS NOT NULL THEN
  IF person.state='TERMINATED' OR person.merged_into IS NOT NULL THEN RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='employee does not accept licence facts';END IF;
  IF NOT public.org_driver_licence_control(NEW.org_id) THEN RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='licence control is off';END IF;
 ELSIF TG_OP='INSERT' THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='a driver profile starts with a licence fact';
 END IF;
 IF TG_OP='INSERT' THEN
  IF NEW.revision<>1 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='invalid initial driver profile';END IF;
  NEW.created_at=clock_timestamp();NEW.updated_at=NEW.created_at;
 ELSE
  IF(NEW.org_id,NEW.employee_id)<>(OLD.org_id,OLD.employee_id) OR NEW.revision<>OLD.revision+1 OR NEW.operation_id=OLD.operation_id THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='invalid driver profile revision, identity or operation';END IF;
  NEW.created_at=OLD.created_at;NEW.updated_at=clock_timestamp();
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER org_driver_profile_write BEFORE INSERT OR UPDATE ON org_driver_profiles FOR EACH ROW EXECUTE FUNCTION org_driver_profile_guard();
CREATE TRIGGER org_driver_profile_keep BEFORE DELETE OR TRUNCATE ON org_driver_profiles FOR EACH STATEMENT EXECUTE FUNCTION org_identity_keep_history();
