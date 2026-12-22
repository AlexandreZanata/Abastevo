# 030 — Abastevo Commercial API, Developer Portal and Billing Boundary

- **Status:** Accepted for local construction (live sales, legal review and VPS activation remain separately gated)
- **Date:** 2026-12-20
- **Related:** [005](005-modular-monolith-and-postgresql.md), [006](006-official-catalog-and-exact-contracts.md), [008](008-privacy-and-retention.md), [012](012-licensing-and-hosted-business.md), [025](025-private-abastevo-empresas-organization-boundary.md), [EDR-394](../enterprise/source-admission.md#f8-commercial-rights-decision-emp-gov-016)

## Context

Abastevo already exposes free anonymous public fuel data on `abastevo.com.br` and the mobile apps, plus the organization-scoped `orgdata` module (`POST /v1/data/orgs/{org_id}/datasets/{dataset_key}/regional-series`) for Abastevo Empresas. Businesses integrating fuel data into mobility apps, fleet systems, ERPs, logistics platforms, rental systems and automotive-benefit fintechs need a self-service commercial API product with:

- four tiers (`developer`: 1,000 calls/month free; `starter`: 25,000/month BRL 99.90; `business`: 150,000/month BRL 299.90; `scale`: 1,000,000/month BRL 999.90),
- developer-friendly `GET` endpoints without an `org_id` in the path,
- a public developer portal, Diátaxis documentation, standalone OpenAPI 3.1 reference and self-service console,
- strict isolation from the free public platform on a shared VPS (4 vCPUs, 16 GB RAM, 200 GB disk).

Four technical constraints in the current codebase shaped this decision:

1. `orgdata`'s `KeyVerifier` currently derives its HMAC pepper from `ANPFUEL_CURSOR_SECRET` (open debt `EMP-DATA-002`).
2. `orgdata`'s `UsageMeter.Read` acquires row locks (`FOR UPDATE`) on organization, key, term and rate-window rows on every single read request, which would serialize bursts on the 1 vCPU / 1 GiB PostgreSQL pod.
3. `contracts/openapi/v1.yaml` is a 57,322-line internal/mixed specification unsuitable for direct publication to external buyers.
4. `EDR-394` admits attributed reuse of `S-ESP-01` (ANP registry) and `S-ESP-02` (ANP weekly station prices) as an owner-accepted risk under Decree 8.777/2016; community observations (`SRC-GEN`), `S-ESP-03`, `S-ESP-05`, OSM/ODbL-derived attributes and EV/OCM feeds are not cleared for commercial API redistribution yet.

## Decision

1. **Product and URL boundaries.**
   - Commercial Data API lives under `/v1/data/*` (resolved from `Authorization: Bearer abv_data_<key_id>.<secret>`, with no `org_id` in customer-facing paths). The existing `POST /v1/data/orgs/{org_id}/datasets/{dataset_key}/regional-series` remains intact for Abastevo Empresas compatibility.
   - Public developer portal, documentation and self-service console live under `developer-web/` and serve at `/developers/` (static, self-hosted, CSP `default-src 'self'`, ready to be mounted at `https://developers.abastevo.com.br/` without code changes).
   - Free public endpoints (`/v1/stations*`, portal, mobile app) stay completely free and separate.

2. **Dedicated key verifier secret (`EMP-DATA-002`).**
   - Commercial API keys use `ANPFUEL_DATA_KEY_VERIFIER_SECRET` (minimum 32 bytes) with optional `ANPFUEL_DATA_KEY_VERIFIER_SECRET_NEXT` for zero-downtime key verification overlap. Commercial API startup refuses to fall back to `ANPFUEL_CURSOR_SECRET`.

3. **Data source boundary for MVP.**
   - Commercial API v1 serves **official ANP-attributed facts and Abastevo-derived aggregates only** (`S-ESP-01`, `S-ESP-02`), requiring `Fonte: ANP`, the ANP source URL, survey period/reference date and checksum provenance on every payload.
   - Community observations, `S-ESP-03` (enforcement), `S-ESP-05` (PMQC), OCM/EV and unreviewed OSM-derived address fields are excluded until their respective rights gates close. Every `WITHDRAWN` rights review blocks serving affected digests immediately. Road-cost data follows [031](031-road-cost-data-and-calculation-pricing.md).

4. **Lock-free read metering and caching.**
   - API keys are validated through a bounded, short-TTL in-memory cache (≤ 30 s, immediately invalidated locally on revoke/rotation/suspension, fail-closed on DB outage) plus `ip_allowlist` CIDR verification for Business/Scale keys.
   - Request-rate fairness uses an in-memory per-family token bucket ahead of PostgreSQL, backed by a bounded global breaker.
   - Monthly quota tracking uses sharded PostgreSQL buckets (`commercial_api_usage_buckets`, no cross-request row lock on a single organization row) plus aggregated daily records (`commercial_api_usage_daily`) with zero PII and zero request coordinates.
   - Read responses use a bounded in-process cache keyed by `(dataset_revision, canonical_query_hash)` with `ETag` / `If-None-Match`. **`304 Not Modified` responses do not consume monthly quota.**

5. **Error format, headers and versioning.**
   - Keep the repository's canonical error envelope `{error:{code,message,trace_id,details}}` (see `docs/backend/api.md`) for consistency across Go handlers and existing clients, with `Retry-After` (RFC 9110), `RateLimit-Limit` / `RateLimit-Remaining` / `RateLimit-Reset` (IETF RateLimit headers draft), `X-Request-Id`, `Abastevo-Source-Attribution: Fonte: ANP` and `Deprecation` / `Sunset` (RFC 8594) reserved for future breaking changes.
   - Maintain a **standalone public contract** at `contracts/openapi/commercial-v1.yaml` (OpenAPI 3.1.0, linted with `vacuum v0.30.6`), verified by a route-parity test against the registered `/v1/data/*` chi routes.

6. **Quota policy.**
   - Default policy is **hard cap** at 100% of monthly allowance: return `429` with `code: "api.quota_exceeded"` and `Retry-After` pointing to the next cycle reset, with opt-in threshold alerts at 80% and 100%. No surprise overage charges.

7. **Billing boundary (MVP → GA).**
   - MVP/Beta uses the same zero-API-key-in-pod pattern proven by `revendasbilling` (PR #317): **Stripe Payment Links + Billing Portal + signed webhooks**, scoped strictly with `metadata[abastevo_billing_scope]=commercial_api`, separate from `revendas`, `personal_premium` and `empresas_fleet`.
   - Brazilian Pix, Pix Automático, Boleto and automated NFS-e integrate via the existing `orgbilling` Asaas adapter prior to broad GA once merchant eligibility and tax rules are confirmed.

8. **Documentation conventions.**
   - Technical docs, ADRs, code and OpenAPI contracts are written in English (`AGENTS.md`).
   - Customer-facing developer landing pages, Diátaxis guides, legal terms and console UI are in Brazilian Portuguese (`pt-BR`) first, structured for later English localization.
   - Documentation follows **Diátaxis** (Tutorials, How-to Guides, Reference, Explanation), **Keep a Changelog 1.1.0**, **SemVer**, **C4 Mermaid diagrams** and ships `openapi.yaml`, `openapi.json` and `llms.txt` from the static build with zero external CDN dependencies.

9. **Independent kill switches.**
   - `ANPFUEL_DATA_API_ENABLED` (default `false`), `ANPFUEL_DATA_API_FREE_SIGNUP_ENABLED` (default `false`), `ANPFUEL_DATA_API_SALES` (default `false`), `ANPFUEL_DATA_API_BILLING_MODE` (`""` | `test` | `live`). Each can be disabled independently without touching active public routes, Revendas, Premium or Abastevo Empresas.

## Consequences

- **Positive:** reuses the proven account system, PostGIS directory/official datasets, `analytics` math, `orgdata` rights/key primitives, Stripe Payment Link security model and `abastevo-deploy-agent` pipeline; protects the shared VPS from burst contention; prevents accidental exposure of internal/private routes in external docs.
- **Negative / Trade-offs:** introduces one new backend module (`commercialapi`), one additive migration (`000326`), one standalone static web package (`developer-web/`) and one additional Stripe provisioning script (`infra/stripe/commercial_api.py`). Sharded/batched usage counting allows tiny bounded overshoot (at most one flush window on concurrent crashes) in exchange for eliminating per-read `FOR UPDATE` contention.
- **Open gates before real paid traffic:** formal legal review of API Terms/DPA and ANP Fala.BR clarification, actual merchant tax/NFS-e validation, real VPS load test measuring unit cost per 1,000 calls, live Stripe/Asaas sandbox acceptance, and operator rollout of Caddy ConfigMap + secrets + rights approvals.
