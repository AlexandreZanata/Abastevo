-- City goal and missions (B-BR-COIN-21, -22, docs/product/community/coins.md).
-- A community price counts while its latest decision is VALIDATED and nobody
-- hid or deleted it, whether it is still current or not. The directory join
-- reads only the public identity, address and pin of a station. No row tells
-- who sent a price.

-- name: CityGoal :one
SELECT count(*)::int AS stations,
    (count(*) FILTER (WHERE EXISTS (
        SELECT 1 FROM community_mission_prices o
        WHERE o.station_id = s.id AND o.received_at >= @week_start::timestamptz AND o.received_at < @week_end::timestamptz
          AND o.visible AND o.validated)))::int AS updated
FROM directory_stations s
WHERE s.state = @state::text AND s.municipality_code = @municipality_code::text AND s.status = 'active';

-- name: CityMissions :many
-- The cursor carries only the station; its name is read here.
WITH page AS (
    SELECT s.id, s.display_name, s.address, s.current_point, latest.received_at
    FROM directory_stations s
    LEFT JOIN LATERAL (
        SELECT o.received_at FROM community_mission_prices o
        WHERE o.station_id = s.id AND o.visible AND o.validated
        ORDER BY o.received_at DESC LIMIT 1
    ) latest ON true
    WHERE s.state = @state::text AND s.municipality_code = @municipality_code::text AND s.status = 'active'
      AND (sqlc.narg(after_id)::uuid IS NULL OR (s.display_name, s.id) > (
          SELECT a.display_name, a.id FROM directory_stations a WHERE a.id = sqlc.narg(after_id)::uuid))
      AND (latest.received_at IS NULL OR latest.received_at <= @since::timestamptz)
    ORDER BY s.display_name, s.id LIMIT @limit_plus_one::int
)
SELECT p.id, p.display_name, p.address, (p.current_point IS NOT NULL)::boolean AS has_pin,
    COALESCE(ST_Y(p.current_point::geometry), 0)::float8 AS lat, COALESCE(ST_X(p.current_point::geometry), 0)::float8 AS lon,
    p.received_at::timestamptz AS last_price_at
FROM page p ORDER BY p.display_name, p.id;

-- name: NearbyMissions :many
WITH page AS (
    SELECT s.id, s.display_name, s.address, s.current_point, latest.received_at,
        ST_Distance(s.current_point, ST_SetSRID(ST_MakePoint(@lon::float8, @lat::float8), 4326)::geography)::float8 AS distance_m
    FROM directory_stations s
    LEFT JOIN LATERAL (
        SELECT o.received_at FROM community_mission_prices o
        WHERE o.station_id = s.id AND o.visible AND o.validated
        ORDER BY o.received_at DESC LIMIT 1
    ) latest ON true
    WHERE s.status = 'active'
      AND ST_DWithin(s.current_point, ST_SetSRID(ST_MakePoint(@lon::float8, @lat::float8), 4326)::geography, @radius_m::float8)
      AND (sqlc.narg(after_id)::uuid IS NULL
           OR (ST_Distance(s.current_point, ST_SetSRID(ST_MakePoint(@lon::float8, @lat::float8), 4326)::geography)::float8, s.id)
              > (@after_distance::float8, sqlc.narg(after_id)::uuid))
      AND (latest.received_at IS NULL OR latest.received_at <= @since::timestamptz)
    ORDER BY distance_m, s.id LIMIT @limit_plus_one::int
)
SELECT p.id, p.display_name, p.address, p.distance_m,
    ST_Y(p.current_point::geometry)::float8 AS lat, ST_X(p.current_point::geometry)::float8 AS lon,
    p.received_at::timestamptz AS last_price_at
FROM page p ORDER BY p.distance_m, p.id;
