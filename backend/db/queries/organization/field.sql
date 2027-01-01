-- name: LatestFieldGPS :one
-- Select the most recent decision before testing validity. Expiration and
-- revocation never fall back to any previous approval.
WITH latest AS (
 SELECT policy_revision,issued_at,expires_at FROM org_field_gps_decisions
 WHERE org_id=CAST(@org_id::text AS uuid)
 ORDER BY revision DESC LIMIT 1
), current_policy AS (
 SELECT revision,policy,notice_in_force_at FROM org_tracking_policies
 WHERE org_id=CAST(@org_id::text AS uuid) AND effective_at<=clock_timestamp()
 ORDER BY revision DESC LIMIT 1
)
SELECT l.issued_at,l.expires_at,l.policy_revision,
 COALESCE(l.policy_revision=p.revision AND p.policy<>'OFF' AND p.notice_in_force_at<=clock_timestamp()
  AND l.expires_at>clock_timestamp(),false)::boolean AS allowed,
 LEAST(l.expires_at,clock_timestamp()+interval '5 minutes')::timestamptz AS lease_end
FROM latest l LEFT JOIN current_policy p ON true;
