-- Read-only login of the scheduled alert evaluator (`ops monitoring eval`,
-- docs/operations/monitoring.md). It can read only the job-queue columns the
-- job rules need, the lifecycle facts that count companies waiting for
-- approval, the state and deadline that count coin photos about to expire, the
-- state and sizes that total the attachments of help reports, the state and
-- reason of each data source, the date, state and revisions that count
-- scheduled forum posts, the counts of public.fiscal_health() and the incidents
-- of the modules with the time of the last look at them: no payload, no error
-- text, no post title or text, no company, account or station, no other table.
-- Apply after 000642 as the migration owner to an existing ordinary login;
-- the operator creates the login and sets its password from a secret first:
--   psql "<owner DSN>" -v ON_ERROR_STOP=1 -v monitoring_role=abastevo_monitoring -f infra/db/monitoring-role.sql
-- Idempotent. It refuses a privileged, owning or member login.
BEGIN;
SELECT pg_catalog.set_config('abastevo.monitoring_role', :'monitoring_role', true);

DO $monitoring_role$
DECLARE
    role_name text := pg_catalog.current_setting('abastevo.monitoring_role');
    role_oid oid;
BEGIN
    IF role_name !~ '^[a-z_][a-z0-9_]{0,46}$' OR role_name IN (current_user, session_user) THEN
        RAISE EXCEPTION 'a distinct lowercase monitoring login is required';
    END IF;
    SELECT oid INTO role_oid FROM pg_catalog.pg_roles WHERE rolname = role_name AND rolcanlogin
        AND NOT (rolsuper OR rolbypassrls OR rolcreaterole OR rolcreatedb OR rolreplication);
    IF role_oid IS NULL OR EXISTS (SELECT 1 FROM pg_catalog.pg_auth_members WHERE member = role_oid OR roleid = role_oid)
       OR EXISTS (SELECT 1 FROM pg_catalog.pg_class WHERE relowner = role_oid)
       OR pg_catalog.has_schema_privilege(role_oid, 'public', 'CREATE')
       OR pg_catalog.has_table_privilege(role_oid, 'public.job_queue', 'INSERT,UPDATE,DELETE,TRUNCATE')
       OR pg_catalog.has_table_privilege(role_oid, 'public.job_dead_acknowledgements', 'INSERT,UPDATE,DELETE,TRUNCATE')
       OR pg_catalog.has_table_privilege(role_oid, 'public.org_platform_index', 'INSERT,UPDATE,DELETE,TRUNCATE')
       OR pg_catalog.has_table_privilege(role_oid, 'public.coin_visits', 'INSERT,UPDATE,DELETE,TRUNCATE')
       OR pg_catalog.has_table_privilege(role_oid, 'public.helpdesk_files', 'INSERT,UPDATE,DELETE,TRUNCATE')
       OR pg_catalog.has_table_privilege(role_oid, 'public.source_checks', 'INSERT,UPDATE,DELETE,TRUNCATE')
       OR pg_catalog.has_table_privilege(role_oid, 'public.forum_post_schedules', 'INSERT,UPDATE,DELETE,TRUNCATE')
       OR pg_catalog.has_table_privilege(role_oid, 'public.forum_posts', 'INSERT,UPDATE,DELETE,TRUNCATE')
       OR pg_catalog.has_table_privilege(role_oid, 'public.module_incidents', 'INSERT,UPDATE,DELETE,TRUNCATE')
       OR pg_catalog.has_table_privilege(role_oid, 'public.module_signals', 'INSERT,UPDATE,DELETE,TRUNCATE') THEN
        RAISE EXCEPTION 'the monitoring evaluator requires a dedicated read-only ordinary login';
    END IF;
    EXECUTE pg_catalog.format('GRANT CONNECT ON DATABASE %I TO %I', pg_catalog.current_database(), role_name);
    EXECUTE pg_catalog.format('ALTER ROLE %I SET default_transaction_read_only = on', role_name);
END
$monitoring_role$;

GRANT USAGE ON SCHEMA public TO :"monitoring_role";
GRANT SELECT (id, kind, status, attempts, lease_token, created_at) ON TABLE public.job_queue TO :"monitoring_role";
GRANT SELECT (job_id, lease_token) ON TABLE public.job_dead_acknowledgements TO :"monitoring_role";
GRANT SELECT (state, pilot, approved, requested_at) ON TABLE public.org_platform_index TO :"monitoring_role";
GRANT SELECT (review_state, review_deadline) ON TABLE public.coin_visits TO :"monitoring_role";
GRANT SELECT (state, kind, declared_bytes, final_bytes, thumbnail_bytes, held_until) ON TABLE public.helpdesk_files TO :"monitoring_role";
GRANT SELECT (source, checked_on, state, reason, detail, checked_at) ON TABLE public.source_checks TO :"monitoring_role";
GRANT SELECT (post_id, state, approved_revision, publish_at) ON TABLE public.forum_post_schedules TO :"monitoring_role";
GRANT SELECT (id, revision) ON TABLE public.forum_posts TO :"monitoring_role";
GRANT SELECT (id, module, signal, level, detail, revision, opened_at, closed_at) ON TABLE public.module_incidents TO :"monitoring_role";
GRANT SELECT (module, signal, blind, looked_at) ON TABLE public.module_signals TO :"monitoring_role";
GRANT EXECUTE ON FUNCTION public.fiscal_health() TO :"monitoring_role";
COMMIT;
