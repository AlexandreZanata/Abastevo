-- Premium time bought with coins (B-BR-COIN-16). Every statement runs in a
-- transaction that holds the owner's account row lock (LockOwner).

-- name: CoinBalance :one
SELECT valid_until FROM premium_coin_balances WHERE account_id = sqlc.arg(account_id)::uuid;

-- name: SaveCoinBalance :exec
INSERT INTO premium_coin_balances (account_id, valid_until, updated_at)
VALUES (sqlc.arg(account_id)::uuid, sqlc.arg(valid_until)::timestamptz, sqlc.arg(now)::timestamptz)
ON CONFLICT (account_id) DO UPDATE SET valid_until = EXCLUDED.valid_until, updated_at = EXCLUDED.updated_at;

-- name: HasStorePremium :one
-- Proof freshness is ignored on purpose: a purchase that only waits for its
-- next check still belongs to the driver, who must not spend coins on it.
SELECT EXISTS (
    SELECT 1 FROM subscription_purchases p
    WHERE p.account_id = sqlc.arg(account_id)::uuid AND NOT p.retired
      AND p.state IN ('ACTIVE', 'CANCELED', 'GRACE')
      AND p.valid_until > sqlc.arg(now)::timestamptz
);
