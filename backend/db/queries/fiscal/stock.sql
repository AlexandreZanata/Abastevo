-- name: FiscalStockWindow :many
-- The unique organization, establishment, SKU, sequence index bounds the input before
-- the correction join. The extra older row proves the opening balance.
WITH movements AS MATERIALIZED (
 SELECT r.* FROM org_fiscal_entries r
 WHERE r.org_id=sqlc.arg(org_id)::text::uuid AND r.establishment_id=sqlc.arg(establishment_id)::text::uuid AND r.sku=sqlc.arg(sku)
 AND r.sequence_no BETWEEN sqlc.arg(oldest)::bigint AND sqlc.arg(newest)::bigint
 ORDER BY r.sequence_no DESC LIMIT 51
)
SELECT e.sequence_no,e.operation_id::text AS operation_id,e.unit,e.kind,
 COALESCE((SELECT c.unit FROM org_fiscal_entries c WHERE c.org_id=e.org_id AND c.establishment_id=e.establishment_id AND c.sku=e.sku AND c.sequence_no=sqlc.arg(revision)::bigint),'')::text AS card_unit,
 COALESCE(e.original_id::text,'')::text AS original_id,
 e.quantity_before,e.value_before,e.quantity_after,e.value_after,
 e.revenue,e.cost,e.expense,e.adjustment,e.recorded_at,
 to_char(e.reporting_day,'YYYY-MM-DD')::text AS reporting_day,
 COALESCE(e.corrects_id::text,'')::text AS corrects_id,
 COALESCE(e.acquired_quantity,0)::bigint AS acquired_quantity,COALESCE(e.acquired_value,0)::bigint AS acquired_value,
 COALESCE(o.kind,'')::text AS source_kind,
 COALESCE(o.quantity_before,0)::bigint AS source_quantity_before,
 COALESCE(o.value_before,0)::bigint AS source_value_before,
 COALESCE(o.quantity_after,0)::bigint AS source_quantity_after,
 COALESCE(o.value_after,0)::bigint AS source_value_after,
 COALESCE(o.revenue,0)::bigint AS source_revenue,
 COALESCE(o.cost,0)::bigint AS source_cost,
 COALESCE(o.expense,0)::bigint AS source_expense,
 COALESCE(o.adjustment,0)::bigint AS source_adjustment,
 COALESCE(o.acquired_quantity,0)::bigint AS source_acquired_quantity,COALESCE(o.acquired_value,0)::bigint AS source_acquired_value
FROM movements e LEFT JOIN org_fiscal_entries o
 ON o.org_id=e.org_id AND o.operation_id=e.original_id AND o.establishment_id=e.establishment_id AND o.sku=e.sku AND o.unit=e.unit
 AND o.sequence_no<e.sequence_no
ORDER BY e.sequence_no DESC;
