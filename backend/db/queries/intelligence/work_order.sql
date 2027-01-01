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

-- name: WorkOrderQuoteVersion :one
SELECT org_work_order_quote_version(sqlc.arg(org_id)::text::uuid,sqlc.arg(work_order_id)::text::uuid)::bigint AS version;

-- name: WorkOrderApprovals :many
-- The approvals of the quote of each order that waits for more than one person
-- (BR-MAINT-022). People who already approved it do not approve it again.
SELECT w.id::text AS work_order_id, GREATEST(s.required,s.given+1)::integer AS required, s.mine::boolean AS mine,
 COALESCE((SELECT jsonb_agg(jsonb_build_object('recorded_at',to_char(p.recorded_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS.US"Z"'),'reason',p.reason,'warning_notes',p.warning_notes) ORDER BY p.step)
  FROM org_approval_steps p WHERE (p.org_id,p.source_kind,p.source_id,p.revision)=(w.org_id,'WORK_ORDER',w.id,v.version)),'[]')::jsonb AS given
 FROM org_work_orders w
 CROSS JOIN LATERAL (SELECT org_work_order_quote_version(w.org_id,w.id) AS version) v
 CROSS JOIN LATERAL org_approval_standing(w.org_id,'WORK_ORDER',w.id,v.version,w.selected_quote_cents,sqlc.arg(member_id)::text::uuid) s
 WHERE w.org_id=sqlc.arg(org_id)::text::uuid AND w.id::text=ANY(sqlc.arg(order_ids)::text[])
  AND w.state='QUOTED' AND w.selected_quote_cents IS NOT NULL AND (s.required>1 OR s.given>0);

-- name: ReportOfOrder :one
-- The damage or the incident from which an order came (BR-MAINT-015).
SELECT number,origin_id::text AS report_id FROM org_work_orders
WHERE org_id=sqlc.arg(org_id)::text::uuid AND id=sqlc.arg(work_order_id)::text::uuid AND origin_kind='INCIDENT_REPORT' AND origin_id IS NOT NULL;
