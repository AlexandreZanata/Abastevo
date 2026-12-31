# Activate Abastevo Pauta

[Product](../product/pauta.md) · [Billing rules and payment exception recovery](../product/pauta-billing.md) · [Referrals](../product/pauta-affiliates.md)

## Provider setup

Use the authorized Brazilian merchant's **current Stripe CLI login**.
Compare the merchant ID and mode in the Dashboard first. Use the same
merchant as the hosted card checkout, with dedicated resources, event
destination and webhook secret. Never reuse a different endpoint's secret.
The service needs no account-wide API credentials.

Keep one operator-owned private state directory per installation outside
any checkout (0700, encrypted storage, no shell tracing). Use a durable
backup with the same controls before provisioning again. The state file
contains the signing secret after creating the endpoint. Never print,
log or commit it. Recover lost state from the backup and verify resource
ownership in Stripe before changing anything. Idempotency keys alone do
not guarantee deduplication across days.

Run the following in test mode first, substituting the verified account ID
and private directory via the environment. After testing, run in live mode
only for the authorized offer. The first invocation verifies the merchant,
one monthly BRL 49.90 card price, hosted portal and Payment Link. It does
not change the default portal or connect a webhook.

```sh
python3 infra/stripe/pauta.py test --account "$MERCHANT_ID" --state-dir "$STATE_DIR"
```

## Deployment sequence

1. Deploy the signed release with the migrations and public landing page.
   The migration job applies the [generated grants](../../infra/db/runtime-role.sql)
   of the release to the runtime role and prints `runtime grants: N added, N removed`
   ([runtime role](enterprise-activation.md#after-every-later-release)). Check that line.
   A pod restart alone does not apply Kubernetes environment references.
2. Check that the public catalog shows current samples, prices and the
   correct city destinations. While the provider is unset, the webhook
   returns 503 and sales stay closed. Run the same provisioning command
   with `--webhook` for the intended mode once the route is reachable.
   Never point two modes at the same running service. The API refuses to start
   with test mode unless `ANPFUEL_ENV` is `development`, so a test purchase
   never grants a term in the public database. Test on an isolated installation
   or local signed replay before configuring the live endpoint.
3. Supply Secret `abastevo-pauta` only to the API through the [deployment references](../../infra/k8s/staging/api-deployment.yaml).
   Use a protected file or secret input stream. Do not use shell arguments,
   service logs or a ConfigMap for secret values. Map the fields below.
   Leave the affiliate switch and key absent. Verify their absence on rollout.
4. Restart the API with its reviewed optional references. Verify readiness,
   invalid signatures, a signed delivery, rejection of anonymous edition
   attempts, origin enforcement and zero access from a return URL. Confirm
   the support and portal links. Enable new sales only for the verified
   live configuration. Confirm the live catalog and hosted price again.
5. Monitor Stripe failed deliveries, aged pending payments and the
   [operator queue](../product/pauta-billing.md) during sales. Inspect
   customer and subscription IDs only in the authorized Stripe session.
   The [Stripe hosted login](https://docs.stripe.com/customer-management/activate-no-code-customer-portal)
   can show the latest active customer for a shared email address. Verify
   the product name before cancelling. Support must handle any mismatch.
   Never request a card number, login code or account key.

| API secret key | State field or value |
| --- | --- |
| ANPFUEL_PAUTA_MODE | test or live |
| ANPFUEL_PAUTA_PRICE_ID | price.id |
| ANPFUEL_PAUTA_LINK_ID | link.id |
| ANPFUEL_PAUTA_LINK_URL | link.url |
| ANPFUEL_PAUTA_PORTAL_URL | portal.url |
| ANPFUEL_PAUTA_WEBHOOK_SECRET | webhook.secret |
| ANPFUEL_PAUTA_SALES | false until approved for sale |

## Recovery

Disable new sales and deactivate only this Payment Link in Stripe. Keep
the webhook and portal online for existing subscriptions. An active or
unresolved renewal blocks account deletion even if the final payment
arrives between the preflight and the account update. A payment received
after deletion is an exception requiring manual review. Do not reverse a
migration or disable webhook processing as a sales control. When rotating
the signing secret, overlap Stripe validity, replace the private state and
API Secret, restart the API, verify delivery and retry failed events.

## Payment health check

Use `abastevo pauta-health` on the restricted host or
`/ops pauta health --operator "$ANPFUEL_OPERATOR_ID"` in the API container.
The read is local to the database. A nonzero process exit means the read
failed. Never interpret a failed read as an empty queue.

| JSON count | Operator follow-up |
| --- | --- |
| `unmatched_paid_invoices_over_30m` | Check delivery of the original signed checkout, subscription, invoice and invoice-payment events. This includes unbound invoices and both modes, excluding confirmed full refunds without a dispute. Verify the correct merchant and mode, restore missing deliveries from Stripe, then confirm the term and rerun the check. Do not ask the customer to pay twice. |
| `deleted_account_renewals` | Investigate each live contract still renewing after account deletion. Review cancellation and subsequent reactivation in Stripe. Escalate to the authorized billing operator to stop unintended renewals and assess any later charges. Never recreate the account or transfer access. |
| `link_exceptions_total` | This cumulative count covers both modes and includes resolved cases. On an increase, inspect the open queue with `abastevo pauta-queue` and follow the [restricted recovery procedure](../product/pauta-billing.md#restricted-recovery-procedure). |

Any nonzero value in the first two counters calls for review. Check after
activation, event replays and provider incidents. Compare results with
Stripe delivery failures because a missing invoice webhook cannot appear
in a local invoice count. Keep case evidence inside the authorized tools.
