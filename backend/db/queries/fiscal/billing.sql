-- name: AddCheckout :exec
INSERT INTO fiscal_checkouts(org_id,operation_id,actor_membership_id,plan,reference_digest,nonce)
VALUES(sqlc.arg(org_id)::text::uuid,sqlc.arg(operation_id)::text::uuid,sqlc.arg(member)::text::uuid,sqlc.arg(plan),sqlc.arg(reference_digest),sqlc.arg(nonce));

-- name: CheckoutAttempts :many
-- Include unresolved attempts even after expiry. A delayed completion can
-- settle a valid reservation and must never race a replacement checkout.
SELECT c.operation_id::text AS operation_id,c.actor_membership_id::text AS member,c.plan,c.reference_digest,
 c.nonce,c.created_at FROM fiscal_checkouts c WHERE c.org_id=sqlc.arg(org_id)::text::uuid
ORDER BY c.created_at DESC LIMIT 33;

-- name: AddStripeFact :execrows
INSERT INTO fiscal_stripe_events(event_digest,payload_hash,event_type,reference_digest,session_digest,
 subscription_digest,customer_digest,invoice_digest,intent_digest,charge_digest,dispute_digest,plan,status,
 created_unix,start_unix,end_unix,paid_unix,amount,refunded,valid,initial,cancelling,disputed)
VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23)
ON CONFLICT (event_digest) DO NOTHING;

-- name: StripeEvidence :one
SELECT payload_hash FROM fiscal_stripe_events WHERE event_digest=$1;

-- name: FiscalClock :one
SELECT floor(extract(epoch FROM statement_timestamp()))::bigint AS epoch;

-- name: StripeHistory :many
-- Follow provider keys, never a client-supplied account, plan or org.
WITH bindings AS (
 SELECT * FROM fiscal_stripe_events WHERE reference_digest=sqlc.arg(reference)::text AND reference_digest<>''
), sessions AS (
 SELECT * FROM fiscal_stripe_events WHERE session_digest<>''
  AND session_digest IN (SELECT session_digest FROM bindings)
), contracts AS (
 SELECT * FROM fiscal_stripe_events WHERE subscription_digest<>''
  AND subscription_digest IN (SELECT subscription_digest FROM bindings)
), invoices AS (
 SELECT * FROM fiscal_stripe_events WHERE invoice_digest<>''
  AND invoice_digest IN (SELECT invoice_digest FROM contracts)
), intents AS (
 SELECT * FROM fiscal_stripe_events WHERE intent_digest<>''
  AND intent_digest IN (SELECT intent_digest FROM invoices)
)
SELECT * FROM bindings UNION SELECT * FROM sessions UNION SELECT * FROM contracts
UNION SELECT * FROM invoices UNION SELECT * FROM intents LIMIT 1025;
