-- name: FiscalOrderPreviewLines :many
-- B-BR-FIS-280. Read an ordered set of sales with the latest declaration
-- of each SKU. Keep missing declarations visible to the company panel.
SELECT l.line_no,l.sale_id::text AS sale_id,e.sku,e.unit,(e.quantity_before-e.quantity_after)::bigint AS quantity_milli,
 e.revenue,l.gross_centavos,l.discount_centavos,l.freight_centavos,
 COALESCE(p.revision,0)::bigint AS revision,COALESCE(p.description,'')::text AS description,
 COALESCE(p.ncm,'')::text AS ncm,COALESCE(p.origin,'')::text AS origin,
 COALESCE(p.gtin,'')::text AS gtin,COALESCE(p.cest,'')::text AS cest
FROM org_fiscal_order_lines l
JOIN org_fiscal_orders h ON h.org_id=l.org_id AND h.order_id=l.order_id
JOIN org_fiscal_entries e ON e.org_id=l.org_id AND e.operation_id=l.sale_id AND e.establishment_id=h.establishment_id AND e.kind='SALE'
LEFT JOIN LATERAL (
 SELECT d.revision,d.description,d.ncm,d.origin,d.gtin,d.cest FROM org_fiscal_products d
 WHERE d.org_id=e.org_id AND d.sku=e.sku ORDER BY d.revision DESC LIMIT 1
) p ON true
WHERE l.org_id=sqlc.arg(org_id)::text::uuid AND l.order_id=sqlc.arg(order_id)::text::uuid
ORDER BY l.line_no LIMIT 21;

-- name: FiscalOrderPreviewPayments :many
-- Read the original declarations. A later reconciliation never rewrites them.
SELECT payment_no,method,amount_centavos FROM org_fiscal_order_payments
WHERE org_id=sqlc.arg(org_id)::text::uuid AND order_id=sqlc.arg(order_id)::text::uuid
ORDER BY payment_no LIMIT 5;
