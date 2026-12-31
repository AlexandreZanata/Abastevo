-- name: InsertAccessDetail :exec
INSERT INTO org_sensitive_access_events (org_id, operation_id, category, stage, membership_id, access_id)
VALUES (CAST(sqlc.arg('org_id')::text AS uuid), CAST(sqlc.arg('operation_id')::text AS uuid), @category, @stage,
    CAST(sqlc.arg('membership_id')::text AS uuid), CAST(sqlc.arg('access_id')::text AS uuid));

-- name: ReserveLivePage :execrows
-- One actor, membership and delegation per authenticated page. Never ignore
-- ID collisions. A conflict must abort the whole read.
INSERT INTO org_audit_events
    (org_id, operation_id, actor_id, delegation_id, action, target_type, target_id, reason_code, request_hash)
SELECT CAST(sqlc.arg('org_id')::text AS uuid), unnest(@requests::text[])::uuid, CAST(@actor::text AS uuid),
       COALESCE(NULLIF(@delegation_id::text, '')::uuid,
           CASE WHEN split_part(current_setting('anpfuel.delegation', true), '|', 1) = @actor::text
           THEN NULLIF(split_part(split_part(current_setting('anpfuel.delegation', true), '|', 2), ',', 1), '')::uuid END),
       'location.live.accessed', 'trip', unnest(@targets::text[])::uuid,
       'member.authorized', unnest(@hashes::text[]);

-- name: InsertLivePageDetails :execrows
INSERT INTO org_sensitive_access_events (org_id, operation_id, category, stage, membership_id, access_id)
SELECT CAST(sqlc.arg('org_id')::text AS uuid), unnest(@requests::text[])::uuid, 'LOCATION_LIVE', 'SERVED',
       CAST(@membership::text AS uuid), unnest(@requests::text[])::uuid;
