-- name: LockTyreWrites :exec
SELECT pg_advisory_xact_lock(hashtextextended('tyre:'||sqlc.arg(org_id)::text,0));

-- name: TyreEnabled :one
SELECT EXISTS (SELECT 1 FROM org_f6_commands WHERE org_id=sqlc.arg(org_id)::text::uuid
 AND entity_id=org_id AND scope_kind='maint.wo.save' AND result_json->>'tyres_enabled'='true') AS enabled;

-- name: TyreComponent :many
SELECT c.id::text AS id,c.kind,c.revision,c.serial_number,c.state,c.position,
 COALESCE(c.asset_id::text,'')::text AS asset_id
FROM org_fleet_components c WHERE c.org_id=sqlc.arg(org_id)::text::uuid
 AND ((sqlc.arg(component_id)::text<>'' AND c.id=nullif(sqlc.arg(component_id)::text,'')::uuid)
 OR (sqlc.arg(serial)::text<>'' AND upper(btrim(regexp_replace(c.serial_number,'[[:space:]]+',' ','g')))=sqlc.arg(serial)::text)) LIMIT 2;

-- name: TyreEvents :many
SELECT (result_json->'tyre')::text AS entry FROM org_f6_commands
WHERE org_id=sqlc.arg(org_id)::text::uuid AND entity_id=sqlc.arg(component_id)::text::uuid
 AND scope_kind='maint.wo.save' AND result_json ? 'tyre'
ORDER BY (result_json->>'revision')::bigint;

-- name: TyreOrder :one
SELECT clock_timestamp()::timestamptz AS happened_at FROM org_work_orders
WHERE org_id=sqlc.arg(org_id)::text::uuid AND id=sqlc.arg(order_id)::text::uuid
 AND asset_id=sqlc.arg(asset_id)::text::uuid AND state NOT IN ('CANCELLED','CLOSED','REJECTED')
FOR SHARE;

-- name: TyrePositionTaken :one
SELECT EXISTS (SELECT 1 FROM org_fleet_components WHERE org_id=sqlc.arg(org_id)::text::uuid AND kind='TYRE' AND state='INSTALLED'
 AND asset_id=sqlc.arg(asset_id)::text::uuid AND upper(btrim(regexp_replace(position,'[[:space:]]+',' ','g')))=sqlc.arg(slot)::text) AS taken;

-- name: InstallTyre :exec
INSERT INTO org_fleet_components(org_id,id,operation_id,asset_id,kind,serial_number,position,state,installed_at,work_order_id)
VALUES(sqlc.arg(org_id)::text::uuid,sqlc.arg(component_id)::text::uuid,sqlc.arg(op)::text::uuid,sqlc.arg(asset_id)::text::uuid,
 'TYRE',sqlc.arg(serial)::text,sqlc.arg(slot)::text,'INSTALLED',sqlc.arg(at_time)::timestamptz,sqlc.arg(order_id)::text::uuid);

-- name: UpdateTyre :execrows
UPDATE org_fleet_components SET asset_id=sqlc.arg(asset_id)::text::uuid,
 position=sqlc.arg(slot)::text,state=sqlc.arg(status)::text,revision=revision+1,
 installed_at=CASE WHEN sqlc.arg(event_kind)::text IN ('TRANSFER','INSTALL') THEN sqlc.arg(at_time)::timestamptz ELSE installed_at END,
 removed_at=CASE WHEN sqlc.arg(status)::text='INSTALLED' THEN NULL WHEN sqlc.arg(event_kind)::text='REMOVE' THEN sqlc.arg(at_time)::timestamptz ELSE removed_at END,
 work_order_id=sqlc.arg(order_id)::text::uuid,updated_at=sqlc.arg(at_time)::timestamptz
WHERE org_id=sqlc.arg(org_id)::text::uuid AND id=sqlc.arg(component_id)::text::uuid AND revision=sqlc.arg(expected)::bigint AND kind='TYRE';

-- name: TyrePilot :one
SELECT EXISTS (SELECT 1 FROM org_onboarding_commands WHERE org_id=sqlc.arg(org_id)::text::uuid
 AND kind='CREATED' AND terms_kind='PILOT') AS pilot;

-- name: UpdateLegacyComponent :execrows
-- A legacy tyre can only return to its own original position while tracking
-- is off. Clear the old removal instant when opening a new installation.
UPDATE org_fleet_components
SET state=$3,
 installed_at=CASE WHEN kind='TYRE' AND $3='INSTALLED' THEN clock_timestamp() ELSE installed_at END,
 installed_meter_value=CASE WHEN kind='TYRE' AND $3='INSTALLED' THEN $4::bigint ELSE installed_meter_value END,
 removed_at=CASE WHEN kind='TYRE' AND $3='INSTALLED' THEN NULL ELSE clock_timestamp() END,
 removed_meter_value=CASE WHEN kind='TYRE' AND $3='INSTALLED' THEN NULL ELSE $4::bigint END,
 reason=$5,revision=revision+1,updated_at=clock_timestamp()
WHERE org_id=$1::uuid AND id=$2::uuid AND ($6::bigint IS NULL OR revision=$6);
