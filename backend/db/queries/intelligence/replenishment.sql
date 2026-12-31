-- name: ReplenishmentBasis :one
-- The balance and withdrawals belong to the same statement snapshot. Keep
-- receipts, corrections and transfers in the balance only. The page of 200
-- movements used by the history view must never truncate this rate.
SELECT t.id::text AS tank_id, t.product, t.unit, t.capacity_milli,
 t.quantity_milli AS balance_milli, statement_timestamp()::timestamptz AS as_of,
 LEAST(30,GREATEST(1,CEIL(EXTRACT(epoch FROM
  (statement_timestamp()-LEAST(t.created_at,min(m.occurred_at))))/86400)))::int AS days,
 count(m.id)::bigint AS dispenses,
 COALESCE(-sum(m.delta_quantity_milli),0)::bigint AS dispensed_milli
FROM org_fuel_tanks t
LEFT JOIN org_fuel_tank_movements m ON (m.org_id,m.tank_id)=(t.org_id,t.id)
 AND m.kind='DISPENSE'
 AND m.occurred_at>statement_timestamp()-interval '720 hours'
 AND m.occurred_at<=statement_timestamp()
WHERE t.org_id=sqlc.arg(org_id)::text::uuid AND t.id=sqlc.arg(tank_id)::text::uuid AND t.state='ACTIVE'
GROUP BY t.org_id,t.id;
