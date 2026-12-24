-- City goal and missions (B-BR-COIN-21, -22, docs/product/community/coins.md).
-- A community price counts while its latest decision is VALIDATED and nobody
-- hid or deleted it, whether it is still current or not. The directory join
-- reads only the public identity, address and pin of a station. No row tells
-- who sent a price.

-- name: CityGoal :one
SELECT count(*)::int AS stations,
    (count(*) FILTER (WHERE EXISTS (
        SELECT 1 FROM community_observations o
        WHERE o.station_id = s.id AND o.received_at >= @week_start::timestamptz AND o.received_at < @week_end::timestamptz
          AND o.hidden_at IS NULL AND o.deleted_at IS NULL
          AND (SELECT d.to_state FROM community_observation_decisions d WHERE d.observation_id = o.id
               ORDER BY d.sequence DESC LIMIT 1) = 'VALIDATED')))::int AS updated
FROM directory_stations s
WHERE s.state = @state::text AND s.municipality_code = @municipality_code::text AND s.status = 'active';

-- name: CityMissions :many
-- The cursor carries only the station; its name is read here.
WITH page AS (
    SELECT s.id, s.display_name, s.address, s.current_point FROM directory_stations s
    WHERE s.state = @state::text AND s.municipality_code = @municipality_code::text AND s.status = 'active'
      AND (sqlc.narg(after_id)::uuid IS NULL OR (s.display_name, s.id) > (
          SELECT a.display_name, a.id FROM directory_stations a WHERE a.id = sqlc.narg(after_id)::uuid))
      AND NOT EXISTS (
          SELECT 1 FROM community_observations o
          WHERE o.station_id = s.id AND o.received_at > @since::timestamptz
            AND o.hidden_at IS NULL AND o.deleted_at IS NULL
            AND (SELECT d.to_state FROM community_observation_decisions d WHERE d.observation_id = o.id
                 ORDER BY d.sequence DESC LIMIT 1) = 'VALIDATED')
    ORDER BY s.display_name, s.id LIMIT @limit_plus_one::int
)
SELECT p.id, p.display_name, p.address, (p.current_point IS NOT NULL)::boolean AS has_pin,
    COALESCE(ST_Y(p.current_point::geometry), 0)::float8 AS lat, COALESCE(ST_X(p.current_point::geometry), 0)::float8 AS lon,
    (SELECT max(o.received_at) FROM community_observations o
     WHERE o.station_id = p.id AND o.hidden_at IS NULL AND o.deleted_at IS NULL
       AND (SELECT d.to_state FROM community_observation_decisions d WHERE d.observation_id = o.id
            ORDER BY d.sequence DESC LIMIT 1) = 'VALIDATED')::timestamptz AS last_price_at
FROM page p ORDER BY p.display_name, p.id;

-- name: NearbyMissions :many
WITH page AS (
    SELECT s.id, s.display_name, s.address, s.current_point,
        ST_Distance(s.current_point, ST_SetSRID(ST_MakePoint(@lon::float8, @lat::float8), 4326)::geography)::float8 AS distance_m
    FROM directory_stations s
    WHERE s.status = 'active'
      AND ST_DWithin(s.current_point, ST_SetSRID(ST_MakePoint(@lon::float8, @lat::float8), 4326)::geography, @radius_m::float8)
      AND (sqlc.narg(after_id)::uuid IS NULL
           OR (ST_Distance(s.current_point, ST_SetSRID(ST_MakePoint(@lon::float8, @lat::float8), 4326)::geography)::float8, s.id)
              > (@after_distance::float8, sqlc.narg(after_id)::uuid))
      AND NOT EXISTS (
          SELECT 1 FROM community_observations o
          WHERE o.station_id = s.id AND o.received_at > @since::timestamptz
            AND o.hidden_at IS NULL AND o.deleted_at IS NULL
            AND (SELECT d.to_state FROM community_observation_decisions d WHERE d.observation_id = o.id
                 ORDER BY d.sequence DESC LIMIT 1) = 'VALIDATED')
    ORDER BY distance_m, s.id LIMIT @limit_plus_one::int
)
SELECT p.id, p.display_name, p.address, p.distance_m,
    ST_Y(p.current_point::geometry)::float8 AS lat, ST_X(p.current_point::geometry)::float8 AS lon,
    (SELECT max(o.received_at) FROM community_observations o
     WHERE o.station_id = p.id AND o.hidden_at IS NULL AND o.deleted_at IS NULL
       AND (SELECT d.to_state FROM community_observation_decisions d WHERE d.observation_id = o.id
            ORDER BY d.sequence DESC LIMIT 1) = 'VALIDATED')::timestamptz AS last_price_at
FROM page p ORDER BY p.distance_m, p.id;
