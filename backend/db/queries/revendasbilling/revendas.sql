-- name: LockRevendasOwner :one
SELECT id FROM accounts WHERE id = @account_id AND status = 'active' FOR UPDATE;

-- name: CurrentCheckout :one
SELECT * FROM revendas_checkouts
WHERE account_id = @account_id AND live = @live AND NOT archived
FOR UPDATE;

-- name: ReserveCheckout :one
INSERT INTO revendas_checkouts (account_id,live,price,payment_link)
VALUES (@account_id,@live,@price,@payment_link)
RETURNING *;

-- name: ArchiveCheckout :exec
UPDATE revendas_checkouts SET archived = true WHERE id = @id;

-- name: LinkCheckout :execrows
UPDATE revendas_checkouts
SET session_digest = @session_digest, customer_digest = @customer_digest,
    subscription_digest = @subscription_digest, initial_invoice_digest = @initial_invoice_digest
WHERE revendas_checkouts.id = @id AND live = @live AND price = @price AND payment_link = @payment_link
  AND EXISTS (SELECT 1 FROM accounts a WHERE a.id = revendas_checkouts.account_id
               AND a.status = 'active' FOR SHARE)
  AND NOT archived AND (session_digest IS NULL OR
      (session_digest = @session_digest AND customer_digest = @customer_digest AND
       subscription_digest = @subscription_digest AND initial_invoice_digest = @initial_invoice_digest));

-- name: LockRevendasWebhook :exec
-- Serialize signed observations, including the ones that have no checkout yet.
-- No network calls or provider requests occur under this transaction lock.
SELECT pg_advisory_xact_lock(782063247532);

-- name: RecordRevendasEvent :execrows
INSERT INTO revendas_stripe_events(event_digest,payload_digest) VALUES (@event_digest,@payload_digest)
ON CONFLICT DO NOTHING;

-- name: ReadRevendasEvent :one
SELECT payload_digest FROM revendas_stripe_events WHERE event_digest = @event_digest;

-- name: RecordContract :exec
INSERT INTO revendas_contracts AS c(subscription_digest,customer_digest,price,state,cancelling,observed,precedence)
VALUES (@subscription_digest,@customer_digest,@price,@state,@cancelling,@observed,@precedence)
ON CONFLICT (subscription_digest) DO UPDATE SET
    state = excluded.state, cancelling = excluded.cancelling,
    observed = excluded.observed, precedence = excluded.precedence
WHERE c.customer_digest = excluded.customer_digest AND c.price = excluded.price
  AND c.state <> 'cancelled' AND (c.observed,c.precedence) < (excluded.observed,excluded.precedence);

-- Failure is not proof of a contract. Only update the known subscription
-- and never clear a scheduled cancellation.
-- name: MarkCollectionFailure :exec
UPDATE revendas_contracts
SET state = 'past_due', observed = @observed, precedence = 5
WHERE subscription_digest = @subscription_digest AND customer_digest = @customer_digest
  AND price = @price AND state <> 'cancelled' AND observed < @observed;

-- name: RecordInvoice :exec
INSERT INTO revendas_invoices(invoice_digest,subscription_digest,customer_digest,price,initial,starts_at,ends_at,paid_at)
VALUES (@invoice_digest,@subscription_digest,@customer_digest,@price,@initial,@starts_at,@ends_at,@paid_at)
ON CONFLICT (invoice_digest) DO NOTHING;

-- name: RecordIntent :exec
INSERT INTO revendas_intents(intent_digest,invoice_digest) VALUES (@intent_digest,@invoice_digest)
ON CONFLICT (intent_digest) DO NOTHING;

-- name: RecordAdjustment :exec
INSERT INTO revendas_reversals AS r(intent_digest,refunded,disputed,dispute_observed,dispute_closed)
VALUES (@intent_digest,@refunded,@disputed,@dispute_observed,@dispute_closed)
ON CONFLICT (intent_digest) DO UPDATE SET
    refunded = greatest(r.refunded,excluded.refunded),
    disputed = CASE WHEN (r.dispute_observed,r.dispute_closed) < (excluded.dispute_observed,excluded.dispute_closed)
        THEN excluded.disputed ELSE r.disputed END,
    dispute_observed = greatest(r.dispute_observed,excluded.dispute_observed),
    dispute_closed = r.dispute_closed OR excluded.dispute_closed;

-- name: GetContract :one
SELECT * FROM revendas_contracts WHERE subscription_digest = @subscription_digest
  AND customer_digest = @customer_digest AND price = @price;

-- name: LatestPaidTerm :one
SELECT i.starts_at, i.ends_at, t.refunded
FROM revendas_paid_terms t JOIN revendas_invoices i USING(invoice_digest)
WHERE t.checkout_id = @checkout_id AND i.starts_at <= clock_timestamp()
ORDER BY i.starts_at DESC LIMIT 1;

-- name: SubscriptionByIntent :one
SELECT i.subscription_digest FROM revendas_invoices i JOIN revendas_intents p USING (invoice_digest)
WHERE p.intent_digest = @intent_digest;

-- name: ReconcileInvoices :many
SELECT c.id,i.invoice_digest,p.intent_digest,
       CASE WHEN r.disputed THEN 7990::bigint ELSE coalesce(r.refunded,0)::bigint END AS adjustment
FROM revendas_checkouts c
JOIN revendas_contracts k ON k.subscription_digest = c.subscription_digest
 AND k.price = c.price AND k.customer_digest = c.customer_digest
JOIN revendas_invoices i ON i.subscription_digest = c.subscription_digest
 AND i.customer_digest = c.customer_digest AND i.price = c.price
 AND (NOT i.initial OR c.initial_invoice_digest = i.invoice_digest)
JOIN revendas_intents p ON p.invoice_digest = i.invoice_digest
LEFT JOIN revendas_reversals r ON r.intent_digest = p.intent_digest
LEFT JOIN revendas_paid_terms t ON t.invoice_digest = i.invoice_digest
WHERE c.subscription_digest = @subscription_digest
 AND (t.invoice_digest IS NULL OR t.refunded <> CASE WHEN r.disputed THEN 7990 ELSE coalesce(r.refunded,0) END)
ORDER BY i.starts_at
FOR UPDATE OF c;

-- name: CreditTerm :execrows
INSERT INTO revendas_paid_terms (checkout_id,invoice_digest,intent_digest,amount)
VALUES (@checkout_id,@invoice_digest,@intent_digest,7990)
ON CONFLICT (invoice_digest) DO NOTHING;

-- name: AdjustTerm :execrows
UPDATE revendas_paid_terms SET refunded = @refunded
WHERE invoice_digest = @invoice_digest AND refunded <> @refunded;

-- name: LinkBinding :one
SELECT
    EXISTS (SELECT 1 FROM revendas_checkouts c WHERE
        c.subscription_digest = @subscription_digest OR c.session_digest = @session_digest
        OR c.initial_invoice_digest = @invoice_digest) AS protected,
    EXISTS (SELECT 1 FROM revendas_checkouts c WHERE c.id = @checkout_id
        AND c.subscription_digest IS NOT NULL) AS taken,
    EXISTS (SELECT 1 FROM revendas_checkouts c WHERE c.id = @checkout_id AND NOT c.archived
        AND c.session_digest = @session_digest AND c.subscription_digest = @subscription_digest
        AND c.initial_invoice_digest = @invoice_digest AND c.customer_digest = @customer_digest) AS same,
    EXISTS (SELECT 1 FROM revendas_link_exceptions x WHERE x.session_digest = @session_digest) AS flagged;

-- name: RecordLinkException :exec
INSERT INTO revendas_link_exceptions (
    live,reason,session_digest,subscription_digest,customer_digest,invoice_digest,event_digest,occurred_at
) VALUES (
    @live,@reason,@session_digest,@subscription_digest,@customer_digest,@invoice_digest,@event_digest,@occurred_at
) ON CONFLICT (session_digest) DO NOTHING;

-- name: ReviewLinks :many
-- Every Revendas invoice on this unbound subscription must be fully refunded.
-- An open dispute alone must never close the operator case.
WITH review AS (
    SELECT x.id,x.live,x.reason,x.occurred_at,x.session_digest,
        (x.reason <> 'PROTECTED_BINDING'
         AND EXISTS (SELECT 1 FROM revendas_contracts c
                     WHERE c.subscription_digest = x.subscription_digest
                       AND c.customer_digest = x.customer_digest AND c.state = 'cancelled')
         AND EXISTS (SELECT 1 FROM revendas_invoices i
                     WHERE i.subscription_digest = x.subscription_digest
                       AND i.customer_digest = x.customer_digest
                       AND i.invoice_digest = x.invoice_digest AND i.initial)
         AND NOT EXISTS (SELECT 1 FROM revendas_invoices i
                         LEFT JOIN revendas_intents p USING (invoice_digest)
                         LEFT JOIN revendas_reversals r USING (intent_digest)
                         WHERE i.subscription_digest = x.subscription_digest
                           AND (coalesce(r.refunded,0) < 7990 OR coalesce(r.disputed,false)))
         AND NOT EXISTS (SELECT 1 FROM revendas_checkouts b
                         WHERE b.subscription_digest = x.subscription_digest
                            OR b.initial_invoice_digest = x.invoice_digest))::boolean AS resolved
    FROM revendas_link_exceptions x
    WHERE (sqlc.narg(event_lookup)::bytea IS NULL OR x.event_digest = sqlc.narg(event_lookup))
      AND (sqlc.narg(case_lookup)::uuid IS NULL OR x.id = sqlc.narg(case_lookup))
      AND (sqlc.narg(after_case)::uuid IS NULL OR x.id > sqlc.narg(after_case))
)
SELECT id,live,reason,occurred_at,session_digest,resolved FROM review
WHERE NOT @only_open::boolean OR NOT resolved
ORDER BY id LIMIT 50;

-- name: RevendasHealth :one
-- One snapshot for all counters. Missing intent mappings are actionable.
SELECT
    (SELECT count(*) FROM revendas_invoices i
     LEFT JOIN revendas_intents p USING (invoice_digest)
     LEFT JOIN revendas_reversals r USING (intent_digest)
     WHERE i.paid_at < now() - interval '30 minutes'
       AND NOT EXISTS (SELECT 1 FROM revendas_paid_terms t WHERE t.invoice_digest = i.invoice_digest)
       AND (coalesce(r.refunded,0) < 7990 OR coalesce(r.disputed,false))
    )::bigint AS unmatched_paid_invoices_over_30m,
    (SELECT count(*) FROM revendas_checkouts c
     JOIN accounts a ON a.id = c.account_id
     JOIN revendas_contracts s ON s.subscription_digest = c.subscription_digest
                           AND s.customer_digest = c.customer_digest AND s.price = c.price
     WHERE a.status = 'deleted' AND c.live AND NOT c.archived
       AND s.state IN ('active','past_due') AND NOT s.cancelling
    )::bigint AS deleted_account_renewals,
    (SELECT count(*) FROM revendas_link_exceptions)::bigint AS link_exceptions_total;
