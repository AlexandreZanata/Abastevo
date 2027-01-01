-- name: ListVehicleTrackers :many
SELECT t.id::text AS id,t.asset_id::text AS asset_id,a.name AS asset_label,t.label,t.provider_code,t.device_code,
       t.expected_seconds,t.revision,t.changed_at,COALESCE(t.connection_id::text,'')::text AS connection_id,
       COALESCE(c.label,'')::text AS connection_label,COALESCE(c.state,'')::text AS connection_state,
       COALESCE(c.revision,0)::bigint AS connection_revision,c.changed_at AS connection_changed,
       ((r.decision='APPROVED' AND (r.expires_at IS NULL OR r.expires_at>statement_timestamp()) AND NOT EXISTS (
          SELECT 1 FROM org_connector_approvals newer
          WHERE newer.org_id=r.org_id AND newer.id=r.id AND newer.revision>r.revision
       )) IS TRUE)::boolean AS approval_current,
       COALESCE(candidate.approval_id,'')::text AS candidate_id,COALESCE(candidate.revision,0)::bigint AS candidate_revision,
       latest.received_at AS last_received_at
FROM org_vehicle_trackers t
JOIN org_assets a ON (a.org_id,a.id)=(t.org_id,t.asset_id)
LEFT JOIN org_connections c ON (c.org_id,c.id)=(t.org_id,t.connection_id)
LEFT JOIN org_connector_approvals r ON (r.org_id,r.id,r.revision)=(c.org_id,c.approval_id,c.approval_revision)
LEFT JOIN LATERAL (
    SELECT max(ready.id::text) AS approval_id,max(ready.revision) AS revision FROM (
        SELECT ar.id,ar.revision FROM org_connector_approvals ar
        WHERE (ar.org_id,ar.resource_id,ar.provider_code)=(t.org_id,t.asset_id,t.provider_code)
          AND ar.kind='TELEMATICS' AND ar.decision='APPROVED' AND ar.credential_ref IS NOT NULL
          AND ar.ready_at<=statement_timestamp() AND (ar.expires_at IS NULL OR ar.expires_at>statement_timestamp())
          AND NOT EXISTS(SELECT 1 FROM org_connector_approvals n
              WHERE n.org_id=ar.org_id AND n.id=ar.id AND n.revision>ar.revision)
        LIMIT 2
    ) ready HAVING count(*)=1
) candidate ON true
LEFT JOIN LATERAL (
    SELECT e.received_at FROM org_telematics_evidence e
    WHERE (e.org_id,e.tracker_id,e.connection_id)=(t.org_id,t.id,t.connection_id)
    ORDER BY e.received_at DESC LIMIT 1
) latest ON true
WHERE t.org_id=sqlc.arg(org_id)::text::uuid AND t.replaced_by IS NULL
  AND (sqlc.arg(after_id)::text='' OR t.id>NULLIF(sqlc.arg(after_id)::text,'')::uuid)
  AND (sqlc.arg(asset_id)::text='' OR t.asset_id=NULLIF(sqlc.arg(asset_id)::text,'')::uuid)
  AND (sqlc.arg(tracker_id)::text='' OR t.id=NULLIF(sqlc.arg(tracker_id)::text,'')::uuid)
ORDER BY t.id LIMIT sqlc.arg(row_limit)::integer;

-- name: LockTrackerVehicle :one
SELECT id::text AS id FROM org_assets
WHERE org_id=sqlc.arg(org_id)::text::uuid AND id=sqlc.arg(asset_id)::text::uuid
  AND kind='VEHICLE' AND state='ACTIVE' FOR SHARE;

-- name: TrackerCandidates :many
SELECT a.id::text AS approval_id,a.revision,COALESCE(c.id::text,'')::text AS connection_id
FROM org_connector_approvals a
LEFT JOIN org_connections c ON (c.org_id,c.approval_id,c.approval_revision)=(a.org_id,a.id,a.revision)
WHERE a.org_id=sqlc.arg(org_id)::text::uuid
  AND a.resource_id=sqlc.arg(asset_id)::text::uuid AND a.provider_code=sqlc.arg(provider_code)::text
  AND a.kind='TELEMATICS' AND a.decision='APPROVED' AND a.credential_ref IS NOT NULL
  AND a.ready_at<=sqlc.arg(as_of)::timestamptz AND (a.expires_at IS NULL OR a.expires_at>sqlc.arg(as_of)::timestamptz)
  AND NOT EXISTS (SELECT 1 FROM org_connector_approvals newer
       WHERE newer.org_id=a.org_id AND newer.id=a.id AND newer.revision>a.revision)
ORDER BY a.id LIMIT 2;

-- name: CreateVehicleTracker :execrows
INSERT INTO org_vehicle_trackers(org_id,id,asset_id,connection_id,label,provider_code,device_code,expected_seconds,revision,changed_at)
VALUES(sqlc.arg(org_id)::text::uuid,sqlc.arg(id)::text::uuid,sqlc.arg(asset_id)::text::uuid,
       NULLIF(sqlc.arg(connection_id)::text,'')::uuid,sqlc.arg(label)::text,sqlc.arg(provider_code)::text,
       sqlc.arg(device_code)::text,sqlc.arg(expected_seconds)::integer,1,sqlc.arg(changed_at)::timestamptz)
ON CONFLICT DO NOTHING;

-- name: EditVehicleTracker :execrows
UPDATE org_vehicle_trackers SET asset_id=sqlc.arg(asset_id)::text::uuid,
   connection_id=NULLIF(sqlc.arg(connection_id)::text,'')::uuid,label=sqlc.arg(label)::text,
   provider_code=sqlc.arg(provider_code)::text,device_code=sqlc.arg(device_code)::text,
   expected_seconds=sqlc.arg(expected_seconds)::integer,revision=revision+1,changed_at=sqlc.arg(changed_at)::timestamptz
WHERE org_id=sqlc.arg(org_id)::text::uuid AND id=sqlc.arg(id)::text::uuid AND revision=sqlc.arg(expected_revision)::bigint;

-- name: RetireVehicleTracker :execrows
UPDATE org_vehicle_trackers SET replaced_by=sqlc.arg(replacement_id)::text::uuid,
    revision=revision+1,changed_at=sqlc.arg(changed_at)::timestamptz
WHERE org_id=sqlc.arg(org_id)::text::uuid AND id=sqlc.arg(id)::text::uuid
  AND revision=sqlc.arg(expected_revision)::bigint AND replaced_by IS NULL;

-- name: ReadVehicleTrackerIdentity :one
SELECT t.id::text AS id,t.device_code,t.connection_id::text AS connection_id,t.provider_code,a.state
FROM org_vehicle_trackers t JOIN org_assets a ON (a.org_id,a.id)=(t.org_id,t.asset_id)
WHERE t.org_id=sqlc.arg(org_id)::text::uuid AND t.asset_id=sqlc.arg(asset_id)::text::uuid
  AND t.connection_id IS NOT NULL AND t.replaced_by IS NULL;
