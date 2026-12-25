-- name: ShowsGuardian :one
-- The public title needs a joined account that turned it on (B-BR-COIN-24).
SELECT EXISTS (
    SELECT 1 FROM coin_accounts m
    WHERE m.account_id = sqlc.arg(account_id)::uuid AND m.show_guardian AND m.left_at IS NULL)::boolean AS shown;
