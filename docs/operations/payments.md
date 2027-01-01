# Payments staging and operations

Stripe cards, Asaas conventional Pix and Pix Automático run disabled by
default. This runbook covers everything beyond pasting API keys:
catalog, webhook registration, events, API versions, merchant identity,
eligibility, notifications, fiscal boundaries, preflight, rotation,
channel-disable, queue recovery, backup/restore and bounded tests.
Production prices, live modes and any real charge stay separately gated
(PAY-21 commercial acceptance); inserting secrets never activates them.
The [provider setup guide](payment-providers-guide.md) walks through the
Stripe and Asaas screens, test cards, company charges and sandbox replay.

## Setup beyond API keys

1. Copy `infra/env.staging.example` to the staging env file and fill the
   `REPLACE_ME_*` placeholders with **test-mode** credentials only
   (`sk_test_*`/`rk_test_*`, `whsec_*`, `acct_*`, `price_*` for Stripe;
   sandbox API key, distinct webhook token, merchant UUID for Asaas).
2. Keep `ANPFUEL_PAYMENTS_CATALOG_VERSION=pay-catalog-v1`. The API and
   worker can load one personal monthly card offer in isolated test mode.
   Both require the same `ANPFUEL_STRIPE_PRICE_CENTAVOS` and Price ID.
   Retain both when stopping sales so settlement can still resolve the
   offer. The live personal catalog remains closed, even if the provider
   has active prices or the general channel preflight passes.
3. Configure `ANPFUEL_PAYMENTS_RETURN_ORIGIN` with the public HTTPS origin
   serving `/billing/checkout/return/` and `/billing/checkout/cancel/`.
   Both are static, unindexed instructions with no session identifiers.
   Neither returning nor closing Checkout changes access or cancels an
   existing subscription. Only verified settlement can grant access.
4. Stripe Dashboard: register the webhook endpoint
   `https://<host>/v1/payments/stripe/webhook` for the pinned API version
   `2026-09-30.endive`, test mode, with invoice, subscription, checkout
   and dispute events; copy the signing secret (`whsec_*`). Restrict the
   API key to the account (`acct_*` merchant must match).
5. Asaas: register `https://<host>/v1/payments/asaas/webhook` with a
   dedicated webhook token (32+ characters, never the API key); the
   handler additionally accepts the previous token during rotation.
   Merchant UUID must match the account. TLS is mandatory at the edge.
6. Portal (optional): create a customer-portal configuration and set
   `ANPFUEL_STRIPE_PORTAL_CONFIGURATION_ID` (`bpc_*`). Empty keeps the
   portal unavailable without affecting anything else.
7. Pix Automático: merchant eligibility is an external Asaas gate; the
   service stays unavailable (`MerchantEligible` false) until the
   authorized eligibility proof lands. Conventional Pix needs no
   eligibility.
8. Notifications: provider email/SMS/WhatsApp and application
   notifications are configured explicitly and never duplicated
   automatically; Asaas customers are created with notifications disabled.
9. Fiscal: provider invoices and receipts are billing references only, never
   fiscal documents. These channels issue nothing and calculate no tax. The
   separate [Fiscal beta](../enterprise/modules/fiscal-issuance.md) previews
   documents and keeps private journals, with issuance and billing closed. Its
   test subscription uses its own
   [Stripe sandbox](../enterprise/fiscal/stripe-operations.md) and webhook, so
   never reuse the keys, links or secrets of this page there. The invoice for a
   subscription sold here stays a workflow of the owner.

## Read-only preflight

Startup logs a redacted preflight (`api.payments`): per channel,
maintenance/new-sales readiness plus blocking reasons
(`disabled-by-flag`, `provider-not-configured`, `mode-mismatch`,
`missing-credentials`, `missing-return-origin`, `missing-catalog`,
`maintenance-disabled`, `invalid-configuration`). Preflight performs no
writes and creates no provider resources. Release criteria:

- Every channel reports a reason (never silently ready).
- Test/staging shows `test` modes only; `live`/`production` modes refuse
  outside production (`mode-mismatch`).
- `NewSalesReady` is false on every channel until sandbox proof.

Keep personal test payments on an isolated database. The app reads active
grants from its own database. Do not connect a sandbox to public accounts.
Do not publish a personal payment link. Before live checkout, authenticate
the website account, bind the order to the original Stripe subscription
and deduplicate renewals by verified invoice service period.

Stripe names the order of the checkout in every invoice of a subscription. A
renewal (`billing_reason: subscription_cycle`) therefore gets an order of its
own, keyed by the subscription and the start of the paid month, with the offer
and the price of the first one, also after the catalog changed. A second payment
for the same month is an excess payment.

## Key rotation

- Stripe webhook secret: rotate in the Dashboard, run both secrets
  through the overlap window (the verifier accepts old+new signatures),
  then retire the old one. Old-only signatures are refused. Intake requires one
  Stripe signature header and one authenticated timestamp within the
  configured tolerance in either direction (five minutes by default).
- Asaas webhook token: set the new token while keeping the previous one
  configured; the handler accepts either during overlap, then clear the
  previous value. The API key is never accepted as the webhook token.
- API keys (`sk_*`/`rk_*`, Asaas key): replace, restart API/worker,
  confirm preflight stays ready and the old key is revoked at the
  provider. Rotation never drops durable inbox rows or paid-through
  access.

## Channel-disable (kill switch)

Set `<channel>_MAINTENANCE_ENABLED=false` and restart. The channel goes
dark: webhook intake answers 503, providers stay unbuilt, inbox rows stay
pending, refunds/switches/portal for that channel refuse. Already-granted
access, free reads and the sibling channel are unaffected. Re-enable by
flipping the flag back; pending rows drain on the next worker tick. Sales
switches (`*_NEW_SALES_ENABLED`) only stop new checkout and never strand
existing subscriptions.

## Queue recovery

- `payment-inbox` jobs are wake-ups: the router drains bounded pending
  rows per configured channel. Missed, reordered or duplicate deliveries
  converge through the same drain — never per-read provider polling.
- Unknown authenticated events are retained minimally with no effect;
  conflicting deliveries are marked `CONFLICT`, never reprocessed. When such a
  notice was about money that arrived (`invoice.paid`, `PAYMENT_RECEIVED`), the
  watch of the modules tells it (`payments/notice-refused`) until the payment is
  accepted, or for thirty days. Nothing here reads the notice again, so find the
  payment in the page of the provider and give the money back there.
- Temporary provider failures defer the affected verified event and allow
  other inbox rows to drain. Stuck `PENDING` rows: inspect `payment_inbox` (`state`, `attempts`,
  `last_error`, `received_at`); fix the blocking cause (credentials,
  mode, provider outage), then wait for the next tick. Never mark rows
  processed by hand and never delete them: deletion destroys the
  exactly-once guards.
- Dead letters follow the standard job policy (bounded retries with
  backoff, then park for audited replay).
- `payment-billing-exit` runs every fifteen minutes and tries again to end
  the renewals that a person or an account deletion asked to end
  (`payment_billing_exit_sources`). A source waits fifteen minutes after its
  first failure and twice as long after each other one, up to twelve hours;
  twenty attempts take a week. An outage, a refused key and a provider that is
  busy with another call (409) are tried again; an answer that names another
  subscription, and the twentieth failure, become `REVIEW`. The watch of the modules tells a request that is open for a day
  or in `REVIEW` while the subscription still renews (`payments/leaving-stuck`):
  end the subscription in the page of the provider, and the notice of the
  provider closes the incident.

## Backup, restore, rollback

- Financial tables (`payment_*`) ride the standard encrypted backup
  ([backup.md](backup.md)) with the same RPO/RTO; billing exits and
  operator actions are retained across account erasure by policy.
- Restore into an isolated database first: stale outbox/operation rows
  cannot replay a charge or refund (lease, generation and idempotency
  fences), and replayed settlement or refund intents converge without a
  second provider write.
- Rollback is forward-only: no destructive migration exists in the
  payment range. Restoring an older binary over newer rows is refused by
  the migration ledger; roll forward instead.
- After restore, reconcile each channel (drain + settlement/refund
  reconcile paths) before opening the edge.

## Bounded tests (no live money)

- Never load-test provider public endpoints and never simulate sandbox
  cases in production.
- Synthetic journeys run against disposable PostGIS with fixture
  verifiers; provider
  business logic (fees, MED names, retry windows) is proven only with
  real sandbox accounts (PAY-21).
- Callback budget reference (disposable PostGIS, PAY-18): 200 intakes
  total 174.76 ms, mean 873.80 µs, p95 1.12 ms; hot inbox/grants/orders
  queries use indexes with no sequential scan.

## Monitoring signals

Checkout/admission/error rates, provider latency/429/outage, ambiguous
writes, financial/access mismatch census, oldest inbox/job age, dead
letters, webhook rejections/retries, mandate eligibility, pending
refunds, unknown disputes and last reconciliation success. Logs carry
correlation IDs, codes and counts only — never payment URLs, QR data,
tokens, signatures, CPF/CNPJ or customer email.
