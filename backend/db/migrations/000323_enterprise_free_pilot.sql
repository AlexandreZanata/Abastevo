-- Pilot declarations are immutable. The row constraint pins both triples,
-- including for SQL clients. No existing declaration changes mode.
ALTER TABLE org_onboarding_commands DROP CONSTRAINT org_onboarding_commands_check,
 ADD CONSTRAINT org_onboarding_commands_check CHECK((kind='CREATED' AND unit_id IS NOT NULL AND employee_id IS NOT NULL AND membership_id IS NOT NULL AND assignment_id IS NOT NULL
  AND terms_version IS NOT NULL AND terms_digest IS NOT NULL AND terms_kind IS NOT NULL
  AND ((terms_version='enterprise-synthetic-dpa-v1' AND terms_digest='590cc4cf31e1909ac9baacb76092897f3dba07b95719953b0f4588b51348f8b3'
  AND terms_kind='SYNTHETIC')
  OR (terms_version='enterprise-free-pilot-v1' AND terms_digest='0597f572941e5079298a99bcf170329a67a51335c4194679e1612ace6254fe78' AND terms_kind='PILOT'))
  AND result_revision=1)
  OR (kind='ACTIVATED' AND unit_id IS NULL AND employee_id IS NULL AND membership_id IS NULL AND assignment_id IS NULL
   AND terms_version IS NULL AND terms_digest IS NULL AND terms_kind IS NULL AND result_revision>1));

CREATE OR REPLACE FUNCTION org_setup_activation_guard() RETURNS trigger
 LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
 IF NOT EXISTS(SELECT 1 FROM public.org_units WHERE org_id=NEW.org_id AND state='ACTIVE')
  OR NOT EXISTS(SELECT 1 FROM public.org_onboarding_commands WHERE org_id=NEW.org_id AND kind='CREATED'
   AND terms_kind IN ('SYNTHETIC','PILOT'))
  OR NOT public.org_access_owner_coverage(NEW.org_id,NULL,NULL,NULL) THEN
  RAISE EXCEPTION USING ERRCODE='P7504',MESSAGE='organization setup incomplete';
 END IF;
 RETURN NEW;
END $$;
