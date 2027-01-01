-- name: DocumentBalanceHistory :many
SELECT revision,operation_id::text AS operation_id,request_hash,total_centavos,allocated_centavos,line_centavos,
 COALESCE(target_kind,'')::text AS target_kind,COALESCE(target_id::text,'')::text AS target_id,COALESCE(expense_id::text,'')::text AS expense_id,reconciliation_state
FROM org_document_balances WHERE org_id=sqlc.arg(org_id)::text::uuid AND document_id=sqlc.arg(document_id)::text::uuid
ORDER BY revision;

-- name: InsertDocumentBalance :exec
INSERT INTO org_document_balances
(org_id,document_id,revision,operation_id,created_by,request_hash,total_centavos,allocated_centavos,line_centavos,target_kind,target_id,expense_id,reconciliation_state)
VALUES(sqlc.arg(org_id)::text::uuid,sqlc.arg(document_id)::text::uuid,sqlc.arg(revision)::bigint,sqlc.arg(operation_id)::text::uuid,
 sqlc.arg(created_by)::text::uuid,sqlc.arg(request_hash)::text,sqlc.arg(total_centavos)::bigint,sqlc.arg(allocated_centavos)::bigint,
 sqlc.arg(line_centavos)::bigint,NULLIF(sqlc.arg(target_kind)::text,''),NULLIF(sqlc.arg(target_id)::text,'')::uuid,NULLIF(sqlc.arg(expense_id)::text,'')::uuid,sqlc.arg(reconciliation_state)::text);
