-- name: ReportTrips :many
-- A pending amendment leaves the last approved revision in effect (BR-AMD-002).
-- The document prints 200 records; the last one tells that older ones exist.
SELECT t.id::text AS id, t.asset_id::text AS asset_id, t.reporting_day::text AS reporting_day, t.occurred_at FROM org_trips t
WHERE t.org_id=sqlc.arg(org_id)::text::uuid AND t.state='COMPLETED' AND EXISTS(SELECT 1 FROM org_trip_review_entries e
  WHERE (e.org_id,e.trip_id)=(t.org_id,t.id) AND e.kind='APPROVE' AND e.recorded_at<=sqlc.arg(cutoff)::timestamptz)
ORDER BY t.occurred_at DESC, t.id LIMIT 201;

-- name: ReportFuelings :many
SELECT id::text, asset_id::text, product, unit, quantity, paid_centavos, occurred_at, source_kind
FROM (
  SELECT f.id,f.asset_id,f.product,f.unit,COALESCE(h.corrected_quantity,f.quantity) AS quantity,
         COALESCE(h.corrected_paid_centavos,f.paid_centavos) AS paid_centavos,f.occurred_at,'EXTERNAL' AS source_kind
  FROM org_fuelings f JOIN LATERAL (
    SELECT r.state,r.corrected_quantity,r.corrected_paid_centavos FROM org_fueling_review_entries r
    WHERE (r.org_id,r.fueling_id)=(f.org_id,f.id) AND r.recorded_at<=sqlc.arg(cutoff)::timestamptz ORDER BY r.sequence DESC LIMIT 1
  ) h ON true WHERE f.org_id=sqlc.arg(org_id)::text::uuid AND f.occurred_at<=sqlc.arg(cutoff)::timestamptz AND h.state='APPROVED'
  UNION ALL
  SELECT id, asset_id, product, unit, quantity_milli AS quantity, cost_centavos AS paid_centavos, occurred_at, 'INTERNAL_TANK' AS source_kind FROM org_internal_fuelings WHERE org_id=sqlc.arg(org_id)::text::uuid AND occurred_at<=sqlc.arg(cutoff)::timestamptz AND review_state='APPROVED'
) s ORDER BY occurred_at DESC, id LIMIT 201;

-- name: ReportCounts :one
SELECT (SELECT count(*) FROM org_work_orders WHERE org_id=sqlc.arg(org_id)::text::uuid) AS orders,
       (SELECT count(*) FROM org_findings WHERE org_id=sqlc.arg(org_id)::text::uuid AND state IN ('OPEN','IN_REVIEW')) AS findings;
