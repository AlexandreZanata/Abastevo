-- name: HistoryClock :one
-- What a sheet is judged by: today and the minute in the company's zone and
-- its window for similar fuelings.
SELECT timezone(o.time_zone,clock_timestamp())::date::text AS today,to_char(timezone(o.time_zone,clock_timestamp()),'HH24:MI')::text AS clock,
 COALESCE(s.duplicate_window_minutes,30)::bigint AS window_minutes
FROM organizations o LEFT JOIN org_finding_settings s ON s.org_id=o.org_id
WHERE o.org_id=sqlc.arg(org_id)::text::uuid;

-- name: HistoryVehicles :many
-- Every asset that ever used one of the keys, with its life in the company.
SELECT a.id::text AS id,a.plate_key,a.fleet_key,a.kind,a.state,a.usage_basis,
 COALESCE(timezone(o.time_zone,a.acquired_at)::date::text,'')::text AS acquired_on,
 COALESCE(timezone(o.time_zone,a.disposed_at)::date::text,'')::text AS disposed_on
FROM org_assets a JOIN organizations o ON o.org_id=a.org_id
WHERE a.org_id=sqlc.arg(org_id)::text::uuid
 AND ((a.plate_key<>'' AND a.plate_key=ANY(sqlc.arg(plates)::text[])) OR (a.fleet_key<>'' AND a.fleet_key=ANY(sqlc.arg(numbers)::text[])))
ORDER BY a.id;

-- name: HistoryTanks :many
-- What the registered tanks accept and hold, with the limit of BR-FUEL-015.
SELECT t.asset_id::text AS asset_id,p.product,
 floor(sum(t.capacity)*(100+COALESCE((SELECT s.tank_tolerance_percent FROM org_finding_settings s WHERE s.org_id=sqlc.arg(org_id)::text::uuid),5))/100)::bigint AS tank_limit
FROM org_asset_tanks t JOIN org_asset_tank_products p ON (p.org_id,p.asset_id,p.tank_position)=(t.org_id,t.asset_id,t.position)
WHERE t.org_id=sqlc.arg(org_id)::text::uuid AND t.asset_id=ANY(sqlc.arg(assets)::text[]::uuid[])
GROUP BY t.asset_id,p.product;

-- name: HistoryLockedMonths :many
SELECT to_char(p.period_month,'YYYY-MM')::text AS month FROM org_finance_periods p
WHERE p.org_id=sqlc.arg(org_id)::text::uuid AND p.state='LOCKED';

-- name: HistoryNearby :many
-- Supplies already stored that may be the same as a line: same asset and
-- product, near in time, with the same quantity or the same total. The rule
-- itself is decided once, in the domain.
WITH line AS (
 SELECT (x->>'n')::int AS n,(x->>'asset')::uuid AS asset_id,x->>'product' AS product,(x->>'quantity')::bigint AS quantity,(x->>'paid')::bigint AS paid,
  timezone(o.time_zone,((x->>'day')::date-1)::timestamp) AS from_at,timezone(o.time_zone,((x->>'day')::date+2)::timestamp) AS to_at,o.time_zone
 FROM organizations o CROSS JOIN jsonb_array_elements(sqlc.arg(lines)::jsonb) x WHERE o.org_id=sqlc.arg(org_id)::text::uuid
)
SELECT l.n::int AS line,'RECORDED'::text AS source,timezone(l.time_zone,f.occurred_at)::date::text AS day,
 to_char(timezone(l.time_zone,f.occurred_at),'HH24:MI')::text AS clock,COALESCE(h.corrected_quantity,f.quantity)::bigint AS quantity,
 COALESCE(h.corrected_paid_centavos,f.paid_centavos)::bigint AS paid
FROM line l JOIN org_fuelings f ON (f.org_id,f.asset_id,f.product)=(sqlc.arg(org_id)::text::uuid,l.asset_id,l.product) AND f.occurred_at>=l.from_at AND f.occurred_at<l.to_at
JOIN LATERAL (
 SELECT r.state,r.corrected_quantity,r.corrected_paid_centavos
 FROM org_fueling_review_entries r WHERE (r.org_id,r.fueling_id)=(f.org_id,f.id) ORDER BY r.sequence DESC LIMIT 1
) h ON true
WHERE h.state NOT IN ('REJECTED','CANCELLED','VOIDED') AND (COALESCE(h.corrected_quantity,f.quantity)=l.quantity OR COALESCE(h.corrected_paid_centavos,f.paid_centavos)=l.paid)
UNION ALL
SELECT l.n::int,'STOCK'::text,timezone(l.time_zone,s.occurred_at)::date::text,to_char(timezone(l.time_zone,s.occurred_at),'HH24:MI')::text,s.quantity_milli,s.cost_centavos
FROM line l JOIN org_internal_fuelings s ON (s.org_id,s.asset_id,s.product)=(sqlc.arg(org_id)::text::uuid,l.asset_id,l.product) AND s.occurred_at>=l.from_at AND s.occurred_at<l.to_at
WHERE s.review_state<>'REJECTED' AND (s.quantity_milli=l.quantity OR s.cost_centavos=l.paid)
UNION ALL
SELECT l.n::int,'IMPORTED'::text,i.happened_on::text,COALESCE(to_char(i.happened_at,'HH24:MI'),'')::text,i.quantity,i.paid_centavos
FROM line l JOIN org_imported_fuelings i ON (i.org_id,i.asset_id,i.product)=(sqlc.arg(org_id)::text::uuid,l.asset_id,l.product) AND i.occurred_at>=l.from_at AND i.occurred_at<l.to_at
WHERE i.quantity=l.quantity OR i.paid_centavos=l.paid
ORDER BY 1,2,3,4,5,6;

-- name: HistoryReadings :many
-- The nearest trusted readings before and after each declared one, in the
-- stretch in which they can be compared. -1 stands for none. A line without
-- time is compared only with other days. stretch is empty when no meter was in
-- service.
WITH line AS (
 SELECT (x->>'n')::int AS n,(x->>'asset')::uuid AS asset_id,x->>'kind' AS kind,
  timezone(o.time_zone,(x->>'day')::date+COALESCE(NULLIF(x->>'clock','')::time,'00:00'::time)) AS from_at,
  timezone(o.time_zone,CASE WHEN x->>'clock'='' THEN ((x->>'day')::date+1)::timestamp ELSE (x->>'day')::date+(x->>'clock')::time+interval '1 minute' END) AS to_at
 FROM organizations o CROSS JOIN jsonb_array_elements(sqlc.arg(lines)::jsonb) x WHERE o.org_id=sqlc.arg(org_id)::text::uuid
)
SELECT l.n::int AS line,COALESCE(s.segment_id::text,CASE WHEN s.ends_at IS NULL THEN '' ELSE 'BEFORE' END)::text AS stretch,
 GREATEST(COALESCE(below.value,-1),COALESCE(imported.below,-1))::bigint AS below,
 COALESCE(LEAST(above.value,imported.above),-1)::bigint AS above
FROM line l
LEFT JOIN LATERAL org_fueling_import_service(sqlc.arg(org_id)::text::uuid,l.asset_id,l.kind,l.from_at,l.to_at) s ON true
LEFT JOIN LATERAL (
 SELECT r.value FROM org_meter_readings r WHERE (r.org_id,r.meter_id)=(sqlc.arg(org_id)::text::uuid,s.meter_id) AND r.occurred_at>=s.starts_at AND r.occurred_at<l.from_at
  AND org_meter_reading_state(r.org_id,r.meter_id,r.id)='VALID'
 ORDER BY r.occurred_at DESC,r.occurred_submicro DESC LIMIT 1
) below ON true
LEFT JOIN LATERAL (
 -- Before the first meter, its opening reading is the next one.
 SELECT r.value FROM org_meters m JOIN org_meter_readings r ON (r.org_id,r.meter_id)=(m.org_id,m.id)
 WHERE (m.org_id,m.asset_id,m.kind)=(sqlc.arg(org_id)::text::uuid,l.asset_id,l.kind) AND (s.meter_id IS NULL OR m.id=s.meter_id)
  AND r.occurred_at>=l.to_at AND (CASE WHEN s.segment_id IS NULL THEN r.occurred_at=s.ends_at ELSE r.occurred_at<s.ends_at END)
  AND org_meter_reading_state(r.org_id,r.meter_id,r.id)='VALID'
 ORDER BY r.occurred_at,r.occurred_submicro LIMIT 1
) above ON true
LEFT JOIN LATERAL (
 SELECT max(i.reading) FILTER(WHERE i.occurred_at+CASE WHEN i.happened_at IS NULL THEN interval '1 day' ELSE interval '1 minute' END<=l.from_at) AS below,
  min(i.reading) FILTER(WHERE i.occurred_at>=l.to_at) AS above
 FROM org_imported_fuelings i WHERE (i.org_id,i.asset_id,i.meter_kind)=(sqlc.arg(org_id)::text::uuid,l.asset_id,l.kind) AND NOT i.reading_in_doubt
  AND i.occurred_at>=s.starts_at AND i.occurred_at<s.ends_at
) imported ON true
ORDER BY l.n;

-- name: InsertFuelingImport :exec
INSERT INTO org_fueling_imports(org_id,id,source,content_digest,entry_zone,actor_membership_id)
VALUES(sqlc.arg(org_id)::text::uuid,sqlc.arg(id)::text::uuid,sqlc.arg(source)::text,sqlc.arg(content_digest)::text,'',sqlc.arg(member)::text::uuid);

-- name: InsertFuelingImportLines :execrows
INSERT INTO org_fueling_import_lines(org_id,import_id,line_number,asset_id,happened_on,happened_at,occurred_at,product,quantity,paid_centavos,fill,meter_kind,reading,reading_in_doubt,supplier_name,note)
SELECT sqlc.arg(org_id)::text::uuid,sqlc.arg(import_id)::text::uuid,(x->>'line')::int,(x->>'asset')::uuid,(x->>'day')::date,NULLIF(x->>'clock','')::time,'-infinity'::timestamptz,
 x->>'product',(x->>'quantity')::bigint,(x->>'paid')::bigint,x->>'fill',NULLIF(x->>'kind',''),(x->>'reading')::bigint,(x->>'doubt')::boolean,x->>'supplier',x->>'note'
FROM jsonb_array_elements(sqlc.arg(lines)::jsonb) x;

-- name: InsertFuelingImportReversal :exec
INSERT INTO org_fueling_import_reversals(org_id,import_id,operation_id,reason,actor_membership_id)
VALUES(sqlc.arg(org_id)::text::uuid,sqlc.arg(import_id)::text::uuid,sqlc.arg(operation_id)::text::uuid,sqlc.arg(reason)::text,sqlc.arg(member)::text::uuid);

-- name: FuelingImports :many
-- Newest first, or one batch. The people are shown by their current names.
SELECT b.id::text AS import_id,b.source,b.content_digest,b.recorded_at::timestamptz AS imported_at,COALESCE(p.display_name,'')::text AS imported_by,
 t.lines::bigint AS lines,t.vehicles::bigint AS vehicles,t.doubts::bigint AS doubts,t.first_day::text AS first_day,t.last_day::text AS last_day,
 t.quantity::text AS quantity,t.paid::text AS paid,
 COALESCE(r.reason,'')::text AS undone_reason,r.recorded_at::timestamptz AS undone_at,COALESCE(u.display_name,'')::text AS undone_by
FROM org_fueling_imports b
CROSS JOIN LATERAL (
 SELECT count(*) AS lines,count(DISTINCT l.asset_id) AS vehicles,count(*) FILTER(WHERE l.reading_in_doubt) AS doubts,min(l.happened_on) AS first_day,max(l.happened_on) AS last_day,
  sum(l.quantity) AS quantity,sum(l.paid_centavos) AS paid
 FROM org_fueling_import_lines l WHERE (l.org_id,l.import_id)=(b.org_id,b.id)
) t
JOIN org_memberships m ON (m.org_id,m.id)=(b.org_id,b.actor_membership_id)
LEFT JOIN org_employee_profiles p ON (p.org_id,p.employee_id)=(b.org_id,m.employee_id)
LEFT JOIN org_fueling_import_reversals r ON (r.org_id,r.import_id)=(b.org_id,b.id)
LEFT JOIN org_memberships w ON (w.org_id,w.id)=(r.org_id,r.actor_membership_id)
LEFT JOIN org_employee_profiles u ON (u.org_id,u.employee_id)=(w.org_id,w.employee_id)
WHERE b.org_id=sqlc.arg(org_id)::text::uuid AND (sqlc.arg(import_id)::text='' OR b.id=NULLIF(sqlc.arg(import_id)::text,'')::uuid)
 AND (sqlc.arg(after_id)::text='' OR (b.recorded_at,b.id)<(SELECT c.recorded_at,c.id FROM org_fueling_imports c
  WHERE (c.org_id,c.id)=(sqlc.arg(org_id)::text::uuid,NULLIF(sqlc.arg(after_id)::text,'')::uuid)))
ORDER BY b.recorded_at DESC,b.id DESC LIMIT sqlc.arg(row_limit)::int;

-- name: FuelingImportLines :many
SELECT l.line_number,l.asset_id::text AS asset_id,a.name AS vehicle,COALESCE(NULLIF(a.plate,''),a.fleet_number)::text AS identifier,
 l.happened_on::text AS day,COALESCE(to_char(l.happened_at,'HH24:MI'),'')::text AS clock,l.product,l.quantity,l.paid_centavos,l.fill,
 COALESCE(l.meter_kind,'')::text AS meter_kind,COALESCE(l.reading,0)::bigint AS reading,l.reading_in_doubt,l.supplier_name,l.note
FROM org_fueling_import_lines l JOIN org_assets a ON (a.org_id,a.id)=(l.org_id,l.asset_id)
WHERE (l.org_id,l.import_id)=(sqlc.arg(org_id)::text::uuid,sqlc.arg(import_id)::text::uuid) AND l.line_number>sqlc.arg(after_line)::int
ORDER BY l.line_number LIMIT sqlc.arg(row_limit)::int;
