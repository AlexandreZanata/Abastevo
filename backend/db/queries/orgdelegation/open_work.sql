-- name: LiveDelegationKeys :many
-- BR-IDN-028: what one member lent or received and nobody ended, as hand-over
-- keys. A list of 40 never stops an exit.
SELECT ('DELEGATION:'||g.id::text)::text AS key FROM org_delegations g
WHERE g.org_id=CAST(sqlc.arg(org_id)::text AS uuid) AND CAST(sqlc.arg(membership_id)::text AS uuid) IN (g.delegator_membership_id,g.delegate_membership_id)
 AND g.ended_at IS NULL AND g.valid_to>now()
ORDER BY g.id LIMIT 40;
