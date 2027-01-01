-- name: FigureBasis :one
-- BR-KPI-007: when a figure was computed and the zone of its days: the one of
-- the unit asked for, or of the company.
SELECT COALESCE((SELECT u.time_zone FROM org_units u WHERE (u.org_id,u.id)=(o.org_id,NULLIF(sqlc.arg(unit_id)::text,'')::uuid)),o.time_zone)::text AS time_zone,
 statement_timestamp()::timestamptz AS computed_at
FROM organizations o WHERE o.org_id=sqlc.arg(org_id)::text::uuid;

-- name: PendingRecords :many
-- IND-013: what waits for a reviewer and what waits for its author, by kind. A
-- wait starts at the submission, or at the return, that the record still has.
WITH entries AS (
 SELECT 'TRIP'::text AS kind,h.trip_id AS id,h.sequence,h.state,h.recorded_at FROM org_trip_review_entries h
  WHERE sqlc.arg(trips)::boolean AND h.org_id=sqlc.arg(org_id)::text::uuid
 UNION ALL SELECT 'FUELING',h.fueling_id,h.sequence,h.state,h.recorded_at FROM org_fueling_review_entries h
  WHERE sqlc.arg(fuelings)::boolean AND h.org_id=sqlc.arg(org_id)::text::uuid
 UNION ALL SELECT 'EXPENSE',e.id,1,e.review_state,e.received_at FROM org_expenses e
  WHERE sqlc.arg(expenses)::boolean AND e.org_id=sqlc.arg(org_id)::text::uuid AND e.origin_kind='DIRECT'
 UNION ALL SELECT 'EXPENSE',h.expense_id,h.sequence,h.state,h.recorded_at FROM org_expense_review_entries h
  WHERE sqlc.arg(expenses)::boolean AND h.org_id=sqlc.arg(org_id)::text::uuid
 UNION ALL SELECT 'WORK_ORDER',w.id,1,'SUBMITTED',w.created_at FROM org_work_orders w
  WHERE sqlc.arg(work_orders)::boolean AND w.org_id=sqlc.arg(org_id)::text::uuid AND w.state IN('REQUESTED','QUOTED')
), records AS (
 SELECT kind,id,(array_agg(state ORDER BY sequence DESC))[1] AS state,max(recorded_at) AS changed_at,max(recorded_at) FILTER(WHERE state='SUBMITTED') AS submitted_at
 FROM entries GROUP BY kind,id
), waiting AS (
 SELECT kind,state='RETURNED' AS returned,CASE WHEN state='IN_REVIEW' THEN COALESCE(submitted_at,changed_at) ELSE changed_at END AS since
 FROM records WHERE state IN('SUBMITTED','IN_REVIEW','RETURNED')
)
SELECT kind,returned::boolean AS returned,count(*)::bigint AS records,
 GREATEST(floor(extract(epoch FROM statement_timestamp()-min(since))),0)::bigint AS oldest_seconds
FROM waiting GROUP BY kind,returned ORDER BY kind,returned;

-- name: UnreconciledDocuments :many
-- IND-014: stored documents whose amount is not fully attributed, by state.
SELECT COALESCE(b.reconciliation_state,d.reconciliation_state)::text AS reconciliation_state,
 count(*)::bigint AS documents, count(*) FILTER(WHERE b.total_centavos IS NULL)::bigint AS missing_totals,
 COALESCE(sum(b.total_centavos),0)::text AS total_centavos,
 GREATEST(floor(extract(epoch FROM statement_timestamp()-min(d.created_at))),0)::bigint AS oldest_seconds
FROM org_documents d
LEFT JOIN LATERAL (SELECT x.reconciliation_state,x.total_centavos FROM org_document_balances x
 WHERE x.org_id=d.org_id AND x.document_id=d.id ORDER BY x.revision DESC LIMIT 1) b ON true
WHERE d.org_id=sqlc.arg(org_id)::text::uuid AND d.storage_state='STORED'
 AND COALESCE(b.reconciliation_state,d.reconciliation_state) IN('UNALLOCATED','PARTIALLY_ALLOCATED','OVER_ALLOCATED')
GROUP BY 1 ORDER BY 1;

-- name: HeldOperations :many
-- IND-015: the items of the sync review queue without a decision, by reason.
SELECT i.code,count(*)::bigint AS items,GREATEST(floor(extract(epoch FROM statement_timestamp()-min(a.received_at))),0)::bigint AS oldest_seconds
FROM org_sync_review_items i
JOIN org_sync_acknowledgements a ON (a.org_id,a.operation_id,a.review_item_id,a.review_proof_version)=(i.org_id,i.operation_id,i.id,i.proof_version)
WHERE i.org_id=sqlc.arg(org_id)::text::uuid AND i.operation_schema=1 AND i.operation_type=ANY(sqlc.arg(visible_types)::text[])
 AND NOT EXISTS(SELECT 1 FROM org_sync_review_resolutions z WHERE (z.org_id,z.review_item_id)=(i.org_id,i.id))
GROUP BY i.code ORDER BY i.code;

-- name: OpenFindings :many
-- IND-019: what waits for a decision, by type and severity. A type that the
-- company switched off is left out.
SELECT f.finding_type,f.severity,count(*)::bigint AS findings,GREATEST(floor(extract(epoch FROM statement_timestamp()-min(f.created_at))),0)::bigint AS oldest_seconds
FROM org_findings f LEFT JOIN org_finding_settings c ON c.org_id=f.org_id
WHERE f.org_id=sqlc.arg(org_id)::text::uuid AND f.state IN('OPEN','IN_REVIEW')
 AND (c.org_id IS NULL OR c.enabled_types_json ? f.finding_type)
GROUP BY f.finding_type,f.severity ORDER BY f.finding_type,array_position(ARRAY['HIGH','MEDIUM','LOW'],f.severity);

-- name: MeasuredAssets :many
-- IND-009, IND-010: what an operating cost per kilometre or per hour of the
-- scope should cover: the vehicles and machines in service now, and any asset
-- with a cost in the period or with readings that gave no usage.
SELECT a.id::text AS id,a.name,COALESCE(NULLIF(a.plate,''),a.fleet_number)::text AS identifier,
 (a.usage_basis='DISTANCE' OR EXISTS(SELECT 1 FROM org_meters m WHERE (m.org_id,m.asset_id,m.kind)=(a.org_id,a.id,'ODOMETER')))::boolean AS by_distance,
 (a.usage_basis='HOURS' OR EXISTS(SELECT 1 FROM org_meters m WHERE (m.org_id,m.asset_id,m.kind)=(a.org_id,a.id,'HOUR_METER')))::boolean AS by_hours
FROM org_assets a JOIN organizations o ON o.org_id=a.org_id
LEFT JOIN org_units u ON (u.org_id,u.id)=(a.org_id,NULLIF(sqlc.arg(unit_id)::text,'')::uuid)
WHERE a.org_id=sqlc.arg(org_id)::text::uuid AND (sqlc.arg(asset_id)::text='' OR a.id=NULLIF(sqlc.arg(asset_id)::text,'')::uuid)
 AND (sqlc.arg(unit_id)::text='' OR EXISTS(SELECT 1 FROM org_asset_unit_periods p WHERE (p.org_id,p.asset_id,p.unit_id)=(a.org_id,a.id,u.id)
  AND (sqlc.arg(last_day)::text='' OR (p.valid_from AT TIME ZONE COALESCE(u.time_zone,o.time_zone))::date<=NULLIF(sqlc.arg(last_day)::text,'')::date)
  AND (sqlc.arg(first_day)::text='' OR p.valid_to IS NULL OR (p.valid_to AT TIME ZONE COALESCE(u.time_zone,o.time_zone))::date>=NULLIF(sqlc.arg(first_day)::text,'')::date)))
 AND (a.state='ACTIVE' AND a.kind IN('VEHICLE','MACHINE') OR a.id=ANY(sqlc.arg(missed)::text[]::uuid[])
  OR EXISTS(SELECT 1 FROM org_expenses e WHERE (e.org_id,e.asset_id)=(a.org_id,a.id)
   AND (sqlc.arg(first_day)::text='' OR e.reporting_day>=NULLIF(sqlc.arg(first_day)::text,'')::date) AND (sqlc.arg(last_day)::text='' OR e.reporting_day<=NULLIF(sqlc.arg(last_day)::text,'')::date))
  OR EXISTS(SELECT 1 FROM org_operating_cost_entries x WHERE (x.org_id,x.asset_id)=(a.org_id,a.id) AND x.operating_cost
   AND (sqlc.arg(first_day)::text='' OR x.reporting_day>=NULLIF(sqlc.arg(first_day)::text,'')::date) AND (sqlc.arg(last_day)::text='' OR x.reporting_day<=NULLIF(sqlc.arg(last_day)::text,'')::date)))
ORDER BY a.name COLLATE "C",a.id;
