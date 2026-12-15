-- name: ActivationInvitations :one
SELECT count(*) AS issued,count(*) FILTER (WHERE state='ACCEPTED') AS accepted
FROM org_invitations WHERE org_id=sqlc.arg(org_id)::text::uuid;

-- name: ActivationMissions :one
-- Use the immutable first completion recorded by the server. Planned times
-- and later edits to mission snapshots cannot change that instant.
SELECT (SELECT count(*) FROM org_trip_missions m WHERE m.org_id=o.org_id) AS created,
 count(t.mission_id) AS completed,
 COALESCE(floor(extract(epoch FROM (min(t.recorded_at)-o.created_at)))::bigint,-1)::bigint AS elapsed_seconds
FROM organizations o
LEFT JOIN org_trip_mission_transitions t ON t.org_id=o.org_id
 AND t.kind='COMPLETE' AND t.source='TRIP' AND t.to_state='COMPLETED'
WHERE o.org_id=sqlc.arg(org_id)::text::uuid
GROUP BY o.org_id,o.created_at;

-- name: ActivationSync :one
-- The receipt is unique by organization and operation. Retransmits may
-- retrieve the receipt but do not produce additional observations.
SELECT count(*) FILTER (WHERE a.result='ACCEPTED') AS accepted,
 count(*) FILTER (WHERE a.result='REJECTED') AS rejected,
 count(*) FILTER (WHERE a.result='ACCEPTED_FOR_REVIEW') AS sent_to_review,
 count(*) FILTER (WHERE i.id IS NOT NULL AND z.review_item_id IS NULL) AS pending_review
FROM org_sync_operations o
JOIN org_sync_acknowledgements a ON (a.org_id,a.operation_id)=(o.org_id,o.operation_id)
LEFT JOIN org_sync_review_items i ON (i.org_id,i.operation_id,i.id,i.proof_version)=(a.org_id,a.operation_id,a.review_item_id,a.review_proof_version)
LEFT JOIN org_sync_review_resolutions z ON (z.org_id,z.review_item_id)=(i.org_id,i.id)
WHERE o.org_id=sqlc.arg(org_id)::text::uuid AND o.operation_schema=1
 AND o.operation_type=ANY(sqlc.arg(visible_types)::text[]);
