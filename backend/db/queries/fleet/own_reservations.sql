-- name: DriverReservations :many
SELECT id::text AS id, starts_at, ends_at, state, no_show_tolerance, (confirmed_at IS NOT NULL)::boolean AS confirmed,
 ended_at, COALESCE(ended_by<>requested_by,false)::boolean AS cancelled_by_other
FROM org_asset_reservations
WHERE org_id=sqlc.arg(org_id)::text::uuid AND asset_id=sqlc.arg(asset_id)::text::uuid
 AND employee_id=sqlc.arg(employee_id)::text::uuid AND requested_by=sqlc.arg(account_id)::text::uuid AND mission_id IS NULL
 AND tstzrange(starts_at,ends_at,'[)') && tstzrange(sqlc.arg(starts_at)::timestamptz,sqlc.arg(ends_at)::timestamptz,'[)')
ORDER BY starts_at,id LIMIT 101;

-- name: DriverBusyWindows :many
-- Deliberately no purpose, people, reason, status, reservation id or block id.
SELECT starts_at,ends_at FROM (
 SELECT GREATEST(starts_at,sqlc.arg(starts_at)::timestamptz)::timestamptz AS starts_at,
 LEAST(ends_at,sqlc.arg(ends_at)::timestamptz)::timestamptz AS ends_at
 FROM org_asset_reservations
 WHERE org_id=sqlc.arg(org_id)::text::uuid AND asset_id=sqlc.arg(asset_id)::text::uuid
 AND (state='FULFILLED' OR (state='CONFIRMED' AND org_asset_reservation_deadline(starts_at,ends_at,no_show_tolerance)>sqlc.arg(evaluated)::timestamptz))
 AND tstzrange(starts_at,ends_at,'[)') && tstzrange(sqlc.arg(starts_at)::timestamptz,sqlc.arg(ends_at)::timestamptz,'[)')
 UNION ALL
 SELECT GREATEST(valid_from,sqlc.arg(starts_at)::timestamptz)::timestamptz AS starts_at,
 LEAST(valid_to,sqlc.arg(ends_at)::timestamptz)::timestamptz AS ends_at
 FROM org_asset_blocks
 WHERE org_id=sqlc.arg(org_id)::text::uuid AND asset_id=sqlc.arg(asset_id)::text::uuid
 AND tstzrange(valid_from,valid_to,'[)') && tstzrange(sqlc.arg(starts_at)::timestamptz,sqlc.arg(ends_at)::timestamptz,'[)')
) occupied ORDER BY starts_at,ends_at LIMIT 201;
