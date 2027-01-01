-- name: GuardedPolicy :one
-- When a legacy editor omits the limit, retain the preceding version's value.
INSERT INTO org_tracking_policies(org_id,revision,policy,notice_version,notice_in_force_at,stationary_hours)
VALUES(CAST(sqlc.arg('org_id')::text AS uuid),sqlc.arg('revision')::bigint,@policy::text,@notice::text,@notice_from::timestamptz,
 COALESCE(NULLIF(@hours::smallint,-1),
  (SELECT p.stationary_hours FROM org_tracking_policies p
   WHERE p.org_id=CAST(sqlc.arg('org_id')::text AS uuid) AND p.revision = sqlc.arg('revision')::bigint-1),4))
RETURNING effective_at;

-- name: StationaryLimit :one
SELECT stationary_hours FROM org_tracking_policies
WHERE org_id=CAST(sqlc.arg('org_id')::text AS uuid) AND revision = sqlc.arg('revision')::bigint;

-- name: ExpectedWithoutRecording :many
-- A stored session owns its policy. Without one, use the policy at intake,
-- never a later change. An absent attempt has no inferred permission failure.
SELECT t.id::text AS trip,
 coalesce(nullif(a.fleet_number,''),nullif(a.plate,''),a.name,'')::text AS asset_label,
 coalesce(u.name,'')::text AS unit_label,
 coalesce(last_step.cause,'NOT_STARTED')::text AS reason
FROM org_trips t
LEFT JOIN org_assets a ON (a.org_id,a.id)=(t.org_id,t.asset_id)
LEFT JOIN org_units u ON (u.org_id,u.id)=(t.org_id,t.unit_id)
LEFT JOIN org_tracking_sessions s ON (s.org_id,s.trip_id)=(t.org_id,t.id)
LEFT JOIN LATERAL (
 SELECT tr.state,tr.cause FROM org_tracking_transitions tr
 WHERE tr.org_id=s.org_id AND tr.session_id=s.id ORDER BY tr.seq DESC LIMIT 1
) last_step ON TRUE
WHERE t.org_id=CAST(sqlc.arg('org_id')::text AS uuid)
 AND t.state='IN_PROGRESS' AND t.id>CAST(@after_id::text AS uuid)
 AND (@unit::text='' OR t.unit_id=NULLIF(@unit::text,'')::uuid)
 AND coalesce(s.policy,(SELECT p.policy FROM org_tracking_policy_in_force(t.org_id,t.received_at) p))='EXPECTED'
 AND (s.id IS NULL OR last_step.state IN ('NOT_STARTED','SUSPENDED','INTERRUPTED','ENDED'))
ORDER BY t.id LIMIT @page_size;
