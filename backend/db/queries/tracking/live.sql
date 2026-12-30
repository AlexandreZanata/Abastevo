-- name: LiveRoster :many
-- Use the immutable trip key for pagination. New revisions cannot move a
-- trip to another page. The extra key indicates whether a page is pending.
SELECT trip_id::text AS trip FROM org_tracking_live_positions
WHERE org_id=CAST(sqlc.arg('org_id')::text AS uuid) AND trip_id > CAST(@after_id::text AS uuid)
 AND (@unit::text='' OR unit_id=NULLIF(@unit::text,'')::uuid)
 AND (expires_at IS NULL OR expires_at > @observed::timestamptz)
ORDER BY trip_id LIMIT @page_size;

-- name: LiveWatch :many
-- Compare each loaded revision independently, including previously unseen
-- commits below a different vehicle's high-water mark.
SELECT trip_id::text AS trip,revision FROM org_tracking_live_positions
WHERE org_id=CAST(sqlc.arg('org_id')::text AS uuid) AND trip_id=ANY(CAST(@trips::text[] AS uuid[]))
 AND (@unit::text='' OR unit_id=NULLIF(@unit::text,'')::uuid)
 AND (expires_at IS NULL OR expires_at > @observed::timestamptz);

-- name: LiveByRevision :many
SELECT trip_id::text AS trip FROM org_tracking_live_positions
WHERE org_id=CAST(sqlc.arg('org_id')::text AS uuid) AND revision > @since::bigint
 AND (@unit::text='' OR unit_id=NULLIF(@unit::text,'')::uuid)
 AND (expires_at IS NULL OR expires_at > @observed::timestamptz)
ORDER BY revision LIMIT @page_size;

-- name: LiveDetails :many
SELECT p.trip_id::text AS trip,p.session_id::text AS session,
 coalesce((SELECT tr.state FROM org_tracking_transitions tr WHERE tr.org_id=p.org_id AND tr.session_id=p.session_id ORDER BY tr.seq DESC LIMIT 1),'')::text AS recording,
 t.state AS lifecycle,coalesce(t.unit_id::text,'')::text AS unit_id,coalesce(u.name,'')::text AS unit_label,t.asset_id::text AS asset,
 coalesce(nullif(a.fleet_number,''),nullif(a.plate,''),a.name,'')::text AS asset_label,
 coalesce(e.display_name,'')::text AS driver,p.revision,
 p.collected_at,p.received_at,p.last_communication_at,p.lat_e7,p.lon_e7,p.accuracy_m,p.speed_cm_s,p.bearing_deg,p.coarse,p.source,
 coalesce(p.operation_id::text,'')::text AS operation,p.expires_at
 FROM org_tracking_live_positions p
 JOIN org_trips t ON(t.org_id,t.id)=(p.org_id,p.trip_id)
 LEFT JOIN org_units u ON(u.org_id,u.id)=(t.org_id,t.unit_id)
 LEFT JOIN org_assets a ON(a.org_id,a.id)=(t.org_id,t.asset_id)
 LEFT JOIN org_employee_profiles e ON(e.org_id,e.employee_id)=(t.org_id,t.driver_employee_id)
 WHERE p.org_id=CAST(sqlc.arg('org_id')::text AS uuid) AND p.trip_id=ANY(CAST(@trips::text[] AS uuid[]))
 AND (@unit::text='' OR t.unit_id=NULLIF(@unit::text,'')::uuid)
 AND (p.expires_at IS NULL OR p.expires_at > clock_timestamp())
 ORDER BY array_position(@trips::text[],p.trip_id::text);

-- name: ReplayBase :one
SELECT EXISTS(SELECT 1 FROM org_tracking_segments
 WHERE org_id=CAST(sqlc.arg('org_id')::text AS uuid) AND trip_id=CAST(@trip::text AS uuid)
 AND replay_revision = @revision::bigint)::boolean AS present;

-- name: ReplaySegments :many
SELECT seq,replay_revision,received_at,collected_at,lat_e7,lon_e7,accuracy_m,
 array_replace(speed_cm_s,NULL,-1)::integer[] AS speed_cm_s,
 array_replace(bearing_deg,NULL,(-1)::smallint)::smallint[] AS bearing_deg,coarse
FROM org_tracking_segments
WHERE org_id=CAST(sqlc.arg('org_id')::text AS uuid) AND trip_id=CAST(@trip::text AS uuid)
 AND replay_revision > @since::bigint ORDER BY seq ASC;
