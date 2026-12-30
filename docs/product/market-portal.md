# Mercado and public fuel prices

**B-BR-MARKET-PORTAL-01.** The landing owns the Portuguese fleet pages.
The Go portal owns fuel prices. Each offers a v1 route index for one
complete artifact, with keys BR, two uppercase state letters or seven
IBGE digits. Index only price pages with a survey sample in the selected
week. Registry-only pages remain usable but do not count as local prices.
Links use the exported path after checking the IBGE identity and state.
Do not infer a working URL from a town's name.

**BUC-MARKET-PORTAL-01.** With a partial or older landing, offer only the
fleet destinations certified by that landing. A standalone, official-only
or untranslated page must stay independent. With no index, keep the old
portal. An invalid index stops generation before the previous artifact
can change. No prices, survey dates or fleet figures pass between products.

**BUC-MARKET-PORTAL-02.** The local review can read the pinned ANP station
workbook in this checkout. Verify its digest and Sunday to Saturday
period before using the same analytics and price page generator. Preserve
every observation and do not infer registry status, coordinates or address.
Keep this build private, offline and excluded from indexing.

## Offline review

From the repository root, after preparing the [Mercado edition](market.md)
and installing the landing dependencies, choose a new private directory.
Allow about 1.2 GiB for both complete price builds on disk. Keep the route
files outside the portal directories so the manifest covers every served
portal file. Review both the route list and the HTML before using an index.

```sh
review="$(mktemp -d)"
(cd landing && npm run build)
(cd backend && go run ./cmd/portalgen --anp-preview \
  --out "$review/first" --price-routes "$review/prices.json")
(cd landing && MARKET_PRICE_ROUTES="$review/prices.json" npm run build)
(cd backend && go run ./cmd/portalgen --anp-preview \
  --market-routes ../landing/dist/mercado/routes.json \
  --out "$review/portal" --price-routes "$review/final.json")
cmp "$review/prices.json" "$review/final.json"
cmp "$review/final.json" "$review/portal/precos/market-routes.json"
(cd backend && go run ./cmd/portalcheck --artifact "$review/portal" \
  --site-url http://localhost)
```

`--anp-preview` uses the repository copy of the
[7–13 June 2026 station survey](https://www.gov.br/anp/pt-br/assuntos/precos-e-defesa-da-concorrencia/precos/arquivos-lpc/2026/revendas_lpc_2026-06-07_2026-06-13.xlsx).
Its 19,676 observations cover 7,386 sellers in 381 municipalities.
Sorriso has 39 observations at 16 sellers. The snapshot timestamp is the
workbook modification time. The review uses private, temporary row-based
IDs, public name minimization and only the municipality as geography.
It has no directory verification, CNPJ lookup, price history, forum posts
or enforcement feed. Never release this preview. The normal portal still
uses a frozen enterprise export.

## Route exchange and rollback

The v1 index is JSON, for example
`{"version":1,"routes":{"BR":"/mercado/","MT":"/mercado/mt/","5107925":"/mercado/mt/sorriso/"}}`.
Both producers use the IBGE slug contract. The price counterpart substitutes
the `/precos/` prefix and includes only the areas with observations.
The CLI writes it by atomic replacement after successful generation.

For a real candidate, use the same optional arguments with
`--snapshot DIR --site-url ORIGIN --landing-url ORIGIN`, where both
origins are the same. The Mercado reader needs the index beside the
corresponding static pages. It checks that every listed page exists.
The private portal manifest binds the destinations actually used.
The link verifier accepts each route only on its corresponding price
page. No dynamic route prefix is globally allowed.

The flags remain optional for independent CLI builds. The build-time
`MARKET_PRICE_ROUTES` input must come only from the **serving** price
release. The independent signed landing build can also omit it and use
the public index at runtime. Never feed preview routes to a release.
Retain the previous pair for rollback. Never advertise unserved files.

## B-BR-MARKET-PORTAL-03 · daily refresh and route discovery

A full same-origin portal publishes `/precos/market-routes.json` with the
same v1 price index as the optional build input. Only sampled price pages
belong in this file. Keep it in the verified portal release so that the
current pointer, withdrawal and rollback cover the index and pages together.
A missing index in an older portal is valid. Never cache old destinations
across a withdrawal. An independent or official-only portal stays outside
this exchange.

## BUC-MARKET-PORTAL-03 · serving releases only

Resolve the serving landing beside the worker's stable search script and
validate its optional `mercado/routes.json` against the same directory.
Existing releases without an index still refresh normally. A malformed
index stops preparation. Recheck the landing before promoting to avoid
linking a superseded landing after a switch. Changing only the route index
must also invalidate a pending or published candidate. Clients retain
`/consultar/` whenever the price index is absent, unavailable or invalid.

The [scheduled refresh](../../backend/internal/modules/enterpriseexport/adapters/jobs/portal_refresh.go)
uses the worker's existing read-only landing mount. For a full build with
matching site and landing origins, configure `PORTAL_SEARCH_JS` to point at
the stable `current/portal-search.js`. The job resolves that directory once
and reads `mercado/routes.json` from it. Each IBGE code must match a canonical
URL and a real, nonempty page. The generation key and serving key include
the validated destinations. The worker checks for a changed directory or
route set again before promotion, including for resumed candidates. The
normal worker schedule can leave one interval between a landing switch
and portal publication. Check the latest refresh outcome and the public
responses after each release.

The [web tier](../../infra/caddy/staging-web.Caddyfile) serves the live
portal's `/precos/market-routes.json` without caching. It includes no
prices, counts or account information. A rollback to an earlier portal
without an index returns 404. A missing first release returns 503.
Neither case serves a retained index. Mercado pages still come from the
signed landing mount, with a same-origin API on the host edge. The
ConfigMap must match the Caddyfile. Run `python3 infra/caddy/test_market_web.py`
and `python3 infra/caddy/host/test_host_edge.py` with local Docker and the
pinned Caddy image to exercise both layers.

Before deliberately retiring an existing Mercado destination, publish a
landing index omitting that route while still keeping the old HTML. Verify
the next price refresh removed its link. Then remove the destination page.
For an emergency rollback restore the matching portal first, or request a
refresh immediately after the landing switch and check all retained links.
The signed landing and generated portal have separate publication pointers.

## B-BR-MARKET-PORTAL-04 · post-release smoke check

The public pages and API must agree with the reviewed snapshot in the
release checkout. The catalog must expose the monthly BRL price and free
allowance, with sales in the explicitly expected state. A request without
a session must never disclose account status. An older price portal can
remain in service during a landing switch. Its cross-links become a
required check after the independent portal refresh.

## BUC-MARKET-PORTAL-04 · confirm the serving revision

Run from the repository root at the exact signed revision. Run the first
check after the landing and API switch, then repeat with `--portal` after
the price portal refresh. Sales default to off. Pass `--sales on` only
when sales were independently enabled for this release.

```sh
python3 -B infra/market/smoke.py --origin https://abastevo.com.br
python3 -B infra/market/smoke.py --origin https://abastevo.com.br --portal
python3 -B infra/market/smoke.py --origin http://127.0.0.1:4180 --portal
python3 -B -m unittest discover -s infra/market -p test_smoke.py
```

The loopback command targets the integrated preview with the catalog and
status routes. The standalone static viewer on port 4178 serves only the
anonymous fleet endpoint. The smoke client follows no redirects, sends
no account proof or cookies and never attempts checkout. Its only POST
is an empty JSON object to the read-only status endpoint. The handler
rejects that incomplete request before authentication. A failed check
exits nonzero without changing the release or printing response bodies.
