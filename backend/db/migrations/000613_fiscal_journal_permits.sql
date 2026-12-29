-- B-BR-FIS-042. Local authority is separate from the encrypted journals.
-- Keep this table EMPTY in logical backups. Crash recovery must close it
-- too. No migration, runtime grant or application creates a permit.
CREATE UNLOGGED TABLE public.fiscal_journal_permits (
 login_name name NOT NULL,
 login_oid oid NOT NULL,
 database_name name NOT NULL,
 database_oid oid NOT NULL,
 family text NOT NULL CHECK (family IN ('NFE','DPS')),
 access_mode text NOT NULL CHECK (access_mode IN ('PRIMARY','RECOVERY')),
 org_id uuid,
 operation_id uuid,
 member_id uuid,
 expires_at timestamptz NOT NULL CHECK (isfinite(expires_at)),
 PRIMARY KEY (login_name,family),
 CHECK ((access_mode='PRIMARY' AND org_id IS NULL AND operation_id IS NULL AND member_id IS NULL)
     OR (access_mode='RECOVERY' AND org_id IS NOT NULL AND operation_id IS NOT NULL AND member_id IS NOT NULL))
);

-- Only the administrator that owns the table provisions permits. Strip any
-- inherited default ACL before commit. A fresh operator gets SELECT only.
REVOKE ALL ON public.fiscal_journal_permits FROM PUBLIC;
DO $$
DECLARE grantee_name name;
BEGIN
 FOR grantee_name IN
  SELECT DISTINCT r.rolname
  FROM pg_catalog.pg_class c
  CROSS JOIN LATERAL pg_catalog.aclexplode(c.relacl) a
  JOIN pg_catalog.pg_roles r ON r.oid=a.grantee
  WHERE c.oid='public.fiscal_journal_permits'::regclass AND a.grantee<>c.relowner
 LOOP
  EXECUTE pg_catalog.format('REVOKE ALL ON TABLE public.fiscal_journal_permits FROM %I',grantee_name);
 END LOOP;
 IF EXISTS (
  SELECT FROM pg_catalog.pg_class c CROSS JOIN LATERAL pg_catalog.aclexplode(c.relacl) a
  WHERE c.oid='public.fiscal_journal_permits'::regclass AND a.grantee<>c.relowner
 ) THEN
  RAISE EXCEPTION 'unexpected issuer permit grant';
 END IF;
END $$;

ALTER TABLE public.fiscal_journal_permits ENABLE ROW LEVEL SECURITY;
CREATE POLICY fiscal_permit_self ON public.fiscal_journal_permits FOR SELECT
 USING (login_name=current_user AND current_user=session_user
    AND database_name=current_database()
    AND database_oid=(SELECT d.oid FROM pg_catalog.pg_database d WHERE d.datname=current_database())
    AND login_oid=(SELECT r.oid FROM pg_catalog.pg_roles r WHERE r.rolname=current_user
                    AND r.rolcanlogin AND NOT r.rolbypassrls AND NOT r.rolsuper)
    AND expires_at>clock_timestamp());

-- Restrictive policies intersect the original forced organization policies.
-- No worker may allocate a number or append an outbound intent on a restore.
-- Recovery can see only the approved job, steps and referenced numbering rows.

CREATE POLICY org_fiscal_nfe_jobs_permit_read ON public.org_fiscal_nfe_jobs AS RESTRICTIVE FOR SELECT
 USING (EXISTS (
  SELECT FROM public.fiscal_journal_permits p
  WHERE p.family='NFE' AND (p.access_mode='PRIMARY'
     OR (p.org_id=org_fiscal_nfe_jobs.org_id AND p.operation_id=org_fiscal_nfe_jobs.operation_id))
 ));
CREATE POLICY org_fiscal_nfe_jobs_permit_append ON public.org_fiscal_nfe_jobs AS RESTRICTIVE FOR INSERT
 WITH CHECK (EXISTS (
  SELECT FROM public.fiscal_journal_permits p
  WHERE p.family='NFE' AND p.access_mode='PRIMARY'
 ));

CREATE POLICY org_fiscal_nfe_steps_permit_read ON public.org_fiscal_nfe_steps AS RESTRICTIVE FOR SELECT
 USING (EXISTS (
  SELECT FROM public.fiscal_journal_permits p
  WHERE p.family='NFE' AND (p.access_mode='PRIMARY'
     OR (p.org_id=org_fiscal_nfe_steps.org_id AND p.operation_id=org_fiscal_nfe_steps.operation_id))
 ));
CREATE POLICY org_fiscal_nfe_steps_permit_append ON public.org_fiscal_nfe_steps AS RESTRICTIVE FOR INSERT
 WITH CHECK (EXISTS (
  SELECT FROM public.fiscal_journal_permits p
  WHERE p.family='NFE' AND (p.access_mode='PRIMARY'
     OR (p.access_mode='RECOVERY' AND p.org_id=org_fiscal_nfe_steps.org_id AND p.operation_id=org_fiscal_nfe_steps.operation_id
       AND p.member_id=org_fiscal_nfe_steps.actor_membership_id
       AND ((stage='CHECKING' AND prior_stage IN ('SENDING','CHECKING','UNCERTAIN'))
         OR (stage IN ('MATCHED','UNCERTAIN') AND prior_stage='CHECKING')
         OR (stage='REVIEW' AND prior_stage IN ('CHECKING','UNCERTAIN') AND checks=3))))
 ));

CREATE POLICY org_fiscal_nfe_issuers_permit_read ON public.org_fiscal_nfe_issuers AS RESTRICTIVE FOR SELECT
 USING (EXISTS (
  SELECT FROM public.fiscal_journal_permits p
  WHERE p.family='NFE' AND (p.access_mode='PRIMARY'
     OR (p.org_id=org_fiscal_nfe_issuers.org_id AND EXISTS (
        SELECT FROM public.org_fiscal_nfe_jobs j
         WHERE j.org_id=p.org_id AND j.operation_id=p.operation_id
           AND j.issuer_key=org_fiscal_nfe_issuers.issuer_key)))
 ));
CREATE POLICY org_fiscal_nfe_issuers_permit_append ON public.org_fiscal_nfe_issuers AS RESTRICTIVE FOR INSERT
 WITH CHECK (EXISTS (
  SELECT FROM public.fiscal_journal_permits p
  WHERE p.family='NFE' AND p.access_mode='PRIMARY'
 ));

CREATE POLICY org_fiscal_nfe_series_permit_read ON public.org_fiscal_nfe_series AS RESTRICTIVE FOR SELECT
 USING (EXISTS (
  SELECT FROM public.fiscal_journal_permits p
  WHERE p.family='NFE' AND (p.access_mode='PRIMARY'
     OR (p.org_id=org_fiscal_nfe_series.org_id AND EXISTS (
        SELECT FROM public.org_fiscal_nfe_jobs j
         WHERE j.org_id=p.org_id AND j.operation_id=p.operation_id
           AND j.issuer_key=org_fiscal_nfe_series.issuer_key AND j.series=org_fiscal_nfe_series.series)))
 ));
CREATE POLICY org_fiscal_nfe_series_permit_append ON public.org_fiscal_nfe_series AS RESTRICTIVE FOR INSERT
 WITH CHECK (EXISTS (
  SELECT FROM public.fiscal_journal_permits p
  WHERE p.family='NFE' AND p.access_mode='PRIMARY'
 ));

CREATE POLICY org_fiscal_dps_jobs_permit_read ON public.org_fiscal_dps_jobs AS RESTRICTIVE FOR SELECT
 USING (EXISTS (
  SELECT FROM public.fiscal_journal_permits p
  WHERE p.family='DPS' AND (p.access_mode='PRIMARY'
     OR (p.org_id=org_fiscal_dps_jobs.org_id AND p.operation_id=org_fiscal_dps_jobs.operation_id))
 ));
CREATE POLICY org_fiscal_dps_jobs_permit_append ON public.org_fiscal_dps_jobs AS RESTRICTIVE FOR INSERT
 WITH CHECK (EXISTS (
  SELECT FROM public.fiscal_journal_permits p
  WHERE p.family='DPS' AND p.access_mode='PRIMARY'
 ));

CREATE POLICY org_fiscal_dps_steps_permit_read ON public.org_fiscal_dps_steps AS RESTRICTIVE FOR SELECT
 USING (EXISTS (
  SELECT FROM public.fiscal_journal_permits p
  WHERE p.family='DPS' AND (p.access_mode='PRIMARY'
     OR (p.org_id=org_fiscal_dps_steps.org_id AND p.operation_id=org_fiscal_dps_steps.operation_id))
 ));
CREATE POLICY org_fiscal_dps_steps_permit_append ON public.org_fiscal_dps_steps AS RESTRICTIVE FOR INSERT
 WITH CHECK (EXISTS (
  SELECT FROM public.fiscal_journal_permits p
  WHERE p.family='DPS' AND (p.access_mode='PRIMARY'
     OR (p.access_mode='RECOVERY' AND p.org_id=org_fiscal_dps_steps.org_id AND p.operation_id=org_fiscal_dps_steps.operation_id
       AND p.member_id=org_fiscal_dps_steps.actor_membership_id
       AND ((stage='CHECKING' AND prior_stage IN ('SENDING','CHECKING','UNCERTAIN'))
         OR (stage IN ('MATCHED','UNCERTAIN') AND prior_stage='CHECKING')
         OR (stage='REVIEW' AND prior_stage IN ('CHECKING','UNCERTAIN') AND checks=3))))
 ));

CREATE POLICY org_fiscal_dps_series_permit_read ON public.org_fiscal_dps_series AS RESTRICTIVE FOR SELECT
 USING (EXISTS (
  SELECT FROM public.fiscal_journal_permits p
  WHERE p.family='DPS' AND (p.access_mode='PRIMARY'
     OR (p.org_id=org_fiscal_dps_series.org_id AND EXISTS (
        SELECT FROM public.org_fiscal_dps_jobs j
         WHERE j.org_id=p.org_id AND j.operation_id=p.operation_id
           AND j.space_key=org_fiscal_dps_series.space_key)))
 ));
CREATE POLICY org_fiscal_dps_series_permit_append ON public.org_fiscal_dps_series AS RESTRICTIVE FOR INSERT
 WITH CHECK (EXISTS (
  SELECT FROM public.fiscal_journal_permits p
  WHERE p.family='DPS' AND p.access_mode='PRIMARY'
 ));
