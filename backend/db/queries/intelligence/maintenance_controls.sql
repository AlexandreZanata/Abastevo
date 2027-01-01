-- name: MaintenanceControl :one
-- The latest explicit choice supersedes old opt-ins. An empty value means
-- the organization has never made a choice, which matters to legacy writers.
SELECT COALESCE((SELECT result_json->>sqlc.arg(control)::text FROM org_f6_commands
 WHERE org_id=sqlc.arg(org_id)::text::uuid AND entity_id=org_id
 AND scope_kind=sqlc.arg(scope)::text AND result_json ? sqlc.arg(control)::text
 ORDER BY created_at DESC, operation_id DESC LIMIT 1),'')::text AS selection;

-- name: WorkOrderComponentLines :many
-- Immutable component receipts are analytical work-order lines. They never
-- replace invoiced lines or post their own expenses on completion or restart.
SELECT entity_id::text AS component_id, (result_json->>'serial_number')::text AS serial_number,
 COALESCE(result_json->>'component_kind','TYRE')::text AS component_kind,
 COALESCE(result_json->'tyre',result_json->'component_event')::text AS entry
FROM org_f6_commands
WHERE org_id=sqlc.arg(org_id)::text::uuid AND scope_kind='maint.wo.save'
 AND (result_json ? 'tyre' OR result_json ? 'component_event')
 AND result_json->>'work_order_id'=ANY(sqlc.arg(order_ids)::text[])
ORDER BY created_at, operation_id;
