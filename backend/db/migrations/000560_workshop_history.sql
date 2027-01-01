-- Existing component records remain untouched. Legacy duplicate labels must
-- be reconciled before they can enter the serialized history.
CREATE INDEX org_work_order_pages ON org_work_orders(org_id, created_at DESC, id DESC);
CREATE INDEX org_wo_command_history ON org_f6_commands(org_id, entity_id, created_at DESC, operation_id DESC)
 WHERE scope_kind='maint.wo.save';
CREATE INDEX org_component_labels ON org_fleet_components(org_id, upper(btrim(regexp_replace(serial_number,'[[:space:]]+',' ','g'))));
CREATE INDEX org_component_positions ON org_fleet_components(org_id, asset_id, upper(btrim(regexp_replace(position,'[[:space:]]+',' ','g'))))
 WHERE kind='TYRE' AND state='INSTALLED';
