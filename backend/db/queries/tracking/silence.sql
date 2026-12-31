-- name: SilenceTenants :many
SELECT org_id::text AS tenant FROM org_platform_index
WHERE org_id > CAST(@after_id::text AS uuid) ORDER BY org_id LIMIT 128;

-- name: RevalidateSilence :one
-- Scope one pass per company. Skip writers, recheck status under the same
-- locks as live projection, and disarm or rearm each due row atomically.
WITH due AS MATERIALIZED (
 SELECT p.org_id,p.trip_id,p.session_id,p.silence_due_at,t.unit_id, @observed::timestamptz AS observed,
        greatest(p.last_communication_at,s.opened_at) AS anchor,
        coalesce(cfg.stale_tracker_seconds,900) AS threshold,
        t.state='IN_PROGRESS' AND p.expires_at IS NULL AND
         (SELECT tr.state FROM org_tracking_transitions tr WHERE tr.org_id=p.org_id AND tr.session_id=p.session_id
          ORDER BY tr.seq DESC LIMIT 1)='RECORDING' AS active
 FROM org_tracking_live_positions p
 JOIN org_trips t ON t.org_id=p.org_id AND t.id=p.trip_id
 JOIN org_tracking_sessions s ON s.org_id=p.org_id AND s.id=p.session_id
 LEFT JOIN org_tracking_settings cfg ON cfg.org_id=p.org_id
 WHERE p.org_id=CAST(sqlc.arg('org_id')::text AS uuid) AND p.silence_due_at <= @observed::timestamptz
 ORDER BY p.silence_due_at,p.trip_id LIMIT 128
 FOR UPDATE OF t,p SKIP LOCKED
), deadlines AS (
 SELECT d.*,d.anchor+(d.threshold+1)*interval '1 second' AS deadline FROM due d
), scheduled AS (
 UPDATE org_tracking_live_positions p SET silence_due_at=CASE WHEN d.active AND d.deadline > d.observed THEN d.deadline END
 FROM deadlines d WHERE p.org_id=d.org_id AND p.trip_id=d.trip_id AND p.silence_due_at=d.silence_due_at
 RETURNING p.trip_id
), raised AS (
 INSERT INTO org_tracking_alerts(org_id,id,kind,trip_id,session_id,unit_id,event_kind,anchor_at,observed_at,duration_seconds,threshold_seconds,radius_m,late_suppressed)
 SELECT d.org_id,gen_random_uuid(),'STALE_TRACKER',d.trip_id,d.session_id,d.unit_id,'',d.anchor,d.observed,
        floor(extract(epoch FROM (d.observed - d.anchor)))::bigint,d.threshold,0,false
 FROM deadlines d JOIN scheduled x ON x.trip_id=d.trip_id
 WHERE d.active AND d.deadline <= d.observed ON CONFLICT DO NOTHING
)
SELECT count(*) AS checked FROM scheduled;
