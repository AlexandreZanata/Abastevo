-- B-BR-CHAT-09. Apply as migration owner on the migrated database:
--   psql -v ON_ERROR_STOP=1 -f infra/db/chat-role.sql
-- The operator separately grants this group to a dedicated, unprivileged
-- INHERIT login that has no direct grants, ownership or other memberships.
BEGIN;
DO $chat$
DECLARE
    group_oid oid;
BEGIN
    IF NOT EXISTS (SELECT FROM pg_catalog.pg_roles WHERE rolname = 'abastevo_chat') THEN
        CREATE ROLE abastevo_chat NOLOGIN NOINHERIT NOSUPERUSER NOBYPASSRLS
            NOCREATEDB NOCREATEROLE NOREPLICATION;
    END IF;
    SELECT oid INTO group_oid FROM pg_catalog.pg_roles WHERE rolname = 'abastevo_chat'
        AND NOT (rolcanlogin OR rolsuper OR rolbypassrls OR rolcreaterole OR rolcreatedb OR rolreplication);
    IF group_oid IS NULL OR current_user = 'abastevo_chat' OR session_user = 'abastevo_chat'
        OR EXISTS (SELECT FROM pg_catalog.pg_auth_members WHERE member = group_oid)
        OR EXISTS (SELECT FROM pg_catalog.pg_class WHERE relowner = group_oid)
        OR EXISTS (SELECT FROM pg_catalog.pg_proc WHERE proowner = group_oid)
        OR EXISTS (SELECT FROM pg_catalog.pg_type WHERE typowner = group_oid)
        OR EXISTS (SELECT FROM pg_catalog.pg_namespace WHERE nspowner = group_oid)
        OR EXISTS (SELECT FROM pg_catalog.pg_database WHERE datdba = group_oid)
        OR pg_catalog.has_schema_privilege(group_oid, 'public', 'CREATE')
        OR pg_catalog.has_database_privilege(group_oid, pg_catalog.current_database(), 'CREATE') THEN
        RAISE EXCEPTION 'chat requires an unprivileged, dedicated NOLOGIN group';
    END IF;
    EXECUTE pg_catalog.format('GRANT CONNECT ON DATABASE %I TO abastevo_chat', pg_catalog.current_database());
END
$chat$;

REVOKE ALL ON ALL TABLES IN SCHEMA public FROM abastevo_chat;
REVOKE ALL ON ALL SEQUENCES IN SCHEMA public FROM abastevo_chat;
REVOKE ALL ON ALL ROUTINES IN SCHEMA public FROM abastevo_chat;
GRANT USAGE ON SCHEMA public TO abastevo_chat;

-- LockKeyAccount and GetFamily use to_jsonb(row), requiring every column.
-- SELECT FOR UPDATE requires UPDATE on one column. The store never writes it.
GRANT SELECT (id, alias, status, created_at, display_name, enterprise_managed_org_id),
    UPDATE (created_at) ON TABLE public.accounts TO abastevo_chat;
GRANT SELECT (account_id, username_hash, key_lookup, key_salt, key_hash, created_at)
    ON TABLE public.account_key_credentials TO abastevo_chat;
GRANT SELECT (id, account_id, refresh_salt, refresh_hash, access_salt, access_hash,
              access_expires, issued_at, revoked_at, purpose),
    INSERT (id, account_id, refresh_salt, refresh_hash, access_salt, access_hash,
            access_expires, issued_at, revoked_at, purpose),
    UPDATE (revoked_at) ON TABLE public.account_session_families TO abastevo_chat;

-- Latest published revision and both listed and whole-sheet state coverage.
GRANT SELECT (revision_id) ON TABLE public.official_current_revisions TO abastevo_chat;
GRANT SELECT (id, survey_start, survey_end, published_at, import_run_id, status)
    ON TABLE public.official_revisions TO abastevo_chat;
GRANT SELECT (id, source_url, source_checksum, error_summary)
    ON TABLE public.official_import_runs TO abastevo_chat;
GRANT SELECT (station_id, amount_milli_brl, revision_id, fuel_product, unit, collected_on, id)
    ON TABLE public.official_station_prices TO abastevo_chat;
GRANT SELECT (id, status, state, municipality_code) ON TABLE public.directory_stations TO abastevo_chat;
GRANT SELECT (municipality_code, station_count, sum_milli_brl, min_milli_brl, max_milli_brl,
              observation_count, revision_id, fuel_product, unit)
    ON TABLE public.official_city_weeks TO abastevo_chat;
GRANT SELECT (station_count, revision_id) ON TABLE public.official_city_week_sources TO abastevo_chat;
GRANT SELECT (seller_count, revision_id, municipality_code)
    ON TABLE public.official_city_week_stations TO abastevo_chat;
COMMIT;
