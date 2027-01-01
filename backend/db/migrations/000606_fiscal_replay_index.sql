-- B-BR-FIS-023. Bound replay lookups to one operation and its recent
-- uncharged receipts even when the command has a long history.
CREATE INDEX org_fiscal_replay_operation ON org_fiscal_requests(org_id,operation_id,recorded_at DESC)
 WHERE NOT charged;
