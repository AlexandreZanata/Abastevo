-- 000743: the panel reads the last record that arrived from each device of a
-- person (BR-IDN-039). The instant is read from the intake, never stored again.
CREATE INDEX org_sync_operations_device ON org_sync_operations(org_id,enrollment_id,claimed_at);
