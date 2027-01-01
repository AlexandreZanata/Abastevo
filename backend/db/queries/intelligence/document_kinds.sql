-- name: DocumentKinds :many
-- The configuration is versioned in command receipts. Each kind has its
-- own revision, and retiring one leaves every prior registration intact.
SELECT DISTINCT ON (result_json->>'document_kind')
 (result_json->>'document_kind')::text AS item_kind, (result_json->>'lead_days')::integer AS lead_days,
 (result_json->>'enabled')::boolean AS enabled, (result_json->>'blocking')::boolean AS blocking,
 (result_json->>'revision')::bigint AS revision
FROM org_f6_commands
WHERE org_id=sqlc.arg(org_id)::text::uuid AND scope_kind='maint.plan.save' AND result_json ? 'document_kind'
ORDER BY result_json->>'document_kind',created_at DESC,operation_id DESC;

-- name: LockDocumentKind :exec
SELECT pg_advisory_xact_lock(hashtextextended('document_kind:'||sqlc.arg(org_id)::text||':'||sqlc.arg(item_kind)::text,0));

-- name: DocumentKindChoice :one
SELECT (result_json->>'lead_days')::integer AS lead_days, (result_json->>'enabled')::boolean AS enabled,
 (result_json->>'revision')::bigint AS revision
FROM org_f6_commands
WHERE org_id=sqlc.arg(org_id)::text::uuid AND scope_kind='maint.plan.save' AND result_json ? 'document_kind'
 AND result_json->>'document_kind'=sqlc.arg(item_kind)::text
ORDER BY created_at DESC,operation_id DESC LIMIT 1;
