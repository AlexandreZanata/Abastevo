-- name: AssignedAssetKeys :many
-- BR-IDN-028: the assets of one member, now or later, as hand-over keys. An
-- asset counts once; a list of 40 never stops an exit.
SELECT DISTINCT ('ASSET:'||a.asset_id::text)::text AS key FROM org_asset_assignments a
JOIN org_memberships m ON (m.org_id,m.employee_id)=(a.org_id,a.employee_id)
WHERE m.org_id=CAST(sqlc.arg(org_id)::text AS uuid) AND m.id=CAST(sqlc.arg(membership_id)::text AS uuid)
 AND NOT org_asset_assignment_ended(a.valid_from,a.valid_to,now())
ORDER BY 1 LIMIT 40;
