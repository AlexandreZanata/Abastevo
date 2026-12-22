# Edge cache operations

Public reads cache at the edge; identity, location and private
payloads never do. The origin owns `Cache-Control`/ETag semantics;
the edge only stores what the origin marks shared, keyed on
method+URL, and purges on moderation or schedule.

## The three tiers

Cloudflare proxies every name to the host Caddy
(`infra/caddy/host/abastevo.caddy`), which sends `/v1` and `/health` to the API
and everything else to the static web tier (`infra/caddy/staging-web.Caddyfile`,
mirrored in `infra/k8s/staging/web-caddy-configmap.yaml`).

`/portal-manifest.json` lists every portal file: 36.7 MB, about one second of
compression per request. The host edge answers 404 for it. Operators and the
portal rehearsal read it through the web tier or from the release directory.

A cached page outlives the release it came from, so the web tier keeps what the
page names:

- `/assets/<name>.<hash>.<ext>`: current landing, then the files the deploy
  agent retained for 30 days, then the portal's retained generations.
- `/dados/busca/<release>/…` and `/dados/<release>/…`: current portal release,
  then the previous one, which the publisher keeps as rollback target. Two portal
  releases later the files answer 404. Official records (`fiscalizacao.json`
  and `parts/` beside it) never come from an earlier release, because a source
  withdrawal must remove them, and nothing does while no portal is published.

`python3 infra/caddy/host/test_host_edge.py` runs the host file in a container
with dummy certificates and stub upstreams; `python3 business-web/tests/caddy.py`
does the same for the web tier. The host runs a newer Caddy than the pinned
image, so validate there again before the switch.

## Allowlist: what caches

| Route | Cache-Control | ETag/304 | Notes |
|---|---|---|---|
| `GET /v1/stations?...` | `public, max-age=60` | yes | Non-sensitive queries only |
| `GET /v1/stations/{id}` | `public, max-age=30, s-maxage=60` | yes | Provenance/quality metadata |
| `GET /v1/stations/{id}/prices` | `public, max-age=60` | yes | Community section carries `expires_at`; clients must honor projection expiry over the TTL |
| `GET /v1/stations/{id}/official-prices?...` | `public, max-age=60` | yes | Revision-aware history |
| `GET /v1/stations/nearby?...` | `no-store` | n/a | Request position never cached, logged or echoed |
| `GET /v1/road-costs/{catalog}` | `public, max-age=3600` | yes | Snapshot shipped with the server; carries no identity |
| `GET /v1/road-costs/trip?...`, `/freight?...` | `public, max-age=3600` | n/a | Municipality codes only, never a position |
| `GET /v1/road-costs/weather-alerts?...` | `public, max-age=300` | n/a | One municipality code |
| All writes/owner reads/uploads/exports | `no-store` | n/a | Signed and owner-scoped |
| All error envelopes | `no-store` | n/a | Owner data never sits in shared caches |

DISPUTED/UNKNOWN projections render null amounts (never an ANP
fill-in), so a cached disputed price cannot mislead: there is no
price in it. Expired projections serve `STALE`/excluded-from-ranking
at query time regardless of worker health (B-BR-008).

## Key policy

- Key = method + URL only. Caddy strips `Cookie` and `Authorization`
  on the four shared-cacheable shapes (invariance proven by the
  `*IgnoreIdentity` unit tests: identical bodies with and without
  identity headers, no `Vary` on identity).
- Never add contributor, station or observation IDs to cache keys or
  log fields; purge procedures take URL prefixes, never identities.

## CDN rules (Cloudflare, provisioned at deploy)

1. Cache `GET /v1/stations*` except `/v1/stations/nearby*`; honor
   origin `Cache-Control` (bounded 30–60 s); bypass cache when the
   origin says `no-store`.
2. Do not vary on `Cookie`/`Authorization` for cached paths (origin
   already strips them on the shared set).
3. TLS 1.2+ to origin with strict origin authentication; trusted
   proxy ranges only (mirrors `Caddyfile`).
4. CDN outage serves from origin, never from a disabled-security
   shortcut.

## In-process shared cache

The API keeps its own small shared cache for the same public reads, so hot
stations and city lists stay cheap even when the edge does not cache.

- `ANPFUEL_PUBLIC_CACHE_MB` is its byte budget (`0` disables it and is the
  recovery). Entries live 15 s at most, never longer than the origin's
  `max-age`, and replies carry `Age`.
- Only `/v1/stations*` (never `nearby`), `/v1/quality/*` and `/v1/charging/*`
  responses marked `public` with a positive `max-age` are kept.
- A request with any header outside a neutral allowlist (signature, session,
  `Origin`, `Range`, unknown names) or with `no-cache`/`max-age=0` always
  reaches storage. Identical concurrent misses run once.

`ANPFUEL_PUBLIC_READS_PER_SECOND` bounds the costly anonymous reads that miss
the cache, per client address (`/64` for IPv6) with a six-second burst; `0`
disables it. Refusals are `429` with `Retry-After`. It needs a correct
`ANPFUEL_TRUSTED_PROXIES`, otherwise every reader shares one allowance.

## Purge procedure

Moderation actions, dispute resolutions and projection rebuilds that
change public prices purge the affected URL prefixes:

```sh
# Purge by URL prefix after a moderation decision (operator host)
curl -sS -X POST "https://api.cloudflare.com/client/v4/zones/${CF_ZONE}/purge_cache" \
  -H "Authorization: Bearer ${CF_TOKEN}" \
  -H "Content-Type: application/json" \
  --data '{"prefixes":["https://'"${CANONICAL_HOST}"'/v1/stations/<station_id>/"]}'
```

Bounded TTLs (≤60 s) cap any missed purge window; `expires_at` on
community sections bounds semantic staleness independently.

## Signature through proxy

Signed owner writes verify through the proxy unchanged: the proxy
forwards method/authority/path/query/content headers verbatim and
only strips `Cookie`/`Authorization` on the shared-cacheable GET
set (which carries no signed traffic). The regression suite below
covers headers; protocol vectors cover signatures (P03-T01, frozen).

## Rollback

Disable the CDN cache rule, purge the affected prefixes, and fall
back to secured origin reads. Origin `Cache-Control` stays correct
without the edge, so reads degrade to slower but safe.

## Regression suite

```sh
# Against a live origin or staging edge (read-only GETs + one 304 round-trip)
BASE_URL=https://staging.example.invalid bash scripts/cache-regression.sh
# On a live deployment, point it at a station that exists there:
STATION=<station uuid> BASE_URL=https://abastevo.com.br bash scripts/cache-regression.sh
```

The suite asserts the allowlist matrix above, ETag/304 round-trips,
`no-store` on nearby/private/errors, identity invariance, and that
no response varies on `Cookie`/`Authorization`. Live edge runs happen
at staging deploy; the same matrix runs as unit tests in CI.
