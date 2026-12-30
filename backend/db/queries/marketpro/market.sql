-- name: LockOwner :one
SELECT id FROM accounts WHERE id= @account_id AND status='active' FOR UPDATE;

-- name: ReadUsage :one
SELECT * FROM market_pro_usage WHERE account_id=$1;

-- name: SaveUsage :exec
INSERT INTO market_pro_usage (account_id,renews_at,queries,burst_minute,burst_count)
VALUES (@account_id,@renews_at,@queries,@burst_minute,@burst_count)
ON CONFLICT (account_id) DO UPDATE SET renews_at=excluded.renews_at,queries=excluded.queries,
 burst_minute=excluded.burst_minute,burst_count=excluded.burst_count;

-- name: EraseUsage :exec
DELETE FROM market_pro_usage WHERE account_id=$1;

-- name: CurrentOrder :one
SELECT * FROM market_pro_orders WHERE account_id= @account_id AND live= @live AND NOT archived FOR UPDATE;

-- name: Reserve :one
INSERT INTO market_pro_orders (account_id,live,price) VALUES (@account_id,@live,@price) RETURNING *;

-- name: Archive :exec
UPDATE market_pro_orders SET archived=true WHERE id=$1;

-- name: IssueSession :execrows
UPDATE market_pro_orders o SET session_digest= @session_digest
WHERE o.id= @id AND NOT archived AND subscription_digest IS NULL
 AND (session_digest IS NULL OR session_digest= @session_digest)
 AND EXISTS (SELECT 1 FROM accounts a WHERE a.id=o.account_id AND a.status='active' FOR SHARE);

-- name: ExpireSession :exec
UPDATE market_pro_orders SET archived=true WHERE id= @id AND session_digest= @session_digest AND subscription_digest IS NULL;

-- name: Bind :execrows
UPDATE market_pro_orders SET customer_id= @customer_id, subscription_digest= @subscription_digest,invoice_digest= @invoice_digest
WHERE id= @id AND live= @live AND price= @price AND session_digest= @session_digest AND NOT archived
 AND (subscription_digest IS NULL OR (customer_id= @customer_id AND subscription_digest= @subscription_digest AND invoice_digest= @invoice_digest));

-- name: HasRenewal :one
SELECT EXISTS (
 SELECT 1 FROM market_pro_orders o LEFT JOIN market_pro_contracts c
 ON c.subscription_digest=o.subscription_digest AND c.price=o.price
 WHERE o.account_id= @account_id AND NOT o.archived AND o.session_digest IS NOT NULL
 AND c.state IS DISTINCT FROM 'cancelled' AND c.cancelling IS NOT TRUE
);

-- name: Contract :one
SELECT * FROM market_pro_contracts WHERE subscription_digest= @subscription_digest
 AND price= @price AND customer_digest= @customer_digest;

-- name: PaidTerm :one
SELECT i.starts_at, i.ends_at,
 (coalesce(a.disputed,false) OR coalesce(a.refunded,0)>=4990)::boolean AS reversed
FROM market_pro_invoices i JOIN market_pro_intents p USING (invoice_digest)
LEFT JOIN market_pro_adjustments a USING (intent_digest)
WHERE i.subscription_digest= @subscription_digest AND i.customer_digest= @customer_digest AND i.price= @price
 AND (NOT i.initial OR i.invoice_digest= @invoice_digest) AND i.starts_at<= @at_time
ORDER BY i.starts_at DESC LIMIT 1;

-- name: RecordEvent :execrows
INSERT INTO market_pro_events (event_digest,payload_digest) VALUES ($1,$2) ON CONFLICT DO NOTHING;

-- name: ReadEvent :one
SELECT payload_digest FROM market_pro_events WHERE event_digest=$1;

-- name: RecordInvoice :exec
INSERT INTO market_pro_invoices(invoice_digest,subscription_digest,customer_digest,price,initial,starts_at,ends_at)
VALUES (@invoice_digest,@subscription_digest,@customer_digest,@price,@initial,@starts_at,@ends_at)
ON CONFLICT (invoice_digest) DO NOTHING;

-- name: RecordIntent :exec
INSERT INTO market_pro_intents(intent_digest,invoice_digest) VALUES (@intent_digest,@invoice_digest)
ON CONFLICT (intent_digest) DO NOTHING;

-- name: RecordContract :exec
INSERT INTO market_pro_contracts AS c(subscription_digest,customer_digest,price,state,cancelling,observed,precedence)
VALUES (@subscription_digest,@customer_digest,@price,@state,@cancelling,@observed,@precedence)
ON CONFLICT (subscription_digest) DO UPDATE SET
    state = excluded.state, cancelling = excluded.cancelling,
    observed = excluded.observed, precedence = excluded.precedence
WHERE c.customer_digest = excluded.customer_digest AND c.price = excluded.price
  AND c.state <> 'cancelled' AND (c.observed,c.precedence) < (excluded.observed,excluded.precedence);

-- Failure is not proof of a contract. Only update the known subscription
-- and never clear a scheduled cancellation.
-- name: MarkCollectionFailure :exec
UPDATE market_pro_contracts
SET state = 'past_due', observed = @observed, precedence = 5
WHERE subscription_digest = @subscription_digest AND customer_digest = @customer_digest
  AND price = @price AND state <> 'cancelled' AND observed < @observed;

-- name: RecordAdjustment :exec
INSERT INTO market_pro_adjustments AS r(intent_digest,refunded,disputed,dispute_observed,dispute_closed)
VALUES (@intent_digest,@refunded,@disputed,@dispute_observed,@dispute_closed)
ON CONFLICT (intent_digest) DO UPDATE SET
    refunded = greatest(r.refunded,excluded.refunded),
    disputed = CASE WHEN (r.dispute_observed,r.dispute_closed) < (excluded.dispute_observed,excluded.dispute_closed)
        THEN excluded.disputed ELSE r.disputed END,
    dispute_observed = greatest(r.dispute_observed,excluded.dispute_observed),
    dispute_closed = r.dispute_closed OR excluded.dispute_closed;
