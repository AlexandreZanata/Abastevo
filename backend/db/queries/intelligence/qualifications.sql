-- name: LockQualification :exec
SELECT pg_advisory_xact_lock(hashtextextended('qualification:'||sqlc.arg(org_id)::text||':'||sqlc.arg(asset)::text,0));

-- name: QualificationForLoad :one
SELECT COALESCE((SELECT (c.result_json->'qualification')::text FROM org_f6_commands c
 WHERE c.org_id=o.org_id AND c.scope_kind='maint.plan.save' AND c.entity_id=NULLIF(sqlc.arg(asset)::text,'')::uuid
 AND c.result_json->'qualification'->>'load_kind'=sqlc.arg(load_kind)::text
 ORDER BY (c.result_json->'qualification'->>'revision')::bigint DESC LIMIT 1),'')::text AS policy,
 (org_driver_licence_control(o.org_id) AND NOT EXISTS(SELECT 1 FROM org_onboarding_commands c WHERE c.org_id=o.org_id AND c.kind='CREATED' AND c.terms_kind='PILOT'))::boolean AS enabled,
 COALESCE((sqlc.arg(starts)::timestamptz AT TIME ZONE o.time_zone)::date::text,'')::text AS start_day,
 COALESCE(((sqlc.arg(ends)::timestamptz - INTERVAL '1 microsecond') AT TIME ZONE o.time_zone)::date::text,'')::text AS end_day
FROM organizations o WHERE o.org_id=sqlc.arg(org_id)::text::uuid;

-- name: CandidateCredentials :many
SELECT e.id::text AS employee,COALESCE(p.licence_expiry_day::text,'')::text AS expiry,COALESCE(p.licence_categories,ARRAY[]::text[])::text[] AS categories,
 COALESCE((SELECT jsonb_object_agg(training.code, training.expiry)::text FROM (
   SELECT DISTINCT ON(c.item_kind) substring(c.item_kind,10)::text AS code,c.expiry_day::text AS expiry
   FROM org_compliance_items c
   WHERE c.org_id=e.org_id AND c.subject_id=e.id AND c.subject_kind='EMPLOYEE'
     AND c.item_kind=ANY(sqlc.arg(course_keys)::text[]) AND c.state NOT IN('SKIPPED','DONE')
   ORDER BY c.item_kind,c.created_at DESC,c.id DESC
 ) training),'{}')::text AS courses
FROM org_employee_identities e LEFT JOIN org_driver_profiles p ON p.org_id=e.org_id AND p.employee_id=e.id
WHERE e.org_id=sqlc.arg(org_id)::text::uuid AND e.id=ANY(sqlc.arg(candidates)::text[]::uuid[]);

-- name: VisibleCompliance :many
SELECT c.id::text AS id, c.subject_kind, c.subject_id::text AS subject_id, c.item_kind,
       c.expiry_day::text AS expiry_day, c.lead_days, c.state, COALESCE(c.document_id::text,'')::text AS document_id,
       c.licence_category, c.revision
FROM org_compliance_items c
WHERE c.org_id=sqlc.arg(org_id)::text::uuid AND
  (c.subject_kind='ASSET' OR (org_driver_licence_control(sqlc.arg(org_id)::text::uuid)
    AND NOT EXISTS (SELECT 1 FROM org_onboarding_commands o WHERE o.org_id=sqlc.arg(org_id)::text::uuid AND o.kind='CREATED' AND o.terms_kind='PILOT')))
ORDER BY c.expiry_day,c.id;
