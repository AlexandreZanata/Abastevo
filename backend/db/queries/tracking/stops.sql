-- name: ReadStop :many
-- Read at most three indexed, single array elements. The projection never
-- stores coordinates of past fixes or extends raw retention.
SELECT p.stop_refs, coalesce(p.stop_radius,0)::double precision AS radius,
       coalesce(cfg.long_stop_seconds,14400)::integer AS threshold, statement_timestamp()::timestamptz AS observed,
       k.n::integer AS slot, g.collected_at[p.stop_refs[k.n+1]]::timestamptz AS at_time,
       coalesce(g.lat_e7[p.stop_refs[k.n+1]],0)::integer AS latitude,
       coalesce(g.lon_e7[p.stop_refs[k.n+1]],0)::integer AS longitude
FROM org_tracking_live_positions p
CROSS JOIN (SELECT unnest(ARRAY[1,3,5]) AS n) k
LEFT JOIN org_tracking_settings cfg ON cfg.org_id=p.org_id
LEFT JOIN org_tracking_segments g ON g.org_id=p.org_id AND g.session_id=p.session_id AND g.seq=p.stop_refs[k.n]
WHERE p.org_id=CAST(sqlc.arg('org_id')::text AS uuid) AND p.trip_id=CAST(@trip::text AS uuid)
  AND p.session_id=CAST(@session::text AS uuid);

-- name: StopTail :many
-- Include overlaps, even if a late batch spans several newer ones.
SELECT seq,last_at,collected_at,lat_e7,lon_e7,accuracy_m,coarse
FROM org_tracking_segments
WHERE org_id=CAST(sqlc.arg('org_id')::text AS uuid) AND session_id=CAST(@session::text AS uuid)
  AND last_at IS NOT NULL AND (last_at,seq)<(@before_at::timestamptz,@before_seq::integer)
ORDER BY last_at DESC,seq DESC LIMIT 16;

-- name: RecordStopAlert :exec
INSERT INTO org_tracking_alerts(org_id,id,kind,trip_id,session_id,unit_id,event_kind,anchor_at,observed_at,duration_seconds,threshold_seconds,radius_m,late_suppressed)
VALUES(CAST(sqlc.arg('org_id')::text AS uuid),gen_random_uuid(),'LONG_STOP',CAST(@trip::text AS uuid),
       CAST(@session::text AS uuid),NULLIF(@unit::text,'')::uuid,'',@anchor_at,@observed_at,@duration_seconds,@threshold_seconds,@radius_m,false)
ON CONFLICT DO NOTHING;
