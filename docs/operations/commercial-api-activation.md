# Abastevo Commercial API activation and VPS rollout runbook

Scope: namespace `abastevo-temp` on the shared VPS (`4 vCPU / 16 GB RAM / 200 GB disk`), `https://abastevo.com.br` and `https://api.abastevo.com.br`. Related decision: [ADR-030](../decisions/030-abastevo-commercial-api.md). Module specification: [commercial-api.md](../enterprise/modules/commercial-api.md).

Never print, paste or commit verifier secrets, Stripe webhook secrets, DSNs or customer API keys.

## Pre-flight gates before enabling sales

1. Legal review of the PT-BR Commercial API Terms (`2026-12-20.v1`), DPA/LGPD posture and optional ANP Fala.BR clarification.
2. Field provenance check confirming RFB/CNEFE/OSM obligations (community observations, `S-ESP-03`, `S-ESP-05` and EV/OCM remain excluded).
3. Isolated VPS-shaped load test (`1 vCPU / 1 GiB` API + DB) confirming p95 latency and zero impact on public `/v1/stations`.
4. Confirm the other unrelated service on the shared host is healthy before and after any Caddy reload.
5. Verified backup receipt (`abastevo-daily-backup`) present and recent.

## Environment variables (API container only; all default off)

| Variable | Purpose | Required when |
|---|---|---|
| `ANPFUEL_DATA_API_ENABLED` | Mounts `/v1/data/*` and `/v1/developer/*` | Always (`true`/`false`) |
| `ANPFUEL_DATA_API_FREE_SIGNUP_ENABLED` | Opens free `developer` workspace creation | Self-service onboarding |
| `ANPFUEL_DATA_KEY_VERIFIER_SECRET` | Dedicated 32+ byte HMAC pepper (`EMP-DATA-002`) | `ENABLED=true` |
| `ANPFUEL_DATA_KEY_VERIFIER_SECRET_NEXT` | Optional 32+ byte second secret that is still accepted ([how to replace the primary](#replacing-the-verifier-secret)) | Secret rotation only |
| `ANPFUEL_DATA_API_PORTAL_ORIGIN` | Allowed browser Origin for `/v1/developer/*` (live: `https://developers.abastevo.com.br`) | Optional |
| `ANPFUEL_DATA_API_CACHE_ENTRIES` | Bounded LRU response cache entries (default `512`, `0` disables) | Optional |
| `ANPFUEL_DATA_API_CACHE_TTL_SECONDS` | Cache TTL seconds (default `120`) | Optional |
| `ANPFUEL_DATA_API_AUTH_CACHE_TTL_SECONDS` | Key auth cache TTL (default `20`, max `30`) | Optional |
| `ANPFUEL_DATA_API_SANDBOX_RATE_PER_MIN` | Per-IP rate limit on `/v1/data/sandbox/*` (default `30`) | Optional |
| `ANPFUEL_DATA_API_BILLING_MODE` | `""` \| `test` \| `live` (`test` refused outside `development`) | Paid billing |
| `ANPFUEL_DATA_API_SALES` | Opens new Stripe Payment Link checkouts | Paid sales only |
| `ANPFUEL_DATA_API_STRIPE_WEBHOOK_SECRET` | Stripe webhook signing secret (`whsec_*`) | `BILLING_MODE` set |
| `ANPFUEL_DATA_API_STRIPE_PORTAL_URL` | Stripe Billing Portal login URL | `BILLING_MODE` set |
| `ANPFUEL_DATA_API_{STARTER,BUSINESS,SCALE}_{PRICE_ID,LINK_ID,LINK_URL}` | Provisioned IDs from `infra/stripe/commercial_api.py`; the API does not start when two plans share one | `BILLING_MODE` set |

The API warns at startup with `config.secret-reused` when a secret serves two
purposes: a verifier secret equal to `ANPFUEL_CURSOR_SECRET`, or
`ANPFUEL_STORE_BINDING_KEY` equal to `ANPFUEL_STORE_TOKEN_KEY`. The warning
names the variables, never a value, and the process keeps running. Do not
replace a store key without a migration plan: stored purchases depend on both.

### Replacing the verifier secret

New keys are signed with the primary secret only. A key is checked with the
primary and then with `_NEXT`, and nothing signs an existing key again. The old
secret therefore moves to `_NEXT` and stays there while a key signed with it
still works. Set `_NEXT` in `abastevo-temp-secrets`: the deployment passes only
the primary from `abastevo-api-billing`, where it wins over the same name in
`abastevo-temp-secrets`.

1. Put the new secret in `_NEXT` and restart the API, so that both instances of
   the next rollout know it.
2. Swap them: the new secret becomes the primary and the old one goes to
   `_NEXT`. Restart. Check that a key issued before the swap still answers `200`.
3. Remove `_NEXT` only when every key issued before the swap has expired, was
   revoked or finished its rotation. A key can last two years, and removing the
   old secret earlier refuses all of them with `401`.

When the old secret is the cursor secret, the warning names `_NEXT` until step 3.

## Rollout sequence

1. Merge protected PR `dev → main`; wait for signed `release-staging` artifact and `abastevo-deploy-agent` migration through `000326`.
2. Check that the migration job printed `runtime grants: N added, N removed`. It gives `abastevo_runtime` the list of the release; [nothing is applied by hand](enterprise-activation.md#after-every-later-release).
3. Provision Stripe resources outside the checkout in a mode-`0700` state directory:
   ```sh
   python3 infra/stripe/commercial_api.py test --account "$ACCOUNT" --state-dir "$STATE"
   # after live merchant review:
   python3 infra/stripe/commercial_api.py live --account "$ACCOUNT" --state-dir "$STATE" --webhook
   ```
4. Apply the updated `infra/k8s/staging/web-caddy-configmap.yaml` and restart the web deployment after verifying the diff against live state (preserve unrelated host Caddy rules).
5. Create Kubernetes Secret `abastevo-api-billing` and set `ANPFUEL_DATA_KEY_VERIFIER_SECRET` in `abastevo-temp-secrets`, keeping `ANPFUEL_DATA_API_SALES=false` initially.
6. Confirm smoke checks:
   - `GET /health/ready` → `200`
   - `GET /developers/`, `/developers/docs/`, `/developers/reference/`, `/developers/openapi.json` → `200` with clean CSP (`default-src 'self'`)
   - `GET /developers/console/` → `X-Robots-Tag: noindex, nofollow`, `Cache-Control: no-store`, `Referrer-Policy: no-referrer`
   - `GET /v1/data/sandbox/stations` → `200` with `"sandbox":true`
   - Synthetic workspace → issue key → call each `/v1/data/*` route → confirm `RateLimit-*`, `Abastevo-Source-Attribution: Fonte: ANP`, `ETag`/`304` (zero quota debit) → revoke → immediate `401`
   - Check PostgreSQL logs show zero `permission denied` errors.
7. Grant 5–10 beta design partners temporary tiers via `/ops api grant-pilot --workspace <uuid> --plan business --until <RFC3339> --operator <id>`.
8. Only after beta acceptance and legal sign-off, flip `ANPFUEL_DATA_API_SALES=true`.

## Kill switches and rollback

- **Pause new sales:** set `ANPFUEL_DATA_API_SALES=false` (active subscribers continue working; webhooks stay active).
- **Pause free signups:** set `ANPFUEL_DATA_API_FREE_SIGNUP_ENABLED=false`.
- **Full API shutdown:** set `ANPFUEL_DATA_API_ENABLED=false` (public site/app, Revendas and Empresas stay unaffected).
- **ANP objection / source withdrawal:** record a `WITHDRAWN` row in `enterprise_data_source_reviews` for the affected digest; reads fail closed with `503 api.source_withdrawn` and clear cached entries immediately.
- **Database rollback:** migrations are forward-only; never drop billing tables or restore an old DB over settled payments.
