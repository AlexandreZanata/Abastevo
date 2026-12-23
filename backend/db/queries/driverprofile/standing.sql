-- Own monthly place of one account (B-BR-COIN-25,
-- docs/product/community/coins.md). Visits, eligibility and order are those of
-- MonthlyDrivers and StationLeader (monthly.sql).

-- name: OwnMonthVisits :one
-- Visits of the account, also those of a contributor that the public ranking
-- leaves out.
SELECT count(DISTINCT v.visit)::bigint AS brazil,
    (count(DISTINCT v.visit) FILTER (WHERE v.state = @uf::text))::bigint AS state,
    (count(DISTINCT v.visit) FILTER (WHERE v.state = @uf::text AND v.municipality_code = @city::text))::bigint AS city
FROM (
    SELECT s.state, s.municipality_code,
        o.station_id::text || ' ' || (o.received_at AT TIME ZONE 'America/Sao_Paulo')::date::text AS visit
    FROM account_contributor_bindings b
    JOIN identity_contributors i ON i.id::text = b.contributor_id
    JOIN community_observations o ON o.contributor_ref = i.attribution_token
    JOIN directory_stations s ON s.id = o.station_id
    WHERE b.account_id = @owner::uuid
      AND o.received_at >= @month_start::timestamptz AND o.received_at < @month_end::timestamptz
      AND o.hidden_at IS NULL AND o.deleted_at IS NULL
      AND (SELECT d.to_state FROM community_observation_decisions d WHERE d.observation_id = o.id
           ORDER BY d.sequence DESC LIMIT 1) = 'VALIDATED'
) v;

-- name: MonthlyStanding :one
-- One pass ranks the city, the state and Brazil. A visit ends with its area:
-- 2 is the city, 1 the rest of the state and 0 the rest of Brazil. No row means
-- that the public ranking leaves the account out.
WITH reporters AS (
    SELECT o.contributor_ref,
        array_agg(DISTINCT o.station_id::text || ' ' || (o.received_at AT TIME ZONE 'America/Sao_Paulo')::date::text
            || CASE WHEN s.state = @uf::text AND s.municipality_code = @city::text THEN ' 2'
                    WHEN s.state = @uf::text THEN ' 1' ELSE ' 0' END) AS visits
    FROM community_observations o
    JOIN directory_stations s ON s.id = o.station_id
    WHERE o.received_at >= @month_start::timestamptz AND o.received_at < @month_end::timestamptz
      AND o.hidden_at IS NULL AND o.deleted_at IS NULL
      AND (SELECT d.to_state FROM community_observation_decisions d WHERE d.observation_id = o.id
           ORDER BY d.sequence DESC LIMIT 1) = 'VALIDATED'
    GROUP BY o.contributor_ref
), drivers AS (
    SELECT driver.account_id, driver.alias, count(DISTINCT v.visit) AS brazil,
        count(DISTINCT v.visit) FILTER (WHERE right(v.visit, 1) IN ('1', '2')) AS state,
        count(DISTINCT v.visit) FILTER (WHERE right(v.visit, 1) = '2') AS city
    FROM reporters r
    CROSS JOIN LATERAL (
        SELECT a.id AS account_id, n.alias
        FROM identity_contributors i
        JOIN account_contributor_bindings b ON b.contributor_id = i.id::text
        JOIN accounts a ON a.id = b.account_id AND a.status = 'active'
        JOIN community_driver_aliases n ON n.account_id = a.id
        WHERE i.attribution_token = r.contributor_ref AND i.status = 'active' AND i.deleted_at IS NULL
        LIMIT 1
    ) driver
    CROSS JOIN LATERAL unnest(r.visits) AS v(visit)
    GROUP BY driver.account_id, driver.alias
), places AS (
    SELECT account_id, brazil, state, city,
        row_number() OVER by_brazil AS brazil_place, lag(brazil) OVER by_brazil AS brazil_above,
        row_number() OVER by_state AS state_place, lag(state) OVER by_state AS state_above,
        row_number() OVER by_city AS city_place, lag(city) OVER by_city AS city_above
    FROM drivers
    WINDOW by_brazil AS (ORDER BY brazil DESC, alias), by_state AS (ORDER BY state DESC, alias), by_city AS (ORDER BY city DESC, alias)
)
SELECT brazil::bigint AS brazil, brazil_place::bigint AS brazil_place, COALESCE(brazil_above, 0)::bigint AS brazil_above,
    state::bigint AS state, state_place::bigint AS state_place, COALESCE(state_above, 0)::bigint AS state_above,
    city::bigint AS city, city_place::bigint AS city_place, COALESCE(city_above, 0)::bigint AS city_above
FROM places WHERE account_id = @owner::uuid;

-- name: OwnStationDays :many
-- The stations where the account may lead; StationLeader decides each one.
SELECT s.id, s.display_name
FROM account_contributor_bindings b
JOIN identity_contributors i ON i.id::text = b.contributor_id AND i.status = 'active' AND i.deleted_at IS NULL
JOIN community_observations o ON o.contributor_ref = i.attribution_token
JOIN directory_stations s ON s.id = o.station_id
WHERE b.account_id = @owner::uuid AND o.received_at > @since::timestamptz
  AND o.hidden_at IS NULL AND o.deleted_at IS NULL
  AND (SELECT d.to_state FROM community_observation_decisions d WHERE d.observation_id = o.id
       ORDER BY d.sequence DESC LIMIT 1) = 'VALIDATED'
GROUP BY s.id
HAVING count(DISTINCT (o.received_at AT TIME ZONE 'America/Sao_Paulo')::date) >= @min_days::int
ORDER BY count(DISTINCT (o.received_at AT TIME ZONE 'America/Sao_Paulo')::date) DESC, s.display_name, s.id
LIMIT @max_rows::int;
