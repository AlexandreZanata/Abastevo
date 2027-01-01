-- name: ReviewedCosts :many
-- One row per signed cost origin, using only decisions available at the
-- requested cutoff. A receipt never doubles as a second operating cost.
WITH params AS (
 SELECT sqlc.arg(org_id)::text::uuid AS org_id,COALESCE(sqlc.narg(cutoff)::timestamptz,statement_timestamp()) AS cutoff,
 NULLIF(sqlc.arg(first_day)::text,'')::date AS first_day,NULLIF(sqlc.arg(last_day)::text,'')::date AS last_day
)
SELECT e.id::text AS id,e.origin_kind,COALESCE(d.category,e.category)::text AS category,
 COALESCE(e.asset_id::text,'')::text AS asset_id,e.reporting_day::text AS reporting_day,e.occurred_at,
 COALESCE(d.paid_centavos,f.corrected_paid_centavos,e.paid_centavos)::bigint AS paid_centavos,
 COALESCE(d.company_centavos,f.corrected_paid_centavos,e.company_centavos)::bigint AS company_centavos,
 COALESCE(d.state,f.state,e.review_state)::text AS review_state,COALESCE(e.unit_id::text,'')::text AS unit_id,e.occurred_submicro
FROM params p JOIN org_expenses e ON e.org_id=p.org_id
LEFT JOIN LATERAL (
 SELECT h.category,h.paid_centavos,h.company_centavos,h.state FROM org_expense_review_entries h
 WHERE e.origin_kind='DIRECT' AND (h.org_id,h.expense_id)=(e.org_id,e.id) AND h.recorded_at<=p.cutoff
 ORDER BY h.sequence DESC LIMIT 1
) d ON true
LEFT JOIN LATERAL (
 SELECT h.state,h.corrected_paid_centavos FROM org_fueling_review_entries h
 WHERE e.origin_kind='FUELING' AND (h.org_id,h.fueling_id)=(e.org_id,e.fueling_id) AND h.recorded_at<=p.cutoff
 ORDER BY h.sequence DESC LIMIT 1
) f ON true
WHERE e.received_at<=p.cutoff AND e.occurred_at<=p.cutoff
 AND (p.first_day IS NULL OR e.reporting_day>=p.first_day) AND (p.last_day IS NULL OR e.reporting_day<=p.last_day)
UNION ALL
SELECT x.id::text,x.origin_kind,x.category,COALESCE(x.asset_id::text,'')::text,x.reporting_day::text,x.occurred_at,
 x.paid_centavos,x.company_centavos,x.review_state,COALESCE(x.unit_id::text,'')::text,0::smallint
FROM params p JOIN org_operating_cost_entries x ON x.org_id=p.org_id
WHERE x.operating_cost AND x.created_at<=p.cutoff AND x.occurred_at<=p.cutoff
 AND (p.first_day IS NULL OR x.reporting_day>=p.first_day) AND (p.last_day IS NULL OR x.reporting_day<=p.last_day);

-- name: FuelMeasurements :many
-- Do not filter out pending, invalid or unmeasured fuelings before checking
-- intervals. The entire span must be proven. Internal stock has no linked
-- fleet reading and therefore breaks a span but still contributes volume. An
-- additive never belongs to a span, so only the volume asks for it.
SELECT f.asset_id::text AS asset_id,f.id::text AS id,f.product,f.unit,COALESCE(h.corrected_quantity,f.quantity)::bigint AS quantity,
 COALESCE(h.corrected_paid_centavos,f.paid_centavos)::bigint AS paid_centavos,
 COALESCE(h.corrected_fill,f.fill)::text AS fill,h.state,f.occurred_at,f.occurred_submicro,
 COALESCE(r.value,0)::bigint AS reading,
 COALESCE(org_meter_reading_segment(f.org_id,f.meter_id,f.reading_id)::text,'')::text AS segment_id,
 COALESCE(m.kind='HOUR_METER',false)::boolean AS hour_meter,
 COALESCE(org_meter_reading_state(f.org_id,f.meter_id,f.reading_id)='VALID',false)::boolean AS valid_reading,
 COALESCE(h.fuel_entered_tank,true)::boolean AS entered_tank,
 COALESCE((SELECT count(*)=1 AND bool_and(t.unit='L') FROM org_asset_tanks t
  WHERE (t.org_id,t.asset_id)=(f.org_id,f.asset_id) AND t.role<>'ADDITIVE'),false)::boolean AS single_tank,
 NOT EXISTS(SELECT 1 FROM org_fueling_warnings w WHERE (w.org_id,w.fueling_id,w.revision)=(f.org_id,f.id,f.revision)
  AND w.code='PRODUCT_NOT_ACCEPTED') AS compatible,
 f.tank_number,e.reporting_day::text AS reporting_day,COALESCE(e.unit_id::text,'')::text AS unit_id
FROM org_fuelings f
JOIN org_expenses e ON (e.org_id,e.fueling_id)=(f.org_id,f.id)
JOIN LATERAL (
 SELECT a.state,a.fuel_entered_tank,a.corrected_quantity,a.corrected_paid_centavos,a.corrected_fill FROM org_fueling_review_entries a
 WHERE (a.org_id,a.fueling_id)=(f.org_id,f.id) ORDER BY a.sequence DESC LIMIT 1
) h ON true
LEFT JOIN org_meter_readings r ON (r.org_id,r.meter_id,r.id)=(f.org_id,f.meter_id,f.reading_id)
LEFT JOIN org_meters m ON (m.org_id,m.id)=(f.org_id,f.meter_id)
WHERE f.org_id=sqlc.arg(org_id)::text::uuid AND (sqlc.arg(asset_id)::text='' OR f.asset_id=NULLIF(sqlc.arg(asset_id)::text,'')::uuid)
 AND (COALESCE(cardinality(sqlc.arg(asset_ids)::text[]),0)=0 OR f.asset_id=ANY(sqlc.arg(asset_ids)::text[]::uuid[]))
 AND h.state<>'CANCELLED' AND (sqlc.arg(additives)::boolean OR f.product<>'ARLA_32') AND f.occurred_at<=statement_timestamp()
UNION ALL
SELECT x.asset_id::text,x.id::text,x.product,x.unit,x.quantity_milli,x.cost_centavos,x.fill,x.review_state,
 x.occurred_at,0::smallint,0::bigint,''::text,false,false,true,
 COALESCE((SELECT count(*)=1 AND bool_and(t.unit='L') FROM org_asset_tanks t
  WHERE (t.org_id,t.asset_id)=(x.org_id,x.asset_id) AND t.role<>'ADDITIVE'),false),
 true,0,x.reporting_day::text,COALESCE(x.unit_id::text,'')::text
FROM org_internal_fuelings x WHERE x.org_id=sqlc.arg(org_id)::text::uuid AND (sqlc.arg(asset_id)::text='' OR x.asset_id=NULLIF(sqlc.arg(asset_id)::text,'')::uuid)
 AND (COALESCE(cardinality(sqlc.arg(asset_ids)::text[]),0)=0 OR x.asset_id=ANY(sqlc.arg(asset_ids)::text[]::uuid[]))
 AND (sqlc.arg(additives)::boolean OR x.product<>'ARLA_32') AND x.occurred_at<=statement_timestamp()
ORDER BY asset_id,occurred_at,occurred_submicro,id;

-- name: KnownKPIDimension :one
SELECT EXISTS (
 SELECT 1 FROM org_units u WHERE sqlc.arg(dimension)::text='UNIT'
 AND (u.org_id,u.id)=(sqlc.arg(org_id)::text::uuid,sqlc.arg(dimension_id)::text::uuid)
 UNION ALL
 SELECT 1 FROM org_assets a WHERE sqlc.arg(dimension)::text='ASSET'
 AND (a.org_id,a.id)=(sqlc.arg(org_id)::text::uuid,sqlc.arg(dimension_id)::text::uuid)
)::boolean;

-- name: ConsumptionVehicles :many
-- Only vehicles with a fueling, recorded or imported, have something to show.
SELECT a.id::text AS id,a.name,COALESCE(NULLIF(a.plate,''),a.fleet_number)::text AS identifier
FROM org_assets a
WHERE a.org_id=sqlc.arg(org_id)::text::uuid AND (sqlc.arg(asset_id)::text='' OR a.id=NULLIF(sqlc.arg(asset_id)::text,'')::uuid)
 AND (sqlc.arg(after_id)::text='' OR (a.name COLLATE "C",a.id)>(SELECT c.name COLLATE "C",c.id FROM org_assets c
  WHERE (c.org_id,c.id)=(a.org_id,NULLIF(sqlc.arg(after_id)::text,'')::uuid)))
 AND (sqlc.arg(asset_id)::text<>'' OR EXISTS(SELECT 1 FROM org_fuelings f WHERE (f.org_id,f.asset_id)=(a.org_id,a.id))
  OR EXISTS(SELECT 1 FROM org_internal_fuelings x WHERE (x.org_id,x.asset_id)=(a.org_id,a.id))
  OR EXISTS(SELECT 1 FROM org_imported_fuelings i WHERE (i.org_id,i.asset_id)=(a.org_id,a.id)))
ORDER BY a.name COLLATE "C",a.id LIMIT sqlc.arg(row_limit)::int;

-- name: ConsumptionAssetTrips :many
-- BR-FUEL-037 (SCR-FUEL-08): completed non-cancelled trips overlapping the
-- requested span window for one asset, with valid same-meter usage when known.
SELECT t.id::text AS trip_id,
 t.occurred_at AS started_at,
 f.occurred_at AS finished_at,
 COALESCE(m.kind,'')::text AS meter_kind,
 COALESCE(sr.value,0)::bigint AS start_value,
 COALESCE(er.value,0)::bigint AS end_value,
 (t.meter_id IS NOT NULL AND f.meter_id=t.meter_id AND t.segment_id IS NOT NULL AND f.segment_id=t.segment_id
  AND t.reading_id IS NOT NULL AND f.reading_id IS NOT NULL
  AND sr.id IS NOT NULL AND er.id IS NOT NULL
  AND org_meter_reading_state(t.org_id,t.meter_id,t.reading_id)='VALID'
  AND org_meter_reading_state(f.org_id,f.meter_id,f.reading_id)='VALID'
  AND er.value>=sr.value)::boolean AS readings_valid
FROM org_trips t
JOIN org_trip_finishes f ON (f.org_id,f.trip_id)=(t.org_id,t.id)
LEFT JOIN org_meters m ON (m.org_id,m.id)=(t.org_id,t.meter_id)
LEFT JOIN org_meter_readings sr ON (sr.org_id,sr.meter_id,sr.id)=(t.org_id,t.meter_id,t.reading_id)
LEFT JOIN org_meter_readings er ON (er.org_id,er.meter_id,er.id)=(f.org_id,f.meter_id,f.reading_id)
WHERE t.org_id=sqlc.arg(org_id)::text::uuid
 AND t.asset_id=sqlc.arg(asset_id)::text::uuid
 AND t.state='COMPLETED'
 AND t.occurred_at<sqlc.arg(window_end)::timestamptz
 AND f.occurred_at>sqlc.arg(window_start)::timestamptz
ORDER BY t.occurred_at,t.id;

-- name: CostParts :many
-- B-BR-EMP-802: the parts by vehicle of the splits known at the cutoff. A split
-- counts only while the approval that it divided is the last review entry.
SELECT p.expense_id::text AS id,p.line,p.asset_id::text AS asset_id,p.company_centavos
FROM (
 SELECT DISTINCT ON (x.expense_id) x.org_id,x.expense_id,x.version,x.review_sequence,x.dimension FROM org_expense_splits x
 WHERE x.org_id=sqlc.arg(org_id)::text::uuid AND x.recorded_at<=COALESCE(sqlc.narg(cutoff)::timestamptz,statement_timestamp())
 ORDER BY x.expense_id,x.version DESC
) s JOIN org_expense_split_parts p ON (p.org_id,p.expense_id,p.version)=(s.org_id,s.expense_id,s.version)
WHERE s.dimension='ASSET' AND NOT EXISTS (
 SELECT 1 FROM org_expense_review_entries h WHERE (h.org_id,h.expense_id)=(s.org_id,s.expense_id)
 AND h.sequence>s.review_sequence AND h.recorded_at<=COALESCE(sqlc.narg(cutoff)::timestamptz,statement_timestamp()));

-- name: ImportedFuelMeasurements :many
-- What the company declared about the past (B-BR-EMP-839), apart from the
-- signed records above: indicators and findings must never read it. The
-- segment is the stretch in which its readings can be compared.
SELECT i.asset_id::text AS asset_id,i.import_id::text AS import_id,i.line_number,i.product,i.unit,i.quantity,i.paid_centavos,i.fill,i.occurred_at,
 i.happened_on::text AS day,(i.happened_at IS NOT NULL)::boolean AS timed,
 COALESCE(i.reading,0)::bigint AS reading,(i.reading IS NOT NULL AND NOT i.reading_in_doubt)::boolean AS valid_reading,
 CASE WHEN i.reading IS NULL THEN '' ELSE COALESCE(s.segment_id::text,'BEFORE') END::text AS segment_id,
 COALESCE(i.meter_kind='HOUR_METER',false)::boolean AS hour_meter,
 COALESCE((SELECT count(*)=1 AND bool_and(t.unit='L') FROM org_asset_tanks t
  WHERE (t.org_id,t.asset_id)=(i.org_id,i.asset_id) AND t.role<>'ADDITIVE'),false)::boolean AS single_tank
FROM org_imported_fuelings i JOIN org_fueling_imports b ON (b.org_id,b.id)=(i.org_id,i.import_id)
LEFT JOIN LATERAL org_fueling_import_service(i.org_id,i.asset_id,i.meter_kind,i.occurred_at,
 CASE WHEN i.happened_at IS NULL THEN timezone(b.entry_zone,(i.happened_on+1)::timestamp) ELSE i.occurred_at+interval '1 minute' END) s ON true
WHERE i.org_id=sqlc.arg(org_id)::text::uuid AND i.asset_id=ANY(sqlc.arg(asset_ids)::text[]::uuid[]) AND i.product<>'ARLA_32'
ORDER BY i.asset_id,i.occurred_at,i.import_id,i.line_number;

-- name: FuelTankGroups :many
-- BR-FUEL-036. The numbers, as a fueling declares them, of the tanks of each
-- vehicle that has several and whose tanks all take the same products.
SELECT t.asset_id::text AS asset_id,array_agg(t.position+1 ORDER BY t.position)::int[] AS tanks
FROM org_asset_tanks t
JOIN LATERAL (SELECT string_agg(p.product,' ' ORDER BY p.product) AS accepted FROM org_asset_tank_products p
 WHERE (p.org_id,p.asset_id,p.tank_position)=(t.org_id,t.asset_id,t.position)) a ON true
WHERE t.org_id=sqlc.arg(org_id)::text::uuid AND t.role<>'ADDITIVE'
GROUP BY t.asset_id HAVING count(*)>1 AND bool_and(t.unit='L') AND count(DISTINCT COALESCE(a.accepted,''))=1;

-- name: ImportedFuelMonths :many
-- What imported history cost in each month. It is never a recorded expense.
SELECT to_char(i.happened_on,'YYYY-MM')::text AS month,sum(i.paid_centavos)::bigint AS paid_centavos,count(*)::bigint AS fuelings
FROM org_imported_fuelings i
WHERE i.org_id=sqlc.arg(org_id)::text::uuid AND (sqlc.arg(asset_id)::text='' OR i.asset_id=NULLIF(sqlc.arg(asset_id)::text,'')::uuid)
 AND (sqlc.arg(first_day)::text='' OR i.happened_on>=NULLIF(sqlc.arg(first_day)::text,'')::date)
 AND (sqlc.arg(last_day)::text='' OR i.happened_on<=NULLIF(sqlc.arg(last_day)::text,'')::date)
GROUP BY 1 ORDER BY 1 DESC;
