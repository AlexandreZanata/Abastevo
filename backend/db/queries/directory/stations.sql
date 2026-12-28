-- Owned by directory. Modules must not import another module's generated
-- package; cross-module reads use owned queries documented in DATA_MODEL.

-- name: CreateStation :one
INSERT INTO directory_stations (id, display_name, address, municipality_code, state)
VALUES (@id, @display_name, @address, @municipality_code, @state)
RETURNING id, display_name, municipality_code, state, status, created_at;

-- name: GetStation :one
SELECT id, display_name, legal_name, address_source, address, municipality_code, state, status,
    ST_AsText(current_point) AS current_point_wkt, current_quality,
    current_revision_id, created_at
FROM directory_stations
WHERE id = @id;

-- name: ResolveActiveIdentifier :one
SELECT s.id, s.display_name, s.municipality_code, s.state, s.status,
    ST_AsText(s.current_point) AS current_point_wkt, s.current_quality,
    s.current_revision_id, s.created_at
FROM directory_identifiers AS i
JOIN directory_stations AS s ON s.id = i.station_id
WHERE i.kind = @kind AND i.normalized_value = @value AND i.valid_to IS NULL;

-- name: StationsByActiveIdentifiers :many
-- Finds many stations at once; an unknown value has no row.
SELECT i.normalized_value, i.station_id
FROM directory_identifiers AS i
WHERE i.kind = @kind AND i.valid_to IS NULL
    AND i.normalized_value = ANY (@identifier_values::text[]);

-- name: CreateIdentifier :one
INSERT INTO directory_identifiers (id, station_id, kind, normalized_value, source_revision_id)
VALUES (@id, @station_id, @kind, @value, @source_revision_id)
ON CONFLICT (kind, normalized_value) WHERE valid_to IS NULL DO NOTHING
RETURNING station_id;

-- name: RetireIdentifier :execrows
UPDATE directory_identifiers
SET valid_to = now()
WHERE kind = @kind AND normalized_value = @value AND valid_to IS NULL;

-- name: CountActiveIdentifiers :one
SELECT count(*) FROM directory_identifiers WHERE valid_to IS NULL;

-- name: CountStations :one
SELECT count(*) FROM directory_stations;

-- name: CreateLocationRevision :one
INSERT INTO directory_location_revisions
    (id, station_id, point, quality, provider, source_reference, supersedes_id)
VALUES (
    @id, @station_id,
    ST_GeogFromText(NULLIF(@point_wkt, '')),
    @quality, @provider, @source_reference, @supersedes_id
)
RETURNING id, station_id, ST_AsText(point) AS point_wkt, quality,
    provider, source_reference, obtained_at, supersedes_id;

-- name: ListLocationRevisions :many
SELECT id, station_id, ST_AsText(point) AS point_wkt, quality,
    provider, source_reference, obtained_at, supersedes_id
FROM directory_location_revisions
WHERE station_id = @station_id
ORDER BY obtained_at ASC, id ASC;

-- name: UpdateStationProjection :exec
UPDATE directory_stations
SET current_point = ST_GeogFromText(NULLIF(@point_wkt, '')),
    current_quality = @quality,
    current_revision_id = @revision_id
WHERE id = @id;

-- A delisted station (suspended or revoked) leaves the lists, the search and the
-- nearby answers. Its own page keeps answering, and an unknown status stays in
-- the lists (B-BR-D13).

-- name: ListStations :many
SELECT id, display_name, legal_name, address_source, address, municipality_code, state, status,
    ST_AsText(current_point) AS current_point_wkt, current_quality,
    current_revision_id, created_at
FROM directory_stations
WHERE status NOT IN ('suspended', 'revoked')
    AND (@state::text = '' OR state = @state)
    AND (@municipality::text = '' OR municipality_code = @municipality)
    -- uuid order equals the lexical order of its canonical lowercase text,
    -- so the primary key serves pages without sorting every station.
    AND (@after_id::text = '' OR id > NULLIF(@after_id::text, '')::uuid)
ORDER BY id ASC
LIMIT @limit_plus_one::int;

-- name: ListCityStations :many
-- One city in id order. The state is compared as bpchar, its own type: a text
-- cast hides its statistics and made the planner sort the whole city.
SELECT id, display_name, legal_name, address_source, address, municipality_code, state, status,
    ST_AsText(current_point) AS current_point_wkt, current_quality,
    current_revision_id, created_at
FROM directory_stations
WHERE municipality_code = @municipality::text
    AND status NOT IN ('suspended', 'revoked')
    AND id > COALESCE(NULLIF(@after_id::text, ''), '00000000-0000-0000-0000-000000000000')::uuid
    AND (@state::text = '' OR state = CAST(@state AS bpchar))
ORDER BY id ASC
LIMIT @limit_plus_one::int;

-- name: SearchStations :many
-- Matches the CPF-minimized public names. The best plan depends on how common
-- the text is, so callers run it with a plan for the actual value.
SELECT id, display_name, legal_name, address_source, address, municipality_code, state, status,
    ST_AsText(current_point) AS current_point_wkt, current_quality,
    current_revision_id, created_at
FROM directory_stations
WHERE public_search_name ILIKE '%' || @q::text || '%'
    AND status NOT IN ('suspended', 'revoked')
    AND (@state::text = '' OR state = @state)
    AND (@municipality::text = '' OR municipality_code = @municipality)
    AND (@after_id::text = '' OR id > NULLIF(@after_id::text, '')::uuid)
ORDER BY id ASC
LIMIT @limit_plus_one::int;

-- A page never measures every station of the radius: the index hands over the
-- closest ones after the cursor by the spherical distance, which differs from
-- the exact one by less than 1%, and that bounds how far the exact search looks.
-- The rows are the candidates of a page: a few more than it holds, and those
-- just before the cursor. The reader measures, orders and cuts them.

-- name: NearbyStations :many
WITH closest AS MATERIALIZED (
    SELECT CASE WHEN COUNT(*) = @limit_plus_one::int THEN MAX(k.sphere_m) * 1.01 + 1 END AS reach_m
    FROM (
        SELECT s.current_point <-> ST_SetSRID(ST_MakePoint(@lon::float8, @lat::float8), 4326)::geography AS sphere_m
        FROM directory_stations AS s
        WHERE s.current_point IS NOT NULL AND s.status NOT IN ('suspended', 'revoked') AND (NOT @has_cursor::boolean
            OR s.current_point <-> ST_SetSRID(ST_MakePoint(@lon::float8, @lat::float8), 4326)::geography > sqlc.arg(after_dist)::float8 * 1.01 + 1)
        ORDER BY s.current_point <-> ST_SetSRID(ST_MakePoint(@lon::float8, @lat::float8), 4326)::geography
        LIMIT @limit_plus_one::int
    ) AS k
)
SELECT id, display_name, legal_name, address_source, address, municipality_code, state, status,
    ST_AsText(current_point) AS current_point_wkt, current_quality,
    current_revision_id, created_at,
    ST_Y(current_point::geometry)::float8 AS lat, ST_X(current_point::geometry)::float8 AS lon
FROM directory_stations
WHERE current_point IS NOT NULL AND status NOT IN ('suspended', 'revoked')
    AND ST_DWithin(current_point, ST_SetSRID(ST_MakePoint(@lon::float8, @lat::float8), 4326)::geography,
        LEAST(@radius_m::int, (SELECT reach_m FROM closest)))
    AND (NOT @has_cursor::boolean
        OR directory_stations.current_point <-> ST_SetSRID(ST_MakePoint(@lon::float8, @lat::float8), 4326)::geography >= sqlc.arg(after_dist)::float8 * 0.99 - 1);

-- The nearby index holds every positioned station in memory. These queries fill
-- it, and must return what NearbyStations and SearchPageReferences return.

-- Every write gives a row a new xmin, so the counts or the sums change with any
-- station, active identifier or official registry run.
-- name: NearbyIndexVersion :one
SELECT concat_ws(' ',
    (SELECT count(*) || ':' || COALESCE(sum(s.xmin::text::bigint), 0) FROM directory_stations AS s WHERE s.current_point IS NOT NULL),
    (SELECT count(*) || ':' || COALESCE(sum(i.xmin::text::bigint), 0) FROM directory_identifiers AS i WHERE i.valid_to IS NULL),
    (SELECT count(*) || ':' || COALESCE(sum(a.xmin::text::bigint + r.xmin::text::bigint), 0)
     FROM registry_assertions AS a
     JOIN registry_source_runs AS r ON r.id = a.run_id
     WHERE a.source IN ('registry-csv', 'registry-api')))::text AS version;

-- name: NearbyIndexStations :many
SELECT s.id, s.display_name, s.legal_name, s.address_source, s.address, s.municipality_code, s.state,
    ST_AsText(s.current_point) AS current_point_wkt, s.current_quality, s.current_revision_id,
    ST_Y(s.current_point::geometry)::float8 AS lat, ST_X(s.current_point::geometry)::float8 AS lon,
    COALESCE(i.normalized_value, '')::text AS cnpj
FROM directory_stations AS s
LEFT JOIN LATERAL (
    SELECT normalized_value FROM directory_identifiers
    WHERE station_id = s.id AND kind = 'CNPJ' AND valid_to IS NULL
    LIMIT 1
) AS i ON TRUE
WHERE s.current_point IS NOT NULL AND s.status NOT IN ('suspended', 'revoked') AND s.id > @after_id::uuid
ORDER BY s.id
LIMIT @page_size::int;

-- Read the public station by ID or resolve its active CNPJ. Keep the
-- station, identifier and latest complete official source in one snapshot.
-- The two lateral lookups follow SearchPageReferences.
-- name: StationDetail :one
SELECT s.id, s.display_name, s.legal_name, s.address_source, s.address, s.municipality_code, s.state,
    ST_AsText(s.current_point) AS current_point_wkt, s.current_quality, s.current_revision_id,
    (i.normalized_value IS NOT NULL)::boolean AS identified, COALESCE(i.normalized_value, '')::text AS active_cnpj,
    COALESCE(a.source, '')::text AS official_source,
    COALESCE(a.display_name, '')::text AS official_display_name,
    a.municipality_code AS official_municipality, a.state AS official_state,
    a.finished_at AS official_finished_at
FROM directory_stations AS s
LEFT JOIN LATERAL (
    SELECT normalized_value FROM directory_identifiers
    WHERE station_id = s.id AND kind = 'CNPJ' AND valid_to IS NULL
    LIMIT 1
) AS i ON TRUE
LEFT JOIN LATERAL (
    SELECT a.source, COALESCE(a.source_display_name, a.display_name)::text AS display_name,
        a.municipality_code, a.state, r.finished_at
    FROM registry_assertions AS a
    JOIN registry_source_runs AS r ON r.id = a.run_id
    WHERE a.source_key = i.normalized_value
        AND a.source IN ('registry-csv', 'registry-api')
        AND r.state = 'complete'
    ORDER BY r.finished_at DESC NULLS LAST, r.started_at DESC
    LIMIT 1
) AS a ON TRUE
WHERE s.id = COALESCE(sqlc.narg(station_id)::uuid, (
    SELECT station_id FROM directory_identifiers
    WHERE kind = 'CNPJ' AND normalized_value = @cnpj::text AND valid_to IS NULL
));

-- Server-side distances for location intake (P16-T03B): exact fixes
-- never persist, so proximity derives in PostGIS at submit time and
-- only bands survive. NULL point or unknown station yields no row.

-- name: FixDistanceM :one
SELECT ST_Distance(current_point,
    ST_SetSRID(ST_MakePoint(@lon::float8, @lat::float8), 4326)::geography) AS distance_m,
    current_quality
FROM directory_stations
WHERE id = @station_id AND current_point IS NOT NULL;

-- name: StationPairDistanceM :one
SELECT ST_Distance(a.current_point, b.current_point) AS distance_m
FROM directory_stations AS a
JOIN directory_stations AS b ON b.id = @other_id
WHERE a.id = @station_id
    AND a.current_point IS NOT NULL AND b.current_point IS NOT NULL;

-- name: StationsMissingProjection :many
SELECT s.id, s.display_name, s.address, s.municipality_code, s.state
FROM directory_stations AS s
WHERE s.current_point IS NULL
    AND NOT EXISTS (
        SELECT 1 FROM directory_location_revisions AS r
        WHERE r.station_id = s.id
    )
ORDER BY s.created_at ASC, s.id ASC
LIMIT @limit_n;

-- name: ActiveReference :one
SELECT EXISTS(SELECT 1 FROM directory_stations WHERE id=$1 AND status='active');

-- name: ExportStations :many
-- Bounded snapshot read for the enterprise export. Includes sourced status and
-- only the active identifier; an invalidated CNPJ is never resurrected.
SELECT s.id, s.display_name, s.legal_name, s.address, s.municipality_code, s.state,
    s.status, ST_AsText(s.current_point) AS current_point_wkt,
    s.current_quality, s.current_revision_id,
    COALESCE(i.normalized_value, '') AS cnpj
FROM directory_stations AS s
LEFT JOIN LATERAL (
    SELECT normalized_value
    FROM directory_identifiers
    WHERE station_id = s.id AND kind = 'CNPJ' AND valid_to IS NULL
    LIMIT 1
) AS i ON TRUE
WHERE (@after_id::text = '' OR s.id::text > @after_id::text)
ORDER BY s.id::text ASC
LIMIT @limit_plus_one::int;

-- name: ExportFingerprint :one
-- Cheap change detector for the private export state. It covers every public
-- station field and the active CNPJ binding without exporting rows.
SELECT (SELECT count(*) FROM directory_stations)::bigint AS stations,
    COALESCE((
        SELECT md5(string_agg(
            id::text || ':' || display_name || ':' || COALESCE(legal_name, '') || ':' || address::text || ':' ||
            COALESCE(municipality_code, '') || ':' || COALESCE(state, '') || ':' ||
            status || ':' || COALESCE(current_quality, '') || ':' ||
            COALESCE(current_revision_id::text, ''), ',' ORDER BY id::text))
        FROM directory_stations
    ), '')::text AS stations_hash,
    COALESCE((
        SELECT md5(string_agg(station_id::text || ':' || normalized_value,
            ',' ORDER BY station_id::text, normalized_value))
        FROM directory_identifiers
        WHERE kind = 'CNPJ' AND valid_to IS NULL
    ), '')::text AS identifiers_hash;

-- Name and city of the sellers of one survey sheet (B-BR-STATION-SURVEY-04, 05).
-- A value is open while it is missing or while an equal or older survey wrote it.
-- The rows are locked in a stable order, and only those that change are written.
-- name: DescribeSurveySellers :execrows
WITH sheet AS (
    SELECT unnest(@cnpjs::text[]) AS cnpj, unnest(@names::text[]) AS name,
        unnest(@municipality_codes::text[]) AS municipality_code, unnest(@states::text[]) AS state
), seller AS (
    SELECT s.id, sheet.name, sheet.municipality_code, sheet.state,
        sheet.name <> '' AND (s.name_survey_start <= @survey_start::date
            OR (s.name_survey_start IS NULL AND s.display_name = 'Posto ' || sheet.cnpj)) IS TRUE AS names,
        sheet.municipality_code <> '' AND (s.locality_survey_start <= @survey_start::date
            OR (s.municipality_code IS NULL AND s.state IS NULL)) IS TRUE AS places
    FROM sheet
    JOIN directory_identifiers AS i ON i.kind = 'CNPJ' AND i.normalized_value = sheet.cnpj AND i.valid_to IS NULL
    JOIN directory_stations AS s ON s.id = i.station_id
    WHERE s.municipality_code IS NULL OR s.display_name = 'Posto ' || sheet.cnpj
        OR s.name_survey_start IS NOT NULL OR s.locality_survey_start IS NOT NULL
    ORDER BY s.id
    FOR NO KEY UPDATE OF s
)
UPDATE directory_stations AS s
SET display_name = CASE WHEN seller.names THEN seller.name ELSE s.display_name END,
    name_survey_start = CASE WHEN seller.names THEN @survey_start::date ELSE s.name_survey_start END,
    municipality_code = CASE WHEN seller.places THEN seller.municipality_code ELSE s.municipality_code END,
    state = CASE WHEN seller.places THEN seller.state ELSE s.state END,
    locality_survey_start = CASE WHEN seller.places THEN @survey_start::date ELSE s.locality_survey_start END
FROM seller
WHERE s.id = seller.id
    AND ((seller.names AND (s.display_name, s.name_survey_start) IS DISTINCT FROM (seller.name, @survey_start::date))
        OR (seller.places AND (s.municipality_code, s.state::text, s.locality_survey_start)
            IS DISTINCT FROM (seller.municipality_code, seller.state, @survey_start::date)));
