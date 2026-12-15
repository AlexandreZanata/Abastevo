-- name: OwnTripFieldReview :many
-- The submitter owns the field decision even when a supervisor started
-- the trip. Later AMEND segments belong to the office workflow.
SELECT e.sequence, e.kind, e.revision, e.state, e.reason,
       e.actor_membership_id::text AS actor_membership_id,
       e.actor_employee_id::text AS actor_employee_id,
       e.operation_id::text AS operation_id, e.recorded_at
FROM org_trip_review_entries s
JOIN org_trip_review_entries e ON (e.org_id, e.trip_id) = (s.org_id, s.trip_id)
WHERE s.org_id = CAST(sqlc.arg(org_id)::text AS uuid)
  AND s.trip_id = CAST(sqlc.arg(trip_id)::text AS uuid)
  AND s.sequence = 1 AND s.kind = 'SUBMIT'
  AND s.actor_membership_id = CAST(sqlc.arg(member_id)::text AS uuid)
  AND NOT EXISTS (
    SELECT 1 FROM org_trip_review_entries a
    WHERE (a.org_id, a.trip_id) = (s.org_id, s.trip_id)
      AND a.kind = 'AMEND' AND a.sequence <= e.sequence
  )
ORDER BY e.sequence;
