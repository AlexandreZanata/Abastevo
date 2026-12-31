-- name: OdometerServiceWindow :one
-- BR-MAINT-012. Use confirmed observations 7–30 local days apart in the
-- current segment. Never cross a rollover or replacement.
SELECT (r.occurred_at AT TIME ZONE o.time_zone)::date::text AS start_day,
       (last_reading.occurred_at AT TIME ZONE o.time_zone)::date::text AS end_day,
       r.value::text AS from_m,last_reading.value::text AS to_m,cv.revision::bigint AS revision
FROM org_meter_readings last_reading
JOIN org_meter_current_values cv ON (cv.org_id,cv.meter_id,cv.reading_id)=(last_reading.org_id,last_reading.meter_id,last_reading.id)
JOIN organizations o ON o.org_id=last_reading.org_id
JOIN org_meter_segments g ON (g.org_id,g.meter_id,g.id)=(cv.org_id,cv.meter_id,cv.segment_id)
JOIN org_meter_readings r ON (r.org_id,r.meter_id)=(g.org_id,g.meter_id)
WHERE last_reading.org_id=sqlc.arg(org_id)::text::uuid
 AND last_reading.meter_id=sqlc.arg(meter_id)::text::uuid AND last_reading.id=sqlc.arg(reading_id)::text::uuid
 AND last_reading.occurred_at<=clock_timestamp()
 AND g.id=sqlc.arg(segment_id)::text::uuid AND g.closed_at IS NULL
 AND (r.occurred_at,r.occurred_submicro)>=(g.opened_at,g.opened_submicro)
 AND r.occurred_at>=(((last_reading.occurred_at AT TIME ZONE o.time_zone)::date-30)::timestamp AT TIME ZONE o.time_zone)
 AND (r.occurred_at AT TIME ZONE o.time_zone)::date<=(last_reading.occurred_at AT TIME ZONE o.time_zone)::date-7
 AND r.value<last_reading.value
 AND r.origin<>'METER_REMOVAL'
 AND COALESCE((SELECT s.state FROM org_meter_reading_states s
   WHERE (s.org_id,s.meter_id,s.reading_id)=(r.org_id,r.meter_id,r.id) ORDER BY s.revision DESC LIMIT 1),r.state)='VALID'
 AND COALESCE((SELECT s.state FROM org_meter_reading_states s
   WHERE (s.org_id,s.meter_id,s.reading_id)=(last_reading.org_id,last_reading.meter_id,last_reading.id)
   ORDER BY s.revision DESC LIMIT 1),last_reading.state)='VALID'
ORDER BY r.occurred_at,r.occurred_submicro,r.received_at,r.id LIMIT 1;
