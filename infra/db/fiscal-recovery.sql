-- B-BR-FIS-042 / BUC-FIS-RECOVERY-02. Private psql input only.
-- The administrator supplies an independently retained source checkpoint.
-- No GRANT, key access, application endpoint or permission to issue.
\set ON_ERROR_STOP on
\set QUIET on
\set VERBOSITY terse
BEGIN;
SET LOCAL search_path = pg_catalog, pg_temp;
SET LOCAL lock_timeout = '5s';
SET LOCAL statement_timeout = '15s';
CREATE TEMP TABLE fiscal_recovery_input ON COMMIT DROP AS SELECT
 :'operator_login'::text AS operator_login, :'family'::text AS family,
 :'target_database'::text AS target_database, :'org_id'::uuid AS org_id,
 :'operation_id'::uuid AS operation_id, :'member_id'::uuid AS member_id,
 :'request_hash'::text AS request_hash, :'signed_sha256'::text AS signed_sha256,
 :'last_stage'::text AS last_stage, :'last_revision'::integer AS last_revision,
 :'lookup_count'::integer AS lookup_count, :'expires_epoch'::bigint AS expires_epoch;

-- Serialize admissions and revocations. Run only on the isolated target
-- while source and destination are quiesced. No locks span network I/O.
LOCK TABLE public.fiscal_journal_permits IN SHARE ROW EXCLUSIVE MODE;
DO $recovery$
DECLARE
 i pg_temp.fiscal_recovery_input%ROWTYPE;
 login_id oid;
 db_id oid;
 deadline timestamptz;
 target_table regclass;
 relation text;
 step_table text;
 found_match boolean;
 can_read boolean;
 is_steps boolean;
 column_name text;
BEGIN
 SELECT * INTO STRICT i FROM pg_temp.fiscal_recovery_input;
 IF current_user<>session_user OR i.target_database<>current_database()::text
    OR i.operator_login !~ '^[a-z_][a-z0-9_]{0,46}$' OR i.operator_login=current_user::text
    OR i.family NOT IN ('NFE','DPS','EVENT') OR i.last_stage NOT IN ('SENDING','CHECKING','UNCERTAIN')
    OR i.last_revision<4 OR i.lookup_count NOT BETWEEN 0 AND 2
    OR i.request_hash !~ '^[0-9a-f]{64}$' OR i.signed_sha256 !~ '^[0-9a-f]{64}$'
    OR row_security_active('public.fiscal_journal_permits') THEN
  RAISE EXCEPTION 'invalid recovery context';
 END IF;
 deadline:=to_timestamp(i.expires_epoch);
 SELECT oid INTO STRICT db_id FROM pg_database WHERE datname=current_database();
 SELECT oid INTO login_id FROM pg_roles
  WHERE rolname=i.operator_login AND rolcanlogin AND NOT
   (rolsuper OR rolcreaterole OR rolcreatedb OR rolreplication OR rolbypassrls);
 IF login_id IS NULL OR NOT isfinite(deadline) OR deadline<=clock_timestamp()
    OR EXISTS (SELECT FROM pg_auth_members WHERE member=login_id OR roleid=login_id)
    OR EXISTS (SELECT FROM pg_class WHERE relowner=login_id)
    OR EXISTS (SELECT FROM pg_database WHERE datdba=login_id)
    OR has_schema_privilege(login_id,'public','CREATE')
    OR EXISTS (SELECT FROM public.fiscal_journal_permits p WHERE p.login_name=i.operator_login
        OR (p.family=i.family AND p.access_mode='PRIMARY' AND p.expires_at>clock_timestamp())) THEN
  RAISE EXCEPTION 'unsafe recovery login or outstanding authority';
 END IF;

 -- Inspect actual table AND column grants. Only the step INSERT may write,
 -- and recorded_at must come from the database.
 step_table:='org_fiscal_'||lower(i.family)||'_steps';
 FOREACH relation IN ARRAY ARRAY['fiscal_journal_permits',
  'org_fiscal_nfe_issuers','org_fiscal_nfe_series','org_fiscal_nfe_jobs','org_fiscal_nfe_steps',
  'org_fiscal_dps_series','org_fiscal_dps_jobs','org_fiscal_dps_steps',
  'org_fiscal_event_jobs','org_fiscal_event_steps','org_fiscal_event_returns']
 LOOP
  target_table:=format('public.%I',relation)::regclass;
  is_steps:=relation=step_table;
  -- The link to a ledger return is no part of a recovery.
  can_read:=relation='fiscal_journal_permits' OR (relation<>'org_fiscal_event_returns'
   AND starts_with(relation,'org_fiscal_'||lower(i.family)||'_'));
  IF has_table_privilege(login_id,target_table,'INSERT,UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER')
     OR has_any_column_privilege(login_id,target_table,'UPDATE,REFERENCES')
     OR has_table_privilege(login_id,target_table,'SELECT')<>can_read
     OR (NOT can_read AND has_any_column_privilege(login_id,target_table,'SELECT'))
     OR (NOT is_steps AND has_any_column_privilege(login_id,target_table,'INSERT'))
     OR NOT EXISTS (SELECT FROM pg_class WHERE oid=target_table AND relrowsecurity
            AND (relation='fiscal_journal_permits' OR relforcerowsecurity)) THEN
   RAISE EXCEPTION 'unsafe recovery journal grants';
  END IF;
  -- A policy limited to another role does not protect this observer.
  -- Check the release's named restrictive pair and public role targets.
  IF relation='fiscal_journal_permits' THEN
   IF NOT EXISTS (SELECT FROM pg_class c WHERE c.oid=target_table AND c.relpersistence='u')
      OR NOT EXISTS (SELECT FROM pg_policy WHERE polrelid=target_table
         AND polname='fiscal_permit_self' AND polcmd='r' AND polroles=ARRAY[0]::oid[]
         AND polqual IS NOT NULL)
      OR EXISTS (SELECT FROM pg_policy WHERE polrelid=target_table AND polname<>'fiscal_permit_self') THEN
    RAISE EXCEPTION 'unexpected permit storage or policy';
   END IF;
  ELSIF (SELECT count(*) FROM pg_policy WHERE polrelid=target_table
       AND NOT polpermissive AND polroles=ARRAY[0]::oid[]
       AND ((polname=relation||'_permit_read' AND polcmd='r' AND polqual IS NOT NULL)
         OR (polname=relation||'_permit_append' AND polcmd='a' AND polwithcheck IS NOT NULL)))<>2 THEN
   RAISE EXCEPTION 'incomplete recovery policy';
  END IF;
  IF is_steps THEN
   FOR column_name IN SELECT attname FROM pg_attribute
        WHERE attrelid=target_table AND attnum>0 AND NOT attisdropped
   LOOP
    IF has_column_privilege(login_id,target_table,column_name,'INSERT') <>
       (column_name IN ('org_id','operation_id','revision','actor_membership_id','stage',
                        'checks','prior_revision','prior_stage','prior_checks','evidence_box')) THEN
     RAISE EXCEPTION 'unsafe recovery step columns';
    END IF;
   END LOOP;
  END IF;
 END LOOP;

 PERFORM set_config('anpfuel.org_id',i.org_id::text,true);
 IF NOT EXISTS (SELECT FROM public.org_memberships m WHERE m.org_id=i.org_id
    AND m.id=i.member_id AND m.state='ACTIVE') OR NOT EXISTS (
    SELECT FROM public.org_audit_events a WHERE a.org_id=i.org_id AND a.operation_id=i.operation_id
      AND a.action='fiscal.'||lower(i.family)||'.reserved' AND a.request_hash=i.request_hash) THEN
  RAISE EXCEPTION 'unverified recovery operation';
 END IF;
 EXECUTE format('LOCK TABLE public.%I IN SHARE MODE',step_table);
 EXECUTE format($query$
  SELECT EXISTS (
    SELECT FROM public.%1$I e
    JOIN public.%1$I s USING (org_id,operation_id)
    JOIN public.%1$I intent USING (org_id,operation_id)
    WHERE e.org_id=$1 AND e.operation_id=$2
      AND s.stage='SIGNED' AND encode(sha256(s.evidence_box),'hex')=$3
      AND intent.stage='SENDING' AND intent.revision<=e.revision
      AND e.stage=$4 AND e.revision=$5 AND e.checks=$6
      AND NOT EXISTS (SELECT FROM public.%1$I later
         WHERE later.org_id=e.org_id AND later.operation_id=e.operation_id AND later.revision>e.revision)
  )$query$,step_table)
 INTO found_match USING i.org_id,i.operation_id,i.signed_sha256,i.last_stage,i.last_revision,i.lookup_count;
 IF NOT found_match OR deadline<=clock_timestamp() THEN
  RAISE EXCEPTION 'stale or unmatched recovery checkpoint';
 END IF;
 INSERT INTO public.fiscal_journal_permits
  (login_name,login_oid,database_name,database_oid,family,access_mode,org_id,operation_id,member_id,expires_at)
 VALUES (i.operator_login,login_id,current_database(),db_id,i.family,'RECOVERY',
         i.org_id,i.operation_id,i.member_id,deadline);
END
$recovery$;
COMMIT;
