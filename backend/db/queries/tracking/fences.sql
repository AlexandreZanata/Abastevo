-- name: FenceCandidates :many
-- All projectors already hold the same trip lock. Outlying fences still
-- advance a known outside watermark, preserving first-entry semantics.
-- A geography buffer polygon is approximate. Bound the spherical distance
-- conservatively instead (110 km per degree, adjusted at the poleward edge).
WITH bounds AS (SELECT @west::float8 AS west, @south::float8 AS south, @east::float8 AS east, @north::float8 AS north), candidates AS MATERIALIZED (
 SELECT g.*, s.geofence_id IS NOT NULL AS known, coalesce(s.inside,false) AS occupied,
        s.entered_at,coalesce(s.dwell_emitted,false) AS emitted,s.last_fix_at,
        coalesce(s.inside,false) OR CASE WHEN g.kind='POLYGON'
        THEN g.geometry && public.ST_MakeEnvelope(b.west,b.south,b.east,b.north,4326)
        ELSE g.center_lat_e7/1e7 BETWEEN b.south - g.radius_m/110000.0 AND b.north + g.radius_m/110000.0
          AND (abs(g.center_lat_e7)>=890000000 OR abs(g.center_lon_e7)>=1500000000 OR
              g.center_lon_e7/1e7 BETWEEN b.west - g.radius_m/(110000.0*cos(radians(abs(g.center_lat_e7)/1e7+0.5)))
                                   AND b.east + g.radius_m/(110000.0*cos(radians(abs(g.center_lat_e7)/1e7+0.5))))
        END AS possible
 FROM org_tracking_geofences g CROSS JOIN bounds b
 LEFT JOIN org_tracking_geofence_states s ON s.org_id=g.org_id AND s.geofence_id=g.id AND s.session_id=CAST(@session::text AS uuid)
 WHERE g.org_id=CAST(sqlc.arg('org_id')::text AS uuid) AND g.enabled AND NOT g.archived
       AND (g.unit_id IS NULL OR g.unit_id::text = @unit::text)
       AND (s.last_fix_at IS NULL OR s.last_fix_at < @last_fix::timestamptz)
), outside AS (
 INSERT INTO org_tracking_geofence_states(org_id,geofence_id,trip_id,session_id,inside,dwell_emitted,last_fix_at)
 SELECT org_id,id,CAST(@trip::text AS uuid),CAST(@session::text AS uuid),false,false,@last_fix::timestamptz
 FROM candidates WHERE NOT possible
 ON CONFLICT(org_id,geofence_id,session_id) DO UPDATE SET last_fix_at=EXCLUDED.last_fix_at
 WHERE NOT org_tracking_geofence_states.inside
   AND (org_tracking_geofence_states.last_fix_at IS NULL OR org_tracking_geofence_states.last_fix_at<EXCLUDED.last_fix_at)
)
SELECT id::text AS fence, kind, coalesce(center_lat_e7,0)::integer AS lat, coalesce(center_lon_e7,0)::integer AS lon,
       coalesce(radius_m,0)::integer AS radius,vertices_lat_e7,vertices_lon_e7,on_enter,on_exit,dwell_seconds,
       known::boolean,occupied::boolean,entered_at,emitted::boolean,last_fix_at,statement_timestamp()::timestamptz AS observed
FROM candidates WHERE possible;

-- name: ApplyFenceBatch :exec
WITH changes AS (
 SELECT unnest(@fences::text[])::uuid AS fence, unnest(@inside::boolean[]) AS occupied,
        unnest(@entered::timestamptz[]) AS arrival, unnest(@emitted::boolean[]) AS emitted
), stored AS (
 INSERT INTO org_tracking_geofence_states(org_id,geofence_id,trip_id,session_id,inside,entered_at,dwell_emitted,last_fix_at)
 SELECT CAST(sqlc.arg('org_id')::text AS uuid),fence,CAST(@trip::text AS uuid),CAST(@session::text AS uuid),
        occupied,arrival,emitted,@last_fix::timestamptz FROM changes
 ON CONFLICT(org_id,geofence_id,session_id) DO UPDATE SET
   inside=EXCLUDED.inside,entered_at=EXCLUDED.entered_at,dwell_emitted=EXCLUDED.dwell_emitted,last_fix_at=EXCLUDED.last_fix_at
 WHERE org_tracking_geofence_states.last_fix_at IS NULL OR org_tracking_geofence_states.last_fix_at<EXCLUDED.last_fix_at
 RETURNING geofence_id
), events AS (
 SELECT unnest(@event_fences::text[])::uuid AS fence,unnest(@kinds::text[]) AS kind,unnest(@instants::timestamptz[]) AS instant,unnest(@late::boolean[]) AS suppressed
), recorded AS (
 INSERT INTO org_tracking_geofence_events(org_id,id,geofence_id,trip_id,session_id,unit_id,event_kind,fix_at,late_suppressed)
 SELECT CAST(sqlc.arg('org_id')::text AS uuid),gen_random_uuid(),fence,CAST(@trip::text AS uuid),CAST(@session::text AS uuid),
        NULLIF(@unit::text,'')::uuid,kind,instant,suppressed
 FROM events JOIN stored ON stored.geofence_id=events.fence
 ON CONFLICT(org_id,geofence_id,session_id,event_kind,fix_at) DO NOTHING
 RETURNING org_id,trip_id,session_id,unit_id,geofence_id,event_kind,fix_at,late_suppressed
)
INSERT INTO org_tracking_alerts(org_id,id,kind,trip_id,session_id,unit_id,geofence_id,event_kind,anchor_at,observed_at,duration_seconds,threshold_seconds,radius_m,late_suppressed)
SELECT org_id,gen_random_uuid(),'GEOFENCE',trip_id,session_id,unit_id,geofence_id,event_kind,fix_at,@observed::timestamptz,0,0,0,false
FROM recorded WHERE NOT late_suppressed ON CONFLICT DO NOTHING;

-- name: AlertWindow :many
-- Only immutable event IDs in this scope participate in the window.
-- Avoid reloading details the reader already holds for that revision.
WITH visible AS MATERIALIZED (
 SELECT id,observed_at FROM org_tracking_alerts a
 WHERE a.org_id=CAST(sqlc.arg('org_id')::text AS uuid) AND NOT a.late_suppressed
   AND (@unit::text='' OR a.unit_id::text = @unit::text)
 ORDER BY a.observed_at DESC,a.id DESC LIMIT @window_size
)
SELECT v.id::text AS event_id,coalesce(c.revision,1)::bigint AS case_revision,coalesce(c.status,'OPEN')::text AS case_status,
       coalesce(a.kind,'')::text AS kind,coalesce(a.trip_id::text,'')::text AS trip,
       coalesce(a.session_id::text,'')::text AS session,coalesce(a.unit_id::text,'')::text AS unit,
       coalesce(a.geofence_id::text,'')::text AS fence, coalesce(a.event_kind,'')::text AS event_kind,
       a.anchor_at,v.observed_at,coalesce(a.duration_seconds,0)::bigint AS duration,coalesce(a.threshold_seconds,0)::bigint AS threshold,
       coalesce(a.radius_m,0)::bigint AS radius
FROM visible v
LEFT JOIN LATERAL (SELECT d.revision,d.status FROM org_tracking_alert_cases d
 WHERE d.org_id=CAST(sqlc.arg('org_id')::text AS uuid) AND d.alert_id=v.id ORDER BY d.revision DESC LIMIT 1) c ON true
LEFT JOIN org_tracking_alerts a ON a.org_id=CAST(sqlc.arg('org_id')::text AS uuid)
 AND a.id=v.id AND NOT(v.id::text=ANY(@known::text[]))
ORDER BY v.observed_at DESC,v.id DESC;
