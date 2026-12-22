-- name: AllocationAt :one
-- EMP-FLEET-005 snapshot port: one statement reads both histories at one
-- microsecond instant, half-open; a missing period yields empty identifiers.
SELECT a.id::text AS asset_id,
 COALESCE(u.unit_id::text,'')::text AS unit_id,u.valid_from AS unit_from,u.valid_to AS unit_to,
 COALESCE(c.cost_centre_id::text,'')::text AS cost_centre_id,c.valid_from AS centre_from,c.valid_to AS centre_to
FROM org_assets a
LEFT JOIN org_asset_unit_periods u ON u.org_id=a.org_id AND u.asset_id=a.id AND u.valid_from<=sqlc.arg(at)::timestamptz AND(u.valid_to IS NULL OR sqlc.arg(at)::timestamptz<u.valid_to)
LEFT JOIN org_asset_cost_centre_periods c ON c.org_id=a.org_id AND c.asset_id=a.id AND c.valid_from<=sqlc.arg(at)::timestamptz AND(c.valid_to IS NULL OR sqlc.arg(at)::timestamptz<c.valid_to)
WHERE a.org_id=CAST(sqlc.arg(org_id)::text AS uuid) AND a.id=CAST(sqlc.arg(asset_id)::text AS uuid);

-- name: ListAssetUnitPeriods :many
SELECT unit_id::text AS target_id,valid_from,valid_to,recorded_at FROM org_asset_unit_periods
WHERE org_id=CAST(sqlc.arg(org_id)::text AS uuid) AND asset_id=CAST(sqlc.arg(asset_id)::text AS uuid)
 AND(sqlc.narg(after_from)::timestamptz IS NULL OR valid_from>sqlc.narg(after_from)::timestamptz)
ORDER BY valid_from LIMIT sqlc.arg(row_limit)::int;

-- name: ListAssetCostCentrePeriods :many
SELECT cost_centre_id::text AS target_id,valid_from,valid_to,recorded_at FROM org_asset_cost_centre_periods
WHERE org_id=CAST(sqlc.arg(org_id)::text AS uuid) AND asset_id=CAST(sqlc.arg(asset_id)::text AS uuid)
 AND(sqlc.narg(after_from)::timestamptz IS NULL OR valid_from>sqlc.narg(after_from)::timestamptz)
ORDER BY valid_from LIMIT sqlc.arg(row_limit)::int;

-- name: AssetTransferByID :one
-- EMP-FLEET-008: one transfer, asked or withdrawn by this operation.
SELECT id::text AS id,asset_id::text AS asset_id,effective_at,request_hash,COALESCE(cancel_operation_id::text,'')::text AS cancel_operation_id,COALESCE(cancel_request_hash,'')::text AS cancel_request_hash
FROM org_asset_transfers WHERE org_id=CAST(sqlc.arg(org_id)::text AS uuid)
 AND(id=CAST(sqlc.arg(operation_id)::text AS uuid) OR cancel_operation_id=CAST(sqlc.arg(operation_id)::text AS uuid));

-- name: LastAssetTransfer :one
SELECT COALESCE(max(sequence),0)::bigint AS sequence,
 COALESCE((array_agg(id::text ORDER BY sequence DESC) FILTER(WHERE cancelled_at IS NULL))[1],'')::text AS standing_id
FROM org_asset_transfers WHERE org_id=CAST(sqlc.arg(org_id)::text AS uuid) AND asset_id=CAST(sqlc.arg(asset_id)::text AS uuid);

-- name: InsertAssetTransfer :exec
INSERT INTO org_asset_transfers(org_id,id,asset_id,sequence,unit_id,cost_centre_id,effective_at,reason,request_hash,actor_membership_id)
VALUES(CAST(sqlc.arg(org_id)::text AS uuid),CAST(sqlc.arg(id)::text AS uuid),CAST(sqlc.arg(asset_id)::text AS uuid),sqlc.arg(sequence)::bigint,CAST(sqlc.arg(unit_id)::text AS uuid),
 CAST(NULLIF(sqlc.arg(cost_centre_id)::text,'') AS uuid),sqlc.arg(effective_at)::timestamptz,sqlc.arg(reason)::text,sqlc.arg(request_hash)::text,CAST(sqlc.arg(actor_membership_id)::text AS uuid));

-- name: CancelAssetTransfer :execrows
UPDATE org_asset_transfers SET cancel_operation_id=CAST(sqlc.arg(operation_id)::text AS uuid),cancel_request_hash=sqlc.arg(request_hash)::text,cancelled_by=CAST(sqlc.arg(actor_membership_id)::text AS uuid),
 cancelled_at=clock_timestamp(),cancel_reason=sqlc.arg(reason)::text
WHERE org_id=CAST(sqlc.arg(org_id)::text AS uuid) AND id=CAST(sqlc.arg(id)::text AS uuid) AND asset_id=CAST(sqlc.arg(asset_id)::text AS uuid) AND cancelled_at IS NULL;

-- name: ListAssetTransfers :many
SELECT id::text AS id,sequence,unit_id::text AS unit_id,COALESCE(cost_centre_id::text,'')::text AS cost_centre_id,effective_at,reason,recorded_at,cancelled_at,cancel_reason
FROM org_asset_transfers WHERE org_id=CAST(sqlc.arg(org_id)::text AS uuid) AND asset_id=CAST(sqlc.arg(asset_id)::text AS uuid)
 AND(sqlc.arg(before_sequence)::bigint=0 OR sequence<sqlc.arg(before_sequence)::bigint)
ORDER BY sequence DESC LIMIT sqlc.arg(row_limit)::int;
