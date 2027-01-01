-- name: OrderClock :one
-- The moment of a step that the request dates, or now. The zone is the one of
-- the unit of the asset, where the reading was typed.
SELECT clock_timestamp()::timestamptz AS now,
 COALESCE((SELECT u.time_zone FROM org_asset_unit_periods p JOIN org_units u ON u.org_id=p.org_id AND u.id=p.unit_id
  WHERE p.org_id=o.org_id AND p.asset_id=sqlc.arg(asset_id)::text::uuid AND p.valid_to IS NULL LIMIT 1),o.time_zone,'America/Sao_Paulo')::text AS zone
FROM organizations o WHERE o.org_id=sqlc.arg(org_id)::text::uuid;

-- name: OrderMeters :many
-- The meters of the asset that were counting at the instant of the step.
SELECT m.id::text AS id,m.kind,s.id::text AS segment_id
FROM org_meters m JOIN org_meter_segments s ON s.org_id=m.org_id AND s.meter_id=m.id AND s.closed_at IS NULL
JOIN org_assets a ON a.org_id=m.org_id AND a.id=m.asset_id
WHERE m.org_id=sqlc.arg(org_id)::text::uuid AND m.asset_id=sqlc.arg(asset_id)::text::uuid AND m.removed_at IS NULL
 AND m.installed_at<=sqlc.arg(at)::timestamptz AND s.opened_at<=sqlc.arg(at)::timestamptz
 AND (a.disposed_at IS NULL OR sqlc.arg(at)::timestamptz<a.disposed_at)
ORDER BY m.kind;

-- name: KeepPastHold :exec
-- A new hold starts on an order whose last one ended.
INSERT INTO org_work_order_past_holds(org_id,work_order_id,position,asset_id,started_at,ended_at,reading_missing)
SELECT w.org_id,w.id,1+(SELECT count(*) FROM org_work_order_past_holds h WHERE h.org_id=w.org_id AND h.work_order_id=w.id)::integer,
 w.asset_id,w.hold_started_at,w.hold_ended_at,w.hold_reading_missing
FROM org_work_orders w
WHERE w.org_id=sqlc.arg(org_id)::text::uuid AND w.id=sqlc.arg(work_order_id)::text::uuid
 AND NOT w.hold_open AND w.hold_started_at IS NOT NULL AND w.hold_ended_at>=w.hold_started_at;

-- name: StartHold :exec
-- One step of the order, so the revision moves once with it.
UPDATE org_work_orders SET state=sqlc.arg(state)::text,started_at=CASE WHEN sqlc.arg(state)::text='IN_EXECUTION' THEN COALESCE(started_at,sqlc.arg(at)::timestamptz) ELSE started_at END,
 hold_open=true,hold_started_at=CASE WHEN hold_open THEN hold_started_at ELSE sqlc.arg(at)::timestamptz END,
 hold_ended_at=NULL,hold_reading_missing=NULL,revision=revision+1
WHERE org_id=sqlc.arg(org_id)::text::uuid AND id=sqlc.arg(work_order_id)::text::uuid;
