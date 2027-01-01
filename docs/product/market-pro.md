# Mercado Pro explorations

The signed-in explorer uses the same compact header as the public fleet
pages. After resizing, the menu stays fully reachable, with a 44 CSS pixel
touch target and no horizontal page scrolling, including at 200% zoom.

## B-BR-MPRO-04 — valid analysis

Only compare two to five distinct municipal IBGE codes from this edition.
The same set in a different order counts once. A map selects BR or a UF and
one published vehicle type or all vehicles. Sorting, changing the displayed
metric, zooming and inspecting a feature are local actions. Invalid regions,
type names and incomplete requests must fail before metering. Require an
authenticated, rate-limited account for custom queries. Never cache private
responses or send credentials in search parameters.

Compute share against the local plated total, year-on-year absolute change
against the same month twelve months earlier and relative change only with
a positive baseline. Show missing data explicitly. Rank only comparable
values. Never treat observed fleet as a forecast or revenue estimate.
Keep the RENAVAM model universe separate from the plated denominator.

## BUC-MPRO-02 — explore

The homepage highlights the monthly no-card allowance. Visitors can inspect
all regional totals and a three-city example, then sign in or create an
account and explicitly submit a vehicle type or custom comparison. Subscription terms and
remaining free uses are visible before submission. See market-subscription.md.
The geographic pages, including the accessible historical table, stay public.

## B-BR-MPRO-07 — immediate public region changes

Changing region displays the new total fleet map and ranking without
submitting an analysis, signing in or spending a unit. Cover Brazil by UF
and all 27 UFs by municipality or equivalent. Fetch one immutable object per
region with its geometry and public totals. Reset stale highlights, searches
and zoom. Never show a previous region during loading or after a failure.
Only the latest selection may render, even when a slow request finishes
after a newer one. A vehicle type is an explicit analysis. While it is
pending, label the public totals and explain how to apply that filter.

## B-BR-MPRO-06 — account and billing notices

Link the specific allowance, renewal, cancellation and data-use notices
from the account panel before Checkout, including for existing accounts.
Keep these product notes outside the versioned articles accepted by the
apps. Explain the shared free budget, when it resets, the separate choice
to buy, the data used to detect repeats and the role of Stripe. A free
account can see when sales are paused. A subscriber can still manage
renewal then. Never present the free budget as a cap on paid access.

## Map data

Use the 2025 IBGE municipal and state meshes, SIRGAS 2000, simplified for
small-screen thematic visualization. Use the IBGE identity in the fleet
catalog, including the Federal District. Exclude features outside that catalog.
Shapes are illustrative and unsuitable for surveying. Load only the selected
area from our origin. Verify geographic coverage at build time.

Source: https://geoftp.ibge.gov.br/organizacao_do_territorio/malhas_territoriais/malhas_municipais/municipio_2025/Brasil/


The offline geometry converter uses the existing operator environment with
Shapely 2.1.2 (BSD-3-Clause, GEOS LGPL). No runtime dependency is shipped.
Verify the pinned hashes before parsing and constrain input to the two 2025
archives. Save BR_Municipios_2025.zip as BR.zip and BR_UF_2025.zip as UF.zip
in a private directory. Run `python3 tools/market-prep/geometry.py DIR`.
Recheck licenses and visual coverage before changing source years.

### B-BR-MARKET-PRO-07 · Public examples and comparison

The three Mato Grosso examples link to the current edition's unmetered
growth view. A total's proportion uses the published parent fleet.
Segment shares use the local fleet. An absent comparison has no rank.
Profile links and optional thumbnails follow the public directory's exact
registration labels. An example may never submit an account or analysis
request. Selecting another city must distinguish the new selection from
the last result until a comparison succeeds.

BUC-MARKET-PRO-07. Select an example via keyboard or touch. Follow its
public link or use the free comparison. Then change the selection without
changing the displayed result or consuming a query until submission.
