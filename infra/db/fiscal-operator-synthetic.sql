-- B-BR-FIS-240. Private psql input only, on a disposable development database.
-- It prepares the separate login of the synthetic operator process
-- (docs/enterprise/fiscal/operations.md#operator-process) and opens the
-- primary permit of both journals for a few hours. Never run it on a server or
-- on a restored copy: nothing here is an approval to issue.
-- The administrator creates the ordinary login and its password first, then
-- runs this as the owner of the schema. Run it again to renew the permit:
--   psql -X -v operator_login=fiscal_operator -v runtime_role=anpfuel_runtime \
--     -v permit_hours=8 -v synthetic=confirmed -f infra/db/fiscal-operator-synthetic.sql
\set ON_ERROR_STOP on
BEGIN;
SET LOCAL search_path = pg_catalog, pg_temp;
SET LOCAL lock_timeout = '5s';
SELECT set_config('abastevo.operator_login', :'operator_login', true),
       set_config('abastevo.runtime_role', :'runtime_role', true),
       set_config('abastevo.permit_hours', :'permit_hours', true),
       set_config('abastevo.synthetic', :'synthetic', true);
LOCK TABLE public.fiscal_journal_permits IN SHARE ROW EXCLUSIVE MODE;
DO $operator$
DECLARE
 login_name constant text:=current_setting('abastevo.operator_login');
 runtime_role constant text:=current_setting('abastevo.runtime_role');
 hours constant integer:=current_setting('abastevo.permit_hours')::integer;
 login_oid oid;
 relation text;
BEGIN
 IF current_setting('abastevo.synthetic')<>'confirmed' OR hours NOT BETWEEN 1 AND 24
    OR login_name !~ '^[a-z_][a-z0-9_]{0,46}$' OR login_name IN (current_user,session_user,runtime_role)
    OR row_security_active('public.fiscal_journal_permits') THEN
  RAISE EXCEPTION 'the owner of the schema must confirm a synthetic database';
 END IF;
 SELECT oid INTO login_oid FROM pg_roles WHERE rolname=login_name AND rolcanlogin AND rolinherit
  AND NOT (rolsuper OR rolbypassrls OR rolcreaterole OR rolcreatedb OR rolreplication);
 IF login_oid IS NULL OR EXISTS (SELECT FROM pg_class WHERE relowner=login_oid)
    OR EXISTS (SELECT FROM pg_auth_members WHERE roleid=login_oid)
    OR EXISTS (SELECT FROM pg_auth_members m JOIN pg_roles r ON r.oid=m.roleid WHERE m.member=login_oid AND r.rolname<>runtime_role)
    OR NOT EXISTS (SELECT FROM pg_roles WHERE rolname=runtime_role AND NOT (rolsuper OR rolbypassrls)) THEN
  RAISE EXCEPTION 'the operator process requires a dedicated ordinary login';
 END IF;
 -- A recovery permit marks a restored copy. Numbers must not move there.
 IF EXISTS (SELECT FROM public.fiscal_journal_permits WHERE access_mode='RECOVERY') THEN
  RAISE EXCEPTION 'a restored copy never receives a primary permit';
 END IF;
 -- Membership checks, audit and drafts use the ordinary rights of the
 -- application. The journals and their document count are the only addition.
 EXECUTE format('GRANT %I TO %I',runtime_role,login_name);
 FOREACH relation IN ARRAY ARRAY['org_fiscal_nfe_issuers','org_fiscal_nfe_series','org_fiscal_nfe_jobs','org_fiscal_nfe_steps',
   'org_fiscal_dps_series','org_fiscal_dps_jobs','org_fiscal_dps_steps'] LOOP
  EXECUTE format('GRANT SELECT, INSERT ON public.%I TO %I',relation,login_name);
 END LOOP;
 EXECUTE format('GRANT INSERT ON public.org_fiscal_documents TO %I',login_name);
 EXECUTE format('GRANT SELECT ON public.fiscal_journal_permits TO %I',login_name);
 INSERT INTO public.fiscal_journal_permits(login_name,login_oid,database_name,database_oid,family,access_mode,expires_at)
  SELECT login_name,login_oid,d.datname,d.oid,f,'PRIMARY',clock_timestamp()+make_interval(hours=>hours)
  FROM pg_database d CROSS JOIN unnest(ARRAY['NFE','DPS']) f WHERE d.datname=current_database()
 ON CONFLICT ON CONSTRAINT fiscal_journal_permits_pkey DO UPDATE SET login_oid=EXCLUDED.login_oid,
  database_name=EXCLUDED.database_name,database_oid=EXCLUDED.database_oid,expires_at=EXCLUDED.expires_at;
END
$operator$;
COMMIT;
