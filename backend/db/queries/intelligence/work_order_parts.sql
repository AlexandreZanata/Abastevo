-- name: PartsEnabled :one
SELECT EXISTS (SELECT 1 FROM org_f6_commands WHERE org_id=sqlc.arg(org_id)::text::uuid
 AND entity_id=org_id AND scope_kind='maint.wo.save' AND result_json->>'parts_enabled'='true') AS enabled;

-- name: PartByCode :one
SELECT name,unit,quantity_milli,value_centavos,revision FROM org_parts_stock_items
WHERE org_id=sqlc.arg(org_id)::text::uuid AND code=sqlc.arg(code)::text;

-- name: ReceivePart :one
INSERT INTO org_parts_stock_items(org_id,id,operation_id,code,name,unit,quantity_milli,value_centavos,work_order_id,last_movement_kind)
VALUES(sqlc.arg(org_id)::text::uuid,sqlc.arg(id)::text::uuid,sqlc.arg(op)::text::uuid,sqlc.arg(code)::text,
 sqlc.arg(name)::text,sqlc.arg(unit)::text,sqlc.arg(quantity)::bigint,sqlc.arg(amount)::bigint,
 nullif(sqlc.arg(order_id)::text,'')::uuid,'RECEIPT')
ON CONFLICT(org_id,code) DO UPDATE SET
 quantity_milli = org_parts_stock_items.quantity_milli + EXCLUDED.quantity_milli,
 value_centavos = org_parts_stock_items.value_centavos + EXCLUDED.value_centavos,
 work_order_id = EXCLUDED.work_order_id, last_movement_kind = 'RECEIPT',
 revision = org_parts_stock_items.revision + 1, updated_at = clock_timestamp()
WHERE org_parts_stock_items.unit = EXCLUDED.unit
 AND org_parts_stock_items.quantity_milli <= 1000000000 - EXCLUDED.quantity_milli
 AND org_parts_stock_items.value_centavos <= 1000000000000 - EXCLUDED.value_centavos
RETURNING quantity_milli,value_centavos;

-- name: LockOrderParts :many
-- All orders take their stock locks in the same order.
SELECT code,name,unit,quantity_milli,value_centavos FROM org_parts_stock_items
WHERE org_id=sqlc.arg(org_id)::text::uuid AND code=ANY(sqlc.arg(codes)::text[])
ORDER BY code FOR UPDATE;

-- name: IssueOrderPart :execrows
UPDATE org_parts_stock_items SET quantity_milli=quantity_milli-sqlc.arg(quantity)::bigint,
 value_centavos=value_centavos-sqlc.arg(amount)::bigint, last_movement_kind='ISSUE',
 work_order_id=sqlc.arg(order_id)::text::uuid, revision=revision+1, updated_at=clock_timestamp()
WHERE org_id=sqlc.arg(org_id)::text::uuid AND code=sqlc.arg(code)::text;

-- name: OrderExecution :one
SELECT lines_json, COALESCE(paid_cents,0)::bigint AS paid_cents, discount_cents
FROM org_work_orders WHERE org_id=sqlc.arg(org_id)::text::uuid AND id=sqlc.arg(order_id)::text::uuid;
