-- name: AddUsageCount :exec
INSERT INTO usage_daily_counts (day, step, count)
VALUES (sqlc.arg(day)::date, sqlc.arg(step)::text, sqlc.arg(count)::bigint)
ON CONFLICT (day, step) DO UPDATE SET count = usage_daily_counts.count + EXCLUDED.count;

-- name: PurgeUsageBefore :exec
DELETE FROM usage_daily_counts WHERE day < sqlc.arg(before)::date;

-- name: UsageCounts :many
SELECT day, step, count FROM usage_daily_counts
WHERE day BETWEEN sqlc.arg(from_day)::date AND sqlc.arg(to_day)::date;

-- name: AccountsCreatedByDay :many
-- Brasília day (UTC−3, no daylight saving time), the same as the API's.
SELECT ((created_at AT TIME ZONE 'UTC') - interval '3 hours')::date AS day, count(*)::bigint AS accounts
FROM accounts
WHERE created_at >= ((sqlc.arg(from_day)::date + interval '3 hours') AT TIME ZONE 'UTC')
  AND created_at < ((sqlc.arg(to_day)::date + 1 + interval '3 hours') AT TIME ZONE 'UTC')
GROUP BY 1;

-- name: ActivePaidAccounts :one
SELECT count(DISTINCT account_id)::bigint FROM subscription_purchases
WHERE environment = 'production' AND NOT retired
  AND state IN ('ACTIVE', 'GRACE', 'CANCELED') AND valid_until > sqlc.arg(now)::timestamptz;
