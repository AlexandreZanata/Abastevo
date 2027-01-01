-- name: LockDriverIncident :one
SELECT id::text AS id FROM org_incident_reports
WHERE org_id=sqlc.arg(org_id)::text::uuid AND id=sqlc.arg(incident_id)::text::uuid
 AND reporter_account_id=sqlc.arg(account_id)::text::uuid AND reporter_membership_id=sqlc.arg(member_id)::text::uuid
 AND trip_id IS NOT NULL FOR UPDATE;

-- name: LockReportedDefect :exec
SELECT id FROM org_incident_reports WHERE org_id=sqlc.arg(org_id)::text::uuid AND id=sqlc.arg(incident_id)::text::uuid FOR UPDATE;

-- name: OpenOrderOfReport :one
-- BR-MAINT-016: the order that already covers the report, whoever asked for it.
SELECT id::text AS id,number,state,revision FROM org_work_orders
WHERE org_id=sqlc.arg(org_id)::text::uuid AND origin_kind='INCIDENT_REPORT' AND origin_id=sqlc.arg(incident_id)::text::uuid
 AND asset_id=sqlc.arg(asset_id)::text::uuid AND state NOT IN ('CLOSED','REJECTED','CANCELLED')
ORDER BY created_at,id LIMIT 1;

-- name: DriverRequestStatus :one
-- The driver sees the open order that covers the report, or the last state of
-- the own order.
SELECT r.asset_id::text AS asset_id, r.description, r.state AS incident_state,
 COALESCE(w.id::text,'')::text AS order_id, COALESCE(w.number,0)::bigint AS number,
 COALESCE(w.state,'')::text AS state, COALESCE(w.hold_open,false)::boolean AS hold_open
FROM org_incident_reports r
LEFT JOIN LATERAL (
 SELECT id,number,state,hold_open FROM org_work_orders w
 WHERE w.org_id=r.org_id AND w.origin_kind='INCIDENT_REPORT' AND w.origin_id=r.id AND w.asset_id=r.asset_id
 AND (w.requester_membership_id=r.reporter_membership_id OR w.state NOT IN ('CLOSED','REJECTED','CANCELLED'))
 ORDER BY w.state IN ('CLOSED','REJECTED','CANCELLED'),created_at,id LIMIT 1
) w ON true
WHERE r.org_id=sqlc.arg(org_id)::text::uuid AND r.id=sqlc.arg(incident_id)::text::uuid
 AND r.reporter_account_id=sqlc.arg(account_id)::text::uuid AND r.reporter_membership_id=sqlc.arg(member_id)::text::uuid
 AND r.trip_id IS NOT NULL;

-- name: CreateDriverRequest :one
INSERT INTO org_work_orders(org_id,id,operation_id,asset_id,kind,origin_kind,origin_id,description,state,requester_membership_id)
VALUES(sqlc.arg(org_id)::text::uuid,sqlc.arg(id)::text::uuid,sqlc.arg(operation_id)::text::uuid,sqlc.arg(asset_id)::text::uuid,
 'CORRECTIVE','INCIDENT_REPORT',sqlc.arg(incident_id)::text::uuid,sqlc.arg(description)::text,'REQUESTED',sqlc.arg(member_id)::text::uuid)
RETURNING number;
