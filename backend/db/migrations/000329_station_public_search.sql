-- 000329: indexed public station search. The column holds the CPF-minimized
-- display and legal names (B-BR-017), one per line, so a search neither runs
-- two regular expressions per station nor matches a hidden CPF. The lookahead
-- keeps the separator available for a second adjacent token, as in
-- kernel.PublicStationLegalName. Names change rarely, so index entries are
-- written at once and searches never read a pending list.
CREATE EXTENSION IF NOT EXISTS pg_trgm;
ALTER TABLE directory_stations ADD COLUMN public_search_name TEXT NOT NULL GENERATED ALWAYS AS (
    regexp_replace(display_name, '(^|[^0-9A-Za-z])([0-9]{11}|[0-9]{3}[.][0-9]{3}[.][0-9]{3}-[0-9]{2})(?=[^0-9A-Za-z]|$)', '\1', 'g')
    || E'\n' ||
    coalesce(regexp_replace(legal_name, '(^|[^0-9A-Za-z])([0-9]{11}|[0-9]{3}[.][0-9]{3}[.][0-9]{3}-[0-9]{2})(?=[^0-9A-Za-z]|$)', '\1', 'g'), '')
) STORED;
CREATE INDEX directory_stations_public_search_idx ON directory_stations USING gin (public_search_name gin_trgm_ops) WITH (fastupdate = off);
