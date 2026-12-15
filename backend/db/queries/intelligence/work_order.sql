-- name: WorkOrderSelectors :many
-- The current selector is proven only by the successful quote command on
-- this revision. Returning a quote moves the revision and clears the proof.
SELECT w.id::text AS work_order_id, COALESCE(c.result_json->>'selector_membership_id','')::text AS selector
 FROM org_work_orders w JOIN org_f6_commands c ON (c.org_id,c.entity_id)=(w.org_id,w.id)
 WHERE w.org_id=sqlc.arg(org_id)::text::uuid AND w.id::text=ANY(sqlc.arg(order_ids)::text[])
   AND w.state='QUOTED' AND c.scope_kind='maint.wo.save' AND c.result_json->>'state'='QUOTED'
   AND c.result_json->>'revision'=w.revision::text;

-- name: ReviewerIsWorkOrderOriginator :one
SELECT EXISTS(
 SELECT 1 FROM org_memberships r JOIN org_memberships a ON a.org_id=r.org_id
 WHERE r.org_id=sqlc.arg(org_id)::text::uuid AND r.id=sqlc.arg(reviewer)::text::uuid
 AND a.id::text=ANY(sqlc.arg(originators)::text[])
 AND (r.id=a.id OR r.account_id=a.account_id OR
      org_sync_review_employee_canonical(r.org_id,r.employee_id)=org_sync_review_employee_canonical(a.org_id,a.employee_id))
)::boolean;

-- name: LockWorkOrderEvidence :one
SELECT id::text FROM org_documents
 WHERE org_id=sqlc.arg(org_id)::text::uuid AND id=sqlc.arg(document_id)::text::uuid
 AND storage_state='STORED'
 AND (sqlc.arg(already_attached)::boolean OR created_by=sqlc.arg(member_id)::text::uuid)
 FOR SHARE;
