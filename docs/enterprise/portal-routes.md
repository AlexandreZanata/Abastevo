# Enterprise portal routes and editorial contract

Owner: enterprise data/static portal plan. Rules: B-BR-ESP-03/06–09/12/16.

This contract freezes the public consultation routes, fields, templates, states
and editorial rules. It does not generate real pages, enable a source, publish a
file or change the existing landing. The prototype under `landing/prototype/` is
labelled synthetic data and is not part of the landing build or `dist/`.

## Route families

| Route | Purpose | Indexability | Data |
| --- | --- | --- | --- |
| `/consultar/` | Station/name/CNPJ search and directory entry | indexable; query strings canonical to `/consultar/` | Directory + latest official observation |
| `/postos/{uuid}/` | Canonical station detail and dated history | indexable only with an official ANP price in the 8 most recent survey weeks and a complete address (D-SEO-02), and while the station is listed (B-BR-SEO-70); otherwise `noindex,follow` | Directory + Official |
| `/precos/` | National overview and links to fuel, state and municipality summaries | indexable | Official current revisions |
| `/precos/{fuel-slug}/` | Fuel hub: national summary, table by state, cities with that fuel (SEO-07) | indexable when the current survey has the fuel | Official current revisions |
| `/precos/etanol-ou-gasolina/` | Ratio between the sample means of hydrous ethanol and regular gasoline for Brazil, each state and each city, beside the general 70% reference (B-BR-SEO-12) | indexable; the page exists only when the national ratio exists | Official current revisions |
| `/precos/boletim-gasolina/` | Gasoline bulletin for the press: per state, the city with the lowest and the highest regular gasoline sample mean, plus the Brazil lists and how to cite (B-BR-SEO-13) | indexable; the page exists only when Brazil has a mean and at least 2 cities rank | Official current revisions |
| `/precos/boletim-gasolina/{date}/` | The gasoline bulletin of one survey week of the export window, addressed by its end date (B-BR-SEO-69) | always `noindex,follow`, never in a sitemap | Official revisions in the export window |
| `/precos/{fuel-slug}/{uf}/` | One fuel in one state: summary, comparison with the previous survey, history by survey week, cities and the state ranking for that fuel (B-BR-SEO-11) | indexable; the page exists only when the state has that fuel in the current survey | Official revisions in the export window |
| `/precos/{fuel-slug}/{uf}/{cidade-slug}/` | One fuel in one city: summary, comparison, every station with that fuel in the current survey (with its bairro and collection date), history by survey week, and the same fuel in the state and in Brazil (B-BR-SEO-11) | indexable; the page exists only when the city has at least 5 stations with that fuel in the current survey | Official revisions in the export window |
| `/precos/{uf}/` | State summary and municipalities (lowercase UF, D-SEO-01) | indexable when the state has observations in the current survey; otherwise honest no-data page `noindex,follow` | Official current revisions + Directory geography |
| `/precos/{uf}/{cidade-slug}/` | Municipality summary and cheapest-in-sample list (D-SEO-01) | indexable when the municipality has observations in the current survey (small samples keep the no-ranking state); otherwise honest no-data page `noindex,follow` | Official current revisions + Directory geography |
| `/precos/{fuel}/historico/`, `/precos/{fuel}/historico/{uf}/` | Monthly tables of up to 104 weeks of one fuel in Brazil or a state, Portuguese only (B-BR-HIST-19) | indexable with at least 26 shown weeks; otherwise `noindex,follow` | ANP series |
| `/fiscalizacao/` | Source-reported official events, event-level | first page indexable when the official slice is present; pagination self-canonical `noindex,follow`; record pages always `noindex,follow` (D-SEO-03) | FQ-07/FQ-08 frozen export; FQ-06 still gated |
| `/curiosidades/` | Approved deterministic data questions | indexable | ESP-04 metrics; official-record questions remain blocked by ESP-11 |
| `/dados/` | Bounded CSV downloads and download manifest | indexable | Latest ESP-03/04 snapshot |
| `/metodologia/` | Sources, dates, clocks, methods, rights and corrections | indexable | Source admission register + metrics definitions |
| `/forum/` | Editorial forum hub: latest posts and categories (SEO-12) | indexable while at least one editorial post is published | Forum editorial web projection (B-BR-SEO-08) |
| `/forum/{categoria-slug}/` | Category hub with its editorial posts | indexable while the category has a published editorial post; no page for empty categories | Forum editorial web projection |
| `/forum/{categoria-slug}/{titulo-slug}-{id8}/` | One editorial post | indexable while published and visible; otherwise absent (404) | Forum editorial web projection |
| `/404.html` | Unknown route or unknown station UUID | noindex | none |

`/postos/{uuid}/` is the only canonical station identity route. Slugs, CNPJ,
name changes and address changes never redirect to another station. An unknown
or withdrawn UUID returns a clear no-data/404 page; it never inherits another
operator's prices or official records.

Search URLs (`/consultar/?q=...`, `?uf=...`) are not indexable variants and
carry a canonical link to `/consultar/`. Empty search queries and filter
combinations are not generated as indexable pages.

### Localized routes

English and Spanish variants use the price hub, fuel, state, fuel-by-state,
methodology, download and insights paths in the
[shared route contract](../product/landing/organic-growth-i18n-plan.md#61-locale-registry-and-routes).
Prices start at `/en/fuel-prices/` and `/es/precios/`. Fuel slugs come from the
locale registry, and UF and city slugs are shared. Every municipality
summary emitted in Portuguese has an English counterpart, including directory
pages without current survey results. Spanish municipality summaries use
the existing IBGE-code list of capitals and border twin cities. Both
variants inherit the Portuguese page's indexation decision. The header
language menu links equivalent pages when available and the language's
home page otherwise. The language menu is never rendered as a separate
row below the header.

Station details, enforcement, the public forum and detailed search also
have localized routes. Individual fuel-by-city pages and the national
ethanol-to-gasoline ratio keep their Portuguese routes.

Localized price pages link to ANP as their source and show the survey period.
Prices use BRL and the canonical survey unit. The English and Spanish
catalogs provide the page copy and the AI review disclosure.

### Android link on public results

When the portal and landing share the published `https://abastevo.com.br`
origin, indexable price and station pages include one optional Google Play
link after the results. The browser sends no referrer. The Play campaign
identifies only the page family (`prices` or `station`). It contains no
address, station ID, fuel, city, search term or visitor identifier. No
store resource is loaded to display the link. Standalone, preview,
official-only and noindex pages omit it. Source attribution, ranking and
structured data remain independent of the invitation.

### Official records

`/fiscalizacao/` consumes a frozen FQ `quality-official-export-v1` JSONL and
manifest from the same read-only snapshot as the price export. It validates the
payload SHA-256, rows, accepted/input counts and association census before
rendering. The index is paginated at 200 records; record pages are stable,
source-reporting and explicit that a fine is not proof of adulteration, guilt or
definitive legal status, and that absence is not a clean-record certificate.
The page never presents a due date as occurrence or ownership and never invents
a station link. The accepted 2025 real edition contains 3,375 event-level fines;
all are `unmatched` in the acceptance Directory. Linked/ambiguous rendering is
covered by synthetic PostGIS/portal tests; live revalidation of fine links is
OWED. The gated placeholder remains when no official snapshot is present.

### Insights and downloads

`/curiosidades/` renders a fixed, approved catalog of deterministic questions over
the same frozen revision: coverage count, national gasoline minimum/maximum
comparison (or an explicit sample-change explanation), fuel coverage, municipality
sample sufficiency, source dates and an exclusion census. Each card shows its
formula and methodology link. There is no generative article, forecast,
“worst station” label or official-record claim while ESP-11 is blocked. The page
is print-friendly through the existing `@media print` rules.

`/dados/` links bounded exports from the latest revision: station identity CSV,
latest station prices CSV and national/state/municipality summary CSV, plus a
JSON manifest with hashes, byte/row counts and notes. Complete five-week
regular gasoline histories add a current count under B-BR-SEO-75. CSVs are
UTF-8, carry source
and period columns, omit private fields and prefix dangerous leading spreadsheet
characters (`=`, `+`, `-`, `@`, tab) with an apostrophe. Downloads do not include
individual historical prices, user media, CPF, contributor GPS or internal documents.
The page never calls the files a candidate or unpublished: the prices are
published under [EDR-394](decisions.md). It states what is still open, the
redistribution by third parties, and the methodology states the precision rule
of the prices ([B-BR-002a](../backend/domain-model.md)).

### Search implementation

`/consultar/` keeps a GET form and an HTML state directory. With JavaScript it
loads exactly one immutable regional shard at
`/dados/busca/{release}/{uf}.json` (or `sem-uf`); no national all-stations locator
is generated. Query normalization is accent-insensitive; numeric and
alphanumeric CNPJ punctuation is stripped; results are capped at 50 and input is
truncated at 80 characters. Shards contain only UUID, display/normalized name,
CNPJ, municipality code/name, UF, source status and the station's latest fuel
counts/prices. A missing or release-mismatched shard falls back to the HTML
directory; obsolete requests are aborted. No API, ANP call or database is used.
A synthetic 6,000-station scale test measured a 2,000-station SP shard at
346,084 bytes / 23,639 gzip versus a synthetic national locator at 1,020,084 /
70,029; the regional design is selected. The first real national build is under
[Performance budgets](#performance-budgets-provisional-esp-10-final).

**B-BR-SEO-73 / BUC-SEO-73 Search within a city by address.** On the
Portuguese, English and Spanish station finders, a visitor selects a city
and can narrow its results by street, number, district or road, with or
without a name or CNPJ. Match the public address line already present in
the city file. Exclude the trailing municipality and postal code. Apply the
filter to the entire city before price sorting and display limits. Show the
address on filtered rows. Keep the selected fuel, source dates, station
links and price order. Clearing the address restores the wider selection.

Compare whole terms, ignoring accents, punctuation, common Portuguese
connectors and leading zeros in numeric terms. Expand common street
abbreviations. Never correct a number or match only its prefix. With no
exact result, offer at most one unambiguous spelling alternative for one
alphabetic word of at least five letters, within one insertion, deletion,
substitution or adjacent transposition. The visitor must accept it. Never
select a station automatically. The field has no form name and never feeds
the national prefix lookup, URLs, storage or network requests. Removing
or changing the city clears the field and its suggestion. The existing
HTML directory stays available without JavaScript.

## Search-engine contract (SEO-01–SEO-08, SEO-12)

Owner decisions D-SEO-01..09 were accepted on 2026-11-14 in the
SEO growth plan. The generator applies them
as follows; tests in `portalgen` prove each rule on fixtures.

- **B-BR-SEO-01 One indexation decision.** One pure function decides whether a
  page is indexable from its family and data facts. The robots meta and the
  sitemap read that same decision: indexable pages are `index,follow` and in a
  sitemap; gated pages are `noindex,follow` and in no sitemap. A build with the
  global indexable switch off is `noindex,nofollow` everywhere, has no sitemap
  and a disallowing `robots.txt`. Enabled locales with reviewed catalogs can
  emit permitted translations. Hreflang uses the same decision, with the
  Portuguese page as the default. See [ADR-028](../decisions/028-ai-reviewed-portal-translations.md).
- **B-BR-SEO-02 Station gate.** A station page is indexable only when the
  station has a valid official ANP price (BRL, canonical unit, collected inside
  its survey week) in one of the 8 most recent distinct survey weeks of the
  snapshot **and** a complete address: a street with letters, a municipality
  name and a known UF.
- **B-BR-SEO-03 Readable geo URLs.** States are `/precos/{uf}/` (lowercase UF);
  cities are `/precos/{uf}/{slug}/`. The slug is: Unicode NFD, drop combining
  marks, lowercase, remove apostrophes (`'` and `’`), replace every run of
  characters outside `[a-z0-9]` with `-`, trim `-`. The IBGE name is the slug
  source; slugs are unique per UF over the full IBGE table (tested). A code
  outside the IBGE table, or a slug that collides inside a build, gets the
  `-{ibge}` suffix. No page links to the retired `/precos/uf/` routes.
- **B-BR-SEO-04 Sitemap index.** Portal output `sitemap.xml` is a
  `<sitemapindex>` of `sitemaps/portal-{family}-{locale}-{n}.xml` files
  (families `hubs`, `precos`, `postos`, `forum`), each at most 45,000 URLs and
  50 MB. Each file contains the indexable pages of its family and locale. The
  web tier exposes the portal index at `/sitemap-portal.xml` and the landing
  sitemap at `/sitemap.xml`. Per-URL `lastmod` is the date
  the page data last changed: the current revision publication date for price
  pages and hubs derived from it, the latest valid observation date for a
  station, the official edition publication for `/fiscalizacao/`, and the build
  date only for pages without a data date. Each of these days is the one in
  Brasília. Translations share the data date
  of the Portuguese source page. No `priority` or `changefreq`.
  The same-origin web tier serves both the landing and portal sitemap URLs in
  its robots response, which mirrors the rendered landing robots file. Every
  crawler group that allows crawling also disallows the admin, company, and
  search shard paths.
- **B-BR-SEO-05 Head contract.** Every page with a configured site URL carries
  an absolute self `<link rel="canonical">` (trailing slash), Open Graph and
  Twitter tags (`og:site_name` `abastevo`, `og:locale` from the locale
  registry, landing image `/assets/brand/og-image-v1.png`, or for Portuguese
  state and fuel hubs `/assets/social/precos-{slug}.png`). Titles use the
  survey end date in the locale's format when it fits. Weekly price pages
  use dated survey language. Descriptions are 120–160 characters, carry only
  figures shown on the page and are unique per indexable page. ALL-CAPS
  registry names are shown in Portuguese title case in the title/H1 while the
  registry and legal names stay visible. A price or station page title has at
  most 65 characters: each page lists candidates from the most to the least
  specific and uses the first that fits, so a long place name drops the survey
  date before it drops the place. Pages show units in words (`litro`, `m³`,
  `botijão de 13 kg`), never the unit code; downloads and search shards keep
  the codes. A fuel hub names the fuel's everyday synonym once, in its
  description and lead (`álcool`, `gás de cozinha`, `gás natural veicular`).
  Indexable members of a translation group carry the same reciprocal
  hreflang set plus `x-default` to the Portuguese page. The canonical points
  to the page itself.
- **B-BR-SEO-06 Structured data.** Inline JSON-LD describes only visible facts:
  `BreadcrumbList` mirroring the visible breadcrumb (Início › Preços › UF ›
  Cidade › Posto), `CollectionPage` + `ItemList` on hubs, fuel, state and city
  pages, with the date, period and source of B-BR-SEO-82, `GasStation` with
  `PostalAddress` (no ratings or offers) on stations
  and `Dataset` with `DataDownload` files, the license text shown on `/dados/`
  and temporal/spatial coverage on `/dados/`. Each JSON-LD page declaration
  uses that page's locale as `inLanguage`.
- **B-BR-SEO-07 Linking.** City pages link nearby cities (k=8, centroid of the
  city's own station coordinates; omitted when no coordinates exist), other
  cities of the UF, the city's stations, fuel hubs and the related landing
  guides/tools. Station pages link their city with a descriptive anchor, up to
  10 other stations of the city and the fuel hubs of their observations. No
  brand field exists in the export, so “mesma bandeira” is not rendered. Every
  indexable page receives at least 3 inbound body links from distinct pages;
  for stations the bound is `min(3, n)` where `n` is the number of indexable
  stations in its city. The link-graph verifier enforces these invariants plus
  self-canonical sitemap URLs and no link to a missing route (landing routes
  are an explicit allowlist).
- **B-BR-SEO-08 Web forum, editorial posts only (SEO-12, D-SEO-06).**
  - *Input.* The export snapshot carries only `PUBLISHED`, `VISIBLE`
    `EDITORIAL` posts whose source is an Abastevo editorial source (kind
    `ABASTEVO`) with approved rights and publication enabled, read through the
    forum module's own export port inside the export's read-only transaction,
    and only while the forum read switch (`ANPFUEL_FORUM_ENABLED`) is on. News,
    bulletins, user topics and comments never enter it (UGC waits for SEO-13).
    Public fields only: id, category (code, name, description), title,
    introduction, body, first publication and update instants, coarse region
    (UF, IBGE), fuel, station id, optional `landing_route` (`/guias/{slug}/`
    or `/ferramentas/{slug}/` pointing to the owning landing guide or
    calculator, SEO-20) and the source display name. A post whose
    public text holds a CPF-shaped token stays out of the snapshot and is
    counted, because the portal privacy check would otherwise refuse the whole
    release. The posts are a snapshot file, so any published-post change also
    changes the export content hash.
  - *Routes.* `/forum/`, `/forum/{categoria}/` (slug of the category name;
    no page for an empty category) and `/forum/{categoria}/{titulo}-{id8}/`:
    the title slug (B-BR-SEO-03 rules, at most 80 characters cut at a `-`)
    plus the first 8 hex characters of the post id; a route still colliding in
    a build uses the full id. A title edit moves the route; nothing is indexed
    yet, so no redirect is kept.
  - *Body.* Rendered with the Android rules: blocks split on blank lines; a
    block whose non-blank lines all start with `- ` is a bullet list; a
    single-line block of at most 80 UTF-16 units not ending in `.:;,!?…` is a
    subheading; anything else is a paragraph keeping its line breaks. Text is
    always escaped: no HTML, Markdown or clickable links from the body.
  - *Post page.* One reading layout for every portal language: back link and
    share button, category, H1, the editorial introduction when the post has
    one, author (“Equipe abastevo” with the mark, linking `/sobre/` when the
    landing shares the build; any other source by its own name), written
    publication date and, when the day differs, update date (America/Sao_Paulo);
    then the body beside “Outras publicações”. The breadcrumb is the shared
    one and stays visible (B-BR-SEO-77).
    - *Call to action and related links.* The post's `landing_route` tool or
      guide (when allowlisted in `LandingRoutes` and the build shares the
      landing origin), else its city prices, else its state prices, is the one
      call to action after the body. The state, city, fuel hub and station
      pages that exist in the same build are listed as related links. No link
      appears twice.
    - *Other posts.* Same-category ring, same region, then a ring over all
      posts, so every post receives links from other posts. Four sit beside the
      body and the rest follow it, with the category list after them.
    - *Cover photo.* Optional, landing shared with the build. Registered in
      `portalgen/forum_covers.go` by the post's 8-character id: files under
      `landing/static/assets/art/` named with their content hash, listed
      narrowest first, the widest one's size (close to 2:1) and alt text in
      pt-BR, en and es. Record the artwork in `provenance.json`. A post without
      an entry has no photo column and no placeholder.
    - *Share.* Hidden without JavaScript. Uses the Web Share API with title,
      introduction and canonical URL, else copies the URL and confirms only
      after the clipboard accepts it.
    Head: `og:type` `article` with published/modified times;
    JSON-LD `DiscussionForumPosting` (headline, an excerpt of the visible body
    as text, datePublished, dateModified, author Organization “Equipe
    abastevo” with `{site}/sobre/`, url, isPartOf the `/forum/` hub) plus the
    breadcrumb Início › Fórum › Categoria › Post. Hubs carry `CollectionPage`
    + `ItemList`.
  - *Indexing and links.* Every forum page is indexable while it exists and is
    listed in the `forum` sitemap family; lastmod is the newest update day of
    the page's posts. State and city price pages show “No fórum” with up to 3
    posts of the same region (city: same municipality first, then statewide
    posts of its UF); `/precos/` lists the 3 latest posts and their
    categories; the portal hubs, header and footer link `/forum/`. Official-
    only builds have no forum.
  - *Feed.* An indexable build with a forum writes `/forum/feed.xml`, an Atom
    1.0 feed of the 20 newest posts: title, the page's meta description as
    summary, publication and update instants, author and category. The feed
    date is the newest entry's update instant, never the build time. Only the
    forum hub, category and post pages advertise it in their head. A build
    without a forum, or with the global switch off, has no feed.
  - *Withdrawal and latency.* A hidden, removed or rejected post, or one whose
    source loses rights, leaves the next export, so the next release has no
    page (404) and no sitemap entry. The export reconcile job (every 6 h)
    compares a fingerprint of the exported fields with the export state and
    enqueues a build; the build enqueues a portal refresh. Worst-case latency
    is about 6 h plus build and generation time.
- **B-BR-SEO-09 Dated answers.** A title or meta description of a price page
  never contains the word “hoje”. The fuel hub, the fuel by area pages and the
  city page carry a visible “Perguntas frequentes” block, and the first three
  also carry a one-paragraph reading of the survey. Every sentence is a fixed
  template over figures the page already shows, built without a language
  model, and a sentence whose condition fails is left out. A “today” question
  is answered only with the survey period, the statement that the site has no
  live price, and the warning that the price may differ today. No page names a
  cheapest station or uses “mais barato”, “preço atual” or “tempo real”: the
  lowest-price question speaks of the lowest price found in a dated sample.
  The block is visible content only; no `FAQPage` or `HowTo` markup is
  emitted.
- **B-BR-SEO-10 Sample mean and comparison.** The mean of a summary is the sum
  of the latest price of each station divided by the station count, in
  milli-BRL, rounded half up (`(2 × sum + n) ÷ (2 × n)` in integers). It is
  shown only for a sample of at least 5 stations, the same minimum as the
  municipal ranking. Its label is “média da amostra”, and the page says it is
  an Abastevo calculation, never an ANP statistic. Fuel hub, state and city
  pages compare each fuel with the previous survey: a movement of the minimum,
  maximum and mean appears only when `analytics.CompareSummaries` reports the
  two station samples as the same; otherwise the row says the sample changed
  and shows the previous figures without a variation. A fuel with no summary
  in the previous survey has no row, and a page with no row has no block. The
  price history series is the one exception to the same-stations condition
  (B-BR-HIST-16). The group of returning stations (B-BR-SEO-71) is a separate
  reading and changes nothing of this row.
- **B-BR-SEO-71 / BUC-SEO-71 Weekly reading for returning stations.**
  On a Portuguese regular gasoline city page where the sample changed,
  a driver can see what happened at the stations surveyed in both weeks.
  Keep the B-BR-SEO-10 comparison of the complete samples unchanged.
  Count increases, decreases and unchanged prices only for the intersection
  of station IDs in two consecutive seven-day surveys, among the stations that
  the site lists (B-BR-SEO-70). Use the same latest
  valid BRL observation per station in litres as the station list, before
  its display cap. Require five matches. Never bridge gaps or revisions of
  a single survey. Identify both periods, the ANP source and the calculation
  by Abastevo. The result describes the common group only.
  A rise or fall requires at least 0.5% change in the unrounded group mean.
  A smaller absolute change is classified as within 0.5%. Repeat the
  classification after removing each station in turn. Show the two group
  means and classification only on unanimous agreement. For a rise or
  fall show the difference between the displayed means. When removing
  a station changes the classification, keep
  just the counts and explain the sensitivity. No citywide inference,
  forecast, price guarantee or change to rankings or structured data.
  For a worked example, filter the ANP station surveys for
  [6–12 December](https://www.gov.br/anp/pt-br/assuntos/precos-e-defesa-da-concorrencia/precos/arquivos-lpc/2026/revendas_lpc_2026_12_06-2026_12_12.xlsx)
  and [13–19 December 2026](https://www.gov.br/anp/pt-br/assuntos/precos-e-defesa-da-concorrencia/precos/arquivos-lpc/2026/revendas_lpc_2026_12_13-2026_12_19.xlsx)
  to regular gasoline in Brasília, DF. The two lists of 50 stations have
  47 in common. The matched price sums of BRL 293.020 and BRL 305.940
  divided by 47 give BRL 6.234/L and BRL 6.509/L rounded. There are 34
  increases, 9 decreases and 4 unchanged prices. The rise survives all
  47 exclusions. The regression test keeps only anonymous price pairs.
- **B-BR-SEO-74 / BUC-SEO-74 Regular gasoline at one station.** A
  visitor to a listed station in any portal language can see how often
  its regular gasoline price was at least 1% below the weekly median of
  the stations surveyed in its municipality. Show the count out of five,
  including zero, and a disclosure with dates, station prices, sample
  sizes, medians and the outcome for each week. Attribute the calculation
  to Abastevo and the surveys to ANP. Samples may change. Do not forecast
  a price, recommend a station or influence rankings or structured data.
  - Use the latest five consecutive seven-day surveys through the newest
    survey, taking the same revision per week as B-BR-SEO-11. Require a
    valid observation at this station and at least five distinct listed
    stations in the municipality in each week. Hide the whole comparison
    on any gap. Each median includes all eligible stations of that week,
    even those without a full history, before any display cap.
  - Use one latest valid BRL/L price per station and week, breaking a
    collection-date tie by the greater price ID. Require positive values.
    Take the middle price for an odd sample and the average of the two
    central prices otherwise. Compare with 99% of the unrounded median,
    including equality. Retain half a milli-BRL when displaying a median
    between two adjacent milli-BRL values.

- **B-BR-SEO-75 / BUC-SEO-75 Follow a gasoline comparison.** The
  municipality directory in each language and the regular gasoline
  municipality table show the same five-week count as the station. A
  reader can follow the link to its evidence. Preserve station order,
  displayed prices, ties, caps, canonical URLs and other fuels. Include
  zero and omit the comparison when a history is incomplete. Every
  station page has an `anp-history` target for Android and web links.
  It leads to the count when available and the dated history otherwise.
  - Search and the price explorer show the same link when regular
    gasoline is selected and the selected price matches the latest
    weekly observation. Its existing price shard can carry an optional
    integer `lowWeeks` from 0 through 5. Never treat absence as zero,
    transfer this count to another fuel or require an extra request.
    Use a new immutable search release and a separate `v2-` download
    path even when regenerating the same input snapshot.
  - Compute the comparison once per snapshot before generating any of
    these views. With eligible histories, the download manifest uses
    `abastevo-downloads-v2` and adds `gasolina-frequencia.csv` to the
    three unchanged files. With none, keep the original v1 census.
    Export one summary row per eligible station ordered by public station
    ID. Include municipality, date range, weeks observed, qualifying count
    and the closing survey's revision, URL and checksum. Keep historical
    prices on the individual station page. The portal verifier must reject
    inconsistent versions, file lists, hashes, headers or row counts.

- **B-BR-SEO-11 Fuel by area pages.** `/precos/{fuel}/{uf}/` exists when the
  state has a summary for that fuel, in the fuel's canonical unit, in the
  current survey. `/precos/{fuel}/{uf}/{cidade}/` exists when the municipality
  summary for that fuel has at least 5 stations, the municipal minimum below
  which the portal shows no ranking and no mean; its city slug is the one of
  the city page. A page that fails its rule is not emitted, and an emitted
  page is indexable under the global switch. Fuel slugs have at least three
  characters and state codes have two, so the first segment under `/precos/`
  tells the two families apart. The page shows one fuel only: its summary row
  and mean (B-BR-SEO-10), the comparison block, one history row per survey
  week of the snapshot (newest first, from the first observation; a week
  without an observation is a gap, never a zero), the cities of the state
  with that fuel and the state ranking. The fuel hub's state table, the state
  page's summary and each city page link it, so every page has at least the
  three inbound links B-BR-SEO-07 asks for. The city variant lists every
  station of the sample by price, then name, with its bairro and collection
  date, cut at 200 rows plus ties at the cutoff, and places the city next to
  its state and Brazil. The fuel hub's city table, the fuel by state page and
  the city page's summary link it. One query has one page: the fuel by city
  page owns “preço {do combustível} em {cidade}”, so the city page's title
  names all fuels and the stations (“Preços dos combustíveis e postos em
  {Cidade} ({UF})”) and never one fuel.
- **B-BR-SEO-72 / BUC-SEO-72 Fuel budget in a city.** On the Portuguese
  fuel-by-city page, a driver can compare two budgets for the same volume
  and check how many sampled prices fit a personal amount. Require at
  least ten distinct stations in the current survey for regular or
  additive gasoline, hydrous ethanol, S10 or S500 diesel sold in BRL/L.
  Use the final valid observation per station before the 200-row display
  limit. A mismatch with the summary suppresses this feature.
  The first reference is the displayed sample mean (B-BR-SEO-10). The
  second is the observed price at rank `n - floor(n / 10)` in ascending
  order, counting from one. Count every price at or below the limit,
  including all ties. The result describes the dated ANP sample. It makes
  no claim about availability, future prices or unsurveyed stations.
  Show a 40 L example in static HTML. The optional browser controls take
  whole litres from 1 through 1,000 and a positive budget in reais to the
  cent. Round each reference cost up to a cent and count prices whose
  exact cost fits the displayed amount. For a personal budget, round the
  affordable price per litre down to a thousandth of a real. Use only
  integer units. Edited inputs stay in the page, outside forms, URLs,
  storage and requests. Invalid inputs must never leave a stale answer.
  A jump link takes the driver to the existing price-sorted station list.
  Repeat the affordable price at the list without changing its order,
  ties, display limit or source data. The fragment contains no inputs.
- **B-BR-SEO-12 Ethanol to gasoline ratio.** The ratio is the sample mean of
  hydrous ethanol divided by the sample mean of regular gasoline, both per
  litre, for the same area and survey. It exists only when each fuel has at
  least 5 stations in that area. It is computed as one exact fraction,
  `(sumE × nG) ÷ (sumG × nE)`, and shown as a percentage with one decimal,
  rounded half up, beside the general 70% reference (“abaixo de 70%”, “em
  70%” or “acima de 70%”). `/precos/etanol-ou-gasolina/` lists Brazil, the
  states and the cities that have a ratio, and exists only when the national
  ratio does; the slug is reserved and is neither a fuel slug nor a state
  code. State and city pages with a ratio show it in one line that links the
  page, and `/precos/` and the two fuel hubs link it. The page states a
  relation between two means: it says the general rule and that each car's
  break-even differs, links the calculator and the guide of the landing, and
  never says “compensa”, “hoje” or “esta semana”.
  On the shared site a state or city ratio also opens the local-language
  calculator with editable sample means. Its fragment carries, in order,
  ethanol and regular gasoline in thousandths of a real per litre and the
  survey end date, for example `#medias=4250,6250,2026-10-17`. It carries
  no place, station, account or user input. Both means must fit the tool's
  price limits. The browser treats the fragment as unverified link data,
  never as a live price or an official statistic. A manual query takes
  precedence and edits stay in the form. The ratio page uses exact sums,
  while the calculator uses the displayed three-decimal prices.
  A station page on the shared site can instead pass its two displayed
  litre prices, only when both latest observations in the current survey
  were collected on the same day. For example, `#posto=4000,6000,2026-10-13`
  uses ethanol, regular gasoline and their collection date. This is an
  individual pair, independent of the area minimum. The calculator labels
  the editable link values separately from averages and removes that
  attribution on a price edit. No identifier or coordinates travel with them.
- **B-BR-SEO-13 Gasoline bulletin for the press.** `/precos/boletim-gasolina/`
  ranks the cities of the current survey by the sample mean of regular
  gasoline per litre (B-BR-SEO-10). A city ranks only when that mean exists
  (at least 5 stations), which is also when its regular gasoline city page
  exists (B-BR-SEO-11). Ties order by name, then IBGE code. The Brazil block shows the national mean and station count, the
  5 cities with the lowest mean and the 5 with the highest; the second list
  never repeats a city of the first. The state table has one row per state
  with a regular gasoline summary: the state mean (or “—” below 5 stations),
  the station count, the number of ranked cities and, when at least 2 cities
  rank, the city with the lowest and the city with the highest mean. Cities
  link their regular gasoline city page and states their regular gasoline
  state page. The page exists only when Brazil has a mean and at
  least 2 cities rank; the slug is reserved and is neither a fuel slug nor a
  state code. It says “menor média” and “maior média”, never “mais barata”,
  “mais cara”, “hoje” or “esta semana”, states that the means are an
  Abastevo calculation and not an ANP statistic, and ends with a “Como
  citar” line naming the ANP survey and its period. It is Portuguese only
  and indexable under the global switch. `/precos/`, the regular gasoline
  hub, the regular gasoline state pages and the ratio page link it. Sending it to newsrooms is a manual owner
  routine ([press bulletin](../operations/press-bulletin.md)).
- **B-BR-SEO-68 Guide links per fuel family.** `/precos/`, state, city, fuel
  hub, fuel by state, fuel by city and history pages link the landing guides of
  the fuels they show:
  regular or additive gasoline (the regular or additive guide), any gasoline
  (how the price is formed), gasoline, ethanol or diesel (ICMS), regular
  gasoline or ethanol (ethanol or gasoline), diesel (S10 or S500) and CNG
  (whether CNG pays off). Each of these pages also links the guide on why
  prices differ between cities. LPG has no guide of its own. A translated page
  links the guide of its own language, labelled with that guide's title. A
  build without the landing links none. Station pages keep their one guide.
- **B-BR-SEO-69 Dated bulletin archive.** While the bulletin of B-BR-SEO-13
  exists, each survey week of the export window that meets its rule (a Brazil
  mean and at least 2 ranked cities) also has
  `/precos/boletim-gasolina/{date}/`, where `{date}` is the last day of the
  survey as `YYYY-MM-DD`. It applies the rules of B-BR-SEO-13 to that week only
  and names its period. A state or city links its page only when this build has
  it. It holds no written editorial text and no comparison to share. It is
  always `noindex,follow` and in no sitemap, and the verifier refuses an
  indexable one. Its citation line gives the permanent address of the bulletin
  with the survey period, and says that the dated address expires. The bulletin
  and each dated page link the other dates. A week
  that leaves the export window loses its page. Portuguese only.

- **B-BR-SEO-70 Listed stations only.** A
  [delisted station](../product/stations/catalog.md) (B-BR-D13) is in no list
  of the site: city and state pages, rankings, summaries, bulletins, search
  files, CSV downloads and the sitemap. The figures of every survey of the
  export are computed without it, and the insight of the excluded observations
  counts its prices as “posto suspenso ou revogado pela ANP”. Its page keeps its
  address, prices, history and status, in every language, as `noindex,follow`;
  a forum post and an official record keep their link to it. The page of a city
  whose only stations are delisted keeps its address and says that it has no
  price; the state page does not list that city. The next export after a change
  of status applies the rule, in both directions.
- **B-BR-SEO-81 / BUC-SEO-81 Dated answer at the top.** On `/precos/`, on a
  state and on a city, in the three languages, the first paragraph after the
  title makes sense when read alone. Marked `data-answer`, it gives the survey
  period, the place, the sample mean, the unit, the fuel, the range, the station
  count and the source, and says that this is not a live price. A state is named
  as a state, “no estado do Rio de Janeiro”, because São Paulo and Rio de Janeiro
  share their name with their capital. The paragraph reads the
  rows of the summary table of the page, written the same way, and keeps “R$”
  and its number on one line. The fuels are
  regular gasoline and hydrous ethanol, in this order. With only one of them it
  reads that one, and with neither the first of additive gasoline, diesel S10,
  diesel S500, CNG and LPG. Three samples get less text:
  - A fuel with fewer than 5 stations gives its range and its count, and the
    text says that there is no mean (B-BR-SEO-10).
  - A city with fewer than 5 stations gives only the survey period and its
    station count, because its page has no summary table.
  - A place without a price in the survey keeps the no-data notice and has no
    such paragraph.

  The caption of the summary table also names the survey period.
- **B-BR-SEO-82 / BUC-SEO-82 One date, one period and one source.** `/precos/`,
  the pages of a state, a city and a fuel, the history, ratio and gasoline
  bulletin pages, and their translations, state the same facts twice: in the
  source line and in the page node of B-BR-SEO-06.
  - `temporalCoverage` is the period of the page. A dated bulletin has its own
    week. A history page goes from its first shown week to its last one.
  - `dateModified` is the visible “Dados atualizados no Abastevo em”: the day
    Abastevo published its import of the survey, or without it the last survey
    day. It is not the day ANP published the survey, and a week imported again
    has the day of the new import. The day is the one in Brasília, because the
    import runs at 00:00 UTC, still the day before in Brazil. It is the sitemap
    day of B-BR-SEO-04 and never the build day, so a new build of the same survey
    keeps it. Without a known day neither of them appears.
  - `isBasedOn` is the ANP survey, with the address linked in the source line,
    and `publisher` is Abastevo.

  A city or a state without a price, the search, the forum, the official records
  and the methodology carry none of these fields. `/dados/` shows the day too,
  and `Dataset` stays only there. The publication time of a build says UTC.
- **B-BR-SEO-83 / BUC-SEO-83 The source line is the citation.** A reader who
  wants to cite a page copies its source line. It gives the source, the period of
  B-BR-SEO-82, “Média calculada pelo Abastevo.” only when the page, or a file it
  offers, has a mean, and the address of the page itself:
  “Fonte: ANP, Levantamento de Preços de Combustíveis, pesquisa de [início] a
  [fim]. Média calculada pelo Abastevo. Disponível em: [endereço].”
  - A history page says “pesquisas semanais de”. A page of fines says “Fonte:
    ANP, multas aplicadas, edição [edição]. Organização: Abastevo.” and its
    address. English and Spanish pages say the same in their language.
  - The bulletin keeps the citation of B-BR-SEO-13, with its permanent address.
    A page without a price has no citation.
  - A Portuguese page with this line links the guide `/pesquisa-com-ia/` as
    “Como usar e citar estes dados” when the build has the landing. The verifier
    knows that route, so the guide is published before or with these pages.
  - A legal name shown under a trade name has a visually hidden “ · ” before it.
    Text taken from the page then keeps the two names apart.
- **B-BR-SEO-84 / BUC-SEO-84 One summary file with a stable address.** A
  reader or an agent that saved `/dados/ultima-pesquisa/resumos.csv` always gets
  the latest survey. The file is UTF-8 with a decimal point and has one row for
  each place and fuel of the survey: period, level, UF, IBGE code, place name,
  fuel, unit, station count, minimum, maximum and mean in BRL with three
  decimals, page address, source address and source checksum.
  - The mean is the one of the page, and it is empty below 5 stations
    (B-BR-SEO-10).
  - `page_url` is the most specific page of the same build with that summary,
    empty when no page has it.
  - The name says “última pesquisa”, because the file has no current price. The
    files with the release in the address keep their names and content.
- **B-BR-SEO-85 / BUC-SEO-85 Data catalog.** `/dados/catalogo.json`
  (`abastevo.data-catalog-v1`) says what each data file is: survey, date of the
  data, publisher, citation model, the reuse note of `/dados/`, the meaning and
  unit of each column, and the address, size, rows and SHA-256 of each file.
  - Only a column of type `decimal` has a decimal point. `amount_brl` is text
    for people, with “R$” and a decimal comma, and its description sends
    calculations to `amount_milli_brl`.
  - The stable summary has no hash in it, because a cache may serve the two
    files of different surveys for some minutes.
  - The toll data belongs to the landing. The catalog gives only its page and its
    licence, the ODbL 1.0. The catalog names no API.
  - `/dados/` lists both addresses first, in the three languages, and its
    `Dataset` includes them.
  - The release manifest declares both files in `stable_downloads`. The verifier
    then checks header, rows, minimum sample, page addresses and hashes. A
    release without the field has neither file and still verifies, so it can be
    restored.

## Price history series

Rules of the two-year series behind the history charts and history pages. They
continue the weekly price history rules of
[ANP ingestion](../backend/anp-ingestion.md#weekly-price-history).

- **B-BR-HIST-12.** The series counts every seller of the ANP sheet placed in a
  city (B-BR-HIST-04), from the city averages of the current published revision
  of each week. A replaced, unpublished or superseded revision counts for
  nothing. It does not count directory stations.
- **B-BR-HIST-13.** It covers up to 104 calendar weeks ending at the newest week
  of the export. One week is one start date; if two current windows start on the
  same day, the one that ends last counts. A week without figures is a gap:
  never zero, never interpolated, and a chart line does not cross it.
- **B-BR-HIST-14.** A state and Brazil are the sums of their cities: sellers,
  summed prices, lowest of the lows and highest of the highs. The mean is the
  summed price divided by the sellers, rounded half up, never a mean of city
  means. A seller whose city is not known is in no city, so also in no state and
  not in Brazil. Units are never mixed.
- **B-BR-HIST-15.** A mean, low or high is shown only with at least five
  sellers, for a city, a state and Brazil alike. With fewer the week is a gap
  for that place.
- **B-BR-HIST-16.** The series says what it counts: the sellers surveyed by ANP
  with a known city, as an Abastevo calculation. It has its own labelled block.
  It is never mixed in one table or chart with the 12-week figures, which count
  directory stations. ANP does not survey the same stations every week: unlike
  the comparison with the previous survey (B-BR-SEO-10), the series shows the
  difference between means when the sample changes. The chart block, the table
  of changes and the methodology page say that this difference is not the price
  change of the same stations.
- **B-BR-HIST-17.** The private export carries the series in its own optional
  file, `price-history.jsonl`, bound by the manifest: one line per place, fuel
  and unit, only the weeks that B-BR-HIST-15 shows, read one row at a time.
  The export is rebuilt when a week of the series appears, is replaced or
  leaves. It is on by default; the worker setting
  `ANPFUEL_ENTERPRISE_EXPORT_PRICE_HISTORY=false` turns it off. Off, or with no
  city figures, the export is the same as without the series.
- **B-BR-HIST-18.** A page of one fuel in Brazil, a state or a city shows the
  series of the newest 52 calendar weeks of the export, in every locale the page
  has: a chart made on the server, without script or inline style, and the same
  figures in text. The chart and text give the weekly mean of B-BR-HIST-14 for
  the fuel in its page unit; the line breaks at every gap. The block says what
  it counts (B-BR-HIST-16) and that it is not to be compared with the station
  tables of the page. A place with fewer than two shown weeks in the window has
  no block. Without the series section the pages are unchanged.
- **B-BR-HIST-19.** `/precos/{fuel}/historico/` (Brazil) and
  `/precos/{fuel}/historico/{uf}/` (a state), in Portuguese only, show the
  series of up to 104 calendar weeks, in the fuel's page unit. A page exists
  where the fuel page of the place exists and the place has at least two shown
  weeks. It has the change of the weekly mean from 4, 12 and 52 weeks before the
  newest shown week of the place (a week without figures is stated as such,
  never replaced by a neighbour) and one table of months per year, newest
  first. A week belongs to the month in which its survey starts. A month is the
  sellers and summed prices of its shown weeks (mean as in B-BR-HIST-14, never
  a mean of weekly means), with the lowest and highest price; a month without a
  shown week is a gap. The page is `noindex,follow` and out of the sitemap with
  fewer than 26 shown weeks; the verifier refuses an indexable one. The fuel,
  fuel by state and fuel by city pages link to them. Without the series section
  there are no such pages. No history or dated bulletin address matches an App
  Link pattern of the Android manifest, so installed apps leave them to the
  browser.

## Page fields (public allowlist)

- **Station list:** canonical UUID, display name, CNPJ only while the active
  binding exists, municipality/UF when known, written as "Sorriso (MT)" in the
  three languages and never as the IBGE code, source-reported operation status,
  survey period, fuel, unit, exact milli-BRL amount formatted as BRL, collection
  date, source revision and an explicit sample/coverage note.
- **Station detail:** all list fields plus allowlisted address components,
  `location_quality`, dated observations by fuel/unit/condition, history points,
  missing-period notes, source URL/checksum, revision ID, source publication
  time and Abastevo publication time. Reviewed coordinates are not rendered in
  V1; no map/tile/geocoding is implied.
- **Summaries:** period, geography (national/state/municipality), fuel/unit,
  station sample count, source observation count, min/max/spread in exact
  milli-BRL, derived label, coverage/exclusion note and methodology link.
- **Official records (later):** source-reported type/status/date/as-of/evidence
  reference, current-company vs historical scope and unknown-finality note.
- **Never public:** CPF, private account/owner data, contributor GPS, user
  photos, internal notes, raw source paths, unverified coordinates, private
  documents or a station risk score.

## Editorial rules

- Say “Preços encontrados na pesquisa da ANP de [start] a [end]”. Do not say
  “preço atual”, “mais barato do Brasil” or “o posto mais barato agora”.
- A ranking is “menores preços encontrados nesta amostra e período”, with sample
  count, ties and exclusions. A historical minimum is not a current offer.
- Official facts and Abastevo-derived calculations are separate: “Fonte: ANP”
  plus “Cálculo Abastevo” for derived summaries/rankings. Never present a derived
  mean as an official ANP statistic.
- Missing data is “Sem observação nesta pesquisa”, never zero. An absent week is
  a gap, not a price of R$ 0,00.
- Status is “informado pela fonte” (active/suspended/revoked); it is not a
  quality, trust or safety score. A fine or action is not proof of adulteration
  or definitive guilt.
- Every price page shows the survey period, collection date, source and last
  Abastevo publication. A stopped scheduler cannot leave an undated “live”
  impression.
- Attribution: “Fonte: ANP, Levantamento de Preços de Combustíveis” with a link
  to the official page; “Não afiliado à ANP”; MIT code notice in the footer.
- No guaranteed savings, laboratory claims, risk ranking or generated article.

## Templates and states

1. **List template:** search form (`GET /consultar/`), UF/city selectors, static
   result cards and links. JavaScript is optional; without it the static cards
   and region links remain usable.
2. **Detail template:** identity header, status, latest observations table,
   dated history table, coverage/missing notes, source/methodology links.
3. **Summary template:** sample denominator, min/max/spread, derived label,
   coverage note and a link to the station list.
4. **Empty state:** “Sem preço ANP nesta pesquisa” plus why (not surveyed,
   missing identity, no observation) and a link to the methodology.
5. **Stale state:** explicit source date/period, last successful check and
   “não é preço ao vivo”; affected data remains visible with its age.
6. **Official-record gate:** `/fiscalizacao/` explains that the slice is not yet
   available; it shows no fabricated records and does not block prices.
7. **Error/404:** clear message, link to `/consultar/` and `/metodologia/`; no
   API call.

## Navigation and accessibility

- Portal header: `Preços`, the landing destinations (B-BR-SEO-66) and the
  station search action. The portal row below lists `Consultar`, `Preços`,
  `Fiscalização` (gated), `Curiosidades`, `Fórum` (only when the build has
  editorial posts) and `Metodologia`. Translated pages list the same sections
  and the data download page.
- Semantic landmarks, one `<h1>`, skip link, table captions/headers, visible
  focus, keyboard operation, 200% zoom/large font, AA contrast, print styles.
- Mobile-first responsive layout at the existing 48rem/64rem breakpoints.
- Essential content, navigation and source dates work with JavaScript disabled.
- No visitor request calls the Abastevo API, ANP API or database. Only static
  same-origin HTML/CSS/JS/JSON/download requests are allowed. CNPJ/search input
  is not sent to analytics or detailed access logs.

From 64rem up, the eight primary links stay on one row. Below that
breakpoint, the keyboard-operated menu places each language note under its
label so it fits the two-column layout at 320px.

To measure the generated portal locally, use the Playwright environment
from `business-web/tests/requirements.txt` with Chromium installed. From
`backend/`, run
`go test -count=1 -tags=browser ./internal/modules/enterpriseexport/portalgen -run '^TestPortalHeaderInChromium$'`.
Set `PANEL_PYTHON` to select the interpreter or `CHROME_BIN` to use a local
Chromium binary. The test generates the synthetic SEO fixture and serves
its local files through Playwright, with page JavaScript disabled and no external requests.

## Performance budgets (provisional; ESP-10 final)

- HTML per consultation page: ≤ 100 KiB compressed.
- Portal-specific JS: ≤ 100 KiB compressed.
- One initial regional search shard: ≤ 512 KiB compressed (raised 2026-10-26
  from the synthetic 250 KiB after the first real national build: SP shard
  8,381 stations = 461,000 gzip bytes, dominated by UUID/CNPJ entropy).
- Portal pages: ≤ 100,000 per release (real national build: 52,578).
- History/detail payloads load only on demand; no national full database to
  every visitor.

## Source and publication gates

- Prices/registry: attributed reuse is admitted by the owner decision EDR-394
  (ESP-01), with the ANP attribution, source link and survey period on every
  page. Redistribution by third parties is not decided, and `/dados/` says so.
- Monetary precision: a workbook price with more than three decimal places
  enters only as float noise, and any other is quarantined
  ([B-BR-002a](../backend/domain-model.md)).
- `/fiscalizacao/` stays gated until FQ-06/07 live runtime, safe station links
  and the selected official-record acceptance exist.
- PMQC is an optional later slice (ESP-11).
- The prototype uses labelled synthetic data; no real source row is published.

## Rollback

The prototype is isolated under `landing/prototype/` and is not part of
`landing/scripts/build.mjs` or `dist/`. Removing it leaves the existing landing,
guides, legal pages and store state untouched.

### City history on fuel pages (B-BR-HIST-20)

The existing Portuguese fuel × city URL also shows the monthly table of
B-BR-HIST-19 when the export has at least 26 eligible weeks for that pair.
Use the same weighted monthly calculation and explicit gaps, up to the
104-week export limit. No new city URL, indexing exception or extra history
source is introduced. The current survey gate and the shorter chart remain
independent of this table.
