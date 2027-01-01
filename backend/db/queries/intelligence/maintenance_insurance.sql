-- name: MaintenancePolicies :many
-- Never project incident information as part of a plain policy read.
SELECT p.id::text AS policy_id,p.policy_number,p.insurer_name,p.asset_ids_json::text AS assets,
 p.valid_from::text AS valid_from,p.expiry_day::text AS expiry_day,p.state,
 (statement_timestamp() AT TIME ZONE o.time_zone)::date::text AS today
FROM org_insurance_policies p JOIN organizations o USING(org_id)
WHERE p.org_id=sqlc.arg(org_id)::text::uuid
ORDER BY p.expiry_day,p.id;

-- name: CoveredIncidents :many
-- Incident dates belong to the recorded entry zone. One query serves both
-- the picker and the write-side coverage check. Claim receipts are keyed by
-- incident so a later incident cannot overwrite an earlier decision.
WITH latest AS (
 SELECT DISTINCT ON (entity_id) entity_id, result_json
 FROM org_f6_commands
 WHERE org_id=sqlc.arg(org_id)::text::uuid AND scope_kind='maint.plan.save'
   AND result_json ? 'insurance_claim'
   AND (sqlc.arg(incident)::text='' OR entity_id::text=sqlc.arg(incident)::text)
 ORDER BY entity_id,created_at DESC,operation_id DESC
)
SELECT p.id::text AS policy_id,i.id::text AS incident_id,i.asset_id::text AS asset_id,
 (i.occurred_at AT TIME ZONE i.entry_zone)::date::text AS day,
 COALESCE(latest.result_json->>'claim_state','NONE')::text AS claim_state,
 COALESCE(latest.result_json->>'insurance_claim','')::text AS claim
FROM org_insurance_policies p
JOIN org_incident_reports i ON i.org_id=p.org_id AND p.asset_ids_json ? i.asset_id::text
 AND (i.occurred_at AT TIME ZONE i.entry_zone)::date BETWEEN p.valid_from AND p.expiry_day
LEFT JOIN latest ON latest.entity_id=i.id
WHERE p.org_id=sqlc.arg(org_id)::text::uuid AND p.state<>'CANCELLED'
 AND (sqlc.arg(incident)::text='' OR i.id::text=sqlc.arg(incident)::text)
 AND (latest.entity_id IS NULL OR latest.result_json->>'policy_id'=p.id::text)
ORDER BY i.occurred_at DESC,i.id,p.id;
