# Mercado Pro billing and free allowance

## B-BR-MPRO-01 · Ownership and scope

Only a valid first-party account session can read an allowance, request a Checkout or portal session, or run an analysis. The server derives the owner from that proof. The public fleet, catalog, prices and location search remain anonymous. Neither the subscription nor the allowance changes identity, registration or trust.

## B-BR-MPRO-02 · Free access

A signed-in account may run ten distinct successful comparison and opportunity queries combined per UTC calendar month without a card. The same normalized query on the same operation is reusable until the month changes. Account locking serializes competing requests. Keep only the current period and up to ten digests, never a raw location or query. Limit both tiers to 30 analysis requests per account per UTC minute alongside the platform's IP defense. Count at most 120 analysis requests per client per minute and 60 Checkout or portal requests per client per hour across accounts. These are request budgets, independent of the ten successful analyses. Account creation retains the shared five per-client attempts per hour.

## B-BR-MPRO-03 · Payment and cancellation

The approved monthly price is BRL 49.90, one licensed unit. The server reserves one Checkout per account and mode. Sales default off independently of existing entitlement, cancellation and free access. Only fresh signed Stripe events can bind the issued session to its subscription and customer. A matching contract, invoice and payment must support the current paid term. A full refund or unresolved dispute removes coverage. Cancellation preserves a verified paid remainder. Refuse account closure during an open Checkout or renewable contract. Do not mix Mercado with Pauta, API, company, Premium or Revendas records.

## B-BR-MPRO-08 · Account export

The account export names Mercado orders and metered usage under the existing
`payments_and_product_billing` exclusion. It never copies Checkout references,
customer identifiers or query digests into the download. Account closure
removes the allowance after the renewal check, preserving other accounts.

## BUC-MPRO-01 · Analyze and subscribe

Sign in, inspect remaining allowance, repeat a query without a second debit, then choose hosted Stripe Checkout when appropriate. A redirect grants nothing. Re-read status after asynchronous payment. An active subscriber uses the same endpoints without consuming free units. Manage or cancel through a short-lived portal session for the bound customer.

## B-BR-MPRO-05 · Safe retries

An unissued reservation may be retried for less than 29 minutes. At 29 minutes, replace it under the owner lock so a new session still satisfies [Stripe’s 30-minute minimum expiry](https://docs.stripe.com/api/checkout/sessions/create?api-version=2026-09-30.endive) with one minute of headroom. An issued session keeps its original reservation, reference and one-hour deadline. After that deadline, wait for its signed expiry or the verified end of a bound subscription. Never expose a late response for an archived reservation.

Verify the signature over the original bytes. After verification, compare deliveries of the same event by their content, excluding only the top-level Stripe delivery count (`pending_webhooks`). Object order, whitespace and equivalent JSON string escapes do not change a receipt. Preserve array order and number literals, including integers larger than 2⁵³. Reject ambiguous duplicate fields and malformed Unicode. Earlier raw-body digests can still recognize exact retries. Without the original payload an altered delivery of a legacy receipt must remain a conflict.

## Runtime and rollout

The public catalog and account allowance work without Stripe configuration. The live payment path is independent of other products.

| Variable | Contract |
| --- | --- |
| `ANPFUEL_MARKET_PRO_MODE` | Empty for free only, `test` on an isolated development database, or `live` |
| `ANPFUEL_MARKET_PRO_SALES` | `true` to accept Checkout, defaults to `false` |
| `ANPFUEL_MARKET_PRO_PRICE_ID` | Dedicated BRL 49.90 monthly price, issued as one unit |
| `ANPFUEL_MARKET_PRO_PORTAL_CONFIG_ID` | Dedicated hosted customer portal configuration with end-of-period cancellation |
| `ANPFUEL_MARKET_PRO_WEBHOOK_SECRET` | Endpoint signing secret from the private state file |
| `ANPFUEL_MARKET_PRO_SECRET_KEY` | Dedicated restricted server key for the same merchant and mode |

Check first that the migration job of the release applied `000530_market_pro.sql` and printed `runtime grants: N added, N removed`; [nothing is applied by hand](../operations/enterprise-activation.md#after-every-later-release). A mode requires all four provider settings even when sales are paused. Use the deployment secret store. Never put credentials in the site build, URLs, checked-in files or logs. The backend accepts only restricted keys for the declared mode. Restrict the key to the service egress address where possible. The only API calls are creation of [Checkout Sessions](https://docs.stripe.com/api/checkout/sessions/create) and [customer portal sessions](https://docs.stripe.com/api/customer_portal/sessions/create). Enable write access to those resources and verify required permissions on the operator's [Stripe keys dashboard](https://docs.stripe.com/keys). The backend does not need access to change prices, webhooks, subscriptions or refunds.

For a separately authorized provisioning run, use the merchant's signed-in Stripe CLI. The helper verifies the expected BR merchant, validates existing resources and rejects scope, price or portal drift. State is private, outside the checkout, owned by the operator and retained across retries. The helper does not issue a runtime key.

```sh
python3 infra/stripe/market.py test --account "$STRIPE_ACCOUNT_ID" --state-dir "$STRIPE_PRIVATE_STATE" --webhook
```

Use the mode of the intended account and only create a webhook on an origin that routes that mode exclusively. The destination is `https://abastevo.com.br/v1/market/pro/webhook`. Never direct a test-mode endpoint at a live application. The private `market-<mode>.json` stores `price.id`, `portal.id` and `webhook.secret`. A missing state file after provisioning requires operator recovery before retrying. The Stripe CLI key is never copied into the API. Pausing sales keeps webhooks, paid coverage and portal access running. Keep this release's webhook and cancellation route available for every active customer even during a frontend rollback.

## Hosted Checkout contract

For the pinned Stripe API, send `allowed_payment_method_types[0]=card`.
Verify `payment_method_types` in the response and signed completion event.
Stripe may vary the one-letter route prefix on its hosted Checkout. Require
HTTPS, the exact Checkout hostname, a single lowercase routing segment and
`/pay/` followed by the exact server-issued session ID. Never store or log
the returned URL.

## Evidence and idempotency

- A database row lock reserves one current order per owner and mode. Its unpredictable UUID determines both the client reference and [Stripe idempotency key](https://docs.stripe.com/api/idempotent_requests). No account identifier, contact or credential goes in metadata. A one-hour expiry is fixed at reservation. Concurrent attempts use identical parameters. The service records only the issued session digest before returning its hosted link. Never reuse an old idempotency key after Stripe's retention period.
- Only an authenticated request can create a portal session. Checkout creates a new Stripe customer for the order. The signed completion supplies the customer ID, retained for portal access. The app does not accept customer IDs, prices, return URLs or subscription IDs from the browser.
- The dedicated endpoint verifies the [raw signed body](https://docs.stripe.com/webhooks), timestamps within five minutes, SDK API version, mode, account scope and exact product metadata. The pinned events are listed in `infra/stripe/market.py`. Connect events are rejected. Receipts and observations commit atomically. Equivalent retries are harmless. Conflicting event content returns 409. Payment-intent observations from the shared merchant are inert without a bound subscription and matching invoice.
- [Subscription events](https://docs.stripe.com/billing/subscriptions/webhooks) may arrive in any order. The latest signed contract, paid invoice period and invoice-payment evidence must agree on the applicable IDs. A redirect, subscription creation alone, unmatched invoice or manually marked payment cannot grant coverage. Terminal cancellation wins over stale updates. Use the signed expired-session event to release abandoned issued sessions. A delayed webhook may require replay through Stripe after fixing the delivery failure. Never unlock a paid account manually from a success URL.
- The current-period allowance resets at 00:00 UTC on the first day of the month. A trusted handler supplies the canonical query after validation. The stack buffers the answer, debits only a successful rendering, commits, then releases bytes. A retry after a network failure reuses the digest. Account deletion removes the usage row and is refused if a session or renewal is still open. IP admission uses the shared trusted-proxy resolver and rotating client budget keys.

## Review checks

Use a disposable PostGIS with `ANPFUEL_TEST_DATABASE_URL`, the Go toolchain from the repository and a local real-data build. The Stripe tests use synthetic events, the SDK signing helper and an in-memory HTTP transport. They never use real cards or provider sessions.

```sh
(cd backend && sqlc vet && sqlc diff)
(cd backend && go test -race -tags=integration ./internal/modules/marketpro/...)
(cd backend && go test -tags=integration -run 'TestMarketProRecovery|TestRuntimeScriptMatchesHead' ./internal/platform/migrate ./internal/platform/runtimegrants)
python3 -B -m unittest discover -s infra/stripe -p test_market.py
(cd landing && npm run typecheck && node --test tests/market-account.test.mjs)
python3 landing/tests/market_billing_browser.py --port 18437
```

The browser test requires a loopback development API connected only to disposable PostGIS with sales off. It intercepts the entire production-origin browser context, serves `landing/dist` locally, and forwards only allowlisted account and analysis calls to that port. It creates a disposable account. No key, user session or private screenshot is saved.
