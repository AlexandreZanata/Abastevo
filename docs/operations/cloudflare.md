# Cloudflare configuration

What is set in the Cloudflare dashboard for `abastevo.com.br`, why, and how to
undo it. Nothing in this repository applies it: the account owner changes it in
the dashboard, and whoever changes it updates this page on the same day.

Adopted on 2026-12-25. Plan: Free, one zone for the whole domain. The account
also holds other domains, which are not part of Abastevo.

Related: what may be stored and for how long is decided by the servers, in
[edge cache](edge-cache.md); the two servers behind it are in
[two servers](two-servers.md); what to do in a wave of visitors is in
[many people at once](overload.md).

## DNS

"First" and "second" are the two servers of [two servers](two-servers.md); their
addresses are in the dashboard.

| Name | Type | Goes to | Proxy |
|---|---|---|---|
| `abastevo.com.br` | A, two records | first and second server | on |
| `www` | A, two records | first and second server | on |
| `api` | A, two records | first and second server | on |
| `admin` | A | primary only | on |
| `developers` | A | primary only | on |
| `abastevo.com.br` | TXT | Google site verification, do not delete | n/a |

- **Two records are the load balancing.** Cloudflare picks one of the two
  addresses for each connection to the servers. There is no health check, no
  weight and no fixed server for one visitor, and none is needed: both answer the
  same reads, and the second one sends every write to the primary by itself. The
  paid Load Balancing product is not used.
- **When one server does not accept connections**, Cloudflare tries the other
  address once (errors 521, 522, 523, 525 and 526), says its documentation. It does
  not try again after a 502 or 503 that a server answered. This was **not
  rehearsed** here: when a server fails, look at the site and delete its records
  instead of counting on the retry.
- **Always proxied.** A grey-cloud record would publish the address of a server,
  and the second server accepts port 443 from Cloudflare only.
- `admin` and `developers` stay on the primary: few people use them, almost
  everything there needs the primary database, and the address fence of the
  panel is easier to reason about with one entrance.

**Take a server out** (maintenance, failure, end of its contract): delete its
three A records. Proxied records change within seconds, visitors notice nothing.
**Put it back:** add them again, proxied, after the
[checks](#check-it) pass on that server's own edge.

**The primary changes:** also point `admin` and `developers` to the new one.

## SSL/TLS

| Setting | Value | Why |
|---|---|---|
| Encryption mode | Full, chosen by the automatic mode | The servers use a self-signed certificate, valid until 2029 and equal on both |
| Always Use HTTPS | on | The redirect is answered by Cloudflare. The second server has port 80 closed, so without this an `http://` visitor sent there would get an error |
| TLS 1.3, Automatic HTTPS Rewrites, Opportunistic Encryption | on | Defaults |
| HSTS in the dashboard | off | The host Caddy already sends the header |

Never choose Flexible: Cloudflare would then talk to port 80 of the servers,
which redirects to HTTPS, and every page would end in a redirect loop.

## Cache rules

Caching → Cache Rules, in this order. When several match, the last one wins, so
rule 3 must stay last.

Rules 1 and 2: *Eligible for cache*; Edge TTL *Use cache-control header if
present, bypass cache if not*; Browser TTL *Respect origin TTL*; nothing else.
Rule 3: *Bypass cache*. Cloudflare therefore never decides a lifetime: an answer
that the servers do not mark as public is not stored even when a rule matches it.

`1 Site publico`

```
(http.host eq "abastevo.com.br"
 and http.request.method in {"GET" "HEAD"}
 and not starts_with(http.request.uri.path, "/v1/")
 and not starts_with(http.request.uri.path, "/health")
 and not starts_with(http.request.uri.path, "/admin")
 and not starts_with(http.request.uri.path, "/empresas")
 and not starts_with(http.request.uri.path, "/developers")
 and not starts_with(http.request.uri.path, "/billing")
 and not starts_with(http.request.uri.path, "/abastevo-dev-photos")
 and not (starts_with(http.request.uri.path, "/revendas") and http.request.uri.query contains "p="))
```

`2 API publica`

```
(http.host in {"abastevo.com.br" "api.abastevo.com.br"}
 and http.request.method in {"GET" "HEAD"}
 and not http.request.uri.query contains "lat="
 and not http.request.uri.query contains "lon="
 and (http.request.uri.path eq "/v1/stations"
  or (starts_with(http.request.uri.path, "/v1/stations/") and not starts_with(http.request.uri.path, "/v1/stations/nearby"))
  or starts_with(http.request.uri.path, "/v1/quality/")
  or starts_with(http.request.uri.path, "/v1/charging/")
  or starts_with(http.request.uri.path, "/v1/road-costs/")
  or http.request.uri.path eq "/v1/prices/ranking"
  or http.request.uri.path eq "/v1/premium/catalog"
  or http.request.uri.path eq "/v1/developer/terms"))
```

`3 Nunca guardar`

```
((http.host eq "admin.abastevo.com.br" and not starts_with(http.request.uri.path, "/admin/assets/"))
 or starts_with(http.request.uri.path, "/v1/admin")
 or starts_with(http.request.uri.path, "/v1/stations/nearby")
 or starts_with(http.request.uri.path, "/v1/uploads")
 or starts_with(http.request.uri.path, "/v1/data/")
 or starts_with(http.request.uri.path, "/v1/contributors")
 or starts_with(http.request.uri.path, "/abastevo-dev-photos")
 or starts_with(http.request.uri.path, "/health")
 or starts_with(http.request.uri.path, "/dados/mapa-dist/empresas/")
 or (starts_with(http.request.uri.path, "/revendas") and http.request.uri.query contains "p="))
```

`/dados/mapa-dist/empresas/` is in rule 3 since 2026-12-29. It holds the street
archive of the company map, 1.6 GB read in small ranges. The Free plan stores
files up to 512 MB, so the edge must pass each range to the servers and never
ask for the whole file.

A new public route that should be stored needs three things: the header from the
server, its path in rule 2, and a line in the table of
[edge cache](edge-cache.md#allowlist-what-caches). A new private route under a
path that rule 1 or 2 covers must answer `no-store`; add it to rule 3 as well.

**Undo:** switch the rule off (the toggle in the list), then Caching →
Configuration → Purge Cache for the affected prefix.

## Other cache settings

| Setting | Value | Why |
|---|---|---|
| Browser Cache TTL | Respect Existing Headers | It was 4 hours, which made browsers keep files longer than the servers allow |
| Tiered Cache | on, Smart Tiered Cache | A miss in one city asks another Cloudflare location before it asks the servers |
| Caching Level | Standard | The query is part of the key: `?q=` and `?limit=` are different answers |
| Always Online | **off, keep it off** | It disables the stale answers that keep pages up while a server fails, and it shares the site with the Internet Archive |
| Development Mode | off | It switches the whole cache off for three hours |
| Crawler Hints, CSAM scanning | off | Not needed |

## Never turn on

- **"Under Attack Mode", "Bot Fight Mode" or a browser challenge for the whole
  domain.** The apps call `/v1/` on the same domain and cannot solve a challenge:
  every installed app would stop.
- **Flexible encryption, Always Online or "Cache Everything" with a fixed
  lifetime.** The reasons are in the tables above.

Open decisions of the account owner are in the [roadmap](../../ROADMAP.md).

## Check it

After any change here or in the host Caddy files:

```sh
H='-A Mozilla/5.0'   # the edge refuses some default script clients
curl -sI $H https://abastevo.com.br/ | grep -i cf-cache-status          # twice: HIT, or UPDATING while it refreshes
curl -sI $H 'https://abastevo.com.br/v1/stations?q=posto' | grep -i cf-cache-status   # twice: HIT
curl -sI $H 'https://abastevo.com.br/v1/stations/nearby?lat=-23.5&lon=-46.6' | grep -i cf-cache-status   # never HIT
curl -sI $H https://admin.abastevo.com.br/admin/login/ | grep -i cf-cache-status      # never HIT
curl -sI http://api.abastevo.com.br/health/live | head -2               # 301 from Cloudflare
EDGE=1 STATION=<station uuid> BASE_URL=https://abastevo.com.br bash scripts/cache-regression.sh
```

Which server answered is not visible from outside. Count it on the servers, in
the access counters of each host Caddy or with `k3s kubectl -n abastevo-temp logs`.
