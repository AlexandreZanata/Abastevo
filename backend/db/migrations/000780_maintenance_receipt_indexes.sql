-- Existing immutable work-order receipts and older opt-ins remain the source
-- of truth. Restrict indexing to maintenance workloads and leave all writes
-- and permissions intact.
CREATE INDEX org_maintenance_control_history
 ON org_f6_commands(org_id,scope_kind,created_at DESC,operation_id DESC)
 WHERE entity_id=org_id;
CREATE INDEX org_maintenance_component_orders
 ON org_f6_commands(org_id,(result_json->>'work_order_id'),created_at,operation_id)
 WHERE scope_kind='maint.wo.save' AND (result_json ? 'tyre' OR result_json ? 'component_event');
CREATE INDEX org_maintenance_component_history
 ON org_f6_commands(org_id,entity_id)
 WHERE scope_kind='maint.wo.save' AND (result_json ? 'tyre' OR result_json ? 'component_event');
CREATE INDEX org_maintenance_document_kind_history
 ON org_f6_commands(org_id,(result_json->>'document_kind'),created_at DESC,operation_id DESC)
 WHERE scope_kind='maint.plan.save' AND result_json ? 'document_kind';
