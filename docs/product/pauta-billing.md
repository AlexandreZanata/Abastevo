# Pauta web subscription

The [Pauta editor](pauta.md) is the sole beneficiary of this plan. One
authenticated account owns the subscription. It has no effect on
registration, ranking, personal Premium or any other service.

## Contract

- **B-BR-PAUTA-PAY-01.** One BRL 49.90 monthly card subscription. Only a
  server-configured Stripe Payment Link may be returned. The link and
  its subscription carry both metadata keys `app=abastevo` and
  `abastevo_billing_scope=pauta`. Currency, amount, quantity, monthly price ID,
  allowed payment method and return URL are fixed in Stripe. Sales off
  preserves reads, reversals, callbacks and customer management.
- **02.** A durable opaque reference reserves a checkout and freezes any
  [affiliate attribution](pauta-affiliates.md) in the same transaction. A
  retry reuses this reservation. Only a verified, paid, card-only completion
  of that link can bind the account, customer, subscription and first invoice.
  No other session can replace them. A URL, redirect, email, signed-in
  browser or subscription status alone cannot enable the plan.
- **03.** Only a verified snapshot webhook is accepted. Enforce the pinned
  version, signing time within five minutes, 1 MiB maximum, dedicated
  endpoint secret, account mode and exact offer. An atomic event record,
  invoice and commission transaction handles retries. Reusing an event ID
  with different content fails. The subscription, completed checkout,
  one paid invoice line for the bound monthly price and its default paid
  payment intent must agree before access. Never accept an out-of-band
  invoice, credit, proration, free trial or different product as settlement.
- **04.** Use the paid line interval with an inclusive start and exclusive
  end. Only the latest started term counts. A failed renewal does not add
  time. Cancellation preserves paid time. A partial refund reduces commission
  and a full refund or dispute blocks the invoice's access. A won dispute
  restores access subject to any refund. Commission reinstatement after a win
  requires separate manual review. Signed cancellation stops replacement
  sales until the paid interval expires.
- **05.** Membership changes are ordered by provider creation time, with
  terminal cancellation winning ties. A signed refund or dispute can arrive
  before the invoice or payment mapping. Its effect is applied in the same
  transaction that credits the corresponding term. Paid effects remain
  isolated by checkout, environment and Stripe object references.
- **06.** The Stripe portal authenticates the cardholder separately.
  While a known subscription still renews, the account deletion path must
  request cancellation through the portal and retry after Stripe confirms
  cancellation. A suspended or deleted account cannot consume paid content.

## User journeys

- **BUC-PAUTA-PAY-01.** A signed-in editor starts or resumes checkout,
  pays on Stripe and returns to the editor. Status stays pending until
  verified events arrive. Payment method, invoices and cancellation are
  available from the customer portal.
- **BUC-PAUTA-PAY-02.** A valid notification commits or asks Stripe to
  retry. Replay failed deliveries from Stripe after fixing the cause.
  A duplicate payment on an already bound reference is refused and needs
  manual review for cancellation and refund. Payment Links can be reopened
  outside the site. The application cannot revoke a shared hosted URL or
  issue a refund with a webhook signing secret.

## Deployment and recovery

Use Stripe snapshot events on API version `2026-09-30.endive`.
Subscribe to `checkout.session.completed`, `customer.subscription.created`,
`customer.subscription.updated`, `customer.subscription.deleted`,
`invoice.paid`, `invoice.payment_failed`, `invoice_payment.paid`,
`charge.refunded`, `charge.dispute.created` and `charge.dispute.closed`.
The [Stripe payment link reference](https://docs.stripe.com/payment-links/url-parameters)
uses exactly `client_reference_id=pauta_<canonical-order-uuid>`. The prefix
isolates the editor from other applications on the merchant account. A bare
UUID, including one that names a real reservation, cannot bind a payment.
An otherwise valid paid session with a missing or malformed reference goes
to the restricted review queue. Use a dedicated webhook secret. No Stripe API
secret is required in this service. Keep the hosted portal login enabled
and configure cancellation at period end, card updates, invoice history and
no plan changes. Test all flows in sandbox before opening sales.

The database retains Pauta invoice numbers for billing reconciliation,
opaque checkout IDs, signed event digests, term dates and amounts.
Invoice-payment and reversal events on a shared merchant do not carry
subscription metadata. They are filtered by currency and amount where
available. Only domain-separated hashes of their references and adjustment
facts are staged, inert until joined to a scoped invoice. The service never
stores card data, addresses, customer email, webhook bodies or Stripe URLs.
Disabling sales on the application does not invalidate a previously copied
link. During a sales rollback also deactivate that link in Stripe, preserving
webhook delivery and the portal. Do not reuse checkout references across
prices, modes or products.

## Unmatched paid links

- **B-BR-PAUTA-PAY-07.** A signed, paid Pauta session without an active,
  unambiguous reserved checkout cannot be assigned to a customer by email,
  support staff or a later order. Persist an opaque review case before
  responding with a conflict. A replay of the same purchase is idempotent.
  Different paid sessions against a bound or obsolete reference have no
  authority over the original subscription or its referral.
- **BUC-PAUTA-PAY-03.** A restricted operator can list open cases and
  compare a Stripe session in a private terminal. The operator cannot grant
  access, move a receipt or mark a case resolved. Only verified cancellation
  and matching full refund evidence close a financial exception. A collision
  with a protected subscription requires separate review.

### Restricted recovery procedure

Use the [operator access controls](../operations/operator-access.md) and
the Stripe Dashboard for the same account and mode. Configure alerts for
failed deliveries to the dedicated Pauta webhook. An unresolved paid link
returns HTTP 409 after the exception commits. Replaying the identical event
keeps returning 409 until matching cancellation and refund facts arrive.
A changed payload under an existing event ID is a separate integrity error.
HTTP 400 can indicate a signature, scope or offer mismatch. HTTP 503 requires
storage or configuration recovery. Inspect failed deliveries even if no case
has been recorded. Never change or sign a Dashboard payload by hand.

1. Run `go run ./cmd/ops pauta queue --operator op-7` from `backend/` in the
   restricted environment. The result contains up to 50 open case UUIDs,
   modes, reason codes and signed event times. For another page use
   `--after` with the last case UUID. No customer, URL or provider ID is
   printed. Start a fresh scan after receiving another alert.
2. In Stripe, inspect the matching checkout completion near that time. Check
   the merchant, mode, Pauta scope, link, subscription, customer, price and
   actual payment. In a private Bash terminal with tracing and recording off,
   compare its Checkout Session ID through stdin. Replace the case placeholder
   only. Do not put a Stripe reference into an argument, ticket or log.

   ```bash
   set +x
   read -r -p 'Case UUID: ' case_uuid
   read -r -s -p 'Checkout Session ID: ' session
   printf '\n'
   printf '%s' "$session" | go run ./cmd/ops pauta match --operator op-7 --case "$case_uuid"
   unset session
   ```

3. A refusal or `PROTECTED` requires escalation. A session, subscription or
   invoice may belong to the original valid purchase. Never cancel or
   refund it based on an alias, amount, email, event time or screenshot.
   For `OPEN`, check the reason. `MISSING_REFERENCE` has no usable prefixed
   order reference. `UNBOUND_REFERENCE` includes unknown or closed account references.
   `DUPLICATE_PURCHASE` is an extra subscription against a previously used
   order. A distinct subscription must be verified independently. Never
   grant service by email or transfer the receipt to another login.
4. Only an authorized operator may [cancel the extra subscription](https://docs.stripe.com/billing/subscriptions/cancel)
   and [refund the duplicate payments](https://docs.stripe.com/refunds).
   Check for existing refunds and [disputes](https://docs.stripe.com/disputes/how-disputes-work)
   before intervening. A dispute is not a refund. Check every invoice on the
   extra subscription. Preserve the original valid subscription and any
   earned access. If the buyer still wants Pauta, start from the signed-in
   editor after recovery.
5. Confirm the outcome in Stripe. If necessary use Stripe's
   [webhook delivery controls](https://docs.stripe.com/webhooks) to resend
   the missing original events. `REVERSED` requires signed cancellation,
   the matching initial invoice and full refund facts on every known
   invoice for that subscription, with no active dispute or protected
   binding. It confirms ledger evidence only. Confirm final refund status
   with the provider. The CLI cannot close a case, issue money or change
   access. Cases without sufficient evidence stay open for review.

## Operator health counts

- **B-BR-PAUTA-PAY-08.** A restricted, read-only check returns three
  counts in one database snapshot. Count distinct signed paid invoices
  more than 30 minutes past the provider payment time with no credited
  term, except those with a verified full refund and no pending dispute.
  Include unbound invoices across both modes because an invoice has no
  independent mode column. Count live, unarchived subscriptions tied to
  deleted accounts with a matching active or past-due contract and no
  scheduled cancellation. Count all recorded Payment Link exceptions,
  including resolved ones, in both modes. The report never exposes
  identifiers, timestamps, reasons, customer details or provider data.
- **BUC-PAUTA-PAY-04.** An operator checks for a reconciliation delay or
  renewed billing after account closure and follows the
  [incident procedure](../operations/pauta.md#payment-health-check).
  The command performs no payment, refund, account or access change.
