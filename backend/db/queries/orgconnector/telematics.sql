-- name: AddTelematicsEvidence :execrows
INSERT INTO org_telematics_evidence (org_id,connection_id,batch_id,trip_id,tracking_session_id,
    provider_code,payload_hash,precise,approximate,insufficient,received_at,tracker_id,observed_at)
VALUES(sqlc.arg('org_id')::text::uuid,sqlc.arg('connection_id')::text::uuid,sqlc.arg('batch_id')::text::uuid,
       sqlc.arg('trip_id')::text::uuid,sqlc.arg('session_id')::text::uuid,sqlc.arg('provider_code')::text,
       sqlc.arg('payload_hash')::text,sqlc.arg('precise')::integer,sqlc.arg('approximate')::integer,
       sqlc.arg('insufficient')::integer,sqlc.arg('received_at')::timestamptz,NULLIF(sqlc.arg('tracker_id')::text,'')::uuid,sqlc.arg('observed_at')::timestamptz[])
ON CONFLICT DO NOTHING;

-- name: ReadTelematicsEvidence :one
SELECT provider_code,payload_hash,precise,approximate,insufficient,received_at FROM org_telematics_evidence
WHERE org_id=sqlc.arg('org_id')::text::uuid AND connection_id=sqlc.arg('connection_id')::text::uuid
  AND batch_id=sqlc.arg('batch_id')::text::uuid;

-- name: LockVehicleGPSDriver :one
SELECT m.id::text AS id
FROM org_memberships m
JOIN org_employee_identities e ON (e.org_id,e.id)=(m.org_id,m.employee_id)
WHERE m.org_id=sqlc.arg('org_id')::text::uuid AND m.id=sqlc.arg('membership_id')::text::uuid
  AND m.state='ACTIVE' AND e.state='ACTIVE'
  AND NOT EXISTS (SELECT 1 FROM org_onboarding_commands c
                  WHERE c.org_id=m.org_id AND c.kind='CREATED' AND c.terms_kind='PILOT')
FOR SHARE OF m,e;
