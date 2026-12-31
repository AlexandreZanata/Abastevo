-- name: SignalQuality :many
-- Compare a bounded set of vehicles on one half-open window. No point
-- coordinates, session identities or device secrets leave this query.
WITH bounds AS (
 SELECT CAST(sqlc.arg('org_id')::text AS uuid) AS tenant,
        sqlc.arg('starts_at')::timestamptz AS first_at,
        least(sqlc.arg('ends_at')::timestamptz,statement_timestamp()) AS last_at
), devices AS MATERIALIZED (
 SELECT t.id,t.org_id,t.asset_id,t.provider_code,a.name,t.replaced_by
 FROM org_vehicle_trackers t
 JOIN org_assets a ON a.org_id=t.org_id AND a.id=t.asset_id
 WHERE t.org_id=CAST(sqlc.arg('org_id')::text AS uuid) AND t.asset_id=ANY(CAST(sqlc.arg('assets')::text[] AS uuid[]))
), service AS (
 SELECT w.tracker_id,w.active,w.starts_at,w.expected_seconds,
        least(w.expires_at,lead(w.starts_at) OVER (PARTITION BY w.tracker_id ORDER BY w.seq)) AS stops_at
 FROM org_tracker_signal_windows w JOIN devices d ON w.org_id=d.org_id AND w.tracker_id=d.id
),
starts AS (
 SELECT t.org_id,t.id,t.occurred_at AS start_at FROM org_trips t JOIN bounds b ON b.tenant=t.org_id WHERE t.asset_id=ANY(CAST(sqlc.arg('assets')::text[] AS uuid[]))
 UNION ALL SELECT r.org_id,r.trip_id,r.occurred_at FROM org_trip_transitions r JOIN bounds b ON r.org_id=b.tenant WHERE r.command='RESUME'
), running AS (
 SELECT t.org_id,t.id AS trip,t.asset_id,s.id AS session_id,starts.start_at,
        least(b.last_at,f.occurred_at,
         (SELECT min(tr.occurred_at) FROM org_trip_transitions tr WHERE tr.org_id=t.org_id AND tr.trip_id=t.id
          AND tr.command IN ('PAUSE','CANCEL') AND tr.occurred_at>=starts.start_at)) AS stop_at
 FROM org_trips t JOIN bounds b ON b.tenant=t.org_id
 JOIN org_tracking_sessions s ON s.org_id=t.org_id AND s.trip_id=t.id
 LEFT JOIN org_trip_finishes f ON f.org_id=t.org_id AND f.trip_id=t.id
 JOIN starts ON starts.id=t.id AND starts.org_id=t.org_id
 WHERE t.asset_id=ANY(CAST(sqlc.arg('assets')::text[] AS uuid[])) AND t.occurred_at<b.last_at
 AND (f.occurred_at IS NULL OR f.occurred_at>b.first_at)
), periods AS (
 SELECT tr.org_id,tr.session_id,tr.occurred_at AS from_at,tr.state,tr.permission,lead(tr.occurred_at) OVER(PARTITION BY tr.session_id ORDER BY tr.seq) AS to_at
 FROM org_tracking_transitions tr JOIN bounds b ON b.tenant=tr.org_id
 WHERE tr.session_id IN (SELECT session_id FROM running)
), recording AS (
 SELECT r.org_id,r.asset_id,r.trip,r.start_at,r.stop_at,p.from_at,p.to_at
 FROM running r JOIN periods p ON p.org_id=r.org_id AND p.session_id=r.session_id WHERE p.state='RECORDING' AND p.permission='PRECISE'
), spans AS MATERIALIZED (
 SELECT d.id AS device,r.trip,s.expected_seconds AS cadence,
        greatest(s.starts_at,b.first_at,r.start_at,r.from_at) AS begins,
        least(s.stops_at,b.last_at,r.stop_at,r.to_at) AS ends
 FROM devices d JOIN bounds b ON d.org_id=b.tenant
 JOIN service s ON s.tracker_id=d.id AND s.active
 JOIN recording r ON r.asset_id=d.asset_id AND r.org_id=d.org_id
 WHERE s.starts_at<b.last_at AND (s.stops_at IS NULL OR s.stops_at>b.first_at)
), expected AS (
 SELECT device,sum(ceil(extract(epoch FROM (ends-begins))/cadence))::bigint AS slots
 FROM spans WHERE begins<ends GROUP BY device
), observations AS (
 SELECT s.device,s.trip,s.begins,s.cadence,fix.at_time,min(e.received_at) AS arrival
 FROM spans s
 JOIN org_telematics_evidence e ON e.org_id=CAST(sqlc.arg('org_id')::text AS uuid) AND e.tracker_id=s.device
      AND e.trip_id=s.trip AND e.received_at>=s.begins AND e.observed_at IS NOT NULL
 CROSS JOIN LATERAL unnest(e.observed_at) AS fix(at_time)
 WHERE s.begins<s.ends AND fix.at_time>=s.begins AND fix.at_time<s.ends
 GROUP BY s.device,s.trip,s.begins,s.cadence,fix.at_time
), deliveries AS (
 SELECT device,count(*) AS samples,
   count(DISTINCT (trip,begins,floor(extract(epoch FROM (at_time-begins))/cadence))) AS filled,
   round(avg(extract(epoch FROM (arrival-at_time))*1000))::bigint AS delay_ms,
   round(max(extract(epoch FROM (arrival-at_time))*1000))::bigint AS peak_ms
 FROM observations GROUP BY device
)
SELECT d.id::text AS tracker,d.asset_id::text AS asset,d.name,d.provider_code,coalesce(x.slots,0)::bigint AS slots,
       coalesce(y.filled,0)::bigint AS filled,coalesce(y.samples,0)::bigint AS samples,
       coalesce(y.delay_ms,0)::bigint AS delay_ms,coalesce(y.peak_ms,0)::bigint AS peak_ms
FROM devices d LEFT JOIN expected x ON x.device=d.id LEFT JOIN deliveries y ON y.device=d.id
WHERE d.replaced_by IS NULL OR x.slots>0
ORDER BY d.provider_code,d.name,d.id;
