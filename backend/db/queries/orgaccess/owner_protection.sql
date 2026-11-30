-- BR-AUTH-016 fact, never authorization: a live organization-wide OWNER period
-- of the membership at database time, whatever its membership/account state.
-- name: MembershipHoldsOwner :one
SELECT EXISTS(SELECT 1 FROM org_role_assignments r
 WHERE r.org_id=CAST(@org_id::text AS uuid) AND r.membership_id=CAST(@membership_id::text AS uuid)
  AND r.role='OWNER' AND r.scope_type='ORG' AND r.scope_target=r.org_id
  AND r.valid_from<=clock_timestamp() AND (r.valid_to IS NULL OR r.valid_to>clock_timestamp())
  AND (r.ended_at IS NULL OR r.ended_at>clock_timestamp()))::boolean AS held;
