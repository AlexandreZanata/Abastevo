-- name: GetDriverProfile :one
-- EMP-IDN-014: the stored facts beside what decides the answer: the
-- organization's licence control and the time zones of the local day. Expired
-- facts are absent here before the purge runs (BR-PRIV-009).
SELECT e.state AS employee_state,(e.merged_into IS NOT NULL)::boolean AS merged,
 COALESCE(d.revision,0)::bigint AS revision,COALESCE(d.licence_categories,'{}')::text[] AS licence_categories,
 COALESCE(to_char(d.licence_expiry_day,'YYYY-MM-DD'),'')::text AS licence_expiry_day,
 COALESCE(o.time_zone,'')::text AS organization_zone,(u.id IS NOT NULL)::boolean AS has_unit,COALESCE(u.time_zone,'')::text AS unit_zone,
 org_driver_licence_control(e.org_id)::boolean AS control_enabled,clock_timestamp()::timestamptz AS read_at
FROM org_employee_identities e JOIN organizations o ON o.org_id=e.org_id
LEFT JOIN org_employee_profiles p ON(p.org_id,p.employee_id)=(e.org_id,e.id)
LEFT JOIN org_units u ON(u.org_id,u.id)=(p.org_id,p.home_unit_id)
LEFT JOIN org_driver_profiles d ON(d.org_id,d.employee_id)=(e.org_id,e.id) AND NOT org_driver_licence_expired(d.org_id,d.employee_id,d.created_at,clock_timestamp())
WHERE e.org_id=CAST(@org_id::text AS uuid) AND e.id=CAST(@employee_id::text AS uuid);

-- name: InsertDriverProfile :exec
INSERT INTO org_driver_profiles(org_id,employee_id,licence_categories,licence_expiry_day,revision,operation_id)
VALUES(CAST(@org_id::text AS uuid),CAST(@employee_id::text AS uuid),@licence_categories::text[],CAST(NULLIF(@licence_expiry_day::text,'') AS date),1,CAST(@operation_id::text AS uuid));

-- name: ChangeDriverProfile :execrows
UPDATE org_driver_profiles SET licence_categories= @licence_categories::text[],licence_expiry_day=CAST(NULLIF(@licence_expiry_day::text,'') AS date),
 revision=revision+1,operation_id=CAST(@operation_id::text AS uuid)
WHERE org_id=CAST(@org_id::text AS uuid) AND employee_id=CAST(@employee_id::text AS uuid) AND revision= @expected_revision::bigint;

-- name: LockExpiredDriverProfiles :execrows
-- The company, only when something is due there. What is being saved about the
-- person ends before the lock is given, and the deletion reads it.
SELECT o.org_id FROM organizations o WHERE o.org_id=CAST(@org_id::text AS uuid) AND EXISTS(SELECT 1 FROM org_driver_profiles d
 WHERE d.org_id=o.org_id AND org_driver_licence_expired(d.org_id,d.employee_id,d.created_at,clock_timestamp())) FOR UPDATE OF o;

-- name: DeleteExpiredDriverProfiles :execrows
-- BR-IDN-040: one person, or the whole company with an empty employee.
DELETE FROM org_driver_profiles d WHERE d.org_id=CAST(@org_id::text AS uuid) AND (@employee_id::text='' OR d.employee_id=CAST(NULLIF(@employee_id::text,'') AS uuid))
 AND org_driver_licence_expired(d.org_id,d.employee_id,d.created_at,clock_timestamp());
