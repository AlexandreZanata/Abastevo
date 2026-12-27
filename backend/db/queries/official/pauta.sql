-- name: PautaCitySamples :many
-- Same observation rule as enterpriseexport/analytics.newer, and the same
-- stations as the public page of the city: a delisted one is out (B-BR-D13).
-- Never mix survey weeks to fill coverage gaps. Resolve a single city again at
-- export.
WITH survey AS MATERIALIZED (
    SELECT r.id, r.survey_start, r.survey_end
    FROM official_current_revisions AS c
    JOIN official_revisions AS r ON r.id=c.revision_id
    WHERE r.status='published' AND r.published_at IS NOT NULL
    ORDER BY r.survey_start DESC, r.id DESC LIMIT 1
), latest AS (
    -- Scalar subqueries, not a join: joined to the survey, the planner reads
    -- the gasoline index entries of every week the country has.
    SELECT DISTINCT ON (p.station_id) p.station_id,p.amount_milli_brl
    FROM official_station_prices AS p
    WHERE p.revision_id=(SELECT id FROM survey)
      AND p.fuel_product='GASOLINE_REGULAR' AND p.unit='L'
      AND p.collected_on BETWEEN (SELECT survey_start FROM survey) AND (SELECT survey_end FROM survey)
    ORDER BY p.station_id,p.collected_on DESC,p.id DESC
)
SELECT d.municipality_code::text AS city, d.state::text AS uf,
    s.id::text AS revision, s.survey_start::date AS starts, s.survey_end::date AS ends,
    count(*)::bigint AS stations, min(p.amount_milli_brl)::bigint AS lowest,
    max(p.amount_milli_brl)::bigint AS highest
FROM latest AS p JOIN directory_stations AS d ON d.id=p.station_id CROSS JOIN survey AS s
WHERE d.municipality_code IS NOT NULL AND d.state IS NOT NULL
  AND d.status NOT IN ('suspended', 'revoked')
  AND (@city_filter::text='' OR d.municipality_code= @city_filter::text)
GROUP BY d.municipality_code,d.state,s.id,s.survey_start,s.survey_end
HAVING count(*) >= 5
ORDER BY d.state,d.municipality_code;
