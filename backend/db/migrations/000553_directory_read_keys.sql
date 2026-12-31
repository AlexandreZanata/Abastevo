-- A reader needs to know whether any relevant writer committed since its
-- last snapshot. Preserve the whole vector (not max(xid), as transactions
-- may commit out of order). One small row per writer lane keeps imports
-- from serializing every editor on a single counter.
CREATE TABLE directory_nearby_versions (
    lane smallint PRIMARY KEY CHECK (lane BETWEEN 0 AND 255),
    revision text NOT NULL
);
REVOKE ALL ON directory_nearby_versions FROM PUBLIC;

CREATE FUNCTION mark_nearby_source() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $$
DECLARE
    writer smallint := pg_backend_pid() % 256;
    stamp text := pg_current_xact_id()::text;
BEGIN
    IF NOT EXISTS (SELECT FROM public.directory_nearby_versions WHERE lane = writer AND revision = stamp) THEN
        INSERT INTO public.directory_nearby_versions(lane, revision)
        VALUES (writer, stamp)
        ON CONFLICT (lane) DO UPDATE SET revision = EXCLUDED.revision;
    END IF;
    RETURN NULL;
END $$;
REVOKE ALL ON FUNCTION mark_nearby_source() FROM PUBLIC;

CREATE TRIGGER nearby_stations_changed AFTER INSERT OR UPDATE OR DELETE OR TRUNCATE ON directory_stations
    FOR EACH STATEMENT EXECUTE FUNCTION mark_nearby_source();
CREATE TRIGGER nearby_identifiers_changed AFTER INSERT OR UPDATE OR DELETE OR TRUNCATE ON directory_identifiers
    FOR EACH STATEMENT EXECUTE FUNCTION mark_nearby_source();
CREATE TRIGGER nearby_registry_changed AFTER INSERT OR UPDATE OR DELETE OR TRUNCATE ON registry_assertions
    FOR EACH STATEMENT EXECUTE FUNCTION mark_nearby_source();
CREATE TRIGGER nearby_runs_changed AFTER INSERT OR UPDATE OR DELETE OR TRUNCATE ON registry_source_runs
    FOR EACH STATEMENT EXECUTE FUNCTION mark_nearby_source();

-- Keep all existing owner/time lookups and add a stable tie-breaker.
CREATE INDEX station_suggestions_owner_page_idx ON station_suggestions (account_id, created_at DESC, id DESC);
CREATE INDEX station_corrections_owner_page_idx ON station_corrections (account_id, created_at DESC, id DESC);
DROP INDEX station_suggestions_owner_idx;
DROP INDEX station_corrections_owner_idx;
