# Abastevo Commercial API

Status: `PROPOSED` → local construction per [ADR-030](../../decisions/030-abastevo-commercial-api.md). Live sales, legal review, NFS-e integration and VPS rollout remain separately gated.

## 1. Purpose

Sell managed, versioned, reliable programmatic access to organized Brazilian fuel station and official price data for mobility apps, fleet management platforms, ERPs, logistics systems, vehicle-rental systems and automotive-benefit fintechs. The free public website and mobile apps remain free; revenue funds managed infrastructure, normalization, historical organization, availability and support.

## 2. Scope

- **In scope (MVP / Beta):** self-service developer workspace (free tier + paid tiers), API key lifecycle (issue, rotate with overlap, revoke, optional IP/CIDR allowlist), commercial `GET /v1/data/*` endpoints (datasets, revisions, stations, CNPJ lookup, nearby PostGIS search, incremental changes, current official prices, organized price history, regional benchmarks/ranking, usage self-read, frozen synthetic sandbox), sharded metering and hard-cap quotas, ETag/`304` caching, Stripe Payment Links + Billing Portal + webhook reconciliation, usage/expiry/ANP-week alerts, `/ops api` operator tooling, standalone OpenAPI 3.1 contract (`contracts/openapi/commercial-v1.yaml`), and static `developer-web/` portal + Diátaxis documentation + console.
- **Later (post-validation):** Asaas Pix/Pix Automático/Boleto + automated NFS-e, signed price-change webhooks (evolving `org_data_watchlists`), bulk CSV/Parquet exports via private S3, official TS/Python SDKs, dedicated `abastevo-data-api` Kubernetes deployment if load demands.
- **Out of scope:** community observations (until `SRC-GEN` relicensing closes), `S-ESP-03` enforcement and `S-ESP-05` PMQC (until dataset licenses are confirmed), EV/OCM catalog (until ODbL/provider terms close), private organization/fleet records, guaranteed real-time pump prices or financial SLA penalties while running on a single shared VPS.

## 3. Entities and ownership

- **Commercial Workspace (`commercial_api_workspaces`):** owned by an `accounts.id` (verified account). Each account may hold at most **one active free (`developer`) workspace**. Maps 1:1 to a dedicated organization-boundary UUID (`workspace_id`) used for RLS isolation without granting fleet-pilot capabilities.
- **Terms Acceptance (`commercial_api_terms_acceptances`):** immutable record of `account_id`, `workspace_id`, `terms_version`, `terms_sha256` and `accepted_at`.
- **API Key (`commercial_api_keys`):** owned by `workspace_id`. Format `abv_data_<uuid>.<64-hex>` (reusing `orgdata/domain.Bearer`). Only the HMAC-SHA256 digest (keyed by `ANPFUEL_DATA_KEY_VERIFIER_SECRET`, with optional `_NEXT` rotation secret) is persisted. Tracks immutable terms (`label`, `scopes`, `issued_at`, `expires_at`, `ip_allowlist`), mutable state (`ACTIVE`, `ROTATING`, `REVOKED`), `family_id` (carries rate limits across rotation), `replacement_id` and `overlap_until`. Secret is revealed exactly once on issuance/rotation.
- **Key Activity (`commercial_api_key_activity`):** separate mutable timestamp row (`last_used_at`) so immutable key terms stay write-protected.
- **Plan Catalog & Rate Policy (`commercial_api_plans`):** immutable plan revisions (`developer`, `starter`, `business`, `scale`) defining monthly call ceiling, per-minute rate limit, burst, history depth (weeks/months or full), max active keys, IP allowlist eligibility and price in centavos BRL.
- **Billing Checkouts / Contracts / Paid Terms / Events / Exceptions (`commercial_api_billing_*`):** mirrors `revendasbilling`'s zero-secret Stripe Payment Link ledger, isolated with `metadata[abastevo_billing_scope]=commercial_api`. Domain-separated SHA-256 digests only — no raw Stripe IDs exposed to external callers.
- **Usage Buckets & Daily Aggregates (`commercial_api_usage_buckets`, `commercial_api_usage_daily`):** sharded counters per `(workspace_id, term_start, shard)` for lock-free increments, plus daily rollups per `(workspace_id, term_start, day, endpoint_group, status_class)`. Zero PII and zero request coordinates.
- **Alert Ledger (`commercial_api_alerts`):** idempotent records per `(workspace_id, term_start, kind, threshold)` preventing duplicate 80%/100%/expiry/new-week notices.

### Field-by-field provenance matrix (MVP v1)

| Response field / endpoint | Underlying source | Rights status | MVP policy |
|---|---|---|---|
| `station_id` | Internal canonical UUID | Owned | **Include** |
| `cnpj_normalized`, `display_name`, `legal_name`, `municipality_code`, `state` | `S-ESP-01` (ANP registry) | `EDR-394` (accepted risk) | **Include** with `Fonte: ANP`; names lose any CPF ([B-BR-017](../../backend/domain-model.md)) |
| `address` (where `address_source` is ANP) | `S-ESP-01` | `EDR-394` | **Include** |
| `address` (where `address_source` is RFB/OpenCNPJ or CNEFE) | RFB / CNEFE | Pending field audit | **Label `address_source`; verify terms before GA** |
| `coordinates` (`location_quality = reviewed`) | ANP API / CNEFE / OSM | Mixed | **Expose `source_class` provenance; omit OSM-only points until ODbL offer verified** |
| `official.*` (`amount_milli_brl`, `fuel_product`, `unit`, `collected_on`, `survey_week_*`, `source_url`, `source_checksum`) | `S-ESP-02` (ANP weekly survey) | `EDR-394` (accepted risk) | **Include** with `Fonte: ANP` |
| `community` | Community observations | `SRC-GEN` pending | **Excluded (omitted / null)** |
| Quality / enforcement / fines | `S-ESP-03/04/05` | Blocked / gated | **Excluded** |
| EV / charging | OSM / OCM | ODbL / provider terms | **Excluded** |
| Tolls, trip, freight, consumption, energy (`/v1/data/tolls*`, `/trips/cost`, `/freight/*`, `/vehicles/consumption`, `/energy/tariffs`) | ANTT, OSM, Inmetro, ANEEL | [Decision 031](../../decisions/031-road-cost-data-and-calculation-pricing.md) | **Include** with source and date; OSM-derived files stay free to download |

## 4. Business rules

- **BR-API-001 — Free public access preserved.** Public web/app fuel data stays free and anonymous. Commercial billing pays only for managed API infrastructure, integration, organized history, availability and support.
- **BR-API-002 — Source attribution mandatory.** Every fuel-price response carries `attribution: "Fonte: ANP"`, official source URL, survey period/reference date and checksum provenance, plus header `Abastevo-Source-Attribution: Fonte: ANP`. Raw ANP bulk files and exclusivity are never sold.
- **BR-API-003 — Official-only separation.** MVP commercial responses never blend community submissions, private company rows or unreviewed sources into official values. Missing data stays `null` / explicit gap (`INSUFFICIENT_SAMPLE`), never zero.
- **BR-API-004 — Dedicated verifier secret.** Key verification uses `ANPFUEL_DATA_KEY_VERIFIER_SECRET` (32+ bytes, optional `_NEXT` rotation), never `ANPFUEL_CURSOR_SECRET`. When one of them repeats it, the API starts and warns with the names of the variables, never a value.
- **BR-API-005 — Least privilege and immediate revocation.** Keys authorize only their explicit scopes (`stations.read`, `prices.read`, `history.read`, `usage.read`, `regional.read`, `roads.read`). Rotation cannot widen scopes. A key family has one overlap at a time: while the replaced key still works, another rotation answers `409 developer.conflict`, until the overlap ends or the owner revokes that key. The plan's key ceiling counts every family with a working key. Revocation invalidates the local auth cache immediately and expires on other instances within ≤ 30 s.
- **BR-API-006 — Exact monetary units.** All fuel prices and benchmarks use integer `amount_milli_brl` with `currency: "BRL"` and canonical `unit` (`L`, `M3`, `KG_13`). Never float.
- **BR-API-007 — Hard-cap quota semantics.** Only `200 OK` billable answers consume quota: 1 call for a query, 5 calls for a trip or freight calculation, stated in `Abastevo-Call-Cost`. An answer that would pass the monthly limit is refused. `304 Not Modified`, `400`, `401`, `403`, `422`, `429`, `5xx`, `/v1/data/usage` and `/v1/data/sandbox/*` never consume quota. At 100%, return `429` (`api.quota_exceeded`) with `Retry-After` until next cycle.
- **BR-API-008 — Anti-abuse on free tier.** Creating a free `developer` workspace requires an active authenticated account and explicit current-terms acceptance, given in a required box beside the laid-out terms ([B-BR-FORM-02](../../product/forms.md)); at most one free workspace exists per account.
- **BR-API-009 — Minimum cohort for benchmarks.** State/municipality aggregates require at least 5 priced stations; fewer returns `INSUFFICIENT_SAMPLE` with no ranking claim.
- **BR-API-010 — Zero request-coordinate retention.** `lat`/`lon` parameters sent to `/v1/data/stations/nearby` never enter logs, metrics, caches, usage tables or error messages.
- **BR-API-011 — Isolated billing scope.** Only signed Stripe events matching `metadata[abastevo_billing_scope]=commercial_api`, exact mode and configured price/link IDs grant paid tiers; an event of another Stripe account, another mode or an implausible time answers 400. Browser returns never grant access. Webhooks may arrive in any order: each signed fact is stored and the paid term is derived from all of them. Only the full listed price in BRL buys a term; an in-scope invoice with another amount answers 503 so Stripe shows it to the operator. So does a checkout that is not complete, paid and equal to the link, plan and price reserved for it: only an exact one binds to the workspace. A payment on an abandoned link, or for an account deleted meanwhile, binds to nothing and stays in the operator's exceptions. A dispute suspends the term and restores it only when it closes in the merchant's favour. A payment keeps one dispute state and its newest fact decides: a second dispute suspends the term again, and winning it restores the term whatever the first result was. A cancelled subscription never becomes active again; the next purchase is a new one. The term in force is the last one that has started, so a renewal paid early keeps the current period. Cancellation at period end preserves remaining paid time; full refund or dispute suspends paid entitlement immediately (reverting to free tier only when requested, never deleting history).
- **BR-API-012 — History depth enforcement.** `/v1/data/stations/{station_id}/prices/history` clips readable survey weeks strictly to the active plan's depth (`developer`: 4 weeks, `starter`: 6 months, `business`: 24 months, `scale`: full available history). Benchmarks are aggregates: naming a published `revision` reads that week on every plan.
- **BR-API-013 — Immediate rights withdrawal.** If a source digest review transitions to `WITHDRAWN`, affected data stops serving immediately and cached entries for that digest are bypassed/invalidated.
- **BR-API-014 — Honest SLA & kill switches.** While running on a single shared VPS, docs state a best-effort 99.5% operational target (not a penalized 99.99% contract). Independent env switches disable new signups, sales or the whole API without affecting existing public/Revendas/Empresas services.
- **BR-API-015 — Complete pagination.** Following `next_cursor` to the end returns every row of the list once. A cursor carries the whole sort key of the last row at full precision, and every value the first page resolved from the clock (the default `since` of `/stations/changes`). It lasts 15 minutes; an expired cursor, one from another filter (for `/stations/nearby` also another `lat` or `lon`) or one without the whole sort key answers `400 api.invalid_parameter`.
- **BR-API-016 — Listed stations only.** `/stations`, `/stations/nearby`, `/benchmarks/ranking` and the state and municipality benchmarks leave the [delisted stations](../../product/stations/catalog.md) (B-BR-D13) out, so their figures agree with the public ranking. The routes of one station keep answering, and `/stations/changes`, which mirrors the catalogue, returns every station with its `status`. The feed is in the order of `created_at`; a station that an operator put back (B-BR-D14) takes the place of that moment, so a client that asks from its last `created_at` gets it again. Benchmarks of a past week counted from the whole sheet do not change.

## 5. Use cases

- **UC-API-01 — Self-service onboarding (Free Developer):** authenticated user views terms, accepts SHA-256-pinned terms, creates their single free workspace, issues first key (shown once), calls `GET /v1/data/stations` and receives `200 OK` with `RateLimit-*` and `Fonte: ANP`.
- **UC-API-02 — Query station by CNPJ / nearby / prices / history:** integrator authenticates with `Bearer abv_data_...`, calls station/price/history endpoints, receives exact `milli_brl` + `ETag`, retries with `If-None-Match` within two minutes and gets `304 Not Modified` with zero quota charge. `/stations/nearby` is not cached and always uses a call.
- **UC-API-03 — Incremental sync (ERP/fleet):** integrator polls `GET /v1/data/stations/changes?since=<timestamp>` using opaque cursor pagination to keep its local catalog synchronized without scraping all stations.
- **UC-API-04 — Regional benchmark:** analyst queries state/municipality averages, min/max/spread and coverage; sparse municipalities return `INSUFFICIENT_SAMPLE`.
- **UC-API-05 — Key rotation without downtime:** workspace owner rotates key with `overlap_until`; both keys pass requests until overlap ends, sharing the same `family_id` rate budget; old key is refused immediately afterward or on explicit revoke.
- **UC-API-06 — Upgrade Free → Paid / Change tier:** owner starts authenticated Stripe Payment Link checkout with scoped `client_reference_id`, webhook confirms signed settlement, term ceiling upgrades atomically without breaking active keys.
- **UC-API-07 — Hit quota / rate limit:** caller exceeds burst/minute limit → `429 api.rate_limited` + `Retry-After`; caller exceeds monthly quota → `429 api.quota_exceeded` + `Retry-After` until cycle end; 80%/100% alert rows recorded once.
- **UC-API-08 — Cancel, refund or account deletion:** cancellation keeps paid access until `term_end`; full refund reverts access; deleting the owner account requires cancelling active auto-renewal (matching Revendas exit guard) and revokes all API keys. A deletion and a payment that arrive together see each other: either the renewal is bound first and stops the deletion, or the payment goes to the operator.

## 6. States and transitions

- **Workspace:** `ACTIVE` → `SUSPENDED` (abuse/operator/billing) → `ACTIVE` (operator restore) | `CLOSED` (account erasure; all keys revoked atomically). A `SUSPENDED` workspace cannot issue, rotate or restrict a key; its owner can still revoke one.
- **API Key:** `ACTIVE` → `ROTATING` (replacement created, `overlap_until` set) → `REVOKED` (terminal); `ACTIVE` → `REVOKED` (terminal); display state `EXPIRED` when `now >= expires_at` or (`ROTATING` and `now >= overlap_until`).
- **Subscription:** `none` (uses free `developer` entitlement) | `pending` (checkout reserved) | `processing` (awaiting contract+invoice convergence) | `active` | `past_due` | `cancelling` (active until `term_end`) | `reversed` (full refund/dispute) | `cancelled`.

## 7. Roles and permissions

- **Data Plane (`/v1/data/*`):** Bearer API key scoped to its workspace (`stations.read`, `prices.read`, `history.read`, `usage.read`, `regional.read`, `roads.read`). Sandbox (`/v1/data/sandbox/*`) is anonymous, synthetic and IP rate-limited.
- **Control Plane (`/v1/developer/*`):** authenticated `accounts` session (`Origin: https://abastevo.com.br` or configured `ANPFUEL_DATA_API_PORTAL_ORIGIN`), strictly verified against `workspace.account_id`. Business/Scale multi-member delegation reuses `org_memberships` in a later cut.
- **Back Office (`/ops api`, `/v1/admin/*`):** operator-only; never accessible by developer keys or customer sessions.

## 8. Offline, concurrency, idempotency and corrections

- **Concurrency:** read metering increments a random/key-hashed shard row in `commercial_api_usage_buckets` (`INSERT ... ON CONFLICT DO UPDATE`), eliminating single-row org locks. Hard-cap check sums shards inside the bounded auth/quota cache refresh and periodically reconciles exact counts.
- **Idempotency:** key issue/rotate/revoke and workspace creation accept `operation_id` UUID (replays converge safely, never revealing an already-committed bearer secret a second time); Stripe webhooks deduplicate on `event_digest` and keep the `payload_digest` of the first delivery.
- **Corrections:** official ANP corrections create new `official_revisions` rows; API responses expose `revision_id` and `source_checksum` so consumers never splice revisions silently. Price history keeps the rows of every published revision of a corrected week and marks the ones in force with `current: true`; the other answers use only the revision in force.

## 9. Events, notifications and integrations

- **Produced:** idempotent usage threshold alerts (`quota_80`, `quota_100`) counted with the plan and the period that the quota uses, `key_expiring_14d/3d/1d`, `anp_week_published` (no job evaluates or sends them yet); Prometheus bounded metrics (`commercial_api_requests_total{group,plan,class}`, `commercial_api_request_seconds_total{group,plan,class}`, `commercial_api_cache_hits_total{result}`).
- **Consumed:** Stripe signed webhook (`POST /v1/developer/billing/webhook`); ANP weekly revision publication; `enterprise_data_source_reviews` (`WITHDRAWN` stops serving).

## 10. Data, formulas and examples

### Plan catalog (initial limits — recalibrate after Phase 5 VPS load test)

| Plan code | Monthly calls | Price (BRL) | Centavos | Rate/min | Burst | History depth | Max active keys | IP allowlist |
|---|---:|---:|---:|---:|---:|---|---:|---|
| `developer` | 1,000 | R$ 0.00 | `0` | 10 | 5 | 4 weeks | 2 | No |
| `starter` | 25,000 | R$ 99.90 | `9990` | 60 | 15 | 6 months | 5 | No |
| `business` | 150,000 | R$ 299.90 | `29990` | 300 | 60 | 24 months | 15 | Yes |
| `scale` | 1,000,000 | R$ 999.90 | `99990` | 1,200 | 200 | Full | 50 | Yes |

### Example price response (`GET /v1/data/stations/{station_id}/prices`)

```json
{
  "station_id": "11111111-1111-4111-8111-111111111111",
  "attribution": "Fonte: ANP",
  "items": [
    {
      "fuel_product": "GASOLINE_REGULAR",
      "unit": "L",
      "condition": { "kind": "STANDARD", "qualifier_id": null },
      "official": {
        "source": "ANP",
        "amount_milli_brl": 5899,
        "currency": "BRL",
        "collected_on": "2026-12-09",
        "survey_week_start": "2026-12-06",
        "survey_week_end": "2026-12-12",
        "revision_id": "22222222-2222-4222-8222-222222222222",
        "source_url": "https://www.gov.br/anp/...",
        "source_checksum": "sha256:...",
        "raw_price_text": "5,899"
      }
    }
  ],
  "generated_at": "2026-12-20T18:00:00Z"
}
```

### Benchmark formula

Equally weighted station mean across the admitted survey revision using exact rational/integer math (matching `enterpriseexport/analytics`):
`mean_milli_brl = sum_milli_brl / station_count` (rounded only for display fields when requested; `sum_milli_brl` and integer min/max/spread preserved verbatim). Minimum 5 priced stations (`INSUFFICIENT_SAMPLE` below 5).

## 11. Screens (`developer-web/`)

All screens implement the five shared states (`loading`, `empty`, `error`, `unavailable`, `forbidden`), responsive layout, keyboard accessibility and strict CSP (`default-src 'self'`).

| ID | Surface | Route | Objective | Auth |
|---|---|---|---|---|
| `SCR-DEV-01` | PUBLIC | `/developers/` | Commercial landing, 6 verticals, pricing, transparency, CTAs | Anonymous |
| `SCR-DEV-02` | PUBLIC | `/developers/docs/` | Diátaxis documentation (Tutorials, How-to, Reference, Explanation, ANP attribution) | Anonymous |
| `SCR-DEV-03` | PUBLIC | `/developers/reference/` | Self-hosted OpenAPI 3.1 interactive reference + multi-language snippets + downloads | Anonymous |
| `SCR-DEV-04` | PUBLIC | `/developers/playground/` | Interactive tester against synthetic `/v1/data/sandbox/*` | Anonymous |
| `SCR-DEV-05` | PUBLIC | `/developers/changelog/`, `/terms/`, `/sla/`, `/status/` | Changelog (Keep a Changelog 1.1.0), legal terms, honest SLA, ANP freshness status | Anonymous |
| `SCR-DEV-06` | CONSOLE | `/developers/console/` | Login, workspace creation + terms acceptance, API keys, usage charts, plan/Stripe billing, alerts, with every refusal explained under its field ([B-BR-FORM-01](../../product/forms.md)) (`noindex`, `no-store`, `no-referrer`) | Account session |

## 12. Acceptance, dependencies, risks, phase and microtasks

- **Acceptance gates:**
  1. `contracts/openapi/commercial-v1.yaml` passes `vacuum v0.30.6` and matches 100% of registered `/v1/data/*` routes.
  2. Real PostGIS integration tests under `abastevo_runtime` + `-race`: cross-workspace isolation, revoked/expired/overlap keys, scope denial, CIDR allowlist, `_NEXT` verifier rotation, concurrent quota/rate burst, zero-coord logging on `/nearby`, history-depth clipping, `WITHDRAWN` immediate block, Stripe webhook replay/out-of-order/scope-mismatch/refund/cancellation.
  3. Isolated VPS-shaped load test (`1 vCPU / 1 GiB` API + DB) confirming p95 targets and zero contention against public `/v1/stations`.
  4. `developer-web/` static build passes CSP, accessibility/DOM safety checks and Chromium E2E tests.
  5. External gates before GA: formal legal review, ANP Fala.BR response (recommended), real merchant Stripe/Asaas verification, NFS-e workflow and beta design-partner validation (3–10 real companies).
- **Dependencies:** `accounts`, `directory`, `official`, `orgdata/domain`, `enterpriseexport/analytics`, `infra/deploy/agent`, `abastevo_runtime` role script (`infra/db/runtime-role.sql`).
- **Risks:** VPS 4 vCPU/16 GB contention (mitigated by lock-free sharded counters, cache + `304`, optional separate deployment); EDR-394 legal scope (mitigated by official-only MVP + `WITHDRAWN` + legal review); low B2B checkout conversion without Pix/Boleto/NFS-e (mitigated by Asaas phase right after beta validation).

## Partner onboarding contract

A partner can try the synthetic sandbox without a key and import the same requests
shown by the reference at `/developers/abastevo.postman_collection.json`. Generate
both views from each operation's `x-abastevo-example` in commercial-v1. Reject
missing required arguments, unsafe URL substitutions and ambiguous authorization
at build time. Keep the API origin fixed, disable redirects and send bearer tokens
only on protected requests. Never include credentials, executable Postman scripts
or user data in downloads.

Start with the Sandbox folder. For protected calls, set `ABASTEVO_API_KEY` in a
private local environment, select a key with the required scopes and run one
request at a time. Running protected folders can consume quota. Replace sample
station IDs, CNPJ and toll IDs with results from authorized list calls. A sample
identifier may have no production record. Keep local secrets out of exports and
shared workspaces. Use the API key, never the account key or a chat token.
