-- name: WorkOrderHistory :many
-- A later single-supplier quote supersedes the active comparison too. A hold of
-- the vehicle carries the selector to its revision and is not a quote.
SELECT COALESCE((SELECT (c.result_json->'comparison')::text FROM org_f6_commands c
 WHERE (c.org_id,c.entity_id)=(w.org_id,w.id) AND c.scope_kind='maint.wo.save'
 AND c.result_json ? 'selector_membership_id' AND NOT c.result_json ? 'hold_open' AND NOT sqlc.arg(mine_only)::boolean
 ORDER BY (c.result_json->>'revision')::bigint DESC NULLS LAST,c.created_at DESC,c.operation_id DESC LIMIT 1),'')::text AS comparison,
 w.id::text AS id,w.number,w.asset_id::text AS asset_id,w.kind,w.origin_kind,
 COALESCE(w.origin_id::text,'')::text AS origin_id,w.description,w.state,
 w.requester_membership_id::text AS requester_id,COALESCE(w.reviewer_membership_id::text,'')::text AS reviewer_id,
 w.selected_quote_cents,w.quote_valid_until,w.approved_cents,w.tolerance_percent,
 w.parts_cents,w.service_cents,w.discount_cents,w.paid_cents,w.arithmetic_mismatch,
 COALESCE(w.expense_id::text,'')::text AS expense_id,w.hold_open,w.after_the_fact,
 w.revision,w.lines_json,w.reason,w.invoice_required,COALESCE(w.invoice_document_id::text,'')::text AS invoice_document_id,
 COALESCE(w.supplier_id::text,'')::text AS supplier_id,w.created_at,
 (w.origin_kind='PREVENTIVE_OCCURRENCE' AND w.state NOT IN ('CLOSED','REJECTED','CANCELLED') AND EXISTS (SELECT 1 FROM org_maintenance_occurrences c
  WHERE (c.org_id,c.id)=(w.org_id,w.origin_id) AND c.recalculated_at>w.created_at))::boolean AS occurrence_recalculated,
 -- BR-MAINT-021: the selected quote is the one of the last decision; the others are history.
 CASE WHEN sqlc.arg(mine_only)::boolean THEN '' ELSE COALESCE((SELECT jsonb_agg(jsonb_strip_nulls(jsonb_build_object(
   'revision',h.order_revision,'selected',h.selected AND h.order_revision=h.last_revision,'supplier_id',h.supplier_id,'total_cents',h.total_cents,
   'valid_until',h.valid_until,'offer',h.offer,'recorded_at',CASE WHEN h.recorded_by IS NOT NULL THEN h.recorded_at END)) ORDER BY h.order_revision DESC,h.position)
  FROM (SELECT x.*,max(x.order_revision) OVER () AS last_revision FROM org_work_order_quotes x WHERE x.org_id=w.org_id AND x.work_order_id=w.id
   ORDER BY x.order_revision DESC,x.position LIMIT 60) h)::text,'') END::text AS quotes
FROM org_work_orders w JOIN organizations o USING (org_id)
WHERE w.org_id= sqlc.arg(org_id)::text::uuid
 AND (NOT sqlc.arg(mine_only)::boolean OR w.requester_membership_id= sqlc.arg(member_id)::text::uuid)
 AND (NOT sqlc.arg(for_review)::boolean OR w.state IN ('REQUESTED','QUOTED'))
 AND (sqlc.arg(work_order_id)::text='' OR w.id=NULLIF(sqlc.arg(work_order_id)::text,'')::uuid)
 AND (sqlc.arg(asset_id)::text='' OR w.asset_id=NULLIF(sqlc.arg(asset_id)::text,'')::uuid)
 AND (sqlc.arg(supplier_id)::text='' OR w.supplier_id=NULLIF(sqlc.arg(supplier_id)::text,'')::uuid)
 AND (sqlc.arg(state_filter)::text='' OR w.state= sqlc.arg(state_filter)::text)
 AND (sqlc.arg(period_start)::text='' OR w.created_at>=NULLIF(sqlc.arg(period_start)::text,'')::date::timestamp AT TIME ZONE o.time_zone)
 AND (sqlc.arg(period_end)::text='' OR w.created_at<(NULLIF(sqlc.arg(period_end)::text,'')::date+1)::timestamp AT TIME ZONE o.time_zone)
 AND (sqlc.arg(before_id)::text='' OR (w.created_at,w.id)<(sqlc.arg(before_at)::timestamptz,NULLIF(sqlc.arg(before_id)::text,'')::uuid))
ORDER BY w.created_at DESC,w.id DESC LIMIT sqlc.arg(row_limit)::int;

-- name: CheckWorkshopOffers :one
SELECT (clock_timestamp() AT TIME ZONE o.time_zone)::date::text AS today,
 (SELECT count(*) FROM org_suppliers s WHERE s.org_id=o.org_id AND s.archived_at IS NULL
    AND s.id=ANY(sqlc.arg(suppliers)::text[]::uuid[]))::integer AS bidders
FROM organizations o WHERE o.org_id=sqlc.arg(org_id)::text::uuid;

-- name: LockServiceOccurrence :one
-- Each recurrence carries the actual or scheduled meter target after rebasing.
-- Preserve the published due date, including previous month-end adjustments.
SELECT p.asset_id::text AS asset_id,p.distance_interval_m,p.distance_lead_m,p.hour_interval_s,p.hour_lead_s,
 p.time_interval_days,p.time_interval_months,p.time_lead_days,
 p.baseline_day,
 COALESCE(o.due_odometer_m-p.distance_interval_m,p.baseline_odometer_m) AS baseline_odometer_m,
 COALESCE(o.due_hour_s-p.hour_interval_s,p.baseline_hour_s) AS baseline_hour_s,p.rebase_rule,
 o.id::text AS occurrence_id,o.sequence,o.state,o.due_odometer_m,o.due_hour_s,o.revision,o.due_day
FROM org_maintenance_plans p
JOIN org_maintenance_occurrences o ON o.org_id=p.org_id AND o.plan_id=p.id
WHERE p.org_id=sqlc.arg(org_id)::text::uuid AND p.id=sqlc.arg(plan_id)::text::uuid AND p.state='ACTIVE'
 AND o.state IN ('UPCOMING','DUE','OVERDUE')
FOR UPDATE OF o;

-- name: PlanOfAssetService :one
SELECT plan_id::text FROM org_maintenance_occurrences
WHERE org_id=sqlc.arg(org_id)::text::uuid AND id=NULLIF(sqlc.arg(occurrence_id)::text,'')::uuid AND asset_id=sqlc.arg(asset_id)::text::uuid;

-- name: LatestServiceReadings :many
-- The value of each kind of meter at an instant, in metres or seconds: the last
-- valid reading up to it, also of a meter that was replaced since, or the last
-- one of all when nobody had read the asset by then.
SELECT DISTINCT ON (m.kind) m.kind,r.value FROM org_meters m CROSS JOIN LATERAL (
 (SELECT true AS by_then,x.value,x.occurred_at,x.occurred_submicro FROM org_meter_readings x WHERE x.org_id=m.org_id AND x.meter_id=m.id AND x.occurred_at<=sqlc.arg(at)::timestamptz
   AND org_meter_reading_state(x.org_id,x.meter_id,x.id)='VALID'
  ORDER BY x.occurred_at DESC,x.occurred_submicro DESC,x.received_at DESC,x.id DESC LIMIT 1)
 UNION ALL
 (SELECT false,x.value,x.occurred_at,x.occurred_submicro FROM org_meter_readings x WHERE x.org_id=m.org_id AND x.meter_id=m.id
   AND org_meter_reading_state(x.org_id,x.meter_id,x.id)='VALID'
  ORDER BY x.occurred_at DESC,x.occurred_submicro DESC,x.received_at DESC,x.id DESC LIMIT 1)) r
WHERE m.org_id=sqlc.arg(org_id)::text::uuid AND m.asset_id=sqlc.arg(asset_id)::text::uuid
ORDER BY m.kind,r.by_then DESC,r.occurred_at DESC,r.occurred_submicro DESC,m.installed_at DESC,m.id;
