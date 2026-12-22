-- Held fuelings and direct expenses (B-BR-EMP-637, EDR-401).

-- name: CreateHeldCostReview :execrows
INSERT INTO org_sync_review_items(org_id,id,operation_id,operation_type,operation_schema,payload_digest,code,author_employee_id)
SELECT o.org_id,sqlc.arg(review_id)::text::uuid,o.operation_id,o.operation_type,o.operation_schema,o.payload_digest,sqlc.arg(code)::text,m.employee_id
FROM org_sync_operations o JOIN org_memberships m ON (m.org_id,m.id,m.account_id)=(o.org_id,o.membership_id,o.owner_account_id)
WHERE (o.org_id,o.operation_id)=(sqlc.arg(org_id)::text::uuid,sqlc.arg(operation_id)::text::uuid)
  AND o.operation_type IN ('fueling.submit','expense.submit') AND o.operation_schema=1;

-- name: InsertHeldCost :exec
INSERT INTO org_held_costs(org_id,review_item_id,operation_id,entity_type,entity_id,asset_id,canonical_operation)
VALUES(sqlc.arg(org_id)::text::uuid,sqlc.arg(review_id)::text::uuid,sqlc.arg(operation_id)::text::uuid,
       sqlc.arg(entity_type)::text,sqlc.arg(entity_id)::text::uuid,sqlc.arg(asset_id)::text::uuid,sqlc.arg(canonical_operation)::bytea);

-- name: HeldCostIdentityReserved :one
SELECT EXISTS(SELECT 1 FROM org_held_costs h WHERE (h.org_id,h.entity_type,h.entity_id)=
 (sqlc.arg(org_id)::text::uuid,sqlc.arg(entity_type)::text,sqlc.arg(entity_id)::text::uuid))::boolean;

-- name: ReadOwnHeldCost :one
SELECT h.review_item_id::text AS review_id,i.code,h.canonical_operation,COALESCE(a.canonical_ack,''::bytea)::bytea AS canonical_ack
FROM org_held_costs h
JOIN org_sync_operations o USING(org_id,operation_id)
JOIN org_sync_review_items i ON (i.org_id,i.id,i.operation_id)=(h.org_id,h.review_item_id,h.operation_id)
LEFT JOIN org_sync_acknowledgements a ON (a.org_id,a.operation_id)=(h.org_id,h.operation_id)
WHERE (h.org_id,h.operation_id,o.membership_id,o.owner_account_id,o.enrollment_id,o.api_origin)
     =(sqlc.arg(org_id)::text::uuid,sqlc.arg(operation_id)::text::uuid,sqlc.arg(membership_id)::text::uuid,
       sqlc.arg(account_id)::text::uuid,sqlc.arg(enrollment_id)::text::uuid,sqlc.arg(origin)::text);

-- name: ListHeldCostIDs :many
-- The state uses the elapsed review-expiry-v1 deadline like every other
-- review queue. Only items with a retained signed operation are listed.
-- Outside an organization-wide reach an item is listed by the same stored
-- facts that decide its own read (B-BR-EMP-700): a held cost by its declared
-- asset, that asset's allocation then and the teams at the receipt; a held
-- correction or cancellation by the fueling it names.
SELECT i.id::text AS id FROM org_sync_review_items i
JOIN org_sync_acknowledgements a ON(a.org_id,a.operation_id,a.review_item_id,a.review_proof_version)=(i.org_id,i.operation_id,i.id,i.proof_version)
LEFT JOIN org_sync_review_resolutions z ON(z.org_id,z.review_item_id)=(i.org_id,i.id)
WHERE i.org_id=sqlc.arg(org_id)::text::uuid AND i.operation_schema=1 AND i.operation_type=ANY(sqlc.arg(operation_types)::text[])
AND(sqlc.arg(after_id)::text='' OR i.id>NULLIF(sqlc.arg(after_id)::text,'')::uuid)
AND(sqlc.arg(state)::text='' OR CASE WHEN z.outcome='ACCEPTED' THEN 'RESOLVED_ACCEPTED' WHEN z.outcome='REFUSED' THEN 'RESOLVED_REFUSED'
 WHEN a.received_at+make_interval(secs=>i.expiry_days::int*86400)<=sqlc.arg(at)::timestamptz THEN 'EXPIRED_UNRESOLVED' ELSE 'OPEN' END=sqlc.arg(state)::text)
AND(sqlc.arg(reach_all)::boolean OR EXISTS(SELECT 1 FROM(
  SELECT h.asset_id,u.unit_id,CASE WHEN u.unit_id IS NULL THEN NULL ELSE c.cost_centre_id END AS cost_centre_id,i.author_employee_id,
   (h.raw->'payload'->>'responsible_employee_id')::uuid AS responsible_employee_id
  FROM(SELECT k.asset_id,convert_from(k.canonical_operation,'UTF8')::jsonb AS raw FROM org_held_cost(i.org_id,i.operation_id) k
   WHERE i.operation_type IN('fueling.submit','expense.submit') AND k.review_item_id=i.id) h
  LEFT JOIN org_asset_unit_periods u ON u.org_id=i.org_id AND u.asset_id=h.asset_id AND u.valid_from<=(h.raw->>'occurred_at')::timestamptz AND(u.valid_to IS NULL OR(h.raw->>'occurred_at')::timestamptz<u.valid_to)
  LEFT JOIN org_asset_cost_centre_periods c ON c.org_id=i.org_id AND c.asset_id=h.asset_id AND c.valid_from<=(h.raw->>'occurred_at')::timestamptz AND(c.valid_to IS NULL OR(h.raw->>'occurred_at')::timestamptz<c.valid_to)
  UNION ALL
  SELECT f.asset_id,f.unit_id,f.cost_centre_id,f.author_employee_id,f.responsible_employee_id
  FROM org_fueling_change_holds g JOIN org_fuelings f ON(f.org_id,f.id)=(g.org_id,g.fueling_id)
  WHERE i.operation_type IN('fueling.correct','fueling.cancel') AND(g.org_id,g.review_item_id,g.operation_id)=(i.org_id,i.id,i.operation_id)) x
 WHERE x.unit_id=ANY(sqlc.arg(reach_units)::text[]::uuid[]) OR x.cost_centre_id=ANY(sqlc.arg(reach_cost_centres)::text[]::uuid[]) OR x.asset_id=ANY(sqlc.arg(reach_assets)::text[]::uuid[])
   OR EXISTS(SELECT 1 FROM org_team_links l WHERE l.org_id=i.org_id AND l.team_id=ANY(sqlc.arg(reach_teams)::text[]::uuid[]) AND l.employee_id IN(x.author_employee_id,x.responsible_employee_id)
    AND l.started_at<=a.received_at AND(l.ended_at IS NULL OR l.ended_at>a.received_at))))
ORDER BY i.id LIMIT sqlc.arg(row_limit)::int;

-- name: ReadHeldCost :one
SELECT i.id::text AS id,i.operation_id::text AS operation_id,i.operation_type,i.payload_digest,i.code,
 o.owner_account_id::text AS owner_account_id,o.membership_id::text AS membership_id,o.enrollment_id::text AS enrollment_id,o.api_origin,
 h.asset_id::text AS asset_id,h.canonical_operation,
 concat_ws(' · ',s.name,NULLIF(s.fleet_number,''),NULLIF(s.plate,''))::text AS asset_label,
 COALESCE(org_sync_review_employee_canonical(i.org_id,i.author_employee_id)::text,'')::text AS author_employee_id,
 COALESCE((SELECT p.display_name FROM org_employee_profiles p WHERE p.org_id=i.org_id AND p.employee_id=org_sync_review_employee_canonical(i.org_id,i.author_employee_id)),'')::text AS author_name,
 a.received_at,(a.received_at+make_interval(secs=>i.expiry_days::int*86400))::timestamptz AS expires_at,
 COALESCE(z.canonical_resolution,''::bytea)::bytea AS canonical_resolution,COALESCE(z.outcome,'')::text AS outcome
FROM org_sync_review_items i
JOIN org_sync_operations o ON(o.org_id,o.operation_id,o.operation_type,o.operation_schema,o.payload_digest)=(i.org_id,i.operation_id,i.operation_type,i.operation_schema,i.payload_digest)
JOIN org_sync_acknowledgements a ON(a.org_id,a.operation_id,a.review_item_id,a.review_proof_version)=(i.org_id,i.operation_id,i.id,i.proof_version)
JOIN (SELECT c.org_id,c.review_item_id,c.asset_id,c.canonical_operation FROM org_held_costs c
 UNION ALL SELECT f.org_id,f.review_item_id,f.asset_id,f.canonical_operation FROM org_held_fuelings f
 UNION ALL SELECT t.org_id,t.review_item_id,t.asset_id,t.canonical_operation FROM org_trip_orphan_costs t
 UNION ALL SELECT x.org_id,x.review_item_id,f.asset_id,x.canonical_operation FROM org_fueling_change_holds x JOIN org_fuelings f ON(f.org_id,f.id)=(x.org_id,x.fueling_id)
) h ON(h.org_id,h.review_item_id)=(i.org_id,i.id)
JOIN org_assets s ON(s.org_id,s.id)=(h.org_id,h.asset_id)
LEFT JOIN org_sync_review_resolutions z ON(z.org_id,z.review_item_id)=(i.org_id,i.id)
WHERE i.org_id=sqlc.arg(org_id)::text::uuid AND i.id=sqlc.arg(id)::text::uuid AND i.operation_schema=1
AND i.operation_type=ANY(sqlc.arg(operation_types)::text[]);

-- name: HeldCostPerson :one
-- The canonical employee of one record, its name and nothing else.
SELECT COALESCE(org_sync_review_employee_canonical(e.org_id,e.id)::text,'')::text AS employee_id,
 COALESCE((SELECT p.display_name FROM org_employee_profiles p WHERE p.org_id=e.org_id AND p.employee_id=org_sync_review_employee_canonical(e.org_id,e.id)),'')::text AS display_name
FROM org_employee_identities e WHERE e.org_id=sqlc.arg(org_id)::text::uuid AND e.id=sqlc.arg(id)::text::uuid;

-- name: HeldCostReviewer :one
-- The reviewer's own canonical employee; the authority already proved the
-- account, the session and the membership.
SELECT org_sync_review_employee_canonical(m.org_id,m.employee_id)::text AS employee_id FROM org_memberships m
WHERE (m.org_id,m.id,m.account_id,m.state)=(sqlc.arg(org_id)::text::uuid,sqlc.arg(membership_id)::text::uuid,sqlc.arg(account_id)::text::uuid,'ACTIVE');

-- name: HeldCostIdentityTaken :one
-- Another operation already used, or also reserved, the record's identity.
SELECT (EXISTS(SELECT 1 FROM org_fuelings f WHERE f.org_id=sqlc.arg(org_id)::text::uuid AND sqlc.arg(entity_type)::text='fueling' AND f.id=sqlc.arg(entity_id)::text::uuid)
 OR EXISTS(SELECT 1 FROM org_expenses e WHERE e.org_id=sqlc.arg(org_id)::text::uuid AND sqlc.arg(entity_type)::text='expense' AND e.id=sqlc.arg(entity_id)::text::uuid)
 OR EXISTS(SELECT 1 FROM org_held_costs h WHERE (h.org_id,h.entity_type,h.entity_id)=(sqlc.arg(org_id)::text::uuid,sqlc.arg(entity_type)::text,sqlc.arg(entity_id)::text::uuid) AND h.operation_id<>sqlc.arg(operation_id)::text::uuid)
 OR EXISTS(SELECT 1 FROM org_trip_orphan_costs h WHERE (h.org_id,h.entity_type,h.entity_id)=(sqlc.arg(org_id)::text::uuid,sqlc.arg(entity_type)::text,sqlc.arg(entity_id)::text::uuid) AND h.operation_id<>sqlc.arg(operation_id)::text::uuid)
 OR EXISTS(SELECT 1 FROM org_held_fuelings h WHERE h.org_id=sqlc.arg(org_id)::text::uuid AND sqlc.arg(entity_type)::text='fueling' AND h.fueling_id=sqlc.arg(entity_id)::text::uuid AND h.operation_id<>sqlc.arg(operation_id)::text::uuid))::boolean AS taken;

-- name: HeldCostTripLinkable :one
-- The trip rule of the normal intake, without today's membership state: the
-- author may have left after both records were made.
SELECT EXISTS(SELECT 1 FROM org_trips t WHERE (t.org_id,t.id,t.asset_id,t.author_membership_id)=
 (sqlc.arg(org_id)::text::uuid,sqlc.arg(trip_id)::text::uuid,sqlc.arg(asset_id)::text::uuid,sqlc.arg(membership_id)::text::uuid)
 AND t.driver_employee_id=t.author_employee_id AND t.state<>'CANCELLED')::boolean AS linkable;

-- name: LinkAcceptedCostTrip :exec
INSERT INTO org_trip_cost_links(org_id,operation_id,trip_id)
VALUES(sqlc.arg(org_id)::text::uuid,sqlc.arg(operation_id)::text::uuid,sqlc.arg(trip_id)::text::uuid);

-- name: LockHeldCost :one
SELECT operation_type FROM org_sync_review_items WHERE org_id=sqlc.arg(org_id)::text::uuid AND id=sqlc.arg(id)::text::uuid FOR UPDATE;

-- name: HeldCostDecisionReceipt :one
SELECT review_item_id::text AS review_item_id,reviewer_account_id::text AS reviewer_account_id,request_hash,canonical_resolution
FROM org_sync_review_resolutions WHERE org_id=sqlc.arg(org_id)::text::uuid AND id=sqlc.arg(id)::text::uuid;

-- name: InsertHeldCostResolution :exec
INSERT INTO org_sync_review_resolutions(org_id,id,review_item_id,expected_revision,outcome,reason,reviewer_account_id,reviewer_membership_id,reviewer_employee_id,reviewer_session_id,request_hash,resolved_at,entity_revision,reading_id,canonical_resolution)
VALUES(sqlc.arg(org_id)::text::uuid,sqlc.arg(id)::text::uuid,sqlc.arg(review_item_id)::text::uuid,sqlc.arg(expected_revision)::bigint,sqlc.arg(outcome)::text,sqlc.arg(reason)::text,
 sqlc.arg(reviewer_account_id)::text::uuid,sqlc.arg(reviewer_membership_id)::text::uuid,sqlc.arg(reviewer_employee_id)::text::uuid,sqlc.arg(reviewer_session_id)::text::uuid,
 sqlc.arg(request_hash)::text,sqlc.arg(resolved_at)::timestamptz,sqlc.narg(entity_revision)::bigint,NULLIF(sqlc.arg(reading_id)::text,'')::uuid,sqlc.arg(canonical_resolution)::bytea);

-- name: InsertHeldCostEffect :exec
INSERT INTO org_sync_effects(org_id,operation_id,entity_revision) VALUES(sqlc.arg(org_id)::text::uuid,sqlc.arg(operation_id)::text::uuid,1);

-- name: HeldCostNow :one
SELECT clock_timestamp()::timestamptz AS now;
