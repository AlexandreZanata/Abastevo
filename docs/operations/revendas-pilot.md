# Revendas and free pilot operations

The [product rules](../product/revendas-and-enterprise-pilot.md) apply independently. Company approval never depends on Stripe. The Play distribution uses internal staff and fleet identifiers, with tracking and receipt capture disabled.

## Approved companies

A representative signs in at `/empresas/`, accepts the free pilot declaration and shares the displayed organization UUID through support. Never ask for an account key or invitation secret. Confirm that the requester represents the company. Approval changes the audited `organizations` capability for that one UUID. An authorized operator runs the following inside the serving API container with the ordinary runtime login. Use a real operator UUID and a new operation UUID for each intended change.

```sh
/ops enterprise capability show --org "$ORG" --capability organizations --operator "$OPERATOR"
/ops enterprise capability set --org "$ORG" --capability organizations --operator "$OPERATOR" --expected-revision "$REVISION" --operation-id "$OPERATION" --enabled
```

Take the revision from the first command. Retry the exact same request only after an ambiguous outcome. For withdrawal read the revision again and use a different operation UUID and `--disabled`. The owner refreshes their registration, completes outstanding setup and activates the organization. They can add vehicles, issue single-use invitations and manage field permissions. The driver accepts an invitation in the app and selects the company. Verify the driver's access separately from the owner. Retain synthetic organizations as demonstrations. Never convert an old receipt in place or turn on enterprise billing for the pilot.

## Revendas deployment

1. Confirm the protected release, the deployed SHA, migrations through 000325 and a recovery point. Apply the release's `infra/db/runtime-role.sql` for the ordinary API/worker role with the migration owner, following [enterprise activation](enterprise-activation.md). The role inventory refuses mismatched schemas. No provider configuration is needed for the public calculator.
2. Check the landing bundle in the signed release. The web deployment reads a separate ConfigMap. Compare the active Caddy configuration before updating it from `infra/k8s/staging/web-caddy-configmap.yaml`, restart the web deployment, check rollout and confirm both public and shared-link headers. Preserve unrelated changes. Never log the query or the opaque public proposal ID.
3. Use the signed-in Stripe CLI with the intended Brazilian merchant, a mode-0700 state directory outside the checkout and a distinct database for local testing. Run `python3 infra/stripe/revendas.py test --account "$ACCOUNT" --state-dir "$STATE"` before provisioning in live mode. Keep the owner-only state file for every future run. It holds identifiers and, after webhook creation, the signing secret. Reusing it verifies the existing product, price, payment link and portal. Never publish a direct payment link. The authenticated checkout reserves an account reference. The shared merchant's private API key stays outside the service.
4. After the API route is installed, run the same command for `live` with `--webhook`. Verify endpoint mode, pinned version, the exact payment link, scope on checkout and subscription, BRL 7990 centavos per month, no trial or coupons and card-only checkout. Configure only the API container via the dedicated optional Kubernetes Secret `abastevo-revendas`. Use the exact seven `ANPFUEL_REVENDAS_*` names in the deployment manifest. Set MODE, PRICE_ID, LINK_ID, LINK_URL, PORTAL_URL, WEBHOOK_SECRET and SALES. Never type secrets into command arguments. Verify secret references before the rollout. A missing configuration closes checkout. A partial payment configuration fails startup.
5. Check readiness, anonymous catalog, rejection of unsigned notifications and unauthorized writes, portal entry, proposal noindex and company login. Validate a sandbox purchase with the Stripe test card and signed delivery locally. Never charge a customer for a smoke test. Confirm the real webhook's delivery and payment reconciliation on its first legitimate sale.

Use `/ops revendas health --operator "$OPERATOR"` for aggregate counts. `/ops revendas queue --operator "$OPERATOR"` lists payment exceptions. Use `/ops revendas match --operator "$OPERATOR" --case "$CASE"` with the private session reference on stdin only. Investigate unmatched payments against the merchant dashboard. A copied or repeated checkout can produce an unassigned payment. Cancel the extra subscription and refund any duplicate payment after verifying the buyer. The exception clears through signed provider facts. No grant is issued by a browser return, customer email, CLI match or unknown subscription.

If sales need to stop, turn SALES off, keep the webhook and portal configured and disable the specific Payment Link at Stripe to prevent reuse of old URLs. Roll back web configuration using the last verified ConfigMap. Keep payment reconciliation available to existing subscribers. Do not drop tables or restore a previous database over received payments.

Public proposals are accessible by possession of the link until revocation, owner deletion, suspension or 90 days. The existing account retention sweep removes expired rows in bounded batches and clears unused brands after the longest supported billing term. A seller can revoke by URL after subscription expiry. The verified paid term controls publishing. A full refund removes access, and cancellation at period end preserves remaining time.
