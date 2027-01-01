-- name: OpenServices :many
-- The open occurrence of each active plan with what its state depends on: the
-- last service, the local day of the asset and the revisions of the meters that
-- the plan uses. A service counts from the end of the day on which it was done.
-- Every new, corrected or voided reading and every meter change raises the
-- revision of its meter, so a stored state is current while both values match.
-- With only another day the stored use still stands (meters_changed is false),
-- unless the asset moved to another unit, a reading was ahead of the clock or an
-- earlier server stored a remaining value that a request had sent.
WITH placed AS (
 SELECT p.*,o.id AS occurrence_id,o.sequence,o.state AS occurrence_state,o.due_odometer_m,o.due_hour_s,o.due_day,o.evaluated_day,o.reading_revision,
  o.used_m,o.used_s,o.projected_due_day,o.reading_day,b.completed_odometer_m,b.completed_hour_s,
  COALESCE(x.valid_from>o.updated_at OR k.last_reading>o.updated_at+interval '1 hour' OR (o.used_m IS NULL)<>(o.remaining_m IS NULL) OR (o.used_s IS NULL)<>(o.remaining_s IS NULL)
   OR o.used_m+o.remaining_m<>p.distance_interval_m OR o.used_s+o.remaining_s<>p.hour_interval_s,false) AS unsure,
  COALESCE(b.completed_day,p.baseline_day)::date AS service_day,a.state AS asset_state,COALESCE(u.time_zone,c.time_zone,'America/Sao_Paulo')::text AS zone,
  COALESCE(k.revision,0)::bigint AS meter_revision
 FROM org_maintenance_plans p
 JOIN org_maintenance_occurrences o ON o.org_id=p.org_id AND o.plan_id=p.id AND o.state IN ('UPCOMING','DUE','OVERDUE')
 JOIN organizations c ON c.org_id=p.org_id
 JOIN org_assets a ON a.org_id=p.org_id AND a.id=p.asset_id
 LEFT JOIN org_maintenance_occurrences b ON b.org_id=o.org_id AND b.plan_id=o.plan_id AND b.sequence=o.sequence-1
 LEFT JOIN org_asset_unit_periods x ON x.org_id=p.org_id AND x.asset_id=p.asset_id AND x.valid_from<=statement_timestamp() AND (x.valid_to IS NULL OR statement_timestamp()<x.valid_to)
 LEFT JOIN org_units u ON u.org_id=x.org_id AND u.id=x.unit_id
 LEFT JOIN LATERAL (SELECT sum(v.revision) AS revision,max(v.occurred_at) AS last_reading FROM org_meters m JOIN org_meter_current_values v ON v.org_id=m.org_id AND v.meter_id=m.id
  WHERE m.org_id=p.org_id AND m.asset_id=p.asset_id
   AND (m.kind='ODOMETER' AND p.distance_interval_m IS NOT NULL OR m.kind='HOUR_METER' AND p.hour_interval_s IS NOT NULL)) k ON true
 WHERE p.org_id=sqlc.arg(org_id)::text::uuid AND p.state='ACTIVE'
  AND (sqlc.arg(plan_id)::text='' OR p.id=NULLIF(sqlc.arg(plan_id)::text,'')::uuid)
  AND (sqlc.arg(asset_id)::text='' OR p.asset_id=NULLIF(sqlc.arg(asset_id)::text,'')::uuid)
)
SELECT id::text AS plan_id,asset_id::text AS asset_id,
 distance_interval_m,distance_lead_m,hour_interval_s,hour_lead_s,time_interval_days,time_interval_months,time_lead_days,service_day,
 COALESCE(due_odometer_m-distance_interval_m,baseline_odometer_m) AS baseline_odometer_m,
 COALESCE(due_hour_s-hour_interval_s,baseline_hour_s) AS baseline_hour_s,
 COALESCE(completed_odometer_m,due_odometer_m-distance_interval_m,baseline_odometer_m) AS service_odometer_m,
 COALESCE(completed_hour_s,due_hour_s-hour_interval_s,baseline_hour_s) AS service_hour_s,
 used_m,used_s,projected_due_day,reading_day,reading_revision,(evaluated_day IS NULL OR reading_revision<>meter_revision OR unsure)::boolean AS meters_changed,
 occurrence_id::text AS occurrence_id,due_day,zone,(statement_timestamp() AT TIME ZONE zone)::date AS today,
 statement_timestamp()::timestamptz AS evaluated_at,meter_revision,
 COALESCE((SELECT s.missing_reading_days FROM org_finding_settings s WHERE s.org_id=sqlc.arg(org_id)::text::uuid),0)::int AS silent_days
FROM placed
WHERE NOT sqlc.arg(stale_only)::boolean OR asset_state NOT IN ('DISPOSED','ARCHIVED')
  AND (evaluated_day IS DISTINCT FROM (statement_timestamp() AT TIME ZONE zone)::date OR reading_revision<>meter_revision)
ORDER BY asset_id,id LIMIT sqlc.arg(row_limit)::int;

-- name: StoreServiceState :exec
-- The revision, which a person who completes or skips the service sends back,
-- moves with the state and with each request of a person. A state that goes back
-- withdraws its alert and marks the recalculation for a work order that was made
-- from the earlier state. The first state of a new occurrence changes nothing.
UPDATE org_maintenance_occurrences o SET
 revision=o.revision+CASE sqlc.arg(cause)::text WHEN 'CREATED' THEN 0 WHEN 'ASKED' THEN 1 ELSE (o.state<>sqlc.arg(state)::text)::int END,
 previous_state=CASE WHEN sqlc.arg(cause)::text<>'CREATED' AND o.state<>sqlc.arg(state)::text THEN o.state ELSE o.previous_state END,
 recalculated_at=CASE WHEN o.state='OVERDUE' AND sqlc.arg(state)::text<>'OVERDUE' OR o.state='DUE' AND sqlc.arg(state)::text='UPCOMING'
  THEN statement_timestamp() ELSE o.recalculated_at END,
 overdue_at=CASE WHEN sqlc.arg(state)::text='OVERDUE' THEN COALESCE(o.overdue_at,statement_timestamp()) END,
 overdue_alerted_at=CASE WHEN sqlc.arg(state)::text='OVERDUE' THEN o.overdue_alerted_at END,
 reading_alerted_at=CASE WHEN sqlc.arg(silent)::boolean THEN o.reading_alerted_at END,
 state=sqlc.arg(state)::text,used_m=sqlc.narg(used_m)::bigint,remaining_m=sqlc.narg(remaining_m)::bigint,
 used_s=sqlc.narg(used_s)::bigint,remaining_s=sqlc.narg(remaining_s)::bigint,
 days_to_due=sqlc.narg(days_to_due)::int,projected_due_day=sqlc.narg(projected_due_day)::date,
 deciding_trigger=sqlc.arg(deciding_trigger)::text,reading_revision=sqlc.arg(reading_revision)::bigint,
 reading_day=sqlc.narg(reading_day)::date,evaluated_day=sqlc.arg(evaluated_day)::date,updated_at=clock_timestamp()
WHERE o.org_id=sqlc.arg(org_id)::text::uuid AND o.id=sqlc.arg(occurrence_id)::text::uuid AND o.state IN ('UPCOMING','DUE','OVERDUE');

-- name: PlansWithService :many
SELECT p.id::text AS id,p.asset_id::text AS asset_id,p.name,p.rebase_rule,p.blocking,p.state,p.revision,
 (p.distance_interval_m IS NOT NULL)::boolean AS by_distance,(p.hour_interval_s IS NOT NULL)::boolean AS by_hours,
 COALESCE(o.id::text,'')::text AS occurrence_id,COALESCE(o.revision,0)::bigint AS occurrence_revision,COALESCE(o.state,'')::text AS occurrence_state,
 o.due_odometer_m,o.due_hour_s,o.due_day,o.used_m,o.remaining_m,o.used_s,o.remaining_s,o.days_to_due,o.projected_due_day,
 COALESCE(o.deciding_trigger,'')::text AS deciding_trigger,COALESCE(o.reading_revision,0)::bigint AS reading_revision,
 o.evaluated_day,o.reading_day,
 COALESCE((SELECT s.missing_reading_days FROM org_finding_settings s WHERE s.org_id=p.org_id),0)::int AS silent_days
FROM org_maintenance_plans p
LEFT JOIN LATERAL (
 SELECT * FROM org_maintenance_occurrences x WHERE x.org_id=p.org_id AND x.plan_id=p.id ORDER BY x.sequence DESC LIMIT 1
) o ON true
WHERE p.org_id=sqlc.arg(org_id)::text::uuid AND (sqlc.arg(asset_id)::text='' OR p.asset_id=NULLIF(sqlc.arg(asset_id)::text,'')::uuid)
ORDER BY p.created_at,p.id;

-- name: MissingReadingDays :one
-- Zero while the company never chose its limit (BR-MAINT-009).
SELECT COALESCE((SELECT s.missing_reading_days FROM org_finding_settings s WHERE s.org_id=sqlc.arg(org_id)::text::uuid),0)::int AS silent_days;

-- name: HasServiceAlert :one
SELECT EXISTS(SELECT 1 FROM org_maintenance_occurrences o
 JOIN org_maintenance_plans p ON p.org_id=o.org_id AND p.id=o.plan_id AND p.state='ACTIVE'
 JOIN org_assets a ON a.org_id=o.org_id AND a.id=o.asset_id
 WHERE o.org_id=sqlc.arg(org_id)::text::uuid AND o.evaluated_day IS NOT NULL
  AND (o.state='OVERDUE' AND o.overdue_alerted_at IS NULL AND a.state NOT IN ('DISPOSED','ARCHIVED')
   OR o.state IN ('UPCOMING','DUE','OVERDUE') AND o.reading_alerted_at IS NULL AND o.evaluated_day-o.reading_day>=sqlc.arg(silent_days)::int
    AND (p.distance_interval_m IS NOT NULL OR p.hour_interval_s IS NOT NULL) AND a.state='ACTIVE'));

-- name: MarkOverdueServices :one
-- The overdue services that nobody was told about yet.
WITH marked AS (
 UPDATE org_maintenance_occurrences o SET overdue_alerted_at=statement_timestamp()
 FROM org_maintenance_plans p,org_assets a
 WHERE o.org_id=sqlc.arg(org_id)::text::uuid AND o.state='OVERDUE' AND o.overdue_alerted_at IS NULL AND o.evaluated_day IS NOT NULL
  AND p.org_id=o.org_id AND p.id=o.plan_id AND p.state='ACTIVE'
  AND a.org_id=o.org_id AND a.id=o.asset_id AND a.state NOT IN ('DISPOSED','ARCHIVED')
 RETURNING 1)
SELECT count(*)::int AS marked FROM marked;

-- name: MarkSilentServices :one
-- The services that count by use on an asset without a reading since the limit.
WITH marked AS (
 UPDATE org_maintenance_occurrences o SET reading_alerted_at=statement_timestamp()
 FROM org_maintenance_plans p,org_assets a
 WHERE o.org_id=sqlc.arg(org_id)::text::uuid AND o.state IN ('UPCOMING','DUE','OVERDUE') AND o.reading_alerted_at IS NULL
  AND o.evaluated_day-o.reading_day>=sqlc.arg(silent_days)::int
  AND p.org_id=o.org_id AND p.id=o.plan_id AND p.state='ACTIVE' AND (p.distance_interval_m IS NOT NULL OR p.hour_interval_s IS NOT NULL)
  AND a.org_id=o.org_id AND a.id=o.asset_id AND a.state='ACTIVE'
 RETURNING 1)
SELECT count(*)::int AS marked FROM marked;
