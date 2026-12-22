-- EMP-TRIP-014 supervisor closure (B-BR-EMP-399..403, EDR-258/259).

-- name: InsertTripClosure :one
-- The insert completes the trip; the database re-proves the trip in
-- progress, the closer and the separation, and publishes the closure only
-- with its audit event.
INSERT INTO org_trip_closures(org_id,trip_id,operation_id,request_hash,closer_membership_id,closer_employee_id,reason,missing_reading_reason)
VALUES(CAST(sqlc.arg(org_id)::text AS uuid),CAST(sqlc.arg(trip_id)::text AS uuid),CAST(sqlc.arg(operation_id)::text AS uuid),sqlc.arg(request_hash)::text,
 CAST(sqlc.arg(closer_membership_id)::text AS uuid),CAST(sqlc.arg(closer_employee_id)::text AS uuid),sqlc.arg(reason)::text,sqlc.arg(missing_reading_reason)::text)
RETURNING closed_at;

-- name: GetTripClosure :one
SELECT trip_id::text AS trip_id,operation_id::text AS operation_id,request_hash,closer_membership_id::text AS closer_membership_id,
 closer_employee_id::text AS closer_employee_id,reason,missing_reading_reason,closed_at
FROM org_trip_closures WHERE org_id=CAST(sqlc.arg(org_id)::text AS uuid) AND trip_id=CAST(sqlc.arg(trip_id)::text AS uuid);

-- name: TripClosureByOperation :one
SELECT trip_id::text AS trip_id,operation_id::text AS operation_id,request_hash,closer_membership_id::text AS closer_membership_id,
 closer_employee_id::text AS closer_employee_id,reason,missing_reading_reason,closed_at
FROM org_trip_closures WHERE org_id=CAST(sqlc.arg(org_id)::text AS uuid) AND operation_id=CAST(sqlc.arg(operation_id)::text AS uuid);

-- name: OpenTrips :many
-- Open trips (IN_PROGRESS or PAUSED, EMP-TRIP-011) with their operational
-- revision, oldest start first, after one trip (keyset).
-- EMP-TRIP-018: the author's membership state shows trips left open by an
-- ended or suspended member. Only the trips within the member's reach over the
-- stored trip are listed (B-BR-EMP-700).
SELECT t.id::text AS id,t.asset_id::text AS asset_id,t.driver_employee_id::text AS driver_employee_id,t.author_membership_id::text AS author_membership_id,
 t.occurred_at,t.occurred_submicro,t.reporting_day::text AS reporting_day,m.state AS author_membership_state,
 t.state,org_trip_revision(t.org_id,t.id)::bigint AS revision,
 concat_ws(' · ',a.name,NULLIF(a.fleet_number,''),NULLIF(a.plate,''))::text AS asset_label,
 r.id::text AS responsible_membership_id,COALESCE(p.display_name,'')::text AS responsible_name
FROM org_trips t
JOIN org_memberships m ON(m.org_id,m.id)=(t.org_id,t.author_membership_id)
JOIN org_assets a ON(a.org_id,a.id)=(t.org_id,t.asset_id)
JOIN org_memberships r ON r.org_id=t.org_id AND r.id=org_trip_responsible_member(t.org_id,t.id)
LEFT JOIN org_employee_profiles p ON(p.org_id,p.employee_id)=(r.org_id,r.employee_id)
WHERE t.org_id=CAST(sqlc.arg(org_id)::text AS uuid) AND t.state IN('IN_PROGRESS','PAUSED')
 AND(sqlc.arg(reach_all)::boolean OR t.unit_id=ANY(sqlc.arg(reach_units)::text[]::uuid[]) OR t.cost_centre_id=ANY(sqlc.arg(reach_cost_centres)::text[]::uuid[])
  OR t.asset_id=ANY(sqlc.arg(reach_assets)::text[]::uuid[]) OR EXISTS(SELECT 1 FROM org_team_links l WHERE l.org_id=t.org_id AND l.team_id=ANY(sqlc.arg(reach_teams)::text[]::uuid[]) AND l.employee_id IN(t.author_employee_id,t.driver_employee_id)
   AND l.started_at<=t.received_at AND(l.ended_at IS NULL OR l.ended_at>t.received_at)))
 AND(sqlc.arg(after_id)::text='' OR(t.occurred_at,t.occurred_submicro,t.id)>(SELECT a.occurred_at,a.occurred_submicro,a.id FROM org_trips a
  WHERE a.org_id=t.org_id AND a.id=CAST(NULLIF(sqlc.arg(after_id)::text,'') AS uuid)))
ORDER BY t.occurred_at,t.occurred_submicro,t.id
LIMIT sqlc.arg(row_limit)::integer;

-- name: OpenTripsOfAuthor :many
-- EMP-TRIP-018: the trips in progress a membership is responsible for
-- (offboarding handover items; EMP-TRIP-012: the receiver of the latest
-- handover, else the starter), bounded like the offboarding review.
SELECT t.id::text AS id FROM org_trips t
WHERE t.org_id=CAST(sqlc.arg(org_id)::text AS uuid) AND t.state IN('IN_PROGRESS','PAUSED')
 AND org_trip_responsible_member(t.org_id,t.id)=CAST(sqlc.arg(membership_id)::text AS uuid)
ORDER BY t.id LIMIT 501;
