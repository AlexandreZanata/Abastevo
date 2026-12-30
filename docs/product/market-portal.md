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

Keep these inputs opt-in. The background worker is unchanged.
For independent publication, take the price index from the **serving**
price release. First serve the landing built against that index, then
generate prices with the serving landing's index. For a replacement or
rollback that removes routes, rebuild the referring surface first with
the intersection of both indexes, or omit the optional index to remove
the links. Switch the destination, verify the served paths, then restore
the appropriate matching index. Retain the previous pair and both
indexes. Never advertise the files of an unserved candidate.
