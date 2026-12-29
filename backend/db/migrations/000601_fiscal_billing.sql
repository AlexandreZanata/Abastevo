-- Test-only Payment Links. A provider observation is never company authority.
CREATE TABLE fiscal_checkouts(
 org_id uuid NOT NULL REFERENCES organizations(org_id),
 operation_id uuid NOT NULL,
 actor_membership_id uuid NOT NULL,
 plan text NOT NULL CHECK(plan IN ('STARTER','BUSINESS','SCALE')),
 reference_digest text NOT NULL UNIQUE CHECK(reference_digest ~ '^[0-9a-f]{64}$'),
 nonce bytea NOT NULL CHECK(octet_length(nonce)=32),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY (org_id,operation_id),
 FOREIGN KEY(org_id,operation_id) REFERENCES org_audit_events(org_id,operation_id),
 FOREIGN KEY(org_id,actor_membership_id) REFERENCES org_memberships(org_id,id)
);
CREATE INDEX fiscal_checkout_by_date ON fiscal_checkouts(org_id,created_at DESC);
ALTER TABLE fiscal_checkouts ENABLE ROW LEVEL SECURITY;
ALTER TABLE fiscal_checkouts FORCE ROW LEVEL SECURITY;
CREATE POLICY fiscal_checkout_scope ON fiscal_checkouts
 USING(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid)
 WITH CHECK(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);

-- No merchant credentials, raw event, company ID, card, e-mail, customer
-- identifier or recoverable Stripe reference in this provider inbox.
CREATE TABLE fiscal_stripe_events(
 event_digest text PRIMARY KEY CHECK(event_digest ~ '^[0-9a-f]{64}$'),
 payload_hash bytea NOT NULL CHECK(octet_length(payload_hash)=32),
 event_type text NOT NULL CHECK(event_type IN ('checkout.session.completed','customer.subscription.created',
   'customer.subscription.updated','customer.subscription.deleted','invoice.paid','invoice.payment_failed',
   'invoice_payment.paid','charge.refunded','charge.dispute.created','charge.dispute.closed')),
 reference_digest text NOT NULL CHECK(reference_digest ~ '^([0-9a-f]{64})?$'),
 session_digest text NOT NULL CHECK(session_digest ~ '^([0-9a-f]{64})?$'),
 subscription_digest text NOT NULL CHECK(subscription_digest ~ '^([0-9a-f]{64})?$'),
 customer_digest text NOT NULL CHECK(customer_digest ~ '^([0-9a-f]{64})?$'),
 invoice_digest text NOT NULL CHECK(invoice_digest ~ '^([0-9a-f]{64})?$'),
 intent_digest text NOT NULL CHECK(intent_digest ~ '^([0-9a-f]{64})?$'),
 charge_digest text NOT NULL CHECK(charge_digest ~ '^([0-9a-f]{64})?$'),
 dispute_digest text NOT NULL CHECK(dispute_digest ~ '^([0-9a-f]{64})?$'),
 plan text NOT NULL CHECK(plan IN ('','STARTER','BUSINESS','SCALE')),
 status text NOT NULL CHECK(status ~ '^[a-z_]{0,40}$'),
 created_unix bigint NOT NULL CHECK(created_unix>0),
 start_unix bigint NOT NULL,
 end_unix bigint NOT NULL,
 paid_unix bigint NOT NULL,
 amount bigint NOT NULL,
 refunded bigint NOT NULL,
 valid boolean NOT NULL,
 initial boolean NOT NULL,
 cancelling boolean NOT NULL,
 disputed boolean NOT NULL,
 received_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX fiscal_checkout_events ON fiscal_stripe_events(reference_digest) WHERE reference_digest<>'';
CREATE INDEX fiscal_subscription_events ON fiscal_stripe_events(subscription_digest) WHERE subscription_digest<>'';
CREATE INDEX fiscal_invoice_events ON fiscal_stripe_events(invoice_digest) WHERE invoice_digest<>'';
CREATE INDEX fiscal_intent_events ON fiscal_stripe_events(intent_digest) WHERE intent_digest<>'';
REVOKE ALL ON fiscal_checkouts,fiscal_stripe_events FROM PUBLIC;
