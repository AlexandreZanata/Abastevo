-- name: ExpiredDocumentBlocks :many
-- The document remains valid for the entire expiry day at the asset's unit.
-- An opt-in, a new registration or a correction cannot block earlier time.
WITH choices AS (
 SELECT DISTINCT ON (result_json->>'document_kind')
  result_json->>'document_kind' AS kind,created_at AS configured_at,result_json
 FROM org_f6_commands
 WHERE org_id=sqlc.arg(org_id)::text::uuid AND scope_kind='maint.plan.save'
  AND result_json ? 'document_kind' AND created_at<=sqlc.arg(at_time)::timestamptz
 ORDER BY result_json->>'document_kind',created_at DESC,operation_id DESC
), records AS (
 SELECT DISTINCT ON (c.item_kind) c.id,c.org_id,c.subject_id,c.expiry_day,c.created_at,d.configured_at
 FROM org_compliance_items c JOIN choices d ON d.kind=c.item_kind
 WHERE c.org_id=sqlc.arg(org_id)::text::uuid AND c.subject_kind='ASSET' AND c.subject_id=sqlc.arg(asset_id)::text::uuid
  AND d.result_json->>'enabled'='true' AND d.result_json->>'blocking'='true'
  AND c.created_at<=sqlc.arg(at_time)::timestamptz AND (c.state NOT IN ('DONE','SKIPPED') OR c.updated_at>sqlc.arg(at_time)::timestamptz)
 ORDER BY c.item_kind,c.expiry_day DESC,c.created_at DESC,c.id
)
SELECT r.id::text AS id,
 greatest(r.created_at,r.configured_at,(r.expiry_day+1)::timestamp AT TIME ZONE COALESCE(u.time_zone,o.time_zone))::timestamptz AS started_at
FROM records r
JOIN organizations o ON o.org_id=r.org_id
LEFT JOIN org_asset_unit_periods a ON a.org_id=r.org_id AND a.asset_id=r.subject_id
 AND a.valid_from<=sqlc.arg(at_time)::timestamptz AND (a.valid_to IS NULL OR a.valid_to>sqlc.arg(at_time)::timestamptz)
LEFT JOIN org_units u ON u.org_id=r.org_id AND u.id=a.unit_id
WHERE r.expiry_day < (sqlc.arg(at_time)::timestamptz AT TIME ZONE COALESCE(u.time_zone,o.time_zone))::date
ORDER BY started_at,r.id;
