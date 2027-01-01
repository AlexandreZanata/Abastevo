-- name: ObservedMeterWindows :many
-- Read the effective state and segment in one MVCC snapshot. The stored
-- segment and intake classification may have been superseded. Include
-- closed spans even when no reading inside them falls in the selected
-- observation window, so an unknown replacement remains a gap.
WITH current_readings AS (
 SELECT r.org_id,r.meter_id,r.id,r.value,r.occurred_at,r.occurred_submicro,r.received_at,
   org_meter_reading_segment(r.org_id,r.meter_id,r.id) AS segment_id,
   a.valid_from AS unit_since,
   (r.occurred_at AT TIME ZONE COALESCE(u.time_zone,o.time_zone))::date AS reporting_day
 FROM org_meter_readings r
 JOIN org_meters m ON (m.org_id,m.id)=(r.org_id,r.meter_id)
 JOIN organizations o ON o.org_id=m.org_id
 LEFT JOIN org_asset_unit_periods a ON (a.org_id,a.asset_id)=(m.org_id,m.asset_id)
   AND a.valid_from<=r.occurred_at AND (a.valid_to IS NULL OR a.valid_to>r.occurred_at)
 LEFT JOIN org_units u ON (u.org_id,u.id)=(a.org_id,a.unit_id)
 WHERE m.org_id=sqlc.arg(org_id)::text::uuid AND r.occurred_at<=statement_timestamp()
   AND (sqlc.arg(asset_id)::text='' OR m.asset_id=NULLIF(sqlc.arg(asset_id)::text,'')::uuid)
   AND (sqlc.arg(unit_id)::text='' OR a.unit_id=NULLIF(sqlc.arg(unit_id)::text,'')::uuid)
   AND org_meter_reading_state(r.org_id,r.meter_id,r.id)='VALID'
)
SELECT m.asset_id::text AS asset_id,m.kind AS meter_kind,s.id::text AS segment_id,
 s.meter_id::text AS meter_id,s.kind AS segment_kind,s.opened_at,s.opened_submicro,
 (CASE WHEN s.kind='ROLLOVER' THEN 0 ELSE opening.value END)::bigint AS open_value,
 s.closed_at,s.closed_submicro,s.closing_value,
 COALESCE(r.id::text,'')::text AS reading_id,COALESCE(r.value,0)::bigint AS reading,
 r.occurred_at,COALESCE(r.occurred_submicro,0)::smallint AS occurred_submicro,r.received_at,r.unit_since
FROM org_meter_segments s
JOIN org_meters m ON (s.org_id,s.meter_id)=(m.org_id,m.id)
JOIN org_meter_readings opening ON (opening.org_id,opening.meter_id,opening.id)=(s.org_id,s.meter_id,s.opening_reading_id)
LEFT JOIN current_readings r ON (r.org_id,r.meter_id,r.segment_id)=(s.org_id,s.meter_id,s.id)
  AND (sqlc.arg(first_day)::text='' OR r.reporting_day>=NULLIF(sqlc.arg(first_day)::text,'')::date)
  AND (sqlc.arg(last_day)::text='' OR r.reporting_day<=NULLIF(sqlc.arg(last_day)::text,'')::date)
WHERE m.org_id=sqlc.arg(org_id)::text::uuid
 AND (sqlc.arg(asset_id)::text='' OR m.asset_id=NULLIF(sqlc.arg(asset_id)::text,'')::uuid)
ORDER BY m.asset_id,m.kind,m.installed_at,m.installed_submicro,m.id,s.opened_at,s.opened_submicro,
 r.occurred_at,r.occurred_submicro,r.received_at,r.id;

-- name: AvailabilityPeriods :many
-- IND-012, BR-MAINT-035: what each asset was in service and what kept it
-- stopped in the last 30 days, on one clock. A period of service is a revision
-- in ACTIVE until the next one, or until the declared instant of a disposal
-- that nobody reverted.
WITH clock AS (SELECT statement_timestamp()-interval '720 hours' AS since,statement_timestamp() AS until),
history AS (
 SELECT r.asset_id,r.revision,r.created_at,r.snapshot->>'state' AS state,
  lead(r.created_at) OVER (PARTITION BY r.asset_id ORDER BY r.revision) AS changed_at
 FROM org_asset_revisions r WHERE r.org_id=sqlc.arg(org_id)::text::uuid
), periods AS (
 SELECT h.asset_id,true AS service,h.created_at AS starts_at,
  LEAST(COALESCE(h.changed_at,c.until),(SELECT max(e.disposed_at) FROM org_asset_lifecycle_events e
   WHERE e.org_id=sqlc.arg(org_id)::text::uuid AND e.asset_id=h.asset_id AND e.revision>h.revision AND e.command='DISPOSE'
   AND NOT EXISTS(SELECT 1 FROM org_asset_lifecycle_events b WHERE (b.org_id,b.asset_id)=(e.org_id,e.asset_id) AND b.revision>e.revision AND b.command='REVERT_DISPOSAL'))) AS ends_at
 FROM history h CROSS JOIN clock c WHERE h.state='ACTIVE'
 UNION ALL
 SELECT w.asset_id,false,w.hold_started_at,CASE WHEN w.hold_open THEN c.until ELSE COALESCE(w.hold_ended_at,c.until) END
 FROM org_work_orders w CROSS JOIN clock c WHERE w.org_id=sqlc.arg(org_id)::text::uuid AND w.hold_started_at IS NOT NULL
 UNION ALL
 SELECT h.asset_id,false,h.started_at,h.ended_at
 FROM org_work_order_past_holds h CROSS JOIN clock c WHERE h.org_id=sqlc.arg(org_id)::text::uuid AND h.ended_at>c.since
 UNION ALL
 SELECT b.asset_id,false,b.valid_from,COALESCE(b.valid_to,c.until)
 FROM org_asset_blocks b CROSS JOIN clock c WHERE b.org_id=sqlc.arg(org_id)::text::uuid
)
SELECT p.asset_id::text AS asset_id,p.service::boolean AS service,p.starts_at::timestamptz AS starts_at,p.ends_at::timestamptz AS ends_at,
 c.since::timestamptz AS since,c.until::timestamptz AS until
FROM periods p CROSS JOIN clock c WHERE p.starts_at<c.until AND p.ends_at>c.since AND p.ends_at>p.starts_at
ORDER BY p.asset_id,p.starts_at;
