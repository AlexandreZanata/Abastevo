-- name: OpenWorkOrderOnAsset :one
-- BR-FLEET-010, BR-MAINT-016: one order outside a terminal state is open work.
SELECT EXISTS(SELECT 1 FROM org_work_orders WHERE org_id=sqlc.arg(org_id)::text::uuid AND asset_id=sqlc.arg(asset_id)::text::uuid
 AND state NOT IN('CLOSED','REJECTED','CANCELLED'))::boolean;
