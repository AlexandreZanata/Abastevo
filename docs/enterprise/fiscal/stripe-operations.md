# Fiscal sandbox billing

**Sorriso, MT beta.** Keep live sales closed. [Estimated prices](economics.md)
are for validation. [Workspace access](workspace.md) and
[fiscal authority](implementation.md) have separate checks. A Stripe receipt
is no evidence of a government authorization or an entitlement to issue.

## Authorize the dedicated sandbox

Use a private interactive terminal on the operator's machine. Avoid shared
CLI sessions, shell tracing, screen recording and environment overrides such
as `STRIPE_API_KEY`. Never print the CLI configuration. Obtain the approved
Brazilian sandbox account ID from the Dashboard and set `ACCOUNT` locally.
Check the account and sandbox label independently before any write.

1. Check `stripe version` and local help first. On 1.56.0 the installed
   `stripe login --help` describes updating the current consent with
   `stripe login` and marks `stripe reauth` deprecated in its own help.
   Some versions retain the separate [reauthorization flow](https://docs.stripe.com/cli/reauth)
   described by the [login reference](https://docs.stripe.com/cli/login).
   Follow the installed flow to add only the dedicated sandbox. Avoid
   `--new-session`, which would replace the operator's current session.
   Compare the pairing code in the official browser flow with the terminal.
   Authorize only the intended sandbox and permissions. Keep pairing codes,
   approval URLs and credentials out of tickets, chat, logs and Git.
2. Run `stripe switch "$ACCOUNT"` to select that sandbox without a live flag.
   Use `stripe whoami` in the same private terminal. Verify the current
   identity, account ID and test environment. An account appearing in the
   authorized list alone does not establish the current selection.
3. Stop on a mismatch, expired login or missing sandbox access. Have the
   merchant administrator grant the sandbox permission before repeating
   authorization. Check `stripe login --help`, `stripe switch --help` and
   `stripe whoami --help` locally if these commands are unavailable.
4. The provisioner checks the account ID and BR country using a read of
   `/v1/account` before it writes any resources. It rejects live responses.
   Retain a dedicated state directory per sandbox. Repeat the identity
   check before listener startup, provisioning, verification and recovery.

### B-BR-FIS-016 / BUC-FIS-SANDBOX

Before provisioning, use the read-only check below. It does not create
files, select a different account, call the resource creation APIs or
display session details. Only the selected, authorized, test-only account
with the expected ID and country BR can pass. See the [Stripe CLI
reference](https://docs.stripe.com/cli) for login and sandbox selection.

```sh
python3 -B infra/stripe/fiscal.py test --account "$ACCOUNT" --preflight
```

Repeat the identity and merchant checks immediately before each creation.
Refuse a live selection, an ambiguous grant, a credential override or a
different merchant. Keep the terminal and the CLI profile dedicated while
running. Identity checks and CLI resource commands are separate processes.
They cannot prevent another operator from switching the profile between
checks. On change stop, reselect and verify saved state before resuming.

## Scope of the provisioner

[The script](../../../infra/stripe/fiscal.py) uses the existing
[Revendas CLI adapter](../../../infra/stripe/revendas.py), Brazilian merchant
check and API version. It creates a separate sandbox product, portal, three
monthly BRL prices and one to sixteen card-only links per price. The optional
endpoint is dedicated to Fiscal. Every resource uses metadata
`app=abastevo` and `abastevo_billing_scope=fiscal`. Subscription metadata
carries the same scope. Each link also declares its policy and slot. The script refuses live mode. No configuration of
Revendas, Pauta or the commercial data API changes.

1. Run the offline tests from the repository root. They mock the provider,
   including mode mismatches, price drift and concurrent operators.
2. For an authorized sandbox drill, use the intended Brazilian merchant's
   [signed-in Stripe CLI](https://docs.stripe.com/cli/post) and a persistent
   operator-owned directory outside the checkout with permissions 0700. Set
   `ACCOUNT` to the approved test merchant identifier and `STATE` to the
   directory path. Keep shell tracing off. Do not pass API keys as arguments.
3. Provision the test resources once. Use the same directory on every run.
   Leave `--webhook` out for the local beta. That option registers the
   canonical `POST https://abastevo.com.br/v1/fiscal/webhook` destination.
   It must stay unused until a dedicated, approved test endpoint is routed
   there. The production API refuses Fiscal billing configuration.

```sh
python3 -B -m unittest discover -s infra/stripe
python3 -B infra/stripe/fiscal.py test --account "$ACCOUNT" --state-dir "$STATE" --links-per-plan 2
python3 -B infra/stripe/fiscal.py test --account "$ACCOUNT" --state-dir "$STATE" --links-per-plan 2 --verify-only
```

Both commands specify two links per plan for a six-link rehearsal.
The default is one. Use the same integer in the range 1–16 for every
retry and verification. The provisioner persists `links_per_plan` and
appends slots in rounds across all three plans. An explicit increase
is possible before first use. Never shrink a pool. A link creation uses
the v2 idempotency namespace. A fresh GET must verify active test mode,
the metadata, one permitted completion and an integer completion count
of zero. A previously used slot blocks this pre-sale check even if
creation returned cached data. Reconcile consumed or abandoned attempts
separately. This command cannot discover resources outside its saved
state. Reconcile and deactivate legacy links in that account first.

The last command only reads provider resources. Preserve `fiscal-test.json`
as secret material with permissions 0600. Each successful step stores the
verified resource atomically. After a crash, check Stripe before retrying.
[Idempotency keys](https://docs.stripe.com/api/idempotent_requests) can
expire after 24 hours. Never start over in a fresh directory after an
ambiguous write. Reconcile missing resources under operator review. The
[webhook signing secret](https://docs.stripe.com/api/webhook_endpoints/create)
comes from creation. A later GET cannot verify a saved secret after rotation.
Verify delivery with a signed test event and rotate the receiver in sync
with the endpoint.

## Recover an interrupted sandbox creation

**B-BR-FIS-034 / BUC-FIS-STRIPE-RECOVERY.** The same operator may resume
a sandbox setup after a lost reply. Before each provider POST, atomically
persist one pending creation alongside its original capacity in private
state. Bind the account, resource, Stripe version, idempotency key and
exact arguments by digest. Preserve the first attempt time across retries.
Never put secret values or raw requests in a pending record.

1. Keep a synchronized host clock and the same protected state directory.
   With no previous unresolved calls, verified older state remains usable.
   Reconcile incomplete setups predating this record with the Dashboard
   before running the new provisioner. A missing record cannot prove an
   earlier request was never sent.
2. Check the [Stripe API v1 retry rules](https://docs.stripe.com/error-low-level#post-requests).
   Within 23 hours and 55 minutes of the first attempt, run the identical
   provisioning command. This local cutoff reserves five minutes before
   the 24-hour retention boundary for the CLI and network. A reversed
   clock, changed request, different capacity, omitted pending webhook,
   unresolved verification or expired window must stop before another POST.
   A dispatch check that detects expiration or a clock earlier than the
   last attempt records a persistent review hold. Correcting the clock
   cannot clear that hold. An unobserved clock error or a stale backup
   can still defeat time checks. Do not restore older state to retry.
3. On every create response, including a replay, read the resource again
   by ID and verify the current test object and settings before saving the
   resource or creating a dependent object. A cached success cannot show
   later edits, deactivation or a consumed link. Persist the confirmed
   record and clear the pending creation together. A webhook GET cannot
   confirm that a signing secret still works. Verify signed delivery.
4. If blocked, keep sales off and preserve the private file. Use the
   sandbox request log and idempotency key to reconcile actual account,
   timing and result with the Dashboard. Escalate uncertain creation or
   secret rotation to the merchant administrator. There is no automatic
   reset, replacement key, retry loop or import of unverified IDs.

## Receiver configuration

Use a disposable development database. The [configuration loader](../../../backend/internal/platform/config/fiscal.go)
requires `ANPFUEL_ENV=development`, `ANPFUEL_ENTERPRISE_ENABLED=true` and
all three offers. Leave Fiscal variables unset on shared production systems.
Inject values through the secret manager. Never copy the state file to the
service, expose bare checkout links or reuse another product's signing secret.

For local testing, run a dedicated [Stripe listener](https://docs.stripe.com/cli/listen)
in the authorized sandbox with a private terminal. It displays a signing
secret. Do not log the output. Confirm the sandbox's default API version is
`2026-09-30.endive` before the drill. Keep other product listeners isolated.

```sh
stripe listen --events checkout.session.completed,checkout.session.expired,customer.subscription.created,customer.subscription.updated,customer.subscription.deleted,invoice.paid,invoice.payment_failed,invoice_payment.paid,charge.refunded,charge.dispute.created,charge.dispute.closed \
  --forward-to http://127.0.0.1:8080/v1/fiscal/webhook
```

| Variable | Sandbox value or private state field |
| --- | --- |
| `ANPFUEL_FISCAL_MODE` | `test` |
| `ANPFUEL_FISCAL_SALES` | `false` outside a controlled sandbox checkout test |
| `ANPFUEL_FISCAL_LINK_POLICY` | `single_use_v1` required for sales or additional slots. |
| `ANPFUEL_FISCAL_WEBHOOK_SECRET` | Dedicated listener secret for local forwarding. Use `webhook.secret` only for the corresponding registered endpoint. |
| `ANPFUEL_FISCAL_PORTAL_URL` | `portal.url` |
| `ANPFUEL_FISCAL_{PLAN}_PRICE_ID` | `price_{plan}.id` |
| `ANPFUEL_FISCAL_{PLAN}_LINK_ID` | `link_{plan}_01.id` |
| `ANPFUEL_FISCAL_{PLAN}_LINK_URL` | `link_{plan}_01.url` |
| `ANPFUEL_FISCAL_{PLAN}_EXTRA_LINKS` | Optional ordered pairs `link_{plan}_02.id=link_{plan}_02.url` through slot 16. Substitute verified values and join pairs with commas, without spaces. |

Substitute STARTER, BUSINESS and SCALE for PLAN, lowercase for plan.
Verify the [prices](https://docs.stripe.com/api/prices/create) of 29990,
59990 and 159990 centavos respectively. Check one licensed item per
[Payment Link](https://docs.stripe.com/api/payment-link/create), no trial,
discounts, automatic tax, optional items or adjustable quantity. The
[customer portal](https://docs.stripe.com/api/customer_portal/configurations/create)
permits payment method changes, invoice history and cancellation at term
end without proration. Test that it cannot change plans. The public page
is `/fiscal/` and both provider returns lead to `/empresas/` on the public
site. Return to the isolated development tab to verify local state. Do not
sign into the public site with test identities.

## Delayed confirmations and retries

### Resume a pending checkout

**B-BR-FIS-040 / BUC-FIS-CHECKOUT-RESUME.** If an owner closes the page, loses a reply or signs in again during a
pending reservation, allow that same member to reopen the identical
sandbox checkout. The private company overview may include an optional
`billing.resume_operation_id` only for the current direct owner who
started that attempt, when the original link and reference still match,
the same plan is available, sales are enabled and the 1,800-second
window remains open. Never include a checkout URL, nonce or reference in
the overview. Exclude this control entirely from signed client responses.

1. Offer a single explicit resume action with the original plan and price.
   Keep new purchases closed while a reservation is pending. Do not open
   Stripe on page load, store the command in browser storage, generate a
   second operation or recover another member's checkout.
2. Require confirmation for this company. Reuse the original plan and
   operation through `checkout/start` with current session proof. Recheck
   authority, sales, provider evidence, expiration and link identity on
   every attempt. A stale, switched or interrupted view must not navigate.
3. Concurrent retries can only recover the original address. They must
   not consume another slot, extend the window, create another audit row
   or grant access. After an authoritative completion, disappearance of
   the link, sales stop, expiry or revocation, refresh the overview and
   reconcile any payment before further action. The provider remains
   responsible for enforcing one completed session across open tabs.

Run the [HTTP checks](../../../backend/internal/modules/organization/adapters/fiscal_checkout_resume_integration_test.go)
against a disposable PostGIS fixture, with race detection enabled. They
exercise concurrent sessions, changed authority, interrupted sales, altered
link and nonce, expiration and a signed completion before the next click.
After building `business-web`, run [the browser exercise](../../../business-web/tests/fiscal_billing.py)
with `python3 -B tests/fiscal_billing.py --chrome` from that directory.
Use `--screenshots DIR` to capture only the synthetic subscription section.
The browser blocks provider navigation. The two identical attempts must
use the same operation, plan, address and reference. A third click after
a signed completion must return HTTP 409, remove the stale control and
refresh the pending review without another navigation. Repeat with an
authorized hosted sandbox before acceptance.

### Expiration and delivery

- One owner command reserves a reference for 1,800 seconds. Only a retry
  with the same organization, member, operation ID and plan can retrieve
  that link while pending and sales remain open. Reuse the original request
  on a lost response. A second command cannot open another checkout.
- At expiry, an unresolved reservation enters `REVIEW`. It prevents new
  checkouts, link replay and paid writes until it is
  [closed](#abandoned-checkouts-renewal-grace-and-closure). A signed
  checkout completed inside the window can still settle after delayed
  delivery. Completion at or after the deadline requires review. A
  scheduled cancellation alone cannot reopen checkout after the paid
  period. Wait for a signed terminal state or a confirmed renewal.
- Bound each network address to 60 deliveries, refilled at three per second,
  and the endpoint to eight at a time after a wait of up to two seconds
  (B-BR-FIS-116). Both checks run before the body is read. Answer 429 or 503
  with `Retry-After`. The body itself must arrive within two seconds.
- Verify the signature over the exact received bytes before comparing
  retries. For the same event ID, object key order, insignificant JSON
  whitespace and the top-level `pending_webhooks` count do not change
  settlement evidence. A changed accepted payment intent or amount yields
  HTTP 409. Keep the original observation immutable and investigate the
  discrepancy in the sandbox Dashboard. Use a fresh disposable database
  for the first drill on this revision. Earlier development snapshots stored
  raw-body hashes, which can conflict with normalized evidence on replay.
  Preserve any earlier database separately for reconciliation.
- Compare the checkout, subscription, invoice and payment in that sandbox
  with the private audit record. Request redelivery of missing genuine
  events to the correct receiver, then recheck the company overview. Never
  edit the journal, insert a fabricated webhook, delete a reservation or
  grant access from a screenshot. An abandoned attempt without a signed
  expiry stays blocked until the audited operator resolution below.
- The provider should deactivate a link on its first completed session.
  A local sales stop or reference timeout cannot invalidate an already
  opened page. Test two simultaneous tabs with the provider. Keep links private.
  Reconcile duplicates and disable the affected sandbox link. Before any
  commercial release, require one provider session per reservation with
  idempotent creation, confirmed expiry and a tested recovery process.

## Acceptance and shutdown

- Have a verified owner initiate a checkout from Empresas. Bind an opaque
  [client reference](https://docs.stripe.com/payment-links/url-parameters)
  to one pending intent, price, organization and environment. Reject missing,
  reused or wrong references. Use [Stripe test data](https://docs.stripe.com/testing)
  only. Check that the browser return alone grants nothing.
- Match the endpoint version `2026-09-30.endive` and the eleven events below.
  [Verify signatures](https://docs.stripe.com/webhooks) on the raw request.
  Test duplicate and reordered deliveries, foreign scopes and live payloads.
  Verify exact currency, gross amount, subscription, customer, link, price
  and period before credit. Quarantine orphan payments for review.
- Exercise each case against the actual receiver. Keep sales closed until
  payment, authorization and reconciliation tests all pass. These instructions
  describe acceptance criteria and provide no evidence of a successful charge.

| Events | Check |
| --- | --- |
| `checkout.session.completed` | Match the reserved checkout once. |
| `checkout.session.expired` | Close only a matching, unpaid reservation. Never grant or revoke a paid term. |
| `customer.subscription.created`, `customer.subscription.updated`, `customer.subscription.deleted` | Reconcile identity, cancellation and term without granting an unpaid extension. |
| `invoice.paid`, `invoice_payment.paid`, `invoice.payment_failed` | Correlate settlement evidence, renewal and failure without double credit. |
| `charge.refunded`, `charge.dispute.created`, `charge.dispute.closed` | Reconcile refunds and dispute outcomes with the original payment. |

To stop, close new checkouts and deactivate the specific Fiscal links in
the sandbox. Preserve the endpoint, portal, records and existing evidence
during reconciliation. Recheck the purpose and ownership of each resource
before any provider action. Never test by charging a customer.

## Abandoned checkouts, renewal grace and closure

The rules are [B-BR-FIS-110 to 114](../modules/fiscal-issuance.md#13-subscription-recovery-renewal-and-quota-rules).
All evaluation is on read from the immutable inbox, with the database clock.

### Close an abandoned reservation

| Evidence for an unbound reservation | Result |
| --- | --- |
| Younger than 1,800 seconds | `UNPAID`, the original owner may resume it |
| Older, with no matching expiry or resolution | `REVIEW` |
| Signed expiry for the same link, reference, plan and amount, 88,200 seconds after the reservation | Closed. The company may start again |
| Audited operator resolution, same age | Closed. The company may start again |
| Any signed completion for that link, before or after closure | The closure has no effect. Settle or review the completion |

The waiting time is the 1,800-second window plus 24 hours, so a session
opened in another tab during the window has also expired. The 24-hour
session lifetime is the provider's documented default as known on
2026-12-29. It is **UNCONFIRMED** here because no provider page was opened
in this work. Confirm it in the sandbox before any commercial use.

The registered sandbox endpoint must send this event. `fiscal.py --webhook`
now expects eleven events, so an endpoint created with ten fails its check
and needs an operator to add `checkout.session.expired` in the Dashboard.

An expired session never affects a completed one. A session that is both
expired and completed is contradictory and stays in `REVIEW`. The closed
reservation keeps its provider link, so each new attempt still consumes
another slot of the finite pool. A completion that arrives after a
replacement was started puts the company in `REVIEW`, because two payments
may exist.

Use the operator command only when no signed expiry arrived, for example
because the owner never opened the page. First deactivate the link in the
sandbox Dashboard, then check that it shows zero completed sessions and no
open session. Run it inside the API container with the ordinary runtime
login. `show` lists only the operation ID, plan, age and state.

```sh
ops enterprise fiscal-checkout show --org "$ORG" --operator "$OPERATOR"
ops enterprise fiscal-checkout resolve --org "$ORG" --checkout "$CHECKOUT" \
  --reason link.unused --operation-id "$NEW_UUID" --operator "$OPERATOR"
```

`link.unused` means the provider shows no session for the link.
`session.expired` means it shows only expired sessions whose event was not
delivered. Reuse the operation ID only to retry the same command. The
resolution is append-only and has no undo. It cannot be used when a
completion, a refund or any other payment evidence exists: those cases
stay in `REVIEW` for reconciliation.

### Renewal grace

The provider closes a renewal some time after the term ends, and events may
arrive in any order. `GRACE` keeps the previous paid access for
`RenewalGraceSeconds` in the [settlement policy](../../../backend/internal/modules/fiscalissuance/domain/settlement/settlement.go).
**The value of six hours is pending owner approval.** Change it in that one
constant.

- The paid chain must be complete up to the term that just ended, with its
  last subscription snapshot active and not cancelling.
- Any refund, dispute (even one won) or failed charge for that term or for
  the renewal refuses grace. So does a terminal, past-due or contradictory
  snapshot.
- Partial, consistent renewal evidence is compatible with grace. Complete
  evidence replaces it with the new `ACTIVE` term.
- Signed calls and web writes continue. Calls count against the ended term
  and its remaining allowance. `X-Fiscal-Term-End` still names the paid
  term. No new checkout is offered.

### Refund after termination

A terminal subscription whose refunded payments were all returned in full
is `ENDED`, and the company may subscribe again. The latest cumulative
refund decides. A later smaller amount, another charge for the same intent
or a partial refund stays in `REVIEW`. A lost dispute also stays there.

### Archive and closure

Archive, closure request and the scheduled closure job refuse a company
whose Fiscal subscription may still be charged. The check reads the stored
evidence and does not depend on the Fiscal sales or mode settings. Schedule
the cancellation in the provider portal and wait for its signed event, then
repeat. If a cancellation is withdrawn during the closure period, the job
fails and the company stays archived until an operator reviews it.

### Open owner decisions

1. Approve the grace length.
2. Replace the static, single-use links with server-side Checkout Sessions.
   That gives each reservation its own expiry and removes the limit of 16
   attempts per plan, but it needs a restricted merchant key on the server.
   Until the owner decides, no merchant key belongs on this API and
   abandoned attempts keep consuming links.
3. Decide how a lost dispute or a partial refund on an ended subscription
   is settled with the customer.

## Incomplete renewal evidence

**B-BR-FIS-BILL-003 / BUC-FIS-BILL-03.** Stripe [does not guarantee
event order](https://docs.stripe.com/webhooks#event-ordering). Treat a
nonempty [subscription invoice reference](https://docs.stripe.com/api/subscriptions/object)
as an outstanding reconciliation obligation for that term. An otherwise
settled third month cannot restore API access while a second-month invoice
named by the subscription is absent. Require its exact interval, paid
invoice, payment-intent link and clearance of any linked adjustment.
Return REVIEW and no active term. A denied request must not post a sale
or charge its quota. Replay the full evidence on delivery of late events.
A partial refund or open dispute still prevents activation. A resolved
winning dispute and unrelated merchant activity must not cause a permanent
block. Preserve the terminal-state path and do not manufacture fixed
thirty-day terms or infer a missing invoice from the calendar.

For automatic access in this beta, the supported single-item monthly
plan has no trial, proration or pause. Compare the actual start and end
seconds from signed invoice lines. Require one uninterrupted chain from
the initial invoice to the current one, even when a whole intermediate
snapshot is missing. Gaps, overlaps, a changed billing anchor or a resumed
contract outside that profile may need manual review. This is an Abastevo
eligibility rule. It makes no claim that the provider has failed to collect
a payment. Preserve amounts and history while reconciling.

## Single-completion link reservations

**B-BR-FIS-026 / BUC-FIS-LINK.** In a dedicated, empty development
sandbox, a verified company owner can reserve one previously unused
Fiscal link per checkout attempt. Preserve the existing hosted billing
pattern, test prices, webhook isolation, private provisioner and API
without merchant credentials. Keep live billing closed.

- Pre-provision new, private, card-only test links with
  [restrictions.completed_sessions.limit set to one](https://docs.stripe.com/payment-links/customize)
  and check the returned policy and active state. Create one to sixteen
  slots per plan. Never apply this shared limit to legacy links. A link
  can create multiple sessions. Verify provider behavior with simultaneous
  tabs before relying on it for a customer. This limit is separate from
  the local reservation window and provider expiration.
- Require ANPFUEL_FISCAL_LINK_POLICY=single_use_v1 when sales are on.
  Keep the existing primary link pair per plan. Additional slots may be
  configured via ANPFUEL_FISCAL_{PLAN}_EXTRA_LINKS as comma-separated
  ID=URL pairs. Reject duplicates, cross-product overlap, unapproved
  origins, incomplete pairs and excess capacity. A setting cannot prove
  the remote restriction. Use verified provisioner output only.
- Reserve the provider link once across organizations in the same
  transaction as the original owner command, audit and random reference.
  Do not reuse a link after local expiry, payment, cancellation or
  rollback of a deployment. Only a replay of the original pending command
  by the same authorized owner can recover the exact assigned link.
  Never expose another reservation or silently move to a new URL.
  Capacity exhaustion fails closed with no audit or checkout committed.
- A [client reference](https://docs.stripe.com/payment-links/url-parameters)
  is browser-controlled. Bind completion to the signed provider link and
  require the independent random reference and all settlement evidence.
  A substituted or missing reference cannot activate an organization.
  Keep legacy records readable under their original policy. Do not
  initiate or reissue legacy checkouts. Preserve the old and new event
  trail through migration, recovery and replay. No raw provider link ID
  or URL in business tables, analytics or logs.

Use the [metadata copied to Checkout Sessions](https://docs.stripe.com/api/payment-link/create)
to check the signed policy marker `abastevo_fiscal_link_policy=single_use_v1`
and exact slot `abastevo_fiscal_slot` such as `starter_02`. Treat a missing
or different value as invalid evidence. This extra configuration check
cannot replace verifying the actual restriction and current provider count.


### Migration, recovery and capacity

[Migration 607](../../../backend/db/migrations/000607_fiscal_link_reservations.sql)
adds separate unique indexes on the digests of the provider ID and its URL.
The [reservation query](../../../backend/db/queries/fiscal/billing.sql)
also refuses a link with an existing signed completion in the inbox.
No lookup of another company's row is needed. The original reference
remains random. The link ID, URL and reference must never appear in an
operational report. The application returns 503 for exhausted capacity or
a changed replay target. The sales switch only indicates whether sales are
allowed. It cannot guarantee a slot remains available during a race.
Additional links require separately verified unused capacity. Preserve
slot ordering and the existing price, link ID and URL on every reload.

A legacy row has empty link fields. Its historical checkout is read
only from previously stored evidence without a link digest. A new attempt
must have both digests. The unvalidated check constraint protects new
inserts while allowing old rows to survive. Do not validate it over
historical rows until there is a reviewed archival or migration decision.
Reconcile old pending checkouts separately. No legacy attempt can be
redirected to a new link. For rollback keep sales disabled and preserve
the migrated database. Never run an older writer or webhook handler
against this schema. Replay only original, authentic provider events.

Keep a pool confined to one database and one test merchant. A new
database, stale restore or rotation does not reset a Stripe limit or
prove an old URL unused. Before resuming, compare each provider count,
lost or delayed confirmation, unresolved session and local reservation
with the operator's private state. Quarantine discrepancies. Retain
already assigned slots when restoring access for settlement. Before
allowing a different rollout, recheck both the old and new inventory.
The current script prepares a bounded rehearsal. It cannot automatically
replenish a running commercial catalog.

For local verification use the [PostGIS and Chrome instructions](workspace.md#reproduce-the-beta-checks).
Run all `TestFiscalStripe` cases, including the two-owner race, signed
orphan completion, rotation, wrong or missing client reference and
extra slot. Verify JSON redaction and independent source signatures.
Test the same scenarios in the dedicated authorized sandbox before
claiming provider acceptance.

### Local evidence for d901e5d1a

The 2026-12-29 MT exercise used synthetic payment events throughout.
Real PostgreSQL with PostGIS and ordinary runtime roles exercised a
two-organization race for one slot. One request succeeded, the other
returned 503 without committing the attempt or its audit event. Replay
preserved the original URL. Changing it failed closed. An additional
verified slot allowed the previously refused command to proceed.
A completed link without a local reservation remained unassigned.
Reusing a consumed URL with a different ID failed. A missing or switched
reference held the original reservation for review without assigning
access to the other company.

A forced migration failure rolled back. Retry and replay through 607
passed with legacy data. The regenerated grant set changed only the
schema version. A separate Chrome scenario intercepted external navigation
and exercised signed activation and refund lockout. A dump restored on
the same disposable server preserved 38 rows across 12 tables, both
reservation and event digests, forced RLS and three new indexes. This
does not establish an off-host restore or an operational recovery time.
The company authorization matrix exercised 660 cells across ten ordinary
roles, with 253 permitted and 407 refused. Its existing scope exclusions
remain in force, including station-only roles and unrouted permissions.

The selected CLI grant did not pass the dedicated sandbox preflight.
No product, link, subscription or payment was created with the provider
during this exercise. Keep merchant validation and commercial release open.
