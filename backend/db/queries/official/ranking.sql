-- Owned by official. MEX-28 server-side ANP weekly ranking; no HTTP route.
-- Every query that reads the rows of a week leaves the delisted stations out, so
-- the counts and averages agree with the list (B-BR-D13).

-- name: CurrentRankingRevision :one
SELECT r.id, r.survey_start, r.survey_end, r.published_at,
    run.source_url, run.source_checksum,
    COALESCE(run.error_summary ? 'unlisted', FALSE)::boolean AS has_unlisted
FROM official_current_revisions AS c
JOIN official_revisions AS r ON r.id = c.revision_id
JOIN official_import_runs AS run ON run.id = r.import_run_id
WHERE c.survey_start = @survey_week_start::date
    AND r.status = 'published'
ORDER BY c.switched_at DESC
LIMIT 1;

-- The same facts of the survey that ended last (the order of LatestCurrentPublishedWeek).
-- name: LatestRankingRevision :one
SELECT r.id, r.survey_start, r.survey_end, r.published_at,
    run.source_url, run.source_checksum,
    COALESCE(run.error_summary ? 'unlisted', FALSE)::boolean AS has_unlisted
FROM official_current_revisions AS c
JOIN official_revisions AS r ON r.id = c.revision_id
JOIN official_import_runs AS run ON run.id = r.import_run_id
WHERE r.status = 'published'
ORDER BY r.survey_end DESC, r.survey_start DESC
LIMIT 1;

-- One latest observation per station, grouped by located municipality.
-- name: RankingMunicipalityAggregates :many
WITH latest AS (
    SELECT DISTINCT ON (p.station_id)
        p.station_id, p.amount_milli_brl
    FROM official_station_prices AS p
    WHERE p.revision_id = @revision_id::uuid
        AND p.fuel_product = @fuel_product::text
        AND p.unit = @unit::text
    ORDER BY p.station_id, p.collected_on DESC, p.id
)
SELECT d.state AS state,
    d.municipality_code AS municipality_code,
    SUM(l.amount_milli_brl)::bigint AS sum_milli_brl,
    COUNT(*)::bigint AS observation_count,
    MIN(l.amount_milli_brl)::bigint AS min_milli_brl,
    MAX(l.amount_milli_brl)::bigint AS max_milli_brl
FROM latest AS l
JOIN directory_stations AS d ON d.id = l.station_id
WHERE d.status NOT IN ('suspended', 'revoked')
    AND d.state IS NOT NULL
    AND d.municipality_code IS NOT NULL
    AND (@uf::text = '' OR d.state = @uf)
    AND (@municipality_code::text = '' OR d.municipality_code = @municipality_code)
GROUP BY d.state, d.municipality_code
ORDER BY d.state ASC, d.municipality_code ASC;

-- Latest observations whose station has no canonical state/municipality.
-- name: RankingUnlocatedObservations :one
WITH latest AS (
    SELECT DISTINCT ON (p.station_id)
        p.station_id
    FROM official_station_prices AS p
    WHERE p.revision_id = @revision_id::uuid
        AND p.fuel_product = @fuel_product::text
        AND p.unit = @unit::text
    ORDER BY p.station_id, p.collected_on DESC, p.id
)
SELECT COUNT(*)::bigint AS unlocated
FROM latest AS l
JOIN directory_stations AS d ON d.id = l.station_id
WHERE d.status NOT IN ('suspended', 'revoked')
    AND (d.state IS NULL OR d.municipality_code IS NULL);

-- Distinct stations present in the revision for the selected geography,
-- independent of the requested product (coverage denominator).
-- name: RankingSourceStations :one
SELECT COUNT(DISTINCT p.station_id)::bigint AS source_stations
FROM official_station_prices AS p
JOIN directory_stations AS d ON d.id = p.station_id
WHERE p.revision_id = @revision_id::uuid
    AND d.status NOT IN ('suspended', 'revoked')
    AND (@uf::text = '' OR d.state = @uf)
    AND (@municipality_code::text = '' OR d.municipality_code = @municipality_code);

-- Raw source rows for the requested product/unit (not deduplicated).
-- name: RankingSourceObservations :one
SELECT COUNT(*)::bigint AS source_observations
FROM official_station_prices AS p
JOIN directory_stations AS d ON d.id = p.station_id
WHERE p.revision_id = @revision_id::uuid
    AND d.status NOT IN ('suspended', 'revoked')
    AND p.fuel_product = @fuel_product::text
    AND p.unit = @unit::text
    AND (@uf::text = '' OR d.state = @uf)
    AND (@municipality_code::text = '' OR d.municipality_code = @municipality_code);

-- The two counts above for the whole country. Every price belongs to a station,
-- so only the few delisted ones are looked up and nothing is joined.
-- name: RankingSourceStationsAll :one
SELECT COUNT(DISTINCT station_id)::bigint AS source_stations
FROM official_station_prices
WHERE revision_id = @revision_id::uuid
    AND station_id NOT IN (SELECT id FROM directory_stations WHERE status IN ('suspended', 'revoked'));

-- name: RankingSourceObservationsAll :one
SELECT COUNT(*)::bigint AS source_observations
FROM official_station_prices
WHERE revision_id = @revision_id::uuid
    AND fuel_product = @fuel_product::text
    AND unit = @unit::text
    AND station_id NOT IN (SELECT id FROM directory_stations WHERE status IN ('suspended', 'revoked'));

-- Stable station ranking: amount asc/desc, station UUID tie-break.
-- name: RankingStationObservations :many
WITH latest AS (
    SELECT DISTINCT ON (p.station_id)
        p.station_id, p.amount_milli_brl, p.collected_on
    FROM official_station_prices AS p
    WHERE p.revision_id = @revision_id::uuid
        AND p.fuel_product = @fuel_product::text
        AND p.unit = @unit::text
    ORDER BY p.station_id, p.collected_on DESC, p.id
)
SELECT l.station_id, d.display_name, l.amount_milli_brl, l.collected_on,
    d.state AS state, d.municipality_code AS municipality_code
FROM latest AS l
JOIN directory_stations AS d ON d.id = l.station_id
WHERE d.status NOT IN ('suspended', 'revoked')
    AND (@uf::text = '' OR d.state = @uf)
    AND (@municipality_code::text = '' OR d.municipality_code = @municipality_code)
    AND (@has_after::boolean = FALSE OR
        (CASE WHEN @sort_asc::boolean
              THEN (l.amount_milli_brl, l.station_id) > (@after_amount::bigint, @after_id::uuid)
              ELSE (l.amount_milli_brl < @after_amount::bigint OR
                    (l.amount_milli_brl = @after_amount::bigint AND l.station_id > @after_id::uuid))
         END))
ORDER BY
    CASE WHEN @sort_asc::boolean THEN l.amount_milli_brl ELSE -l.amount_milli_brl END ASC,
    l.station_id ASC
LIMIT @limit_plus_one::int;

-- One municipality: start from its few stations instead of reading the whole
-- national revision. Each query returns exactly what its national counterpart
-- above returns for the same municipality.
-- name: RankingMunicipalityAggregatesIn :many
SELECT d.state AS state,
    d.municipality_code AS municipality_code,
    SUM(l.amount_milli_brl)::bigint AS sum_milli_brl,
    COUNT(*)::bigint AS observation_count,
    MIN(l.amount_milli_brl)::bigint AS min_milli_brl,
    MAX(l.amount_milli_brl)::bigint AS max_milli_brl
FROM directory_stations AS d
CROSS JOIN LATERAL (
    SELECT p.amount_milli_brl
    FROM official_station_prices AS p
    WHERE p.revision_id = @revision_id::uuid
        AND p.fuel_product = @fuel_product::text
        AND p.unit = @unit::text
        AND p.station_id = d.id
    ORDER BY p.collected_on DESC, p.id
    LIMIT 1
) AS l
WHERE d.municipality_code = @municipality_code::text
    AND d.status NOT IN ('suspended', 'revoked')
    AND d.state IS NOT NULL
    AND (@uf::text = '' OR d.state = @uf)
GROUP BY d.state, d.municipality_code
ORDER BY d.state ASC, d.municipality_code ASC;

-- name: RankingSourceStationsIn :one
SELECT COUNT(*)::bigint AS source_stations
FROM directory_stations AS d
WHERE d.municipality_code = @municipality_code::text
    AND d.status NOT IN ('suspended', 'revoked')
    AND (@uf::text = '' OR d.state = @uf)
    AND EXISTS (
        SELECT 1 FROM official_station_prices AS p
        WHERE p.revision_id = @revision_id::uuid AND p.station_id = d.id
    );

-- name: RankingSourceObservationsIn :one
SELECT COUNT(*)::bigint AS source_observations
FROM directory_stations AS d
JOIN official_station_prices AS p ON p.station_id = d.id
WHERE d.municipality_code = @municipality_code::text
    AND d.status NOT IN ('suspended', 'revoked')
    AND (@uf::text = '' OR d.state = @uf)
    AND p.revision_id = @revision_id::uuid
    AND p.fuel_product = @fuel_product::text
    AND p.unit = @unit::text;

-- name: RankingStationObservationsIn :many
SELECT d.id AS station_id, d.display_name, l.amount_milli_brl, l.collected_on,
    d.state AS state, d.municipality_code AS municipality_code
FROM directory_stations AS d
CROSS JOIN LATERAL (
    SELECT p.amount_milli_brl, p.collected_on
    FROM official_station_prices AS p
    WHERE p.revision_id = @revision_id::uuid
        AND p.fuel_product = @fuel_product::text
        AND p.unit = @unit::text
        AND p.station_id = d.id
    ORDER BY p.collected_on DESC, p.id
    LIMIT 1
) AS l
WHERE d.municipality_code = @municipality_code::text
    AND d.status NOT IN ('suspended', 'revoked')
    AND (@uf::text = '' OR d.state = @uf)
    AND (@has_after::boolean = FALSE OR
        (CASE WHEN @sort_asc::boolean
              THEN (l.amount_milli_brl, d.id) > (@after_amount::bigint, @after_id::uuid)
              ELSE (l.amount_milli_brl < @after_amount::bigint OR
                    (l.amount_milli_brl = @after_amount::bigint AND d.id > @after_id::uuid))
         END))
ORDER BY
    CASE WHEN @sort_asc::boolean THEN l.amount_milli_brl ELSE -l.amount_milli_brl END ASC,
    d.id ASC
LIMIT @limit_plus_one::int;

-- A past week stores rows only of sellers that are in the directory. Its
-- averages were counted from the whole sheet (B-BR-HIST-04). The first two
-- digits of a municipality code are the state.
-- name: RankingCityWeeks :many
SELECT municipality_code, station_count, sum_milli_brl, min_milli_brl, max_milli_brl, observation_count
FROM official_city_weeks
WHERE revision_id = @revision_id::uuid
    AND municipality_code BETWEEN @first_code::text AND @last_code::text
    AND fuel_product = @fuel_product::text
    AND unit = @unit::text
ORDER BY municipality_code;

-- name: RankingCityWeekSellers :one
-- The whole country also has the sellers whose city is not known.
SELECT COALESCE(CASE WHEN @country::boolean
    THEN (SELECT w.station_count FROM official_city_week_sources AS w WHERE w.revision_id = @revision_id::uuid)
    ELSE (SELECT SUM(s.seller_count) FROM official_city_week_stations AS s
        WHERE s.revision_id = @revision_id::uuid
            AND s.municipality_code BETWEEN @first_code::text AND @last_code::text)
    END, 0)::bigint AS source_stations;
