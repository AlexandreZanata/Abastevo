-- Own monthly place of one account (B-BR-COIN-25,
-- docs/product/community/coins.md). Visits, eligibility and order are those of
-- MonthVisits and StationLeader (monthly.sql).

-- name: OwnMonthVisits :one
-- Visits of the account now, also those of a contributor that the public
-- ranking leaves out. The ranked ones count for the place; without an alias or
-- a ranked visit there is none.
SELECT count(DISTINCT v.visit)::bigint AS brazil,
    (count(DISTINCT v.visit) FILTER (WHERE v.in_state))::bigint AS state,
    (count(DISTINCT v.visit) FILTER (WHERE v.in_city))::bigint AS city,
    (count(DISTINCT v.visit) FILTER (WHERE v.ranked))::bigint AS ranked_brazil,
    (count(DISTINCT v.visit) FILTER (WHERE v.ranked AND v.in_state))::bigint AS ranked_state,
    (count(DISTINCT v.visit) FILTER (WHERE v.ranked AND v.in_city))::bigint AS ranked_city,
    COALESCE((SELECT n.alias FROM community_driver_aliases n JOIN accounts a ON a.id = n.account_id
              WHERE a.id = @owner::uuid AND a.status = 'active'), '')::text AS alias
FROM (
    SELECT COALESCE(s.state = @uf::text, false) AS in_state,
        COALESCE(s.state = @uf::text AND s.municipality_code = @city::text, false) AS in_city,
        i.status = 'active' AND i.deleted_at IS NULL AS ranked,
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
