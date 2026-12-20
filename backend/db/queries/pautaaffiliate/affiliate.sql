-- name: CreatePartner :execrows
INSERT INTO pauta_affiliates (code,partner_id,bps,active)
VALUES ($1,$2,$3,$4) ON CONFLICT DO NOTHING;

-- name: UpdatePartner :execrows
UPDATE pauta_affiliates SET bps=$1, active=$2, revision=revision+1
WHERE code=$3 AND partner_id=$4 AND revision=$5;

-- name: ReadPartner :one
SELECT partner_id, bps, active, revision FROM pauta_affiliates WHERE code=$1;

-- name: LockAccount :one
SELECT status FROM accounts WHERE id=$1 FOR SHARE;

-- name: LockPartner :one
SELECT p.partner_id,p.bps,p.active,a.status AS owner_status
FROM pauta_affiliates p JOIN accounts a ON a.id=p.partner_id
WHERE p.code=$1 FOR SHARE;

-- name: BindCheckout :execrows
INSERT INTO pauta_affiliate_attributions (checkout_id,buyer_id,live,code,partner_id,source,bps)
SELECT c.id,c.account_id,c.live,sqlc.arg(code)::text,sqlc.arg(partner_id)::uuid,
       sqlc.arg(referral_source)::text,sqlc.arg(rate)::integer
FROM pauta_checkouts c WHERE c.id=sqlc.arg(checkout_id)::uuid AND c.account_id=sqlc.arg(buyer_id)::uuid
ON CONFLICT DO NOTHING;

-- name: CaptureByCheckout :one
SELECT buyer_id, code, source, bps FROM pauta_affiliate_attributions WHERE checkout_id=$1;

-- name: CreditInvoice :execrows
INSERT INTO pauta_affiliate_credits (invoice_digest,checkout_id,bps,gross,commission)
VALUES ($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING;

-- name: GetCredit :one
SELECT checkout_id,bps,gross FROM pauta_affiliate_credits WHERE invoice_digest=$1;

-- name: ReverseInvoice :exec
INSERT INTO pauta_affiliate_reversals (invoice_digest,gross,bps,refunded,remaining)
SELECT sqlc.arg(digest)::bytea,sqlc.arg(gross)::bigint,sqlc.arg(bps)::integer,sqlc.arg(refunded)::bigint,sqlc.arg(remaining)::bigint
WHERE NOT EXISTS (SELECT 1 FROM pauta_affiliate_reversals
                  WHERE invoice_digest=sqlc.arg(digest) AND refunded >= sqlc.arg(refunded))
ON CONFLICT DO NOTHING;

-- name: PartnerSummary :many
WITH selected AS (
    SELECT code,partner_id,bps,active,revision FROM pauta_affiliates
    WHERE code>sqlc.arg(after_code)::text ORDER BY code LIMIT 51
)
SELECT p.code,p.partner_id,p.bps,p.active,p.revision,
       count(DISTINCT a.checkout_id)::bigint AS checkouts,
       count(DISTINCT a.checkout_id) FILTER (WHERE a.source='cookie')::bigint AS via_cookie,
       count(c.invoice_digest)::bigint AS invoices,
       coalesce(sum(c.gross),0)::bigint AS gross,
       coalesce(sum(r.refunded),0)::bigint AS refunded,
       coalesce(sum(coalesce(r.remaining,c.commission)),0)::bigint AS commission
FROM selected p
LEFT JOIN pauta_affiliate_attributions a ON a.code=p.code AND a.live=sqlc.arg(live)::boolean
LEFT JOIN pauta_affiliate_credits c ON c.checkout_id=a.checkout_id
LEFT JOIN LATERAL (
    SELECT rev.refunded, rev.remaining FROM pauta_affiliate_reversals rev
    WHERE rev.invoice_digest=c.invoice_digest ORDER BY rev.refunded DESC LIMIT 1
) r ON true
GROUP BY p.code,p.partner_id,p.bps,p.active,p.revision ORDER BY p.code;
