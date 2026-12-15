-- name: LinkTripCost :execrows
INSERT INTO org_trip_cost_links(org_id,operation_id,trip_id)
SELECT t.org_id,sqlc.arg(operation_id)::text::uuid,t.id FROM org_trips t
JOIN org_memberships m ON (m.org_id,m.id,m.employee_id)=(t.org_id,t.author_membership_id,t.driver_employee_id)
WHERE (t.org_id,t.id,t.asset_id,t.author_membership_id)=
      (sqlc.arg(org_id)::text::uuid,sqlc.arg(trip_id)::text::uuid,sqlc.arg(asset_id)::text::uuid,sqlc.arg(membership_id)::text::uuid)
  AND t.driver_employee_id=t.author_employee_id AND t.state<>'CANCELLED'
  AND m.state='ACTIVE' AND m.account_id=sqlc.arg(account_id)::text::uuid;

-- name: TripCostLinked :one
SELECT EXISTS(SELECT 1 FROM org_trip_cost_links
 WHERE (org_id,operation_id,trip_id)=(sqlc.arg(org_id)::text::uuid,sqlc.arg(operation_id)::text::uuid,sqlc.arg(trip_id)::text::uuid));

-- name: CreateOrphanCostReview :execrows
INSERT INTO org_sync_review_items(org_id,id,operation_id,operation_type,operation_schema,payload_digest,code,author_employee_id)
SELECT o.org_id,sqlc.arg(review_id)::text::uuid,o.operation_id,o.operation_type,o.operation_schema,
       o.payload_digest,'ORPHAN_REFERENCE',m.employee_id
FROM org_sync_operations o JOIN org_memberships m ON (m.org_id,m.id,m.account_id)=(o.org_id,o.membership_id,o.owner_account_id)
WHERE (o.org_id,o.operation_id)=(sqlc.arg(org_id)::text::uuid,sqlc.arg(operation_id)::text::uuid)
  AND o.operation_type IN ('fueling.submit','expense.submit') AND o.operation_schema=1 AND m.state='ACTIVE';

-- name: StoreOrphanCost :exec
INSERT INTO org_trip_orphan_costs(org_id,review_item_id,operation_id,entity_type,entity_id,asset_id,canonical_operation)
VALUES(sqlc.arg(org_id)::text::uuid,sqlc.arg(review_id)::text::uuid,sqlc.arg(operation_id)::text::uuid,
       sqlc.arg(entity_type)::text,sqlc.arg(entity_id)::text::uuid,sqlc.arg(asset_id)::text::uuid,sqlc.arg(canonical_operation)::bytea);

-- name: ReadOrphanCost :one
SELECT h.review_item_id::text AS review_id,h.canonical_operation,COALESCE(a.canonical_ack,''::bytea)::bytea AS canonical_ack
FROM org_trip_orphan_costs h
JOIN org_sync_operations o USING(org_id,operation_id)
JOIN org_sync_review_items i ON (i.org_id,i.id,i.operation_id)=(h.org_id,h.review_item_id,h.operation_id)
LEFT JOIN org_sync_acknowledgements a ON (a.org_id,a.operation_id)=(h.org_id,h.operation_id)
WHERE (h.org_id,h.operation_id,o.membership_id,o.owner_account_id,o.enrollment_id,o.api_origin)
     =(sqlc.arg(org_id)::text::uuid,sqlc.arg(operation_id)::text::uuid,sqlc.arg(membership_id)::text::uuid,
       sqlc.arg(account_id)::text::uuid,sqlc.arg(enrollment_id)::text::uuid,sqlc.arg(origin)::text)
 AND i.code='ORPHAN_REFERENCE';

-- name: ReviewedCostHasTrip :one
SELECT EXISTS(SELECT 1 FROM org_sync_operations o
 JOIN org_trip_cost_links l ON (l.org_id,l.operation_id)=(o.org_id,o.operation_id)
 WHERE (o.org_id,o.entity_type,o.entity_id)=(sqlc.arg(org_id)::text::uuid,sqlc.arg(entity_type)::text,sqlc.arg(entity_id)::text::uuid));
