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
FROM org_employee_identities e LEFT JOIN org_driver_profiles p ON p.org_id=e.org_id AND p.employee_id=e.id AND NOT org_driver_licence_expired(p.org_id,p.employee_id,p.created_at,statement_timestamp())
WHERE e.org_id=sqlc.arg(org_id)::text::uuid AND e.id=ANY(sqlc.arg(candidates)::text[]::uuid[]);

-- name: VisibleCompliance :many
-- BR-MAINT-038: the day of the unit where the vehicle or the employee is, and
-- whether an item of the same subject and kind expires later.
SELECT c.id::text AS id, c.subject_kind, c.subject_id::text AS subject_id, c.item_kind,
       c.expiry_day::text AS expiry_day, COALESCE(rule.lead_days,c.lead_days)::integer AS lead_days, c.state, COALESCE(c.document_id::text,'')::text AS document_id,
       c.licence_category, c.skip_reason, c.revision,
       (statement_timestamp() AT TIME ZONE COALESCE(u.time_zone,o.time_zone))::date::text AS today,
       EXISTS(SELECT 1 FROM org_compliance_items n WHERE (n.org_id,n.subject_kind,n.subject_id,n.item_kind)=(c.org_id,c.subject_kind,c.subject_id,c.item_kind)
         AND n.expiry_day>c.expiry_day AND n.state<>'SKIPPED')::boolean AS renewed
FROM org_compliance_items c
JOIN organizations o ON o.org_id=c.org_id
LEFT JOIN LATERAL (
 SELECT (f.result_json->>'lead_days')::integer AS lead_days
 FROM org_f6_commands f
 WHERE f.org_id=c.org_id AND f.scope_kind='maint.plan.save' AND f.result_json ? 'document_kind'
   AND f.result_json->>'document_kind'=c.item_kind
 ORDER BY f.created_at DESC,f.operation_id DESC LIMIT 1
) rule ON c.subject_kind='ASSET'
LEFT JOIN org_asset_unit_periods a ON c.subject_kind='ASSET' AND a.org_id=c.org_id AND a.asset_id=c.subject_id
  AND a.valid_from<=statement_timestamp() AND (a.valid_to IS NULL OR a.valid_to>statement_timestamp())
LEFT JOIN org_employee_profiles e ON c.subject_kind='EMPLOYEE' AND e.org_id=c.org_id AND e.employee_id=c.subject_id
LEFT JOIN org_units u ON u.org_id=c.org_id AND u.id=COALESCE(a.unit_id,e.home_unit_id)
WHERE c.org_id=sqlc.arg(org_id)::text::uuid AND
  (c.subject_kind='ASSET' OR (org_driver_licence_control(sqlc.arg(org_id)::text::uuid)
    AND NOT EXISTS (SELECT 1 FROM org_onboarding_commands t WHERE t.org_id=sqlc.arg(org_id)::text::uuid AND t.kind='CREATED' AND t.terms_kind='PILOT')))
ORDER BY c.expiry_day,c.id;

-- name: SkipCompliance :one
-- BR-MAINT-038: an open expiry that stopped applying. An item that a later
-- expiry renewed is already DONE.
UPDATE org_compliance_items c SET state='SKIPPED',skip_reason=sqlc.arg(reason)::text,revision=c.revision+1,updated_at=clock_timestamp()
WHERE c.org_id=sqlc.arg(org_id)::text::uuid AND c.id=sqlc.arg(id)::text::uuid AND c.revision=sqlc.arg(revision)::bigint AND c.state NOT IN('SKIPPED','DONE')
  AND (c.subject_kind='ASSET' OR org_driver_licence_control(c.org_id))
  AND NOT EXISTS(SELECT 1 FROM org_compliance_items n WHERE (n.org_id,n.subject_kind,n.subject_id,n.item_kind)=(c.org_id,c.subject_kind,c.subject_id,c.item_kind)
    AND n.expiry_day>c.expiry_day AND n.state<>'SKIPPED')
RETURNING c.revision;
