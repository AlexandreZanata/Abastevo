-- The database image installed these three when the database was created. No
-- table, function or query uses them. PostGIS images from 3.7 on no longer bring
-- the geocoder: a newer server would keep an extension without its files, and a
-- backup made there would not restore. Without CASCADE an unknown use stops the
-- migration and nothing changes.
DROP EXTENSION IF EXISTS postgis_tiger_geocoder;
DROP EXTENSION IF EXISTS postgis_topology;
DROP EXTENSION IF EXISTS fuzzystrmatch;
-- Their schemas stay behind, empty.
DROP SCHEMA IF EXISTS tiger;
DROP SCHEMA IF EXISTS tiger_data;
DROP SCHEMA IF EXISTS topology;

-- The same installation put those schemas in the search path of the database.
-- Another value was set by somebody and stays.
DO $$
BEGIN
    IF EXISTS (
        SELECT FROM pg_catalog.pg_db_role_setting AS s
        JOIN pg_catalog.pg_database AS d ON d.oid = s.setdatabase
        CROSS JOIN LATERAL unnest(s.setconfig) AS c
        WHERE d.datname = current_database() AND s.setrole = 0
            AND c IN ('search_path="$user", public, tiger, topology', 'search_path="$user", public, topology, tiger')
    ) THEN
        EXECUTE format('ALTER DATABASE %I RESET search_path', current_database());
    END IF;
END $$;
