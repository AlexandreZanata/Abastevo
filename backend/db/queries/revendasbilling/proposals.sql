-- name: SetBrand :execrows
INSERT INTO revendas_brands(account_id,live,starts_at,brand)
VALUES (@account_id,@live,@starts_at,@brand)
ON CONFLICT (account_id,live,starts_at) DO UPDATE SET brand=EXCLUDED.brand
WHERE revendas_brands.brand=EXCLUDED.brand;

-- name: CurrentBrand :one
SELECT brand FROM revendas_brands WHERE account_id = @account_id AND live = @live AND starts_at = @starts_at;

-- name: CreateProposal :one
INSERT INTO revendas_proposals(account_id,live,starts_at,comparison)
VALUES (@account_id,@live,@starts_at,@comparison)
RETURNING id,comparison,created_at,expires_at;

-- name: RemoveProposal :exec
DELETE FROM revendas_proposals WHERE account_id = @account_id AND live = @live AND id = @id;

-- name: PurgeExpired :exec
DELETE FROM revendas_proposals WHERE id IN (
 SELECT id FROM revendas_proposals WHERE expires_at<=clock_timestamp()
 ORDER BY expires_at LIMIT 100 FOR UPDATE SKIP LOCKED
);

-- name: PublicProposal :one
SELECT p.id,b.brand,p.comparison,p.created_at,p.expires_at
FROM revendas_proposals p JOIN revendas_brands b USING (account_id,live,starts_at)
JOIN accounts a ON a.id=p.account_id
WHERE p.id = @id AND p.live = @live AND p.expires_at>clock_timestamp() AND a.status='active';

-- name: RecentProposals :many
SELECT p.id,b.brand,p.comparison,p.created_at,p.expires_at
FROM revendas_proposals p JOIN revendas_brands b USING (account_id,live,starts_at)
WHERE p.account_id = @account_id AND p.live = @live AND p.expires_at>clock_timestamp()
ORDER BY p.created_at DESC,p.id LIMIT 30;

-- name: PurgeUnusedBrands :exec
-- No term exceeds 32 days. Keep a revoked proposal's brand for that term.
DELETE FROM revendas_brands WHERE (account_id,live,starts_at) IN (
 SELECT b.account_id,b.live,b.starts_at FROM revendas_brands b
 WHERE b.starts_at < clock_timestamp()-interval '33 days'
 AND NOT EXISTS (SELECT 1 FROM revendas_proposals p WHERE
   p.account_id=b.account_id AND p.live=b.live AND p.starts_at=b.starts_at)
 ORDER BY b.starts_at LIMIT 100 FOR UPDATE SKIP LOCKED
);
