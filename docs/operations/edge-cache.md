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
- `/dados/busca/<release>/…`, `/dados/<release>/…` and `/dados/v2-<release>/…`
  (downloads with the gasoline history): current portal release,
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
| `GET /v1/stations/by-cnpj/…`, `/{id}/profile`, `/{id}/announced-prices`, `/{id}/promotions` | `public, max-age=30, s-maxage=60` | n/a | Public station data |
| `GET /v1/quality/…`, `/v1/charging/…` | `public, max-age=60` | yes | `/v1/charging/catalog/*` is immutable; `/v1/quality/enforcement/stations` is `no-store` |
| `GET /v1/prices/ranking` | `public, max-age=0, must-revalidate` | yes | Stored but always checked |
| `GET /v1/public/fuel-prices` | `public, max-age=0, must-revalidate` | yes | Not stored at the edge: no Cloudflare rule names `/v1/public/`, so each request reaches the primary ([rule](../backend/api.md#simple-answer-for-people-and-agents)) |
| `GET /v1/public/openapi.json` | `public, max-age=3600` | yes | File held in memory; not stored at the edge either |
| `GET /v1/premium/catalog`, `/v1/developer/terms` | `public, max-age=300` | n/a | |
| `GET /v1/contributors` | outside every edge rule | n/a | The answer varies by `Origin` |
| `GET /v1/stations/nearby?...`, `GET /v1/community/missions?...` | `no-store` | n/a | Request position never cached, logged or echoed |
| `GET /v1/stations/{id}/guardian` | `private, no-store` | n/a | Turning the title off counts on the next read |
| `GET /v1/road-costs/{catalog}` | `public, max-age=3600` | yes | Snapshot shipped with the server; carries no identity |
| `GET /v1/road-costs/trip?...`, `/freight?...` | `public, max-age=3600` | n/a | Municipality codes only, never a position |
| `GET /v1/road-costs/weather-alerts?...` | `public, max-age=300` | n/a | One municipality code |
| All writes/owner reads/uploads/exports | `no-store` | n/a | Signed and owner-scoped |
| All error envelopes | `no-store` | n/a | Owner data never sits in shared caches |

DISPUTED/UNKNOWN projections render null amounts (never an ANP
fill-in), so a cached disputed price cannot mislead: there is no
price in it. Expired projections serve `STALE`/excluded-from-ranking
at query time regardless of worker health (B-BR-008).

## Lifetime at the edge

The edge must not decide from `Cache-Control` alone: `max-age=0` forces a check
with the origin on every view, and `must-revalidate` or `s-maxage` forbids a
stale answer while the origin is down. The two Caddy tiers therefore send
`Cloudflare-CDN-Cache-Control` beside it, on 200 and 304 only. Browsers do not
see it.

| Answers | Edge lifetime |
|---|---|
| Public landing and portal pages, `/sitemap-portal.xml` | 5 min, stale for 10 min while refreshing, stale for a day when the origin fails |
| Forum pages | 1 min, stale for 1 min while refreshing, 10 min when the origin fails: a moderated post leaves quickly |
| `/v1/stations*` (never `nearby`), `/v1/quality/*`, `/v1/charging/*` that the API marks public for one minute, without `lat`/`lon` | 1 min, stale for 10 min when the origin fails |

Nothing private carries it: `/revendas/?p=…` (a shared proposal), `/empresas/`,
`/admin/`, `/developers/`, errors and the admin host.

With the API rule below, an answer can be a minute older than the API's own. A moderated price stays visible that much longer, and a person who has just
sent a price, a promotion or a charging report may not see it in the next read:
the API cache obeys `no-cache` in a request, Cloudflare does not.

## Key policy

- Key = method + URL only. Answers on the shared routes do not depend on
  identity (`*IgnoreIdentity` unit tests: identical bodies with and without
  identity headers, no `Vary` on identity).
- Never add contributor, station or observation IDs to cache keys or
  log fields; purge procedures take URL prefixes, never identities.

## CDN rules

Without a cache rule Cloudflare stores only static file types, the CSV downloads
of the portal among them; every page and API answer would reach the servers
(`cf-cache-status: DYNAMIC`). Three rules exist since 2026-12-25. Their exact
text, the other dashboard settings, the reasons and the undo of each are in
[Cloudflare configuration](cloudflare.md), the only copy to keep up to date:

1. Site: the public pages of the apex.
2. API: the public reads of the table above, without `lat`/`lon`.
3. Last, bypass: the admin host and everything private.

They never set a lifetime: an answer that the servers do not mark as public is
not stored even when a rule matches it. The Free plan honours
`Cloudflare-CDN-Cache-Control`: a page with `max-age=0` for browsers answered
`HIT` for five minutes and then `UPDATING`, which is the stale copy during the
refresh.

## Host edge

That Caddy also serves other sites, so check them after a reload. Sources, in
`infra/caddy/host/`:

| File | On the host |
|---|---|
| `abastevo.caddy` | `/etc/caddy/abastevo.caddy`, the sites of `abastevo.com.br` |
| `cloudflare-ranges.caddy` | `/etc/caddy/cloudflare-ranges.caddy`, the one list of Cloudflare addresses |
| `peers/alone.caddy`, `primary.caddy`, `follower.caddy` | `/etc/caddy/abastevo/peers/`; one of them is also `/etc/caddy/abastevo/peers.caddy`, where this server sends its requests |
| `Caddyfile` | only its global block, carried over by hand into `/etc/caddy/Caddyfile`, which also imports the other sites |
| `caddy.service.d/restart.conf` | `/etc/systemd/system/caddy.service.d/restart.conf` |

- A read waits up to seven seconds for a restarting pod instead of failing.
  Health checks and writes answer at once, and a request that reached the API is
  never sent twice.
- `request_buffers` stays out: on Caddy 2.10.2 held writes lost their body.
- `peers.caddy` is `alone` unless there are [two servers](two-servers.md). Then
  the anonymous reads of `backend/cmd/api/testdata/split_reads.json` go to both.
- While `/run/abastevo/hold-writes` exists every write gets 503 with
  `Retry-After`. A planned change of the primary uses it; no reload is needed.
- `http://127.0.0.1:8081` is the API and the web tier of this server alone, for
  the smoke test of the release agent. It is not reachable from outside.
- A failed proxy request is logged without the request, because it holds the
  client's address and, for a nearby search, the position. The two loggers serve
  every site of the host.
- A request that skips Cloudflare is still answered. The refusal is written and
  switched off (`abastevo_origin` in `abastevo.caddy`). Switch it on only while
  the `cdn_ranges` rule of the
  [host check](../../infra/deploy/agent/README.md#host-check) runs on that
  server: a missing range would refuse real visitors.

Install a change, on the host as root:

```sh
install -m 0644 cloudflare-ranges.caddy /etc/caddy/cloudflare-ranges.caddy   # before a file that imports it
install -d /etc/caddy/abastevo/peers && install -m 0644 peers/*.caddy /etc/caddy/abastevo/peers/
[ -e /etc/caddy/abastevo/peers.caddy ] || install -m 0644 peers/alone.caddy /etc/caddy/abastevo/peers.caddy
install -m 0644 abastevo.caddy /etc/caddy/abastevo.caddy.new
cp -p /etc/caddy/abastevo.caddy /etc/caddy/abastevo.caddy.previous
mv /etc/caddy/abastevo.caddy.new /etc/caddy/abastevo.caddy
caddy validate --config /etc/caddy/Caddyfile --adapter caddyfile && systemctl reload caddy
# Undo: put abastevo.caddy.previous back, validate, reload.
```

The web tier reads its file only at start (`admin off`): apply the ConfigMap,
then `kubectl -n abastevo-temp rollout restart deployment/abastevo-temp-web`.
The old pod keeps answering for 5 seconds before it stops (`preStop`), because
one refused connection makes the edge send the pages to the other server, which
has none and answers 503. Change the second server first.

## In-process shared cache

The API keeps its own small shared cache for the same public reads, so hot
stations and city lists stay cheap even when the edge does not cache.

- `ANPFUEL_PUBLIC_CACHE_MB` is its byte budget (`0` disables it and is the
  recovery). Entries live 15 s at most, never longer than the origin's
  `max-age`, and replies carry `Age`. The budget counts the backing
  capacity of each stored body, the key and an allowance for metadata.
  The cache reuses its own buffered copy on a miss. Each reader still gets
  independent headers. Private routes, non-neutral request headers and
  queries over the key limit bypass key construction. The full URI is
  still checked against the key limit before lookup.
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
- `/v1/community/feed`, `/v1/community/summary`, `/v1/community/goal`,
  `/v1/community/drivers/ranking`, `/v1/community/drivers/monthly` and
  `/v1/forum/categories` say `no-store` to every client and still live here
  for at most 5 s, because their answer depends on the query only. Any write
  that this process accepts drops them all before its own answer leaves, except
  the requests that change no shared answer, which `unseenWrite` lists: a
  counted page view, a crash report, a challenge, a renewed session, the
  private helpdesk requests, the account-export status and downloads, the exact
  `/v1/reports/verify` receipt lookup, the operations that company phones send
  and the private Fiscal integrations. Verification still runs every time and
  shares no response. An
  erased account, a hidden photo or the reader's own post is right in the next
  read; a change by the worker shows within 5 s. Behind the monthly ranking and
  the own place stands one count of the whole month for each process
  (B-BR-COIN-23, `driverprofile/adapters/tally.go`): one database connection at
  a time, busy for at most a sixtieth of the time for each month that somebody
  reads. Never add a path whose answer depends on who asks. The bodies carry
  `generated_at` and no app keeps an `ETag` for them, so they get no `304`.
- Identical concurrent misses run once. The reader who runs it may leave while
  others wait; the query ends early only when nobody wants the answer. A
  failure (`5xx`) goes to all who waited for it, so it is not repeated once per
  reader; the next reader asks storage again.

The nearby index is a read-only copy of the public stations. It never keeps
request coordinates. Every 30 seconds it reads at most 256 writer revisions
maintained in the same transactions as changes to stations, identifiers,
registry assertions and source runs. A changed vector causes a fresh snapshot.
A complete refresh every ten minutes also reconciles unchanged revisions. A
copy last verified more than 60 seconds ago cannot answer a nearby request.

City and nearby missions use the most recent visible, validated observation
for each station. The partial index on `community_mission_prices` keeps earlier
eligible entries so a correction, moderation or deletion exposes the previous
candidate immediately. The projection stores no price, user or location.
The city goal counts any eligible observation in its requested week.

The private suggestion and correction lists also bypass this cache. Their
continuation identifies an earlier record of the authenticated owner. Its
creation time and ID anchor the next page even during concurrent inserts.
An unavailable or foreign anchor yields an empty page.

With the in-process cache enabled, the API warms three fixed national
reads before readiness, after the nearby index has had its first load window.
It makes anonymous GETs to forum categories and the monthly and general
driver rankings. They pass through normal admission and cache controls.
They count as cache reads but do not enter visitor analytics. A two-second
shared deadline ends preparation. No locations, account or company data
are used. Disabling the shared cache also disables preparation.

`ANPFUEL_PUBLIC_READS_PER_SECOND` bounds what one client address (`/64` for
IPv6) may ask for when the cache has no answer. Each kind of work has its own
allowance, so none of them refuses the station screens:

| Kind | Per second | At once |
|---|---:|---:|
| Station lists, nearby, price ranking, simple price answer, enforcement list, feed, drivers' rankings, city goal, missions | the setting | six seconds of it |
| Trip and freight calculation | 2 | 20 |
| City summary, map assertions, driver profile, forum, feedback, contributors, vote tally | 20 | 200 |
| Account requests before any proof: recovery, key login, provider login, session refresh, email code | 10 | 100 |
| Website counts: page views and Play link activations | 10 | 100 |
| Public check of a company report | 5 | 50 |
| Native map manifest and packages, in whole or in parts | 10 | 200 |
| Files of help reports, in parts | 10 | 200 |
| Data interface of the companies | 10 | 100 |

Station detail, prices and profile have none: carriers put many people behind
one address. Refusals are `429` with `Retry-After`. `0` disables all of them.
They need a correct `ANPFUEL_TRUSTED_PROXIES`, otherwise every reader shares
one allowance.

## Rooms for anonymous reads

Anonymous reads share the request pool (18 connections) in rooms, so one kind
never takes the place of another or of a signed request, which has no room. The
vote tally of a price report is one anonymous read with or without a signature.

| Room | At once | Reads |
|---|---:|---|
| stations | 8 | `/v1/stations*` except nearby |
| nearby | 2 | `/v1/stations/nearby`; needs a connection only while the copy in memory is missing |
| community | 3 | community, forum, feedback, contributors, vote tally of a price report |
| reference | 3 | ranking, simple price answer, map assertions, quality, charging, Pauta catalog, shared vehicle proposals |
| revendas | 3 | Revendas catalog only, no connection |
| routes | 2 | trip and freight; processor only, no connection |
| photos | 16 | driver photos; they wait for the storage without a connection |
| maps | 16 | native map manifest and packages; they wait for their reader without a connection |

The Revendas catalog reads only the configured sales flag and price. It
uses no database slot and remains `no-store`. Proposals still use the
reference room so revocation and expiry are checked on every request.

A read waits up to three seconds for its place, with at most 1,024 in the queue
of a room. Then it gets `503`
`request.overloaded` with `Retry-After`, `no-store` and no database work. The
sizes live in `backend/cmd/api/public_reads.go`; a new anonymous route needs a
room or a written reason there, and a test checks it.

A request ends after 12 seconds, before the 15 seconds in which its answer can
still be written: a handler that gives up in silence answers `503`
`request.timeout`. Requests that carry a file keep 30 seconds, the download of a
company export two minutes and the files of help reports as long as their size
needs, and the time to write the answer grows with them (`transferDeadline`).
The forum stream has its own life.

## Purge procedure

Lifetimes of a minute or a few cap most cases; `expires_at` on community
sections bounds semantic staleness independently. When something must disappear
now (a removal request, a published error), the account owner purges it in the
dashboard: Caching → Configuration → Purge Cache → Custom Purge, by URL or by
prefix (`abastevo.com.br/v1/stations/<station_id>/`). No API token for this
exists on the host. Avoid "Purge Everything": every visit then reaches the VPS.

The web tier also answers the search files and downloads of the release before
the current one. A withdrawal deletes them on the host. A corrected release does
not: for a removal request, first delete the folder `dados/` of the previous
release under the portal root (`previous` in `state.json`), then purge the
prefix `abastevo.com.br/dados/`, which covers both download addresses.

## Signature through proxy

Signed owner writes verify through the proxy unchanged: the proxy
forwards method/authority/path/query/content headers verbatim. The regression suite below
covers headers; protocol vectors cover signatures (P03-T01, frozen).

## Rollback

Turn the CDN cache rule off, purge the affected prefixes, and fall
back to secured origin reads. Origin `Cache-Control` stays correct
without the edge, so reads degrade to slower but safe.

## Regression suite

```sh
# Against a live origin or staging edge (read-only GETs + one 304 round-trip)
BASE_URL=https://staging.example.invalid bash scripts/cache-regression.sh
# On a live deployment, point it at a station that exists there:
EDGE=1 STATION=<station uuid> BASE_URL=https://abastevo.com.br bash scripts/cache-regression.sh
```

The suite asserts the allowlist matrix above, ETag/304 round-trips,
`no-store` on nearby/private/errors, identity invariance, and that
no response varies on `Cookie`/`Authorization`. `EDGE=1` adds what only the
deployed edge can answer: the closed manifest, single security headers and
private routes that never come out of Cloudflare's cache. Run it after every
change of the two Caddy files; the same matrix runs as unit tests in CI.
