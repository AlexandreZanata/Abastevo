-- name: FiscalReceiptPlaces :many
-- B-BR-FIS-207. Locate the immutable entries bound to a confirmed command.
-- An exact statement retry can name the same entry on several lines.
SELECT e.establishment_id::text AS establishment_id,
 COALESCE(peer.establishment_id::text,'')::text AS other_id,
 EXISTS(SELECT 1 FROM org_fiscal_order_lines h WHERE h.org_id=e.org_id AND h.sale_id=e.operation_id) AS commercial,
 COALESCE(e.kind='OPENING_CASH' OR src.kind='OPENING_CASH',false)::boolean AS opening_cash
FROM unnest(sqlc.arg(entry_ids)::text[]::uuid[]) AS line(id)
JOIN org_fiscal_entries e ON e.org_id=sqlc.arg(org_id)::text::uuid AND e.operation_id=line.id
LEFT JOIN org_fiscal_entries src ON e.kind='REVERSAL' AND src.org_id=e.org_id AND src.operation_id=e.original_id
LEFT JOIN org_fiscal_entries peer ON peer.org_id=e.org_id AND peer.transfer_id=e.transfer_id AND peer.operation_id<>e.operation_id
WHERE e.transfer_id IS NULL OR peer.operation_id IS NOT NULL;
