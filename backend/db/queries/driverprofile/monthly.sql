-- Monthly ranking and station guardian (B-BR-COIN-23, -24,
-- docs/product/community/coins.md). One account, station and calendar day of
-- Brasília is one visit. A price counts while its latest decision is VALIDATED
-- and nobody hid or deleted it, as in DriverStats, and so does the eligibility.
-- LIMIT 1 keeps the owner of a contributor (at most one) an index lookup per
-- contributor: the planner underestimates the prices of a period and would
-- otherwise compare every account with every one of them.

-- name: MonthVisits :many
-- Every visit of the month, added up for each account and city: the board of
-- Brazil, of every state and of every city comes from this one read
-- (domain.MonthBoard). The area is "state municipality_code".
WITH reporters AS (
    SELECT o.contributor_ref,
        array_agg(DISTINCT o.station_id::text || ' ' || (o.received_at AT TIME ZONE 'America/Sao_Paulo')::date::text
            || ' ' || COALESCE(s.state::text, '') || ' ' || COALESCE(s.municipality_code, '')) AS visits
    FROM community_observations o
    JOIN directory_stations s ON s.id = o.station_id
    WHERE o.received_at >= @month_start::timestamptz AND o.received_at < @month_end::timestamptz
      AND o.hidden_at IS NULL AND o.deleted_at IS NULL
      AND (SELECT d.to_state FROM community_observation_decisions d WHERE d.observation_id = o.id
           ORDER BY d.sequence DESC LIMIT 1) = 'VALIDATED'
    GROUP BY o.contributor_ref
)
SELECT driver.account_id::text AS account_id, driver.alias, area.area::text AS area, count(DISTINCT v.visit)::bigint AS visits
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
CROSS JOIN LATERAL (SELECT substr(v.visit, 49) AS area) area -- after the station and the day
GROUP BY driver.account_id, driver.alias, area.area;

-- name: PublicDrivers :many
-- What the board shows of its drivers now. An account that left the ranking
-- after the count has no row.
SELECT a.id::text AS account_id, n.alias, a.display_name AS public_name,
    EXISTS (SELECT 1 FROM community_driver_photos p
            WHERE p.account_id = a.id AND p.state = 'active') AS has_photo
FROM accounts a
JOIN community_driver_aliases n ON n.account_id = a.id
WHERE a.id = ANY (@accounts::uuid[]) AND a.status = 'active'
  AND EXISTS (SELECT 1 FROM account_contributor_bindings b
              JOIN identity_contributors i ON i.id::text = b.contributor_id AND i.status = 'active' AND i.deleted_at IS NULL
              WHERE b.account_id = a.id);

-- name: StationLeader :one
-- The account with the most days, whether or not it shows the title: the
-- caller asks the coins module before anything leaves the server.
SELECT driver.account_id::text AS account_id, driver.alias, driver.public_name,
    count(DISTINCT (o.received_at AT TIME ZONE 'America/Sao_Paulo')::date)::int AS days,
    EXISTS (SELECT 1 FROM community_driver_photos p
            WHERE p.account_id = driver.account_id AND p.state = 'active') AS has_photo
FROM community_observations o
CROSS JOIN LATERAL (
    SELECT a.id AS account_id, a.display_name AS public_name, n.alias
    FROM identity_contributors i
    JOIN account_contributor_bindings b ON b.contributor_id = i.id::text
    JOIN accounts a ON a.id = b.account_id AND a.status = 'active'
    JOIN community_driver_aliases n ON n.account_id = a.id
    WHERE i.attribution_token = o.contributor_ref AND i.status = 'active' AND i.deleted_at IS NULL
    LIMIT 1
) driver
WHERE o.station_id = @station_id::uuid AND o.received_at > @since::timestamptz
  AND o.hidden_at IS NULL AND o.deleted_at IS NULL
  AND (SELECT d.to_state FROM community_observation_decisions d WHERE d.observation_id = o.id
       ORDER BY d.sequence DESC LIMIT 1) = 'VALIDATED'
  AND NOT EXISTS (
      SELECT 1 FROM representation_grants g
      WHERE g.account_id = driver.account_id AND g.station_id = @station_id::uuid AND g.status IN ('active', 'suspended'))
GROUP BY driver.account_id, driver.alias, driver.public_name
HAVING count(DISTINCT (o.received_at AT TIME ZONE 'America/Sao_Paulo')::date) >= @min_days::int
ORDER BY days DESC, driver.alias
LIMIT 1;
