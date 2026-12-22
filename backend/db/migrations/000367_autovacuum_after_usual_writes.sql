-- Autovacuum waits for a share of a table, and that share outgrew what one
-- usual write brings: the weekly ANP import (about 19 000 rows) got neither
-- statistics nor a visibility map, so the week that everybody reads was planned
-- as one row. A fixed number of rows does not move away as the tables grow.
-- The setting takes a lock that reads and writes pass.
ALTER TABLE official_station_prices SET (
    autovacuum_analyze_scale_factor = 0, autovacuum_analyze_threshold = 5000,
    autovacuum_vacuum_insert_scale_factor = 0, autovacuum_vacuum_insert_threshold = 5000);
-- A registry sync leaves a few thousand dead rows, less than the fifth of the
-- stations that autovacuum waits for, spread over almost every page.
ALTER TABLE directory_stations SET (
    autovacuum_vacuum_scale_factor = 0, autovacuum_vacuum_threshold = 500);
