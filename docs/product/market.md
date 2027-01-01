# Abastevo Mercado

B-BR-MARKET-01. A reader can move between Brazil, a state or the Federal
District, and a municipality without signing in. Each page reports registered
vehicles. Transfers, entries and removals affect the stock. A change in stock
cannot measure sales, new registrations, traffic, parts demand or consumption.
Only Brazilian Portuguese has editorial copy. No plate or owner lookup, precise
location, stored query, third-party script or paid data service is involved.

B-BR-MARKET-02. Municipal vehicle types determine stock. Reconcile each UF
and Brazil independently, retaining any explicitly unassigned official counts
outside the municipality list. Compare exact civil months. A missing base
has no difference, a zero base has a difference but no rate. Divide changes
by the base and shares by the same area's stock for that month. Keep original
type distinctions. Never sum parallel distributions. Model labels preserve
the official description. Count an explicit brand only when its mapping has
been checked. Report missing assignments separately from the tail below rank
ten. Aggregate all rows before ranking at each level.

B-BR-MARKET-03. The site and the anonymous API read the same checksum-pinned
offline edition. Unknown identifiers return 404. Without an edition no fleet
link or page is emitted. An invalid edition blocks the build. Only a matched
price destination may be described as local. Price survey dates and fleet
months are independent. The search list contains names and routes only.
The national and state lists and equivalent history table work offline
with scripting disabled once the HTML has loaded.

BUC-MARKET-01. Enter Mercado from the home, find a homonymous city with the
state abbreviation, inspect the counts and source, open an available price
page and return to the same place. Without a municipal survey, use the labeled
state or search alternative. Compare the JSON response with the page.
BUC-MARKET-02. Prepare a new candidate in isolation. Check the source hashes,
coverage, national and municipal balances and visual output. Reapplying the
same release must be deterministic. Failure and concurrent preparation leave
the previous edition readable. Restore a retained manifest to roll back.

## Public homepage map

B-BR-MARKET-04. The Portuguese homepage reports official stock for Brazil
and each UF from one edition. Use the same annual comparison as the public
pages. A missing comparison, a zero base and a stable month are distinct.
Only enable the map for a matching national mesh and 27 matching totals.
The local selection never requests location, sends a query or spends a use.

BUC-MARKET-04. A reader starts at Brazil, chooses a state on the map or in
the list, then returns to Brazil. Hover only previews the name. A failed
map preserves the list. Without scripts the national summary and both links
remain available. Without a published edition the whole section is absent.

## Explore with a free account

[Mercado Pro](market-pro.md) adds a no-card trial and a professional
subscription alongside the public pages. See [allowance and billing](market-subscription.md),
[native ingestion](market-rust.md), [source monitoring](market-health.md)
and the [primary host package](../../infra/market/README.md). The static
preview can display all 28 public maps and the example comparison without a database. The custom
queries and account lifecycle require the account API and PostGIS.

BUC-MARKET-03. The public site check runs the map without a database.
The separate Mercado browser check starts its own loopback preview, price
portal, account API and disposable PostGIS. With an independent landing,
JavaScript must resolve the sampled municipality or its state from the served
price index. Without JavaScript the independent build retains the search link.
The paired review below must instead retain its pinned state link even without
JavaScript. Neither check uses an existing account, live database or payment
provider. After building `landing/dist` without a price index, run
`python3 -B scripts/market-browser-tests.py` with Docker, Go and the browser
dependencies from `business-web/tests/requirements.txt`.

## Read the same edition locally

The static landing owns `/mercado/`, `/mercado/{uf}/` and
`/mercado/{uf}/{municipality}/`. Generate HTML once per route, using the
existing road layout and tables, public navigation, fonts, styles, social
image generator, breadcrumbs and sitemap. Only the names, state codes and
paths index is fetched on demand. Each market page includes its own table,
source, methodology and the separate denominator for its rankings.

The existing API serves `GET /v1/market/fleet/{area}`. Use `BR`, `MT` or
`5107925` for Brazil, Mato Grosso or Sorriso. The
[contract](../../contracts/openapi/v1.yaml) describes the response. A reader
can revalidate the public JSON with `If-None-Match`. A missing edition or an
unknown area returns 404. A corrupt edition prevents startup. The API checks
one embedded release on startup, retains only the area responses and makes
no database or government requests. It bounds decompression at 32 MiB.
Every startup verifies the compressed digest, gzip integrity, metadata and
area index. Only the exact embedded manifest pinned in `snapshot/embed.go`
can reuse the full validation performed in the release tests. That manifest
also pins the compressed bytes. Other editions validate every area on
startup with up to four workers, capped by `GOMAXPROCS`. A single invalid
area rejects the edition. After a candidate passes the offline audit, update
the pin with `sha256sum "$data/manifest.json"` and run the entire suite.
`TestFullEdition` verifies the pin and compares every individual response
with the fully validated edition. Restore the pin with the old manifest
on a rollback.
Run `go test ./internal/modules/market/application -bench=BenchmarkOpenFleet -benchmem`
from `backend` to measure the embedded edition. Rebuild the binary for a new edition.

From the root, with the project's Node, Go and Python 3.11+ toolchains,
run the [local preview](../../scripts/preview-market.sh). It installs the
locked landing dependencies if missing, builds in an isolated ignored
directory, checks both route indexes and starts a loopback server. Use
`--build-only` to just print the restart command. Keep the preview private.
The [price exchange](market-portal.md) explains the independent survey,
optional indexes, failure behavior and rollback order.

```bash
bash scripts/preview-market.sh
# In another shell, with the landing browser test prerequisites installed
curl -fsS http://127.0.0.1:4178/v1/market/fleet/5107925
python3 landing/tests/market_browser.py --capture build/market-captures
```

For a landing-only build, use `(cd landing && npm run build && npm run check)`.
With no price index, the general search link is the only price destination.
Use `npm run build -- --without-market` to exercise the previous navigation.
A missing selection manifest automatically has that behavior. The site and
API build from the same [edition](../../backend/internal/modules/market/snapshot/data/README.md).
Only the anonymized aggregates and their manifest belong in source control.

## Prepare or update a local candidate

Check the [source register](../architecture/sources/register.md#src-senatran)
before any public use. Review all item IDs and the most recent common month
using the [fleet instructions](market-import.md) and the
[RENAVAM instructions](market-models.md). Both explain local file ingestion,
replays, refreshes and cache receipts. Use a durable private directory for
`work`. The commands below reproduce the initial review. On later reviews
set `month` and `reviewed` together. Keep the same review date for the same
inputs. Dates in download receipts never set the page modification date.

```bash
set -eu
work="$HOME/.cache/abastevo/market"
month=2026-10
reviewed=2026-12-30
data=backend/internal/modules/market/snapshot/data
mkdir -p "$work"
python3 tools/market-prep/fleet.py discover --year "${month%-*}" --cache "$work/cache/fleet"
python3 tools/market-prep/models.py --cache "$work/cache" --discover
python3 tools/market-prep/fleet.py prepare --month "$month" --months 13 \
  --cache "$work/cache/fleet" --output "$work/fleet.json"
python3 tools/market-prep/models.py --cache "$work/cache" \
  --fleet "$work/fleet.json" --output "$work/models.json"
candidate="$(mktemp -d "$work/candidate.XXXXXXXX")"
python3 tools/market-prep/release.py --dest "$candidate" prepare \
  --fleet "$work/fleet.json" --models "$work/models.json" --reviewed "$reviewed"
python3 tools/market-prep/release.py --dest "$candidate" verify
python3 -m unittest discover -s tools/market-prep
```

These commands use the Python reference, which does not count each vehicle
type twelve months before (`previous` in `types`). Use their edition to
investigate. The one to publish comes from the native reader, through the
[updater](market-health.md). Without those counts the pages lose the annual
change of each type, and the next forced check ends as `different-edition`.

`release.py prepare` refuses an edition that lacks a municipality of the
IBGE table, a UF or Brazil, or that has any other place. The message names the
first codes. Inspect the candidate manifest, counts and gaps first. Reuse the cache
monthly. The fleet preparation reads only new or explicitly refreshed
periods. Use `--refresh "$month"` on fleet preparation and `--refresh` on
the model command for same-month corrections. Abort on an unavailable
month. A monthly local timer may run just the two discovery commands and
save stdout and stderr privately. Never schedule automatic publication.

Select the inspected candidate in a private worktree. Retain a copy of
the prior selection including its compressed payload outside Git. A file
lock serializes selection, the new digest is written first and one atomic
manifest replacement commits the edition. An interruption before that
step leaves the old manifest valid. Do not stage old digests.

```bash
previous="$(mktemp -d "$work/previous.XXXXXXXX")"
cp "$data"/manifest.json "$data"/*.json.gz "$previous/"
cp -n "$candidate"/*.json.gz "$data/"
python3 tools/market-prep/release.py restore "$candidate/manifest.json"
python3 tools/market-prep/release.py verify
(cd landing && npm ci && npm run typecheck && npm test && npm run build && npm run check)
python3 tools/market-prep/audit.py --cache "$work/cache/fleet" \
  --dist landing/dist --report "$work/audit.csv"
bash scripts/preview-market.sh --build-only
```

For a first import in a tree without an existing selection, omit the backup
copy. To restore an earlier edition, use its retained directory for
`previous`. Check the landing again and restart from the newly built pair.
The restore command rejects missing payloads and mismatched checksums.

```bash
cp -n "$previous"/*.json.gz "$data/"
python3 tools/market-prep/release.py restore "$previous/manifest.json"
python3 tools/market-prep/release.py verify
bash scripts/preview-market.sh
```

## Public fleet explorer

B-BR-MARKET-05. The headline and stock changes describe the published
month even when the reader explores earlier months. Plot elapsed calendar
months, break at gaps and use the same window in the accessible table.
The two independent distributions have their own denominators. Only
compare aligned periods and territories. A logo identifies an exact
canonical brand, never a rank, vehicle category or market share.

BUC-MARKET-05. Find a locality, inspect a month by touch or keyboard,
toggle its history to a table, expand vehicle types and read both sources.
Changing the window never requests another edition. Search failure
retains the directory. A new verified snapshot regenerates the pages,
navigation and ranks without manual values or remote chart services.

B-BR-MARKET-06. The inline Pro invitation keeps its trial terms readable
and the same first-party destination even without the decorative image.
Its presentation is independent of the homepage map and the Pro product.

BUC-MARKET-06. Read the free monthly allowance, focus the invitation by
keyboard or touch and open the existing Pro page from any fleet geography.
