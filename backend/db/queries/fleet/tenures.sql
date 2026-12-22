-- name: AssetTenureByID :one
-- EMP-FLEET-004: the change recorded by this operation.
SELECT id::text AS id,asset_id::text AS asset_id,starts_at,request_hash
FROM org_asset_tenures WHERE org_id=CAST(sqlc.arg(org_id)::text AS uuid) AND id=CAST(sqlc.arg(id)::text AS uuid);

-- name: LastAssetTenure :one
SELECT COALESCE(max(sequence),0)::bigint AS sequence,COALESCE((array_agg(id::text ORDER BY sequence DESC))[1],'')::text AS id
FROM org_asset_tenures WHERE org_id=CAST(sqlc.arg(org_id)::text AS uuid) AND asset_id=CAST(sqlc.arg(asset_id)::text AS uuid);

-- name: InsertAssetTenure :exec
INSERT INTO org_asset_tenures(org_id,id,asset_id,sequence,kind,supplier_id,contract_reference,starts_at,expected_end,request_hash,actor_membership_id)
VALUES(CAST(sqlc.arg(org_id)::text AS uuid),CAST(sqlc.arg(id)::text AS uuid),CAST(sqlc.arg(asset_id)::text AS uuid),sqlc.arg(sequence)::bigint,sqlc.arg(kind)::text,
 CAST(NULLIF(sqlc.arg(supplier_id)::text,'') AS uuid),sqlc.arg(contract_reference)::text,sqlc.arg(starts_at)::timestamptz,CAST(NULLIF(sqlc.arg(expected_end)::text,'') AS date),
 sqlc.arg(request_hash)::text,CAST(sqlc.arg(actor_membership_id)::text AS uuid));

-- name: ListAssetTenures :many
-- A period ends where the next one starts; the last one is open.
SELECT t.id::text AS id,t.sequence,t.kind,COALESCE(t.supplier_id::text,'')::text AS supplier_id,COALESCE(s.name,'')::text AS supplier_name,t.contract_reference,t.starts_at,
 n.starts_at AS ends_at,COALESCE(to_char(t.expected_end,'YYYY-MM-DD'),'')::text AS expected_end,t.recorded_at
FROM org_asset_tenures t
LEFT JOIN org_suppliers s ON(s.org_id,s.id)=(t.org_id,t.supplier_id)
LEFT JOIN org_asset_tenures n ON(n.org_id,n.asset_id,n.sequence)=(t.org_id,t.asset_id,t.sequence+1)
WHERE t.org_id=CAST(sqlc.arg(org_id)::text AS uuid) AND t.asset_id=CAST(sqlc.arg(asset_id)::text AS uuid)
 AND(sqlc.arg(before_sequence)::bigint=0 OR t.sequence<sqlc.arg(before_sequence)::bigint)
ORDER BY t.sequence DESC LIMIT sqlc.arg(row_limit)::int;
