-- Rewarded ads (B-BR-ADS-01..11). Every statement runs in a transaction
-- that holds the owner's account row lock (LockOwner), which serializes
-- ticket issue and credit per account.

-- name: AdBalance :one
SELECT valid_until FROM premium_ad_balances WHERE account_id = sqlc.arg(account_id)::uuid;

-- name: SaveAdBalance :exec
INSERT INTO premium_ad_balances (account_id, valid_until, updated_at)
VALUES (sqlc.arg(account_id)::uuid, sqlc.arg(valid_until)::timestamptz, sqlc.arg(now)::timestamptz)
ON CONFLICT (account_id) DO UPDATE SET valid_until = EXCLUDED.valid_until, updated_at = EXCLUDED.updated_at;

-- name: AdLedgerCounts :one
SELECT
    count(*) FILTER (WHERE state = 'credited' AND credited_day = sqlc.arg(day)::date)::int AS credited_today,
    count(*) FILTER (WHERE state = 'open' AND expires_at > sqlc.arg(now)::timestamptz)::int AS open_tickets,
    count(*) FILTER (WHERE issued_at > sqlc.arg(hour_ago)::timestamptz)::int AS issued_last_hour
FROM premium_ad_tickets WHERE account_id = sqlc.arg(account_id)::uuid;

-- name: AdTicketByOperation :one
SELECT id, expires_at FROM premium_ad_tickets
WHERE account_id = sqlc.arg(account_id)::uuid AND operation_id = sqlc.arg(operation_id)::uuid;

-- name: InsertAdTicket :exec
INSERT INTO premium_ad_tickets (id, account_id, operation_id, issued_at, expires_at, state)
VALUES (sqlc.arg(id)::uuid, sqlc.arg(account_id)::uuid, sqlc.arg(operation_id)::uuid,
        sqlc.arg(issued_at)::timestamptz, sqlc.arg(expires_at)::timestamptz, 'open');

-- name: PruneAdTickets :exec
DELETE FROM premium_ad_tickets
WHERE account_id = sqlc.arg(account_id)::uuid AND issued_at < sqlc.arg(before)::timestamptz;

-- name: OwnAdTicket :one
SELECT id, state, expires_at, credited_minutes FROM premium_ad_tickets
WHERE id = sqlc.arg(id)::uuid AND account_id = sqlc.arg(account_id)::uuid;

-- name: AdTicketOwner :one
SELECT account_id FROM premium_ad_tickets WHERE id = sqlc.arg(id)::uuid;

-- name: LockAdTicket :one
SELECT account_id, state, expires_at, transaction_digest FROM premium_ad_tickets
WHERE id = sqlc.arg(id)::uuid FOR UPDATE;

-- name: AdTransactionTicket :one
SELECT id FROM premium_ad_tickets WHERE transaction_digest = sqlc.arg(transaction_digest)::text;

-- name: SettleAdTicket :execrows
UPDATE premium_ad_tickets
SET state = sqlc.arg(state)::text, transaction_digest = sqlc.arg(transaction_digest)::text,
    settled_at = sqlc.arg(settled_at)::timestamptz, credited_day = sqlc.narg(credited_day)::date,
    credited_minutes = sqlc.arg(credited_minutes)::int
WHERE id = sqlc.arg(id)::uuid AND state = 'open';
