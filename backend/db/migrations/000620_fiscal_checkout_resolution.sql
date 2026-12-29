-- B-BR-FIS-110. Accept the signed expiry of a checkout session. Expired and
-- completed sessions are the only events that carry a payment link.
ALTER TABLE fiscal_stripe_events
 DROP CONSTRAINT fiscal_stripe_events_event_type_check,
 DROP CONSTRAINT fiscal_stripe_events_check,
 ADD CONSTRAINT fiscal_stripe_events_event_type_check CHECK(event_type IN (
   'checkout.session.completed','checkout.session.expired','customer.subscription.created',
   'customer.subscription.updated','customer.subscription.deleted','invoice.paid','invoice.payment_failed',
   'invoice_payment.paid','charge.refunded','charge.dispute.created','charge.dispute.closed')),
 ADD CONSTRAINT fiscal_stripe_events_link_check CHECK (link_digest='' OR (link_digest ~ '^[0-9a-f]{64}$'
   AND event_type IN ('checkout.session.completed','checkout.session.expired')));

-- B-BR-FIS-111. One audited, append-only operator resolution for an unbound
-- reservation. It never overrides provider evidence and never grants access.
CREATE TABLE fiscal_checkout_resolutions(
 org_id uuid NOT NULL,
 checkout_id uuid NOT NULL,
 operation_id uuid NOT NULL,
 reason text NOT NULL CHECK(reason IN ('link.unused','session.expired')),
 resolved_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(org_id,checkout_id),
 UNIQUE(org_id,operation_id),
 CHECK(operation_id<>checkout_id),
 FOREIGN KEY(org_id,checkout_id) REFERENCES fiscal_checkouts(org_id,operation_id),
 FOREIGN KEY(org_id,operation_id) REFERENCES org_audit_events(org_id,operation_id)
);
ALTER TABLE fiscal_checkout_resolutions ENABLE ROW LEVEL SECURITY;
ALTER TABLE fiscal_checkout_resolutions FORCE ROW LEVEL SECURITY;
CREATE POLICY fiscal_checkout_resolutions_read ON fiscal_checkout_resolutions FOR SELECT
 USING(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
CREATE POLICY fiscal_checkout_resolutions_append ON fiscal_checkout_resolutions FOR INSERT
 WITH CHECK(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
REVOKE ALL ON fiscal_checkout_resolutions FROM PUBLIC;

-- A default ACL of the migration owner can grant update or delete on each
-- new table. Remove it here. The release grants restore SELECT and INSERT.
DO $$
DECLARE grantee_name name;
BEGIN
 FOR grantee_name IN
  SELECT DISTINCT r.rolname
  FROM pg_catalog.pg_class c
  CROSS JOIN LATERAL pg_catalog.aclexplode(c.relacl) a
  JOIN pg_catalog.pg_roles r ON r.oid=a.grantee
  WHERE c.oid='public.fiscal_checkout_resolutions'::regclass AND a.grantee<>c.relowner
 LOOP
  EXECUTE pg_catalog.format('REVOKE ALL ON TABLE public.fiscal_checkout_resolutions FROM %I',grantee_name);
 END LOOP;
END $$;
