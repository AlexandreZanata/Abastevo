-- name: ChecklistRunOperation :one
-- The operation already holding a run identity (EMP-CHECK-002).
SELECT operation_id::text AS operation_id FROM org_checklist_runs
WHERE org_id=CAST(sqlc.arg(org_id)::text AS uuid) AND id=CAST(sqlc.arg(id)::text AS uuid);

-- name: ChecklistVersionStamps :many
SELECT version,published_at FROM org_checklist_template_versions
WHERE org_id=CAST(sqlc.arg(org_id)::text AS uuid) AND template_id=CAST(sqlc.arg(template_id)::text AS uuid) ORDER BY version;

-- name: ChecklistPolicyHistory :many
SELECT revision,mode,validity_seconds,effective_at FROM org_checklist_policy_revisions
WHERE org_id=CAST(sqlc.arg(org_id)::text AS uuid) AND template_id=CAST(sqlc.arg(template_id)::text AS uuid) ORDER BY revision;

-- name: InsertChecklistRun :exec
INSERT INTO org_checklist_runs(org_id,id,operation_id,payload_digest,asset_id,unit_id,cost_centre_id,context,template_id,template_version,policy_revision,
 server_policy_revision,started_at,occurred_at,occurred_submicro,entry_zone,device_offset_seconds,device_outcome,recheck_outcome,outcome,outcome_differs,
 template_superseded,acknowledged,author_account_id,author_membership_id,author_employee_id,enrollment_id,revision)
VALUES(CAST(sqlc.arg(org_id)::text AS uuid),CAST(sqlc.arg(id)::text AS uuid),CAST(sqlc.arg(operation_id)::text AS uuid),sqlc.arg(payload_digest)::text,
 CAST(sqlc.arg(asset_id)::text AS uuid),CAST(sqlc.narg(unit_id)::text AS uuid),CAST(sqlc.narg(cost_centre_id)::text AS uuid),sqlc.arg(context)::text,
 CAST(sqlc.arg(template_id)::text AS uuid),sqlc.arg(template_version)::int,sqlc.arg(policy_revision)::int,sqlc.arg(server_policy_revision)::int,
 sqlc.arg(started_at)::timestamptz,sqlc.arg(occurred_at)::timestamptz,sqlc.arg(occurred_submicro)::smallint,sqlc.arg(entry_zone)::text,
 sqlc.arg(device_offset_seconds)::bigint,sqlc.arg(device_outcome)::text,sqlc.arg(recheck_outcome)::text,sqlc.arg(recheck_outcome)::text,
 sqlc.arg(outcome_differs)::boolean,sqlc.arg(template_superseded)::boolean,sqlc.arg(acknowledged)::boolean,CAST(sqlc.arg(author_account_id)::text AS uuid),
 CAST(sqlc.arg(author_membership_id)::text AS uuid),CAST(sqlc.arg(author_employee_id)::text AS uuid),CAST(sqlc.arg(enrollment_id)::text AS uuid),1);

-- name: InsertChecklistRunAnswerWithoutPhoto :exec
-- Answers without a manifest retain the original pre-evidence projection.
INSERT INTO org_checklist_run_answers(org_id,run_id,template_id,template_version,position,answer,note,photo,damage_id,known_run_id)
VALUES(CAST(sqlc.arg(org_id)::text AS uuid),CAST(sqlc.arg(run_id)::text AS uuid),CAST(sqlc.arg(template_id)::text AS uuid),sqlc.arg(template_version)::int,
 sqlc.arg(position)::int,sqlc.arg(answer)::text,sqlc.narg(note)::text,false,
 CAST(sqlc.narg(damage_id)::text AS uuid),CAST(sqlc.narg(known_run_id)::text AS uuid));

-- name: InsertChecklistRunAnswer :exec
INSERT INTO org_checklist_run_answers(org_id,run_id,template_id,template_version,position,answer,note,photo,photo_document_id,photo_sha256,photo_bytes,damage_id,known_run_id)
VALUES(CAST(sqlc.arg(org_id)::text AS uuid),CAST(sqlc.arg(run_id)::text AS uuid),CAST(sqlc.arg(template_id)::text AS uuid),sqlc.arg(template_version)::int,
 sqlc.arg(position)::int,sqlc.arg(answer)::text,sqlc.narg(note)::text,sqlc.arg(photo)::bool,
 CAST(sqlc.narg(photo_document_id)::text AS uuid),sqlc.narg(photo_sha256)::text,sqlc.narg(photo_bytes)::bigint,
 CAST(sqlc.narg(damage_id)::text AS uuid),CAST(sqlc.narg(known_run_id)::text AS uuid));

-- name: LookupKnownChecklistDamage :one
-- Reads the referenced answer, run and item metadata without locking joined immutable tables (BR-CHECK-009).
SELECT i.id::text AS damage_id,i.asset_id::text AS asset_id,
 r.template_id::text AS template_id,r.template_version,ti.label AS item_label,a.answer
FROM org_checklist_run_answers a
JOIN org_checklist_runs r ON (r.org_id,r.id)=(a.org_id,a.run_id)
JOIN org_checklist_template_items ti ON (ti.org_id,ti.template_id,ti.version,ti.position)=(a.org_id,a.template_id,a.template_version,a.position)
JOIN org_incident_reports i ON (i.org_id,i.id)=(a.org_id,a.damage_id)
WHERE a.org_id=CAST(sqlc.arg(org_id)::text AS uuid)
 AND a.run_id=CAST(sqlc.arg(run_id)::text AS uuid)
 AND a.position=sqlc.arg(position)::int
 AND i.report_type='DAMAGE';

-- name: LockChecklistDamageState :one
-- Locks only the mutable damage report row so concurrent dismissal cannot race reuse (BR-CHECK-009).
SELECT state AS damage_state FROM org_incident_reports
WHERE org_id=CAST(sqlc.arg(org_id)::text AS uuid)
 AND id=CAST(sqlc.arg(id)::text AS uuid)
 AND report_type='DAMAGE'
FOR UPDATE;

-- name: InsertChecklistDamageReport :exec
-- Creates one non-blocking DAMAGE report linked atomically to its checklist answer (BR-CHECK-009).
INSERT INTO org_incident_reports(org_id,id,operation_id,payload_digest,report_type,incident_kind,asset_id,unit_id,cost_centre_id,trip_id,description,location,blocks_use,
 reporter_account_id,reporter_membership_id,reporter_employee_id,enrollment_id,occurred_at,occurred_submicro,entry_zone,device_offset_seconds,state,revision,
 checklist_run_id,checklist_position)
VALUES(CAST(sqlc.arg(org_id)::text AS uuid),CAST(sqlc.arg(id)::text AS uuid),CAST(sqlc.arg(operation_id)::text AS uuid),sqlc.arg(payload_digest)::text,
 'DAMAGE',NULL,CAST(sqlc.arg(asset_id)::text AS uuid),CAST(sqlc.narg(unit_id)::text AS uuid),CAST(sqlc.narg(cost_centre_id)::text AS uuid),NULL,
 sqlc.arg(description)::text,NULL,false,
 CAST(sqlc.arg(reporter_account_id)::text AS uuid),CAST(sqlc.arg(reporter_membership_id)::text AS uuid),CAST(sqlc.arg(reporter_employee_id)::text AS uuid),
 CAST(sqlc.arg(enrollment_id)::text AS uuid),sqlc.arg(occurred_at)::timestamptz,sqlc.arg(occurred_submicro)::smallint,sqlc.arg(entry_zone)::text,
 sqlc.arg(device_offset_seconds)::bigint,'REPORTED',1,
 CAST(sqlc.arg(checklist_run_id)::text AS uuid),sqlc.arg(checklist_position)::int);

-- name: GetChecklistRun :one
SELECT r.id::text AS id,r.operation_id::text AS operation_id,r.payload_digest,r.asset_id::text AS asset_id,COALESCE(r.unit_id::text,'')::text AS unit_id,
 COALESCE(r.cost_centre_id::text,'')::text AS cost_centre_id,r.context,r.template_id::text AS template_id,r.template_version,r.policy_revision,r.server_policy_revision,
 r.started_at,r.occurred_at,r.occurred_submicro,r.entry_zone,r.device_offset_seconds,r.device_outcome,r.recheck_outcome,r.outcome,r.outcome_differs,
 r.template_superseded,r.acknowledged,r.author_account_id::text AS author_account_id,r.author_membership_id::text AS author_membership_id,
 r.author_employee_id::text AS author_employee_id,r.enrollment_id::text AS enrollment_id,r.received_at,r.revision,
 COALESCE(l.actor_membership_id::text,'')::text AS released_by,l.recorded_at AS released_at
FROM org_checklist_runs r LEFT JOIN org_checklist_run_releases l ON(l.org_id,l.run_id)=(r.org_id,r.id)
WHERE r.org_id=CAST(sqlc.arg(org_id)::text AS uuid) AND r.id=CAST(sqlc.arg(id)::text AS uuid);

-- name: ChecklistRunAnswers :many
SELECT a.position,a.answer,a.note,a.photo,i.critical,
 COALESCE(a.damage_id::text,'')::text AS damage_id,
 COALESCE(a.known_run_id::text,'')::text AS known_run_id
FROM org_checklist_run_answers a
JOIN org_checklist_template_items i ON(i.org_id,i.template_id,i.version,i.position)=(a.org_id,a.template_id,a.template_version,a.position)
WHERE a.org_id=CAST(sqlc.arg(org_id)::text AS uuid) AND a.run_id=CAST(sqlc.arg(run_id)::text AS uuid) ORDER BY a.position;

-- name: ChecklistRunPhotos :many
-- Load all declared manifests together, only for runs with photo answers.
SELECT a.position,COALESCE(a.photo_document_id::text,'')::text AS photo_document_id,
 COALESCE(a.photo_sha256,'')::text AS photo_sha256, COALESCE(a.photo_bytes,0)::bigint AS photo_bytes,
 EXISTS(SELECT 1 FROM org_document_links l JOIN org_documents d ON (d.org_id,d.id)=(l.org_id,l.document_id)
   WHERE l.org_id=a.org_id AND l.checklist_photo_id=a.photo_document_id AND d.storage_state='STORED') AS stored
 FROM org_checklist_run_answers a
WHERE a.org_id=CAST(sqlc.arg(org_id)::text AS uuid) AND a.run_id=CAST(sqlc.arg(run_id)::text AS uuid) AND a.photo ORDER BY a.position;

-- name: ChecklistRunForUpdate :one
-- A release serializes on the run row (B-BR-EMP-442).
SELECT id::text AS id,asset_id::text AS asset_id,outcome,revision,author_account_id::text AS author_account_id,
 author_membership_id::text AS author_membership_id,author_employee_id::text AS author_employee_id
FROM org_checklist_runs WHERE org_id=CAST(sqlc.arg(org_id)::text AS uuid) AND id=CAST(sqlc.arg(id)::text AS uuid) FOR UPDATE;

-- name: ChecklistRunReleaseByOperation :one
SELECT run_id::text AS run_id,actor_account_id::text AS actor_account_id,request_hash,recorded_at
FROM org_checklist_run_releases WHERE org_id=CAST(sqlc.arg(org_id)::text AS uuid) AND operation_id=CAST(sqlc.arg(operation_id)::text AS uuid);

-- name: InsertChecklistRunRelease :exec
INSERT INTO org_checklist_run_releases(org_id,run_id,revision,reason,actor_account_id,actor_membership_id,actor_employee_id,operation_id,request_hash)
VALUES(CAST(sqlc.arg(org_id)::text AS uuid),CAST(sqlc.arg(run_id)::text AS uuid),2,sqlc.arg(reason)::text,CAST(sqlc.arg(actor_account_id)::text AS uuid),
 CAST(sqlc.arg(actor_membership_id)::text AS uuid),CAST(sqlc.arg(actor_employee_id)::text AS uuid),CAST(sqlc.arg(operation_id)::text AS uuid),sqlc.arg(request_hash)::text);

-- name: ChecklistBlockingRuns :many
-- EDR-285: the BLOCKING runs of an asset whose period (declared completion
-- until the release) contains the instant.
SELECT r.id::text AS id,r.occurred_at,l.recorded_at AS released_at FROM org_checklist_runs r
LEFT JOIN org_checklist_run_releases l ON(l.org_id,l.run_id)=(r.org_id,r.id)
WHERE r.org_id=CAST(sqlc.arg(org_id)::text AS uuid) AND r.asset_id=CAST(sqlc.arg(asset_id)::text AS uuid) AND r.recheck_outcome='BLOCKING'
 AND r.occurred_at<=sqlc.arg(at)::timestamptz AND(l.recorded_at IS NULL OR sqlc.arg(at)::timestamptz<l.recorded_at)
ORDER BY r.occurred_at,r.id;

-- name: ListChecklistRunQueue :many
-- EMP-CHECK-004 (EDR-328): the organization's runs in queue order after the
-- given key: the current outcome BLOCKING, then a disagreement held for
-- review, then every other run; the newest declared completion first; then
-- the identifier. Only the runs within the member's reach (B-BR-EMP-700).
-- Limit the authorized keys first. Only issue positions, never answer
-- notes or photos, are part of the queue. Positions are positive and
-- unique per run, so count = last position proves there are no gaps.
WITH prioritized AS (
 SELECT org_id,id,occurred_at,CASE WHEN outcome='BLOCKING' THEN 0 WHEN outcome_differs THEN 1 ELSE 2 END AS queue_group
 FROM org_checklist_runs WHERE org_id=CAST(sqlc.arg(org_id)::text AS uuid)
  AND(sqlc.arg(reach_all)::boolean OR unit_id=ANY(sqlc.arg(reach_units)::text[]::uuid[]) OR cost_centre_id=ANY(sqlc.arg(reach_cost_centres)::text[]::uuid[]) OR asset_id=ANY(sqlc.arg(reach_assets)::text[]::uuid[]))
), page AS (
 SELECT r.org_id,r.id,r.occurred_at,r.queue_group FROM prioritized r
 WHERE sqlc.arg(after_id)::text='' OR r.queue_group>sqlc.arg(after_group)::int
  OR(r.queue_group=sqlc.arg(after_group)::int AND(r.occurred_at<sqlc.arg(after_at)::timestamptz
   OR(r.occurred_at=sqlc.arg(after_at)::timestamptz AND r.id>CAST(NULLIF(sqlc.arg(after_id)::text,'') AS uuid))))
 ORDER BY r.queue_group,r.occurred_at DESC,r.id LIMIT sqlc.arg(row_limit)::int
)
SELECT r.id::text AS id,r.asset_id::text AS asset_id,r.context,r.template_id::text AS template_id,r.template_version,
 r.policy_revision,r.server_policy_revision,r.started_at,r.occurred_at,r.occurred_submicro,r.device_outcome,r.recheck_outcome,
 r.outcome,r.outcome_differs,r.template_superseded,r.acknowledged,r.received_at,r.revision,
 COALESCE(l.actor_membership_id::text,'')::text AS released_by,l.recorded_at AS released_at,
 flags.answer_count,flags.last_position,flags.issues,flags.critical
FROM page p
JOIN org_checklist_runs r ON (r.org_id,r.id)=(p.org_id,p.id)
LEFT JOIN org_checklist_run_releases l ON (l.org_id,l.run_id)=(r.org_id,r.id)
CROSS JOIN LATERAL (
 SELECT COUNT(*)::int AS answer_count,COALESCE(MAX(a.position),0)::int AS last_position,
  COALESCE(array_agg(a.position ORDER BY a.position) FILTER (WHERE a.answer='NOT_OK'),'{}')::int[] AS issues,
  COALESCE(array_agg(a.position ORDER BY a.position) FILTER (WHERE a.answer='NOT_OK' AND i.critical),'{}')::int[] AS critical
 FROM org_checklist_run_answers a
 JOIN org_checklist_template_items i ON (i.org_id,i.template_id,i.version,i.position)=(a.org_id,a.template_id,a.template_version,a.position)
 WHERE (a.org_id,a.run_id)=(r.org_id,r.id)
) flags
ORDER BY p.queue_group,p.occurred_at DESC,p.id;

-- name: ChecklistRunGateFacts :one
-- EMP-TRIP-019 (EDR-334): a run as a trip boundary reads it, with the
-- recording of its release; no row lock (the caller holds the root lock).
SELECT r.id::text AS id,r.asset_id::text AS asset_id,r.context,r.template_id::text AS template_id,r.author_membership_id::text AS author_membership_id,
 r.occurred_at,r.occurred_submicro,r.recheck_outcome,l.recorded_at AS released_at
FROM org_checklist_runs r LEFT JOIN org_checklist_run_releases l ON(l.org_id,l.run_id)=(r.org_id,r.id)
WHERE r.org_id=CAST(sqlc.arg(org_id)::text AS uuid) AND r.id=CAST(sqlc.arg(id)::text AS uuid);

-- name: ChecklistPhotoAuthor :one
SELECT r.author_membership_id::text AS author FROM org_checklist_run_answers a
JOIN org_checklist_runs r ON (r.org_id,r.id)=(a.org_id,a.run_id)
WHERE a.org_id=CAST(sqlc.arg(org_id)::text AS uuid) AND a.photo_document_id=CAST(sqlc.arg(id)::text AS uuid);

-- name: CompareReturnedChecklist :many
-- Only the exact two runs bound to one trip. A repeated label never establishes identity.
WITH compared AS (
 SELECT l.context,a.position,i.label,a.answer,count(*) OVER (PARTITION BY l.context,i.label) AS occurrences
 FROM org_trip_checklist_links t
 JOIN org_trip_checklist_links l ON (l.org_id,l.trip_id)=(t.org_id,t.trip_id)
 JOIN org_checklist_runs r ON (r.org_id,r.id)=(l.org_id,l.run_id)
 JOIN org_checklist_run_answers a ON (a.org_id,a.run_id)=(r.org_id,r.id)
 JOIN org_checklist_template_items i ON (i.org_id,i.template_id,i.version,i.position)=(a.org_id,a.template_id,a.template_version,a.position)
 WHERE t.org_id=CAST(sqlc.arg(org_id)::text AS uuid) AND t.run_id=CAST(sqlc.arg(run_id)::text AS uuid)
 AND t.context='RETURN' AND r.asset_id=CAST(sqlc.arg(asset_id)::text AS uuid)
)
SELECT b.position,b.label,
 CASE WHEN b.answer='OK' AND d.answer='NOT_OK' THEN 'CLEARED'
      WHEN d.answer='NOT_OK' THEN 'PREVIOUS' WHEN d.answer='OK' THEN 'NEW' ELSE 'UNKNOWN' END::text AS condition
FROM compared b LEFT JOIN compared d ON d.context='DEPARTURE' AND d.label=b.label AND b.occurrences=1 AND d.occurrences=1
WHERE b.context='RETURN' AND (b.answer='NOT_OK' OR (b.answer='OK' AND d.answer='NOT_OK')) ORDER BY b.position;
