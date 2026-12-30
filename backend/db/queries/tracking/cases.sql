-- name: CurrentAlertCase :one
SELECT coalesce(c.revision,1)::bigint AS revision,coalesce(c.status,'OPEN')::text AS status,
       coalesce(c.owner_membership_id::text,'')::text AS owner,c.due_at,clock_timestamp()::timestamptz AS observed
FROM org_tracking_alerts a
LEFT JOIN LATERAL (SELECT revision,status,owner_membership_id,due_at FROM org_tracking_alert_cases
 WHERE org_id=a.org_id AND alert_id=a.id ORDER BY revision DESC LIMIT 1) c ON true
WHERE a.org_id=CAST(sqlc.arg('org_id')::text AS uuid) AND a.id=CAST(@alert::text AS uuid) AND NOT a.late_suppressed;

-- name: RecordCaseDecision :execrows
INSERT INTO org_tracking_alert_cases(org_id,alert_id,revision,operation_id,actor_membership_id,owner_membership_id,action,status,note,due_at)
VALUES(CAST(sqlc.arg('org_id')::text AS uuid),CAST(@alert::text AS uuid),@revision,
       CAST(@operation::text AS uuid),CAST(@actor::text AS uuid),CAST(@owner::text AS uuid),@action,@status,@note,@due_at)
ON CONFLICT(org_id,alert_id,revision) DO NOTHING;

-- name: CaseHistory :many
SELECT revision,status,action,note,recorded_at,due_at,actor_membership_id::text AS actor,owner_membership_id::text AS owner
FROM org_tracking_alert_cases
WHERE org_id=CAST(sqlc.arg('org_id')::text AS uuid) AND alert_id=CAST(@alert::text AS uuid)
 AND (@before::bigint=0 OR revision < @before::bigint)
ORDER BY revision DESC LIMIT 20;

-- name: CaseQueue :many
-- Latest decisions remain discoverable after an alert leaves the live window.
SELECT c.alert_id::text AS alert,a.kind,a.trip_id::text AS trip,c.revision,c.status,c.due_at,c.owner_membership_id::text AS owner
FROM org_tracking_alert_cases c
JOIN org_tracking_alerts a ON a.org_id=c.org_id AND a.id=c.alert_id
WHERE c.org_id=CAST(sqlc.arg('org_id')::text AS uuid) AND c.alert_id > CAST(@after_id::text AS uuid)
 AND NOT a.late_suppressed AND (c.status='RESOLVED') = @closed::boolean
 AND NOT EXISTS(SELECT 1 FROM org_tracking_alert_cases newer WHERE newer.org_id=c.org_id AND newer.alert_id=c.alert_id AND newer.revision>c.revision)
ORDER BY c.alert_id LIMIT 21;
