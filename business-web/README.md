# Business web (Abastevo Empresas)

Static company web app served at `/empresas/` from the signed landing bundle.
An existing Abastevo account signs in, picks one of its organizations and works
in it. The first mission starts with setup and a driver invitation. A manager
can check role assignments, register a vehicle and its tank, install the
odometer, activate the vehicle and assign a driver. Planning from the vehicle
preselects it on the mission board. The review panels show trip, fueling and expense
decisions separately from synchronization and checklist incidents. Every read and command goes to the
backend's company plane (`/v1/org-access/*`, `/v1/orgs/{org_id}/*`), which
decides all authority. It is not the admin panel (`admin-web/`) or a station
portal.

### Manager workspace

Selecting a company is explicit. A directory shortcut must go through the
same account, membership and context checks as the company picker. A saved
setup offers a direct return to operations only after the server confirms
both an active organization and the organization capability. Saving a
registration does not admit a company to the pilot. A pending setup links
to its checklist and keeps the operations panels closed. A saved application
displays its organization UUID as a support reference only while awaiting
approval. An administrator must never ask for an account key or invitation. A new request
requires affirmative consent to the exact version and digest of the free
pilot terms. A pending applicant uses synthetic data. An approved pilot
uses internal team and fleet identifiers and excludes personal documents,
photos, sensitive data, GPS and tracking. Legacy demonstration workspaces
retain their synthetic terms. Validate every explicit data mode against
the two allowed values. Never infer approval from the mode alone.

The panel uses the shared frame of the
[portal design system](../docs/product/portal-design-system.md).
`scripts/portal.mjs` holds the groups of the menu and the company picker;
`src/sections.ts` puts each section in its group, shows one at a time and keeps
it in the address after `#`. A new section appears in the menu by itself, in
"Outras seções" until it has a group. The search covers functions, not
records, and triggers no network request. A sign-out, switch or permission change removes the selection, search text,
private suggestions, pending view work and any displayed invitation code.

The on-demand summary reads one page per permitted source. Fleet and mission
reads may be scoped. Invitations require company-wide employee read and
invitation management. A missing source has no counter. Only a complete,
company-wide view supports a first-mission recommendation. The mission
summary includes the open count and up to three entries by start time with a stable
ID tie-breaker. A paginated result describes only the pages received.
Opening an item reloads the assignment board and checks the current record.
It never changes the assignment or supersedes a pending command. Failure
clears old values and allows retry. A successful empty read shows the
next permitted step, not a fabricated deadline, approval or fleet size.

Use the fleet search for an entire authorized fleet. Name or identifier,
lifecycle and kind travel together on the first request and on continuation.
An edited query requires a new first page. The row opens the current record,
with a direct jump to reservations and blocks under the same authority.
The mission board filters the pages already loaded by title, active vehicle,
status and overlap with a planned day in the browser zone. It keeps the
filters across page loads and offers start-time ordering. A vehicle selected
through fleet search beyond the ten-page picker is checked individually.
The approvals filter hides confirmed empty queues only.

After a build, `python3 -B tests/workfleet.py` exercises job lookup, a
paginated synthetic fleet, automatic replay updates, a local reference
map, fence configuration and loss of permission. Use `--screenshots DIR`
for local captures. The [web guide](../docs/enterprise/ux-web.md#5-data-and-freshness)
defines the visible refresh interval and map limits. A temporary failure
removes the positions and keeps the filters, fence and route being typed. A
refusal or a company change clears both. The signed
[vehicle adapter](../docs/enterprise/modules/imports-notifications-integrations.md#company-connection-registry)
is separate from the phone recording flow.

### Company guides and public PDF verification

The panel and sign-in page link to `/empresas/ajuda/`. The guide shares the
public site header, type, button sizes and keyboard focus indicators. It uses
the [mobile tutorial](../docs/assets/app-tutorial/CAPTURE_CONTRACT.md) pattern
for instructions, expected results, recovery and a highlighted control.
A direct link uses the lesson key after `#`. The guide loads a fingerprinted
catalog with no credentials. Searching and switching between the panel and
Android are local operations. Only the open lesson loads its images.

The full panel inventory is in `guide/lessons.json` and the Android inventory
and source paths in `guide/mobile.json`. The build publishes only the fields
needed for the lessons. It leaves out the three lessons and seven images of the closed Fiscal beta
unless `ABASTEVO_FISCAL=1`. The guest profile picture comes directly from the
mobile tutorial. Keep protected company windows out of all image captures.
The Android steps for those windows must remain text-only. Confirm the
guest entry point and marker position when its source capture changes.

Use the project's Playwright environment, the reviewed local national street
pack described below and an empty, private temporary directory. The renderer
test creates synthetic PDFs and proof vectors without a live account. Run
from the repository root with `PACK` pointing to the local `.abmap`.

```sh
work=$(mktemp -d)
npm --prefix business-web run build
(cd backend && ABASTEVO_SYNTHETIC_REPORT_DIR="$work" go test -p=1 -count=1 \
  -run '^TestReportProofMatchesEveryTextStreamAndEveryReferencePixel$' \
  ./internal/modules/intelligence/adapters)
python3 -B business-web/scripts/capture_guide.py --out "$work/shots" \
  --reports "$work" --atlas "$PACK"
```

Chromium uses test responses on loopback. The script starts the full Chromium
in Portuguese, because date and file fields follow the language of the browser.
Install it with `playwright install chromium`. A red border surrounds a measured
control just for the screenshot. Capture the interface at its native size.
Check each image for legibility, the intended target, synthetic records and
the absence of personal data, document contents, secrets or active invitations.
Date fields must show day, month and year.
Copy reviewed JPEGs and the corresponding entries in `index.json` to
`guide/captures/`. The index binds each image to a SHA-256 digest and the
control's center for keyboard and small-screen zoom. A partial run accepts
area names from the script's help. Use `fiscal-reports` for the accountant and
stored document panels. For example, `operations` includes work order history,
forecasts and tyre events, `monitoring` includes alert ownership and provider
quality, and `accounts` includes replenishment. Only `reports` needs the proof
vectors and only `maps` needs the local archive. Keep all unaffected index
entries.
Rebuild, run `npm --prefix business-web run check`, the Node suite and
`python3 -B business-web/tests/guide.py`. Panel inventory changes require a
matching lesson and an explicit review of the coverage test.

The independent `/empresas/verificar/` page accepts a public QR reference or
an original file. It never loads a company session, embeds a PDF, follows its
links or uploads it. See [the receipt and page format](../docs/enterprise/modules/intelligence.md#pdf-issuance-and-verification).
The download and audit acceptance test in `tests/browser.py` uses
`EMP_EXPORT_BROWSER=1` with disposable PostGIS and MinIO fixtures. It checks
the actual worker publication, public lookup and rejection of a modified file.
For a dated fuel ledger or trip log, first issue the index, then choose a
numbered volume from the completed index. Fuel statements use the reporting
day recorded for each purchase or tank withdrawal. The timestamp displayed
in the company's time zone may fall on a different day. The same requester
needs current access for each operation. If the set changes across the
original cutoff, generate a fresh index. A pending job never offers its
temporary object for download. Verify the index and each volume independently.

### Fiscal beta

Open **Financeiro → Fiscal** in a selected company. The [panel](../docs/enterprise/fiscal/panel.md)
requires organization-wide permission. The [public page](../landing/static/fiscal/index.html)
at `/fiscal/` describes the beta. Use synthetic operations only. Entries,
stock counts, cost summaries and draft requests have no fiscal value.
Select **Conferir NFS-e** on a saved service draft to run the
[transient review](../docs/enterprise/fiscal/nfse-review.md). Use
synthetic values only. The result never authorizes issuance.
[Checkout](../docs/enterprise/fiscal/stripe-operations.md) uses an isolated
development sandbox. Never configure a provider or a certificate for the
local browser scenarios.

**Recebimentos e pagamentos** requires both company-wide ledger and
payment permissions through the owner's or finance officer's own role.
Delegation alone cannot authorize a cash read or write. The [cash workflow](../docs/enterprise/fiscal/cash.md)
records externally observed transactions and manual statement checks.
Device times may display a date outside the company's reporting month.
Use only synthetic references. Never enter bank details or credentials.

Use **Agenda por vencimento**, **Em atraso** or **Sem vencimento** in
the same cash panel to review obligations across source months. Select
an account to review [installments](../docs/enterprise/fiscal/schedules.md)
or edit a monthly proposal before confirmation. The calendar uses the
company's local day. A plan records expected amounts without moving funds.

**Clientes da API Fiscal** lets the direct owner inspect shared usage,
choose permissions and review an integration's public fingerprint. Use
only the public part of an externally generated Ed25519 key pair. Rotate
by registering and testing a different key before revoking the old one.
Grant agenda and installment access separately from cash operations.
Schedule reads include account balances. Schedule writes allow plan
creation, replacement and removal. Each permission requires consent.
The [machine API contract](../docs/enterprise/fiscal/clients.md) defines
the signed requests and the allowance per paid test period.

### Street maps for company operations

The default build names one immutable national OpenStreetMap archive on
the existing same-origin map distribution mount. Opening the visible map
with live permission fetches positions automatically. The first public
range request reads eleven bytes. Subsequent requests fetch the root,
directories and only the cells at the current scale. A reviewed regional
build or a local file can override the default. Removing the file
restores automatic loading. A browser never requests tiles, fonts, routing or
geocoding from an external provider. Without coverage, the panel keeps the
position, track, fence and accessible list layers. The independent WGS84
GeoJSON overlay is still available for private yards.

#### National roads and overview

Prepare a country-wide public Brazil PBF with a verified digest. The
example assumes a new, private staging directory with enough temporary
disk and the following inputs already set, `PUBLIC_PBF`, `PBF_SHA256`,
`WORK` and `BUSINESS` (the absolute path to this directory). Use
the published geographic extract independently of fleet locations.
The offline C++17 tool streams OSM XML through system Expat (MIT) with
DTDs disabled and no external entity loader. It uses system zlib
(zlib license) for bounded gzip members. Both libraries are for offline
preparation on a patched host. No native code or new dependency runs in
the web app. Source metadata is removed before indexing. The process
rejects missing nodes, malformed coordinates and oversized cells.

```bash
set -euo pipefail
cd "$WORK"
printf '%s  %s\n' "$PBF_SHA256" "$PUBLIC_PBF" | sha256sum -c -
osmconvert "$PUBLIC_PBF" --drop-author --drop-version --drop-relations -o=brazil.o5m
osmfilter brazil.o5m --keep='highway=' --keep-tags='all highway= name= ref= area=' \
  --drop-author --drop-version -o=roads.o5m
g++ -O3 -std=c++17 -Wall -Wextra -Werror "$BUSINESS/scripts/streets_country.cpp" \
  -lexpat -lz -o prepare
osmconvert roads.o5m --out-osm | ABMAP_MAJOR_FILE="$WORK/major.jsonl" \
  ./prepare "$PBF_SHA256" "$WORK/roads.abmap"
python3 -B "$BUSINESS/scripts/streets_overview.py" roads.abmap major.jsonl brasil.abmap
sha256sum brasil.abmap
python3 -B "$BUSINESS/tests/test_streets_country.py"
python3 -B "$BUSINESS/tests/test_streets_overview.py"
```

The one-step command accepts up to 134,217,728 nodes. Allow memory for its
1.5 GiB node table, the sparse directory and the system. On build hosts
with short job windows, the following two steps can replace the pipeline
that writes `roads.abmap`. Only use the private intermediate directory
on the same trusted machine and with the same tool build. The second step
can be retried without reading the extract again. Keep both the completed
checkpoint and its corresponding major-road file until verification.

```bash
osmconvert roads.o5m --out-osm | ABMAP_MAJOR_FILE="$WORK/major.jsonl" \
  ./prepare --partition "$PBF_SHA256" "$WORK/checkpoint"
./prepare --assemble "$WORK/checkpoint" "$WORK/roads.abmap"
```

The prefix is `ABMAP2\n`, then the same length and JSON framing as
ABMAP1. The root carries the public PBF SHA-256 and a one-degree
directory per populated area in `tiles`. Each entry points to a plain
JSON index (up to 200 KiB) of up to 50 × 50 street cells. Cells still
use global signed indices with mathematical floor and the ABMAP1 gzip
payload. All offsets are relative to the end of the root. The optional
`overview` array has three additional directory sets using 10 × 10
cells at 0.2°, 2° and 20°. These levels preserve selected vertices of
major roads and prioritize longer ways. The overview is cartographic
context only. Precise trip data and fence geometry use their own scale.

Record the source, the distribution decision and the ODbL offer in the
[source register](../docs/architecture/sources/register.md#national-street-archive-decision)
first. Then publish the archive read-only as
`/srv/map-dist/empresas/streets-<archive-sha256>.abmap`. On the servers this
is the `map-dist/empresas` folder of the files root. Upload to the primary
under a temporary name, compare the SHA-256, make it readable by everyone and
rename it. The follower copies the folder from the primary once a day and
deletes what the primary does not have, so never upload to the follower alone.
Copy it there at once when a release depends on it.
Use the digest of the finished bytes in `scripts/build.mjs`. The default
web bundle contains the reference only, keeping the large database
out of the signed landing bundle and Git. Retain the previous digest for
rollback. Verify a 206 byte-range response on
`/dados/mapa-dist/empresas/streets-<archive-sha256>.abmap` before rolling
out a build. Never forward cookies, referrers or range header logs to a
map provider. Coverage reflects roads present in that edition of OSM.
If distribution is unavailable, retry under **Ruas e áreas da empresa**
or select the verified file locally. The fleet and list remain usable.

#### Regional files

For private validation, use a public OSM extract with a pinned source and
SHA-256. Follow the [source register](../docs/architecture/sources/register.md).
Prepare a node-first regional OSM XML file with the existing offline tools.
Choose the region from public geography independently of any company.
Retain its source date, URL, region bounds, digest and the corresponding
ODbL source offer outside the web artifact. Use a new output path for
each generation. Never add private geometry, POIs, fleet records or
organization identifiers to the public archive.

```sh
osmconvert "$PUBLIC_PBF" --drop-author --drop-version --drop-relations \
  -b="$PUBLIC_REGION_BOUNDS" -o=region.o5m
osmfilter region.o5m --keep="highway= building= leisure=park natural=water" \
  --drop-author --drop-version -o=region.osm
python3 scripts/streets.py region.osm region.abmap
sha256sum region.abmap
python3 -B tests/test_streets.py
```

`ABMAP1` consists of ASCII `ABMAP1\n`, a little-endian unsigned 32-bit
header size, a UTF-8 JSON index and independent gzip JSON cells. The
index carries the input XML digest and maps `floor(latE7/200000):floor(lonE7/200000)`
to a byte offset relative to the end of the index and a length. Each
feature is a drawing class, a short label and a flat list of latitude and
longitude E7 pairs. A complete feature can intersect several cells. The
renderer removes duplicates before painting. Cells omit incomplete ways
and the generator rejects author metadata, DTDs and excessive sizes.
If a dense region exceeds a cell limit, prepare a roads-only extract.

After source and distribution approval, an operator can set both
`ANPFUEL_COMPANY_STREETS_FILE` (absolute path ending in `.abmap`) and
`ANPFUEL_COMPANY_STREETS_SHA256` (reviewed digest) for `npm run build`.
The default build references the national edition. An override build verifies the
copy and includes it under `/empresas/assets/streets-<digest>.abmap`.
The HTML carries only the digest. Serve it with byte-range support.
Check for 206 and exact Content-Range. Whole-file responses and
redirects are refused. No credentials or referrer are sent. Byte ranges
can reveal the area in use, so keep them out of request logs. The local
file option sends no archive requests at all.

Run `python3 -B tests/dispatch.py` and `python3 -B tests/workspace.py` after
building. These loopback-only browser checks use synthetic responses and complement the real API
and database exercise in `tests/browser.py`.

### Form refusals

`src/forms.ts` holds the rules and the wording the sign-in, company and
invitation forms share. A form checks what it can before sending: the key has
32 characters of the server's alphabet, names have at most 120 characters and
the first unit carries no invisible character. Each problem is written below
its field, with `aria-invalid`, and the first one takes the focus. A refusal
about no field in particular goes beside the button, or scrolls to the status
that offers the same operation again. Only registered codes reach the page and
none is printed: `ApiError` also carries the `Retry-After` seconds, the range
codes of the settings and whether the server answered at all. The three
requests of a sign-in share one time limit.

A typed key leaves the field once it worked or the server refused it. When a
session expires, the company being typed stays in memory for the same account
and returns after sign-in without the terms acceptance. An explicit sign-out
discards it. The server answers the ceiling of three companies in setup with
the same `RATE_LIMITED` code as the write budget; only the budget sends
`Retry-After`, and that is how the panel tells them apart.

`python3 -B tests/formstates.py` walks these states on loopback at two widths.

### Cross-client mission check

Build this app first. The opt-in Go test `TestMissionNativeSourceFixture`
(tags `integration nativefixture`, run from the organization adapters package)
uses a private directory under `/data/dev` and a disposable PostGIS database.
Set `EMP_TRIP021_NATIVE_FIXTURE_DIR` to that directory with mode 0700 and
`EMP_TRIP021_BROWSER=1` to create both assignments through Chromium and
verify the completed mission after the Android test. Playwright needs its
Chromium binary available. The browser serves only local static assets and
contacts the fixture on loopback over TLS. Manager proof stays on stdin.

For the review loop set `EMP_TRIP021_BROWSER=review`. Run the first five
methods of `EnterpriseMissionNativeDeviceTest` in order in separate processes
on an isolated API 36 emulator. Install the private fixture as specified by
the device test. Disconnect its local TLS bridge after stage 1, signal
`reassign` in the fixture directory after stage 2, wait for `reassigned`
and restore the bridge after stage 3. Pass `-e enterpriseReview 1` to stages
5 through 7. After stage 5 create the empty marker `return`, wait for
`return-done`, then run stage 6. Signal `approve`, wait for `approve-done`,
then run stage 7 and signal `stop`. The fixture checks both organizations,
one linked trip, seven accepted operations, one return and one approval of
revision two. No private proof, payload or receipt should enter logs.

To also check a departure inspection, diesel purchase, toll and two synthetic
receipts, use `EMP_TRIP021_BROWSER=field` with the disposable validation
MinIO storage variables and `-e enterpriseField 1` on every device stage.
Keep the review arguments. After stage 4 detach the bridge for
`stage4bOfflineFuelingExpenseAndReceipts` and reattach it before stage 5.
The browser creates the template and checks the documents through the audited
content routes. Expect ten accepted operations and no records in the second
organization for this field day.

For the expense correction case use `EMP_TRIP021_BROWSER=correction` and
add `-e enterpriseExpenseReview 1` to the Android review stages. The manager
returns the original toll. The driver keeps the amount paid at BRL 12.50
and corrects the company share to BRL 10.00. The fixture checks the
unchanged original, the sequence of five appended review entries, the
approval of revision two and BRL 334.50 of approved operating costs on
both the organization and vehicle dashboards.

To exercise an explicit trip choice as well, use
`EMP_TRIP021_BROWSER=linked` with the correction procedure and add
`-e enterpriseTripCosts 1` to stage 4b and every later stage. The browser
checks the verified association on both reviews. The database must have
two different cost origins on the completed trip and none on the other
organization. In the other modes no link may be inferred from time alone.

For an offline incident as well, use `EMP_TRIP021_BROWSER=incident` and
pass `-e enterpriseIncident 1` with the linked-trip arguments from stage
4b onward. The manager checks the synthetic damage report and downloads
its photo through the audited route, acknowledges the report and records
the resolution. Expect eleven accepted operations, three stored documents
and exactly two incident transitions. The activation indicator counts
only its nine eligible submissions in this scenario.

For the author's own correction of a fueling, use
`EMP_TRIP021_BROWSER=fueling` with every incident argument and add
`-e enterpriseFuelingReview 1` from stage 4b onward. The driver types the
same purchase twice by mistake. The manager returns the first one, and the
driver signs 48 litres for BRL 311.52 and cancels the repeated entry. The
manager receives version two beside the original 50 litres, no longer sees
a duplicate and approves it. Expect fourteen accepted operations, one
approved fueling cost and BRL 321.52 of approved operating costs.

## Layout

| Path | Contents |
|------|----------|
| `src/main.ts`, `src/app.ts` | Entry point and shell (routing, session guard, idle expiry). |
| `src/api.ts` | Transport: same-origin, memory-only CSRF, no-store, redirect refusal, 10 s deadline (120 s for the content of an export), bounded JSON. |
| `src/controller.ts`, `src/company.ts`, `src/model.ts` | Membership source port, current memberships and role catalog, identity-carrying values. |
| `src/employees.ts` + `panel.ts`, `src/setup.ts` + `setuppanel.ts`, `src/missions.ts` + `missionpanel.ts`, `src/checks.ts` + `checkpanel.ts` | Feature parsers/controllers (employees and invitations, onboarding and settings, missions, checklists and incidents) and their DOM panels. |
| `src/overview.ts`, `roles.ts`, `fleet.ts` and their panels | Bounded first-operation summary, role assignments and fleet preparation. |
| `src/reviewqueue.ts`, `tripreviews.ts`, `fuelreviews.ts`, `expensereviews.ts` and their panels | Scoped queue, record history, reasoned decisions, trip and fueling correction proposals and private evidence. Authors can correct their own returned standalone expenses. |
| `src/people.ts`, `vehicles.ts`, `legal.ts`, `ownership.ts` and their panels, `src/trackingpolicy.ts` | Employee corrections and joins, vehicle status and schedule, declared documents, closure and ownership transfer, trip location rule. |
| `static/` | `index.html` shell, `404.html`, `robots.txt`, assets. |
| `scripts/build.mjs`, `scripts/check.mjs` | Build (home header, tokens, fonts and brand through `landing/scripts/site-chrome.mjs`, fingerprinted ES-module graph, allowlisted dist) and dist verification. |
| `tests/*.test.mjs` | Node suites: parsers and controllers against in-memory synthetic servers. |
| `tests/*.py` | Local-only browser and edge checks (below). |

Routes: `/empresas/`, `/empresas/entrar/`, `/empresas/criar/`,
`/empresas/organizacoes/{org_uuid}/` and its `configuracao/` child; anything
else is a real 404.

## Commands

```sh
npm ci
npm run typecheck
npm run build
npm run check
npm test
```

`make quick-verify` runs these, plus `python3 business-web/tests/caddy.py`, when
`business-web/`, its landing asset inputs or the staging web Caddyfile/ConfigMap
change. `release-staging` copies `dist/` into the landing bundle's `empresas/`.

Local-only checks (never target staging, production or a user's browser):

```sh
python3 -B business-web/tests/fiscal.py --chrome      # synthetic API and responsive panel
python3 -B business-web/tests/fiscal_agenda.py --chrome  # synthetic calendar, editor and responsive checks
EMP_EXPORT_BROWSER=0 python3 -B business-web/tests/fiscal_schedule.py --chrome  # local plans, allocation and revision conflicts
python3 -B business-web/tests/fiscal_archive.py --chrome  # stored documents, holds and the closed switch
python3 -B business-web/tests/fiscal_accountant.py --chrome  # figures for the accountant, balances and the closed switch
python3 -B business-web/tests/fiscal_clients.py --chrome  # synthetic owner, API quotas and rotation
python3 -B business-web/tests/fiscal_parties.py --chrome  # customer registry with the real Go API and PostGIS
EMP_EXPORT_BROWSER=0 python3 -B business-web/tests/fiscal_api.py --chrome  # same local requirements as browser.py
EMP_EXPORT_BROWSER=0 python3 -B business-web/tests/fiscal_stock.py --chrome  # stock valuation and stable pages
EMP_EXPORT_BROWSER=0 python3 -B business-web/tests/fiscal_sites.py --chrome  # two establishments, transfer and company total
EMP_EXPORT_BROWSER=0 python3 -B business-web/tests/fiscal_correction.py --chrome  # everyday corrections
EMP_EXPORT_BROWSER=0 python3 -B business-web/tests/fiscal_review.py --chrome  # transient review and stale service draft
EMP_EXPORT_BROWSER=0 python3 -B business-web/tests/fiscal_cash.py --chrome  # local receipts, matching, refund and conflict
EMP_EXPORT_BROWSER=0 python3 -B business-web/tests/fiscal_billing.py --chrome  # local signed events and API proofs
python3 business-web/tests/caddy.py           # pinned Caddy image; needs Docker and PyYAML
python3 business-web/tests/browser.py         # real Go API + HTTPS proxy; Playwright/Chromium,
                                              # psycopg, Go, openssl, disposable loopback
                                              # ANPFUEL_TEST_DATABASE_URL
(cd business-web && npm run build && python3 tests/roles.py)
(cd business-web && npm run build && python3 tests/meters.py)
(cd business-web && npm run build && python3 tests/templates.py)
(cd business-web && npm run build && python3 tests/exports.py)
(cd business-web && npm run build && python3 tests/notices.py)
(cd business-web && npm run build && python3 tests/connections.py)
(cd business-web && npm run build && python3 tests/expensereviews.py)
(cd business-web && npm run build && python3 tests/tripreviews.py)
(cd business-web && npm run build && python3 tests/fuelamendments.py)
(cd business-web && npm run build && python3 tests/budgetoverruns.py)
(cd business-web && npm run build && python3 tests/opentrips.py)
(cd business-web && npm run build && python3 tests/triplist.py)
(cd business-web && npm run build && python3 tests/heldcosts.py)
(cd business-web && npm run build && python3 tests/invitation.py)
(cd business-web && npm run build && python3 tests/missionboard.py)   # synthetic routes
(cd business-web && npm run build && python3 tests/checkpanel.py)     # synthetic routes
(cd admin-web && npm run build) && python3 business-web/tests/supportaccess.py   # both panels, real API
(cd admin-web && npm run build) && python3 business-web/tests/backoffice.py      # owner, employee and companies, real API and S3
```

`browser.py` migrates only the explicit disposable database, runs the API as a
generated NOSUPERUSER/NOBYPASSRLS login with explicit grants, and removes it
afterwards.
The real inbox flow requests and cancels a closure on the empty synthetic
organization. It checks mandatory delivery, read state and versioned
preferences, then restores the organization for the next test. The card
flow uses an approved source account scoped to the disposable database.
It verifies two confirmations retain one line and create no new expense,
including a check that the disabled integration refuses further previews.
`supportaccess.py` signs in to this panel and to the admin panel in separate
sessions and applies the SQL of the support runbook as written.
The default run checks the export queue, exact audit filters and refusals
for a driver, a different organization and a file still being prepared.
To exercise the real worker and private downloads too, set
`EMP_EXPORT_BROWSER=1` with the disposable validation stack's
`ANPFUEL_TEST_STORAGE_ENDPOINT`, `ANPFUEL_TEST_STORAGE_BUCKET`,
`ANPFUEL_TEST_STORAGE_ACCESS_KEY_ID` and `ANPFUEL_TEST_STORAGE_SECRET_ACCESS_KEY`.
The storage endpoint must use HTTP on 127.0.0.1 with an explicit port.
The local TLS proxy forwards only export object paths to that endpoint.
The test verifies the downloaded ZIP, its manifest and filtered CSV, checks
the refusal of a grant issued for another organization, and checks the two
sensitive audit events. Dispose of the validation bucket with its stack.

## Rules

- TypeScript `7.0.2` only (dev dependency); no framework, bundler, runtime
  dependency, inline script, service worker, remote font or `_headers` file.
  Security headers and cache rules live in `infra/caddy/staging-web.Caddyfile`.
- The URL never grants access. UI permission hints from `contexts/read` only
  shape controls; the server rechecks every command.
- No credential in the URL, web storage or a client cache. The CSRF value and
  company session metadata live only in memory; full loads and restored pages
  require a new sign-in. The client never reads the HttpOnly cookie and never
  uses account refresh tokens.
- Sign-in probes the company plane with a credential-free request first, so a
  disabled plane never receives the account key.
- The account key login asks for `"purpose": "company_web"`. That family is
  single-use proof for the company cookie: the exchange ends its access
  window, it never refreshes, and web sign-ins therefore never use up the
  account's app session budget. Never sign in to the company plane with a
  standard family.
- Every navigation or organization switch clears the previous scope and
  discards late responses. Logout, expiry and authority loss clear private
  state; a 401 or fresh-proof refusal resets the shell.
- Commands carry one immutable operation ID and the revision the user saw. An
  unknown outcome is retried only as the same operation; `CONFLICT` re-reads,
  never auto-retries.
- Shown state is the latest server read; a pending command never changes it.
- Private document content is fetched only through the audited content path
  and handed to the browser as a download, never kept.
- A report request needs an explicit export hint plus the format's read
  permission. The server rechecks the current requester on each step. Jobs
  are verified against the organization-bound parameters digest. A download
  obtains and consumes the short-lived grant in two private POSTs, then
  verifies the size, row count, media type and SHA-256 against the selected
  job before handing the file to the browser. No public link is created.
- The audit search takes exact actor, action, target and category filters.
  Local date and time bounds are sent as UTC instants, inclusive at the
  start and exclusive at the end. The server returns at most 100 events.
- Financial periods use the reporting month returned by the server. Reopening
  requires a private reason and the separate reopen permission. After a
  change the panel reads the month again and checks the history.
- Preventive maintenance uses active fleet selections and explicit meter
  inputs. A different authorized member reviews the current quote. A return
  requires a new selection. A work order with an open hold cannot close.
  For a new invoice link, use a stored document uploaded by the same member.
- Budget periods include the first reporting day and exclude the end day.
  Limits cover direct expenses and fueling expenses. Work orders and stock
  postings remain in the separate operating cost ledger. The available
  amount excludes pending costs. An approval refused for insufficient
  capacity discloses neither the budget line nor the amount to a reviewer.
- The personal inbox uses the active account's own membership. Only the
  registered in-app notifications are rendered. Mandatory alerts cannot
  be muted. The application never follows a link supplied by a notice.
- Connections accept the ID and revision of an existing approval. No
  provider credential input is collected. Fuel card imports require
  both import and fueling review rights. The exact mapped CSV is kept
  in memory until the preview is confirmed, discarded or invalidated.
  A lost acknowledgement is retried with the same operation ID.

See [enterprise](../docs/enterprise/README.md) and
[security and privacy](../docs/security/security-privacy.md).
