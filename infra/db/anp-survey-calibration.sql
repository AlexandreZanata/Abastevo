-- Which published survey weeks would the review of the import hold today?
-- (B-BR-SOURCE-10, docs/operations/anp-source-drift.md#check-the-limits)
--
-- One read-only statement over the stored weeks. It compares each week with the
-- published week before it, writes nothing, and shows counts, never a row, a CNPJ
-- or a station. It needs migration 000380 only, so it runs before the release that
-- brings a new limit, and on the read-only copy. The last column must be empty for
-- every ordinary week. The limits are those of domain/review.go and of
-- contracts/testdata/anp-source/vocabulary-v1.json; a test compares the answers.
WITH week AS (
    SELECT c.survey_start, c.revision_id,
        lag(c.revision_id) OVER (ORDER BY c.survey_start) AS base_id,
        run.error_summary -> 'unlisted' AS unlisted,
        s.unknown_city_rows
    FROM official_current_revisions AS c
    JOIN official_revisions AS r ON r.id = c.revision_id
    JOIN official_import_runs AS run ON run.id = r.import_run_id
    LEFT JOIN official_city_week_sources AS s ON s.revision_id = c.revision_id
),
possible (fuel, low, high) AS (
    VALUES ('ETHANOL', 1500, 20000), ('GASOLINE_REGULAR', 1500, 20000), ('GASOLINE_ADDITIVED', 1500, 20000),
        ('DIESEL_S500', 1500, 20000), ('DIESEL_S10', 1500, 20000), ('CNG', 1500, 20000), ('LPG_P13', 30000, 400000)
),
size AS (
    SELECT p.revision_id, p.fuel_product AS fuel, count(*) AS n,
        count(*) FILTER (WHERE p.amount_milli_brl NOT BETWEEN l.low AND l.high) AS outside
    FROM official_station_prices AS p
    JOIN possible AS l ON l.fuel = p.fuel_product
    WHERE p.revision_id IN (SELECT revision_id FROM week)
    GROUP BY p.revision_id, p.fuel_product
),
newest AS MATERIALIZED (
    SELECT DISTINCT ON (p.revision_id, p.fuel_product, p.station_id)
        p.revision_id, p.fuel_product AS fuel, p.station_id, p.amount_milli_brl::float8 AS price
    FROM official_station_prices AS p
    WHERE p.revision_id IN (SELECT revision_id FROM week)
    ORDER BY p.revision_id, p.fuel_product, p.station_id, p.collected_on DESC, p.source_row
),
median AS (
    SELECT revision_id, fuel, percentile_cont(0.5) WITHIN GROUP (ORDER BY price) AS price
    FROM newest GROUP BY revision_id, fuel
),
pair AS (
    SELECT w.revision_id, a.fuel, count(*) AS pairs, percentile_cont(0.5) WITHIN GROUP (ORDER BY a.price / b.price) AS ratio
    FROM week AS w
    JOIN newest AS a ON a.revision_id = w.revision_id
    JOIN newest AS b ON b.revision_id = w.base_id AND b.fuel = a.fuel AND b.station_id = a.station_id
    GROUP BY w.revision_id, a.fuel
),
fuel AS (
    SELECT w.revision_id, l.fuel, coalesce(b.n, 0) AS before,
        coalesce(a.n, 0) + coalesce((w.unlisted ->> l.fuel)::bigint, 0) AS now,
        CASE
            WHEN p.pairs >= 100 THEN p.ratio
            WHEN a.n >= 100 AND b.n >= 100 THEN ma.price / mb.price
        END AS ratio
    FROM week AS w
    CROSS JOIN possible AS l
    LEFT JOIN size AS a ON a.revision_id = w.revision_id AND a.fuel = l.fuel
    LEFT JOIN size AS b ON b.revision_id = w.base_id AND b.fuel = l.fuel
    LEFT JOIN median AS ma ON ma.revision_id = w.revision_id AND ma.fuel = l.fuel
    LEFT JOIN median AS mb ON mb.revision_id = w.base_id AND mb.fuel = l.fuel
    LEFT JOIN pair AS p ON p.revision_id = w.revision_id AND p.fuel = l.fuel
),
base AS (
    SELECT w.revision_id, sum(s.n) AS n
    FROM week AS w JOIN size AS s ON s.revision_id = w.base_id
    GROUP BY w.revision_id
),
fuels AS (
    SELECT f.revision_id,
        string_agg(fuel || to_char(100 * (ratio - 1), 'SG990.0') || '%', ' ' ORDER BY abs(ratio - 1) DESC)
            FILTER (WHERE ratio IS NOT NULL) AS price_changes,
        min(now::float8 / before) FILTER (WHERE before >= 100) AS smallest,
        bool_or(before >= 100 AND now::float8 / before
            < CASE WHEN before::float8 / b.n::float8 < 0.05 THEN 0.10 ELSE 0.40 END) AS gone,
        bool_or(abs(ratio - 1) > 0.25) AS jumped
    FROM fuel AS f LEFT JOIN base AS b ON b.revision_id = f.revision_id
    GROUP BY f.revision_id
),
total AS (
    SELECT revision_id, sum(n) AS n, sum(outside) AS outside FROM size GROUP BY revision_id
),
city AS (
    SELECT revision_id, municipality_code AS code, sum(observation_count) AS n
    FROM official_city_weeks
    WHERE revision_id IN (SELECT revision_id FROM week)
    GROUP BY revision_id, municipality_code
),
state AS (
    SELECT revision_id, left(code, 2) AS state, sum(n) AS n, count(*) AS cities
    FROM city GROUP BY revision_id, left(code, 2)
),
place AS (
    SELECT revision_id, sum(n) AS n, sum(cities) AS cities FROM state GROUP BY revision_id
),
lost AS (
    SELECT w.revision_id, string_agg(b.state, ' ' ORDER BY b.state) AS states, sum(b.n) AS n
    FROM week AS w
    JOIN state AS b ON b.revision_id = w.base_id AND b.n >= 10
    LEFT JOIN state AS a ON a.revision_id = w.revision_id AND a.state = b.state
    WHERE a.state IS NULL AND w.unknown_city_rows IS NOT NULL
    GROUP BY w.revision_id
)
SELECT w.survey_start AS week, t.n AS rows, b.n AS rows_before, f.price_changes,
    round((100 * f.smallest)::numeric, 1) AS smallest_fuel_percent,
    a.cities, c.cities AS cities_before, l.states AS ibge_states_lost,
    round(100.0 * w.unknown_city_rows / nullif(a.n + w.unknown_city_rows, 0), 2) AS unknown_city_percent,
    round(100.0 * t.outside / t.n, 2) AS impossible_price_percent,
    concat_ws(' ',
        CASE WHEN t.outside::float8 / t.n > 0.01 THEN 'price-range' END,
        CASE WHEN (b.n - t.n)::float8 / b.n > 0.20 THEN 'row-drop' END,
        CASE WHEN f.gone THEN 'product-gone' END,
        CASE WHEN f.jumped THEN 'price-jump' END,
        CASE WHEN a.n + w.unknown_city_rows >= 100 AND w.unknown_city_rows::float8 / (a.n + w.unknown_city_rows)::float8 > 0.02 THEN 'cities-unknown' END,
        CASE WHEN l.n::float8 / c.n::float8 > 0.01 THEN 'states-missing' END,
        CASE WHEN c.cities >= 50 AND (c.cities - a.cities)::float8 / c.cities::float8 > 0.30 THEN 'cities-drop' END
    ) AS would_be_held
FROM week AS w
JOIN total AS t ON t.revision_id = w.revision_id
JOIN fuels AS f ON f.revision_id = w.revision_id
LEFT JOIN total AS b ON b.revision_id = w.base_id
LEFT JOIN place AS a ON a.revision_id = w.revision_id
LEFT JOIN place AS c ON c.revision_id = w.base_id
LEFT JOIN lost AS l ON l.revision_id = w.revision_id
ORDER BY w.survey_start;
