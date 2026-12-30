-- name: FiscalProductLatest :one
SELECT revision,description,ncm,origin,gtin,cest
FROM org_fiscal_products
WHERE org_id=sqlc.arg(org_id)::text::uuid AND sku=sqlc.arg(sku)
ORDER BY revision DESC LIMIT 1;

-- name: FiscalProductDeclare :exec
INSERT INTO org_fiscal_products
 (org_id,operation_id,actor_membership_id,sku,revision,description,ncm,origin,gtin,cest)
VALUES (sqlc.arg(org_id)::text::uuid,sqlc.arg(operation_id)::text::uuid,
 sqlc.arg(member)::text::uuid,sqlc.arg(sku),sqlc.arg(revision),
 sqlc.arg(description),sqlc.arg(ncm),sqlc.arg(origin),sqlc.arg(gtin),sqlc.arg(cest));

-- name: FiscalGoodsDraft :one
-- Return an original sale only while the matching goods draft is open.
SELECT e.sku,e.unit,d.model,d.sale_id::text AS sale_id,
 (e.quantity_before-e.quantity_after)::bigint AS quantity_milli,e.revenue,
 statement_timestamp()::timestamptz AS review_at
FROM org_fiscal_drafts d
JOIN org_fiscal_entries e ON e.org_id=d.org_id AND e.operation_id=d.sale_id
WHERE d.org_id=sqlc.arg(org_id)::text::uuid AND d.operation_id=sqlc.arg(draft_id)::text::uuid
 AND d.model IN ('55','65') AND e.kind='SALE'
 AND NOT EXISTS (SELECT 1 FROM org_fiscal_drafts n WHERE n.org_id=d.org_id AND n.replaces_id=d.operation_id)
 AND NOT EXISTS (SELECT 1 FROM org_fiscal_entries r WHERE r.org_id=d.org_id AND (r.original_id=d.sale_id OR r.corrects_id=d.sale_id AND r.kind='CUSTOMER_RETURN'));
