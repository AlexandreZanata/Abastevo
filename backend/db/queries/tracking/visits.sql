-- name: VisitMission :one
SELECT l.mission_id::text AS mission_id FROM org_trip_mission_links l
WHERE l.org_id=sqlc.arg(org_id)::text::uuid AND l.trip_id=sqlc.arg(trip_id)::text::uuid
  AND EXISTS (SELECT 1 FROM org_route_plans p WHERE p.org_id=l.org_id AND p.owner_kind='MISSION' AND p.owner_id=l.mission_id)
  AND NOT EXISTS (SELECT 1 FROM org_route_plans p WHERE p.org_id=l.org_id AND p.owner_kind='TRIP' AND p.owner_id=l.trip_id);
