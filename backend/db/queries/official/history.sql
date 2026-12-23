-- Owned by official. Twenty-four months of weekly prices: loading one week in
-- one pass, the averages of its cities and the comparison read by the apps.

-- name: ListStagedRows :many
SELECT source_row, station_id, fuel_product, unit, amount_milli_brl, raw_price_text, collected_on
FROM official_station_prices
WHERE revision_id = @revision_id
ORDER BY source_row;

-- name: StageStationPrices :execrows
INSERT INTO official_station_prices
    (id, revision_id, station_id, fuel_product, unit, amount_milli_brl,
     raw_price_text, collected_on, source_row)
SELECT unnest(@ids::uuid[]), @revision_id::uuid, unnest(@station_ids::uuid[]),
    unnest(@fuel_products::text[]), unnest(@units::text[]), unnest(@amounts::bigint[]),
    unnest(@raw_price_texts::text[]), unnest(@collected_days::date[]), unnest(@source_rows::integer[]);

-- name: CreateCityWeekSource :execrows
INSERT INTO official_city_week_sources (revision_id, source_checksum, unknown_city_rows, station_count)
VALUES (@revision_id, @source_checksum, @unknown_city_rows,
    (SELECT count(DISTINCT station_id) FROM official_station_prices WHERE revision_id = @revision_id))
ON CONFLICT (revision_id) DO NOTHING;

-- name: InsertCityWeeks :execrows
INSERT INTO official_city_weeks
    (revision_id, municipality_code, fuel_product, unit, station_count,
     observation_count, sum_milli_brl, min_milli_brl, max_milli_brl)
SELECT @revision_id::uuid, unnest(@municipality_codes::text[]), unnest(@fuel_products::text[]),
    unnest(@units::text[]), unnest(@station_counts::integer[]), unnest(@observation_counts::integer[]),
    unnest(@sums::bigint[]), unnest(@minimums::bigint[]), unnest(@maximums::bigint[]);

-- name: UpsertStationCities :execrows
-- The order in which the weeks arrive changes nothing. Only a week that is not
-- older than the last one moves seen_at.
INSERT INTO official_station_cities AS known (station_id, municipality_code, first_week, last_week, seen_at)
SELECT unnest(@station_ids::uuid[]), unnest(@municipality_codes::text[]), @survey_start::date, @survey_start::date, clock_timestamp()
ON CONFLICT (station_id, municipality_code) DO UPDATE
SET first_week = LEAST(known.first_week, EXCLUDED.first_week),
    last_week = GREATEST(known.last_week, EXCLUDED.last_week),
    seen_at = CASE WHEN EXCLUDED.last_week >= known.last_week THEN EXCLUDED.seen_at ELSE known.seen_at END;

-- name: RevisionHasCityWeeks :one
SELECT EXISTS (SELECT 1 FROM official_city_week_sources WHERE revision_id = @revision_id);

-- name: LockPriceComparisons :exec
SELECT pg_advisory_xact_lock(hashtextextended('official-price-comparisons', 0));

-- name: RefreshPriceComparisons :one
-- Ages count calendar weeks from the newest survey week, so a week that ANP did
-- not publish stays a gap. A city average counts only with enough stations. Each
-- week is compared with the city of that week, the trend is of the newest city.
WITH weeks AS MATERIALIZED (
    SELECT c.revision_id, c.survey_start,
        ((max(c.survey_start) OVER () - c.survey_start) / 7)::integer AS age
    FROM official_current_revisions AS c
    JOIN official_revisions AS r ON r.id = c.revision_id
    WHERE r.status = 'published'
), city AS MATERIALIZED (
    SELECT w.age, m.municipality_code, m.fuel_product, m.unit, m.station_count,
        CASE WHEN m.station_count >= @minimum_stations::integer
            THEN m.sum_milli_brl::numeric / m.station_count END AS mean
    FROM weeks AS w
    JOIN official_city_weeks AS m ON m.revision_id = w.revision_id
    WHERE w.age <= 52
), home AS MATERIALIZED (
    SELECT DISTINCT ON (station_id) station_id, municipality_code,
        count(*) OVER (PARTITION BY station_id) > 1 AS moved
    FROM official_station_cities
    ORDER BY station_id, last_week DESC, seen_at DESC
), latest AS (
    SELECT p.station_id, p.fuel_product, p.unit, p.amount_milli_brl, w.age, w.survey_start
    FROM weeks AS w
    CROSS JOIN LATERAL ( -- The ranking index already has each week in this order.
        SELECT DISTINCT ON (o.fuel_product, o.unit, o.station_id)
            o.fuel_product, o.unit, o.station_id, o.amount_milli_brl
        FROM official_station_prices AS o
        WHERE o.revision_id = w.revision_id
        ORDER BY o.fuel_product, o.unit, o.station_id, o.collected_on DESC, o.id
    ) AS p
    WHERE w.age < 52
), placed AS (
    SELECT l.*, h.municipality_code AS home_code,
        CASE WHEN h.moved THEN (
            SELECT s.municipality_code
            FROM official_station_cities AS s
            WHERE s.station_id = l.station_id AND l.survey_start BETWEEN s.first_week AND s.last_week
            ORDER BY s.first_week DESC, s.seen_at DESC
            LIMIT 1
        ) ELSE h.municipality_code END AS week_code
    FROM latest AS l
    JOIN home AS h ON h.station_id = l.station_id
), station AS (
    SELECT l.station_id, l.fuel_product, l.unit, l.home_code AS municipality_code,
        (min(ARRAY[l.age, l.amount_milli_brl]))[2] AS last_amount, -- Of the lowest age.
        max(l.survey_start) AS last_start,
        count(c.mean) FILTER (WHERE l.age < 4) AS weeks_4,
        count(c.mean) FILTER (WHERE l.age < 12) AS weeks_12,
        count(c.mean) AS weeks_52,
        round(avg(l.amount_milli_brl - c.mean) FILTER (WHERE l.age < 4)) AS deviation_4,
        round(avg(l.amount_milli_brl - c.mean) FILTER (WHERE l.age < 12)) AS deviation_12,
        round(avg(l.amount_milli_brl - c.mean)) AS deviation_52
    FROM placed AS l
    LEFT JOIN city AS c ON c.age = l.age AND c.municipality_code = l.week_code
        AND c.fuel_product = l.fuel_product AND c.unit = l.unit
    GROUP BY l.station_id, l.fuel_product, l.unit, l.home_code
), trend AS (
    SELECT municipality_code, fuel_product, unit,
        max(station_count) FILTER (WHERE age = 0) AS stations,
        round(max(mean) FILTER (WHERE age = 0)) AS mean_0,
        round(max(mean) FILTER (WHERE age = 4)) AS mean_4,
        round(max(mean) FILTER (WHERE age = 12)) AS mean_12,
        round(max(mean) FILTER (WHERE age = 52)) AS mean_52
    FROM city
    WHERE age IN (0, 4, 12, 52)
    GROUP BY municipality_code, fuel_product, unit
), fresh AS (
    INSERT INTO official_price_comparisons AS kept
        (station_id, fuel_product, unit, revision_id, municipality_code,
         last_amount_milli_brl, last_survey_start, weeks_4, weeks_12, weeks_52,
         deviation_4_milli_brl, deviation_12_milli_brl, deviation_52_milli_brl,
         city_stations, city_mean_milli_brl, city_mean_4_milli_brl,
         city_mean_12_milli_brl, city_mean_52_milli_brl)
    SELECT s.station_id, s.fuel_product, s.unit, newest.revision_id, s.municipality_code,
        s.last_amount, s.last_start, s.weeks_4, s.weeks_12, s.weeks_52,
        s.deviation_4, s.deviation_12, s.deviation_52,
        t.stations, t.mean_0, t.mean_4, t.mean_12, t.mean_52
    FROM station AS s
    CROSS JOIN (SELECT revision_id FROM weeks WHERE age = 0 LIMIT 1) AS newest
    LEFT JOIN trend AS t ON t.municipality_code = s.municipality_code
        AND t.fuel_product = s.fuel_product AND t.unit = s.unit
    ON CONFLICT (station_id, fuel_product, unit) DO UPDATE SET
        revision_id = EXCLUDED.revision_id, municipality_code = EXCLUDED.municipality_code,
        last_amount_milli_brl = EXCLUDED.last_amount_milli_brl,
        last_survey_start = EXCLUDED.last_survey_start,
        weeks_4 = EXCLUDED.weeks_4, weeks_12 = EXCLUDED.weeks_12, weeks_52 = EXCLUDED.weeks_52,
        deviation_4_milli_brl = EXCLUDED.deviation_4_milli_brl,
        deviation_12_milli_brl = EXCLUDED.deviation_12_milli_brl,
        deviation_52_milli_brl = EXCLUDED.deviation_52_milli_brl,
        city_stations = EXCLUDED.city_stations, city_mean_milli_brl = EXCLUDED.city_mean_milli_brl,
        city_mean_4_milli_brl = EXCLUDED.city_mean_4_milli_brl,
        city_mean_12_milli_brl = EXCLUDED.city_mean_12_milli_brl,
        city_mean_52_milli_brl = EXCLUDED.city_mean_52_milli_brl
    RETURNING station_id, fuel_product, unit
), gone AS (
    DELETE FROM official_price_comparisons AS old
    WHERE NOT EXISTS (
        SELECT 1 FROM station AS s
        WHERE s.station_id = old.station_id AND s.fuel_product = old.fuel_product AND s.unit = old.unit
    )
    RETURNING old.station_id
)
SELECT (SELECT count(*) FROM fresh)::bigint AS kept, (SELECT count(*) FROM gone)::bigint AS removed;

-- name: StationPriceComparisons :many
SELECT k.station_id, k.fuel_product, k.unit, k.municipality_code,
    k.last_amount_milli_brl, k.last_survey_start, k.weeks_4, k.weeks_12, k.weeks_52,
    k.deviation_4_milli_brl, k.deviation_12_milli_brl, k.deviation_52_milli_brl,
    k.city_stations, k.city_mean_milli_brl, k.city_mean_4_milli_brl,
    k.city_mean_12_milli_brl, k.city_mean_52_milli_brl,
    r.survey_start, r.survey_end
FROM official_price_comparisons AS k
JOIN official_revisions AS r ON r.id = k.revision_id
WHERE k.station_id = ANY (@station_ids::uuid[])
ORDER BY k.station_id, k.fuel_product, k.unit;
