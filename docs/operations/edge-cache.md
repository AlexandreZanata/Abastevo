# Edge cache operations

Public reads cache at the edge; identity, location and private
payloads never do. The origin owns `Cache-Control`/ETag semantics;
the edge only stores what the origin marks shared, keyed on
method+URL, and purges on moderation or schedule.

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
  `Origin`, `Range`, unknown names) always reaches storage.
- A reader who asks for a new representation (`no-cache`, `no-store`,
  `max-age=0`) reaches storage too, except on `/v1/stations/{id}`,
  `/v1/stations/{id}/profile` and `/v1/quality/*`. Installed apps send that
  header each time they open these screens, so there it joins the running read
  or takes an answer of at most 5 s. Any write that this process accepts ends
  those answers at once. Prices, promotions and charging reports stay out: a
  person who has just sent one must see it.
- `/v1/community/feed`, `/v1/community/summary`, `/v1/community/drivers/ranking`
  and `/v1/forum/categories` say `no-store` to every client and still live here
  for at most 5 s, because their answer depends on the query only. Any write
  that this process accepts drops them all before its own answer leaves, so an
  erased account, a hidden photo or the reader's own post is right in the next
  read; a change by the worker shows within 5 s. Never add a path whose answer
  depends on who asks. The bodies carry `generated_at` and no app keeps an
  `ETag` for them, so they get no `304`.
- Identical concurrent misses run once. The reader who runs it may leave while
  others wait; the query ends early only when nobody wants the answer. A
  failure (`5xx`) goes to all who waited for it, so it is not repeated once per
  reader; the next reader asks storage again.

`ANPFUEL_PUBLIC_READS_PER_SECOND` bounds what one client address (`/64` for
IPv6) may ask for when the cache has no answer. Each kind of work has its own
allowance, so none of them refuses the station screens:

| Kind | Per second | At once |
|---|---:|---:|
| Station lists, nearby, price ranking, enforcement list, feed, drivers' ranking | the setting | six seconds of it |
| Trip and freight calculation | 2 | 20 |
| City summary, map assertions, driver profile, forum, feedback, contributors, vote tally | 20 | 200 |
| Account requests before any proof: recovery, key login, provider login, session refresh, email code | 10 | 100 |

Station detail, prices and profile have none: carriers put many people behind
one address. Refusals are `429` with `Retry-After`. `0` disables all of them.
They need a correct `ANPFUEL_TRUSTED_PROXIES`, otherwise every reader shares
one allowance.

## Rooms for anonymous reads

Anonymous reads share the request pool (10 connections) in rooms, so one kind
never takes the place of another or of a signed request, which has no room. The
vote tally of a price report is one anonymous read with or without a signature.

| Room | At once | Reads |
|---|---:|---|
| stations | 4 | `/v1/stations*` |
| community | 2 | community, forum, feedback, contributors, vote tally of a price report |
| reference | 2 | ranking, map assertions, quality, charging, public catalogs, shared vehicle proposals |
| routes | 2 | trip and freight; processor only, no connection |
| photos | 16 | driver photos; they wait for the storage without a connection |

A read waits up to one second for its place. Then it gets `503`
`request.overloaded` with `Retry-After`, `no-store` and no database work. The
sizes live in `backend/cmd/api/public_reads.go`; a new anonymous route needs a
room or a written reason there, and a test checks it.

A request ends after 12 seconds, before the 15 seconds in which its answer can
still be written: a handler that gives up in silence answers `503`
`request.timeout`. Requests that carry a file keep 30 seconds and the forum
stream has its own life.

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
