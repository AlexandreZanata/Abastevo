# Map discovery behavior and source admission contract

Date: 2026-10-24. Status: FROZEN_FOR_IMPLEMENTATION (MAP-01).
Scope: Android map discovery, public station/charging overlays and pricing
projection. It does not authorize deployment, external feeds or source
activation.

Companions: execution plan,
phase registry,
[source register](../../architecture/sources/register.md),
[ADR-022](../../decisions/022-comaps-derived-native-map-engine.md) and
[contract fixtures](../../../contracts/testdata/map-discovery/cases-v1.json).

## Information products

Two independently versioned public products share admission/provenance:

1. **Native reference map**: roads, places, search index and routing graph
   derived from admitted OSM data (ODbL), rendered by the pinned native engine.
2. **Abastevo overlay**: canonical station UUIDs, exact ANP price observations,
   community projections, charging identities/connectors, location quality and
   attribution. Price updates never rebuild the routing graph.

Private state (favorites, trips, precise location, charge history) is a third,
account-scoped product and is never published.

## Frozen artifact formats

- `contracts/map/poi-assertions-v1.schema.json` freezes source-specific site
  assertions: canonical UUIDs, CNPJ text, station/charging identities, separate
  display/entrance/road points, exact `amount_milli_brl`, product/unit pairs,
  clocks, rights and derived capability flags. One site may have several
  source-specific assertions merged by explicit identity, never by proximity.
- `contracts/map/native-map-manifest-v1.schema.json` freezes the pinned engine
  and generator SHA, `.mwm` format version, region/bbox, package digests,
  overview/neighbor dependencies and ODbL/Apache attribution. Missing or
  mismatched dependencies block activation.
- `contracts/map/prepared-envelope-v1.schema.json` reuses the existing
  `charging-prepared-v1` manifest/hash/census fields. `product_class` and
  `visibility` keep `REFERENCE`, `PUBLIC_OVERLAY` and `PRIVATE_STATE` artifacts
  separate; private state can never be `PUBLIC`.
- Goldens live in `contracts/testdata/map/`. Rust, Go and Kotlin reject unknown
  fields, duplicate IDs, wrong hashes/rights/profiles, product/unit mismatches,
  overflow, centroid-as-pin, truncated streams and unsupported versions.
  Validation is all-or-nothing; no partial overlay is published.

## Native iOS search and pin admission

Map search requests Abastevo station results within the chosen IBGE municipality. Apple's `MKLocalSearch` runs separately from the station directory, and admitted chargers retain their catalog attribution and pin policy. List-only station records remain searchable. Camera recentering needs a single eligible result or an explicit eligible selection. Search and manual origin selection are available without starting continuous location updates.

## Mandatory behavior rules

### B-BR-MAP-01 — Identity and location

- A station pin requires an admitted public geometry with a known quality.
- `reviewed` coordinates may be shown as the station/entrance display point.
  `osm-mapped` node/centroid geometry may be shown as an explicitly approximate
  OSM reference pin, visually and semantically distinct from a reviewed station.
  `unknown` and `city-centroid` geometry never become an exact pin; they remain
  reachable through the accessible result list with an explicit location warning.
- Display point, entrance and road-snap are separate values. Navigation targets
  the admitted entrance/access when present; otherwise it warns that the last
  segment may be imprecise.
- CNPJ stays alphanumeric text with leading zeros. Station UUID and charging
  place/equipment/connector identities are preserved. Proximity alone never
  merges two records.

### BUC-MAP-STATION — Compare a pin and start directions

Select one UUID from a pin or accessible list. A shared anchor opens
a chooser. Keep zoom and frame the selection in the visible map above
the non-modal panel. A new selection replaces the previous one, including
all pending prices and directions. Tapping outside clears it. Back first
collapses expanded details and then closes the panel.

The summary identifies fuel, original units, source, date, conditions and
brand when reported. A straight-line distance requires a recent usable
device fix. Never substitute the map query radius or distance to the camera.
Only a calculated route supplies driving distance and duration. Expansion
offers other reported fuels from the same source, address, profile and
the existing price-report flow. Neither absent nor older observations are
estimates of what the pump charges today.

### B-BR-MAP-02 — Price source

- `ANP` mode shows only individual official station observations. `Comunidade`
  mode shows only the current validated community projection.
- Switching the selector atomically changes pins, quick sheet, list and cache
  identity. A response produced for an older selection/generation is discarded,
  even if it arrives later.
- There is no silent fallback between sources. Absence is displayed as absence.
- Public OSM reference-only POIs have no invented ANP/community linkage.

### B-BR-MAP-03 — Money, units and product

- Preserve exact decimal values, currency, product, sale unit, tariff condition,
  observed date and survey/reference period.
- Municipal averages, wholesale/distribution prices, LPG cylinder prices and
  electric kWh/min/session tariffs are never relabeled as a station per-liter
  price.
- Unknown is not zero and never means free.
- Premium/additive products remain distinct from regular products.

### B-BR-MAP-04 — Electric stations in ANP mode

- Chargers remain discoverable in `ANP` mode.
- Their quick sheet states that ANP does not supply electric tariffs and offers
  an explicit action to switch to `Comunidade`.
- Source mode and service-type filter are independent; the selector is never
  silently disabled.

### B-BR-MAP-05 — Service types

- Fuel, charging and combined sites have stable identities and distinct
  accessible symbols (fuel pump and electric plug/bolt). Text labels are always
  present; color alone is not the signal.
- A fuel marker does not certify fuel quality; a charging marker does not
  certify current availability.
- Co-located services expose both service types without duplicate selectable
  pins or duplicated prices.

### B-BR-MAP-OPEN-01 — The map opens where it was asked

- Opening the map shows the stored or chosen city without any tap.
- Before its first frame the engine answers with the view of an empty screen
  (latitude 88.26, longitude 320). A camera outside Web Mercator (latitude
  beyond 85.06 or longitude beyond 180) is never believed, applied or stored.
  Cameras stored by versions that could believe it are not read.
- Without the server, the camera of a chosen city comes from its saved
  stations; stations of other cities do not frame it.
- While it starts, the engine also reports views on the way to the asked one.
  A camera is owed until the engine is seen showing it: meanwhile the engine's
  report is neither believed nor stored, and the camera is sent again for up to
  eight seconds. A touch on the map, a station, a route or a map that follows
  the person ends the debt.
- Tests: `MapOpensWhereAskedTest`, `CameraKeeperTest` and
  `MapDiscoveryViewModelTest`.

### B-BR-MAP-FOCUS-01 — Focused station

- A tapped fuel or charging station becomes the focused station. The map
  draws it as one green disc with a white border and its white pump or plug,
  in place of its regular pin, never stacked on it.
- The focus stays through map drags, zooms, background taps and station
  reloads, even when the station leaves the loaded area. It moves only when
  the user taps another station or picks one from a list, and ends only when
  the panel is closed (close button, Back or swipe down).
- The exact sheet price appears above the focused pin (B-BR-MAP-FOCUS-02). A
  station without a usable price keeps the same focus with no price.

### B-BR-MAP-FOCUS-02 — The price follows its pin

- Picking a station centres it once in the area above the panel. A drag or a
  fling then belongs to the user: the camera is never pulled back.
- The price stays on the focused pin through drags, flings, pinch zooms and
  rotations, double taps and two-finger taps, exactly like the green focus
  disc. It leaves the screen with the pin and returns with it, and it never
  covers the panel or the status bar.
- The engine offers no screen projection. The app calibrates one when the
  engine centres the station, replays the engine's own gesture rules, and
  checks each step against the engine's centre and draw scale.
- When the app cannot know where the pin is (a one-finger zoom, a compass tap,
  a zoom limit, a camera command such as recentring), the price hides until
  the station is picked again. A price is never drawn anywhere but on its pin.
- Tests: `PinProjectionTest` (drag, fling, pinch, rotation, double tap, slow
  engine, refusals) and `StationSelectionTest` (placement and clipping).

### B-BR-MAP-MISSION-01 — Mission markers

The missions map (`MissionsMapScreen`) is a layer over the map of the app, not
another engine. It exists only while the Abastevo Coins program answers.

- The engine draws only the pins of its symbol atlas, so the app draws the coin
  markers over it, and the engine leaves the marked stations out of its own pins.
  A marker is where its station is on the map, or it is hidden.
- The markers are there only while the map rests. The engine reports a camera
  before it drew it, so a marker that follows a movement runs ahead of the map.
  Every touch of the map, a mission chosen in the list, every other camera
  command, the first position of the phone and every move that nobody asked for
  hide them until the map is measured again. When the app itself makes the map
  jump (a chosen mission, the recenter button, the first position), the markers
  leave first and the map goes three frames later.
- `MarkerTracker` measures it, because the engine offers no projection. Once no
  finger is down and the camera rested for 250 ms, the app scrolls the map by a
  few pixels (4 at street level, about 30 at the closest zoom), the other way and
  back to where it was. How far the engine's centre went tells scale and rotation.
  The last two answers must agree within 0.05 pixel, which no other movement does;
  otherwise it tries again, with other steps and after a longer rest. An engine
  that gives no answer is asked about every 20 seconds.
- A finger on a marker belongs to the marker, so after a gesture of two fingers
  the map may never hear the last one leave. Two seconds after the first one left,
  without another touch, the map counts as free.
- Limits. The markers come back about 0.5 seconds after the map rests, and later
  on a phone that draws slowly. A map that never rests has none. The engine
  reports no move below 0.00001 degree, so a marker may be 1 metre off. When the
  engine stops drawing for more than 100 ms just as a measure ends, the map is
  still one step of it away. Measuring ends the engine's following of the position.
- Choosing a mission in the list wins over the first position after a tap on the
  recenter button. A centring that the engine dropped is asked again, up to three
  times, unless the person moved the map.
- While the markers cannot be placed for 1.2 seconds, as in a long drag, the
  engine shows its own pins, the selected mission as the focused one. After
  5 seconds a button centres the mission again.
- "Rota" opens the route above this screen, so Back returns to the same mission.
- Selecting a mission centres it once in the free map. A city that finishes
  loading does not move the camera away from it.
- The list in the sheet holds every mission; the markers add nothing to it for a
  screen reader. A mission without a point says so and has no marker, no
  distance and no route.
- Opening it never asks for the location. Without a permission the missions are
  those of the chosen city, without a distance.
- Leaving it gives the map back with all pins and nothing selected. The camera
  then goes to a city that was chosen meanwhile, except when the person leaves
  with a route.
- Tests: `MarkerTrackerTest` (each gesture and command on a simulated engine that
  is late, drops commands or takes them in another order) and
  `MissionsMapViewModelTest`.

### B-BR-MAP-OVERLAY-01 — No redraw flash

- The engine plays a pop-in animation for every pin it creates, so the map
  never recreates pins that stay. Each overlay refresh removes only the pins
  that left and creates only the pins that arrived, in one owned category.
- Focusing a station changes at most two pins: its regular pin leaves and the
  previously focused one returns. A refresh with the same stations changes
  nothing. Refreshes are applied one at a time; the newest waits for the one
  in flight.
- Imported pins are matched to their stations by name and place, never by
  import order. If they do not match, the layer is rebuilt once from scratch.
- Tests: `OverlayKmlTest` (the two-pin focus change, the no-op refresh and the
  matching rules).

### B-BR-MAP-PANEL-01 — One station panel

- Fuel, charging and combined stations open the same non-modal panel at the
  bottom of the map. Collapsed, it shows the name, brand or kind, distance, the
  current price and the Details and Directions actions.
- Expanded, the details sit in three tabs: Prices (source switch and every
  product with its price, condition and date), Location (address, legal name,
  distance, location quality and the nearby list) and Source (origin, date,
  cached state, open-source note for chargers and the ANP link).
- Registry names, brands and addresses that arrive in capitals are shown in
  title case: connectors (da, de, do, e…) in lower case, and acronyms, state
  codes, Roman numerals and letters next to digits kept as given. Text with
  any lower-case letter is shown unchanged. The address splits at its dash
  into a street line and a muted locality line.
- The price sits in one outlined block: product and source, then the price
  with its unit, then condition and date. Without a price the same block shows
  an info icon with the reason, so both states keep one alignment.
- A fixed bar keeps Report price, the station profile and Directions visible in
  every tab. Charging keeps B-BR-MAP-04: ANP never shows an invented tariff and
  offers the switch to Community.

### B-BR-MAP-TOLL-01 — Toll layer

- Toll plazas and free-flow gantries are one free layer of the map, on by
  default, with their own chip in the filters. Turning it off never hides a
  station. Facts, prices and their status follow
  [road costs](../road-costs.md) (B-BR-ROAD-01, 02 and 08).
- The pins use the same overlay as stations, with an indigo sign and white
  figure: a barrier for a plaza, a gantry for free flow. They are never
  grouped with stations, never priced on the pin and never part of the
  nearby station list.
- They appear from zoom 9, at most the 150 nearest to the centre. The tolls
  of the route on the map stay visible at any zoom.
- Tapping one opens its own sheet: name, kind, road, operator, price for
  car, motorcycle and per axle, weekend prices when published, status in
  words ("não confirmado"), source and date, the operator's help number and,
  on free flow, the deadline and the official payment page. The help button
  opens the dialer; the person places the call.
- A toll sheet and a station panel are never open together, and neither
  opens during guidance.
- The list comes from the copy on the device, so the layer works offline. It
  is refreshed at most once a day, without position or route in the request.
- Tests: `TollOverlayTest`, `MapTollLayerTest`.

### B-BR-MAP-06 — Clocks and status

- Geometry, price, community reports and any future live status have separate
  `observed_at`, `published_at`, `fetched_at`, source and generation values.
- Static reference status, dated community working reports and live availability
  are visually and semantically distinct.
- No fixed expiry or confidence percentage is invented. The interface always
  shows source/date; cached data never masquerades as current.
- Tapping a marker never starts a network scrape of the original source.

### B-BR-MAP-07 — Rights

- Absent, mismatched or revoked rights block publication.
- Attribution remains visible offline and in exports.
- Source IDs and provenance survive deduplication and reprocessing.
- OSM data is ODbL, not MIT. Code licenses, data licenses and artwork licenses
  are reported separately.

### B-BR-MAP-08 — Privacy

- Public POI coordinates are distinct from private home/route/favorite/history
  coordinates.
- Public map reads are anonymous. Signed writes and owner reads require the
  existing proof/ownership rules.
- No telemetry of raw coordinates or routes. No implicit background recording.
- Browsing, search and manual city selection work without location permission.

### B-BR-MAP-09 — Persistence and updates

- Map binaries live outside Room; Room stores overlay generations/metadata only.
- Overlay and native map packages activate atomically after manifest signature,
  digest, size, path and dependency checks. The last valid generation survives
  crash, cancellation and disk-full.
- A price/overlay generation updates independently from the routing graph.
- Account erasure/revocation survives private restore; public packages never
  enter the private media bucket.

### B-BR-MAP-10 — Route truth

- Roads, restrictions and entrances govern routing; straight-line distance is
  never presented as a drivable route.
- Missing regional/neighbor packages are shown explicitly with a download
  action.
- No live-traffic claim without an admitted traffic feed.

### B-BR-MAP-11 — Electric trip truth

- Compatibility, useful battery, initial SOC, consumption, reserve and road
  detours govern stop estimates.
- A failed primary alternative must be reachable under the stated assumptions.
- Insufficient evidence is displayed. No guaranteed-arrival badge or invented
  exact charging time.

### B-BR-MAP-12 — Accessibility and free use

- Retain an accessible result list, 48dp targets, labels, 200% font, narrow
  screens, TalkBack semantics and light/dark/dynamic themes.
- Fuel/charging symbols have independent shapes.
- Basic discovery and community remain free; no paid trust, contribution
  privilege or safety-warning paywall.

### B-BR-MAP-13 — Distribution security

- Authenticated manifests and package digests are verified before activation.
- Paths, hosts, bytes, formats and dependency sets are constrained.
- Private media permissions are not weakened for public map delivery.
- Package deletion cannot race an active route.

### B-BR-MAP-14 — Native boundary

- Keep `com.anpfuel`, MIT notices and existing modules.
- Native C++/JNI types stay behind a narrow Android adapter. No parallel
  canonical account/station/price database and no unreviewed proprietary SDK.
- Engine failure is reported; it never justifies a silent WebView/MapLibre/
  Google substitution.

## Use cases

### BUC-MAP-01 — Anonymous browse without GPS

GIVEN a user with no account and location permission denied
WHEN the map opens
THEN the last public region/camera and admitted overlays render, a manual city
search is available, and no location prompt blocks browsing.

### BUC-MAP-02 — Source/product/period switch

GIVEN the map is showing ANP gasoline for a survey period
WHEN the user switches to Comunidade
THEN only community projections replace the prices, the older response is
discarded, and pins/list/sheet/cache share the new source identity.

### BUC-MAP-03 — Pin → quick price → profile

GIVEN a visible reviewed station with a known selected-fuel price
WHEN the user taps it
THEN a bottom sheet shows name, service type, exact product/unit price, source,
date/period, location quality and actions for route, full profile and report.
The profile route is the existing station profile.

### BUC-MAP-04 — Public contribution recovery

GIVEN an authorized user submits a price/status report offline
WHEN connectivity returns or the process restarts
THEN the signed outbox item is retried idempotently or visibly fails; no
unvalidated report is shown as public truth.

### BUC-MAP-05 — Regional download/update/rollback

GIVEN a compatible regional package is available
WHEN the download is interrupted or its digest/signature fails
THEN the partial file is not activated, the previous generation remains usable,
and the user can resume/retry or roll back explicitly.

#### Download activation

- **B-BR-MAP-DL-ACTIVATION-01** — Downloaded packages can be ready while
  verification, backup, publication or a scheduled retry is still in progress.
  Observe the unique generation work through completion. Confirm success only
  when the requested generation is active and its native files are published.
  A previous active row alone cannot confirm a repair.
- **BUC-MAP-DL-ACTIVATION-01** — When updating a running map, the driver
  can wait through a delayed activation without starting another download,
  or cancel. A terminal failure or incomplete publication offers a retry.
  Show localized explanations instead of internal error identifiers.

#### Download progress

- **B-BR-MAP-DL-PROGRESS-01** — While a package streams, its stored
  downloaded bytes, which the downloads screen polls every 500 ms, advance at
  least every 512 KiB or every 500 ms, always reach the full size, never go
  backwards and never pass the signed size. A transfer that stores only its
  start and end left the bar at 0% until completion. Contract:
  `MapDownloadProgressGate` and the "download progress is stored while the
  package streams" test in `MapPackageRepositoryTest`. Each package row shows
  its phase from the store constants (`mapPackagePhase`, `MapPackagePhaseTest`):
  a READY package is complete, never "queued".

#### Mobile data for regional downloads

- **B-BR-MAP-MOBILE-01** — The map download preference is off by default and
  applies independently of background price sync. It permits user-requested
  map packages on mobile data when enabled. Without permission, package work
  requires an unmetered connection.
- **BUC-MAP-MOBILE-01** — On the map screen, a missing downloadable region on
  a validated mobile connection prompts before starting its download when the
  preference is off. Dismissal leaves the map usable and the region offer
  available. Confirmation authorizes only the requested download and its
  retries, without changing the saved preference.

### BUC-MAP-06 — Offline search/route/guidance

GIVEN all required region/neighbor packages are active and the device is offline
WHEN the user searches and starts a car route
THEN the real native search/route/guidance works, and missing packages or
restrictions are shown instead of a straight-line substitute.

### BUC-MAP-07 — Electric plan with failed primary

GIVEN a vehicle with useful battery, SOC, reserve and consumption
WHEN the primary compatible charger is unavailable
THEN the app shows the reachable alternative under stated assumptions, or states
that no evidenced alternative exists. It does not guarantee arrival.

### BUC-MAP-08 — Private save/export/backup/erase

GIVEN an owner saves a favorite/trip or records a trip explicitly
WHEN exporting, restoring or erasing
THEN ownership is enforced, public data notices are retained, and no home/route
coordinate is published by default.

### BUC-MAP-09 — Source revocation/moderation

GIVEN a source or record is withdrawn, corrected or rights-blocked
WHEN a new public generation is published
THEN the map stops serving it without rewriting history, and caches/cursors
bound to the old generation are invalidated.

### BUC-MAP-10 — Upgrade and optional car host

GIVEN an existing installation and optional Android Auto host
WHEN the app upgrades or the host connects/disconnects
THEN public/private data survives, phone navigation remains independent, and
missing host certification is reported, not fabricated.

## Fixture-derived decisions

The versioned fixtures in
`contracts/testdata/map-discovery/cases-v1.json` freeze the following decisions:

- ANP-only, community-only, no-price and combined sites are all representable.
- Missing and city-centroid geometry never render as exact pins.
- A wrong product/unit pair and a municipal aggregate are rejected.
- A delayed response for an old source generation is dropped.
- A rights-blocked record is excluded.
- Unknown charging power/tariff remains unknown; it is not zero/free.

## Out of scope

No national completeness, live availability, operator feed, payment/reservation/
OCPP control, upstream OSM editing, cloud voice, traffic forecast, iOS/CarPlay or
guaranteed safe arrival is contracted here.

## MAP-14 T03 release-build recovery (2026-10-24)

- **B-BR-MAP-BUILD-01:** a distributable engine AAR comes from the pinned
  `:sdk:assembleRelease` task with minSdk 26. Debug Java classes mixed with a
  release native library are probe inputs, never accepted release artifacts.
- **B-BR-MAP-BUILD-02:** the modern NDK uses LLD with ThinLTO retained; source
  patches are recorded and reapplicable. Generated Ninja files are not edited.
- **B-BR-MAP-BUILD-03:** artifact verification checks actual release BuildConfig,
  native ABI/stripping/LOAD alignment and hashes. It does not certify runtime
  16 KB compatibility, transitive rights or the other ENGINE_GATE obligations.
- **BUC-MAP-BUILD-01:** GIVEN CMake 3.22.1 and NDK 28.2, WHEN a C/C++ ThinLTO
  library links without the source fix, THEN the obsolete gold option fails;
  WITH the recorded source fix, the library links using NDK LLD with 16 KB
  alignment and ThinLTO still enabled.
- **BUC-MAP-BUILD-02:** GIVEN a debug/hybrid AAR or wrong minSdk/ABI, WHEN
  release candidate verification runs, THEN it refuses publication and retains
  any prior output. A valid Gradle release AAR publishes to a new output only.


## MAP-14 final source/runtime acceptance

- **B-BR-MAP-ADMIT-01:** only hash-pinned admitted resources enter an engine
  candidate. Code2000 shareware and KhmerOS without an established preferred-
  source offer are excluded; unchanged open fonts retain their notices.
- **B-BR-MAP-ADMIT-02:** package the full retained license/source-offer bundle,
  preserve code and native bytes during resource filtering, reject unreviewed
  resource changes, and never replace an existing verified candidate.
- **B-BR-MAP-REPRO-01:** native release linking removes unshipped debug metadata
  before computing its build ID, so independent source/build paths produce
  identical release bytes. ThinLTO remains enabled.
- **BUC-MAP-ADMIT-01:** GIVEN a raw pinned AAR, WHEN admission packages it, THEN
  both excluded fonts are absent, every retained resource digest matches,
  license notices are embedded and Java/native code bytes are unchanged.
- **BUC-MAP-ADMIT-02:** unknown/changed/traversal assets or an existing output
  refuse publication and retain the previous candidate.

- **B-BR-MAP-HOST-01:** host teardown releases the engine exactly once, drops
  pending readiness/overlay generations and cancels search/route listeners.
  A late native callback must not revive a discarded host.
- **BUC-MAP-HOST-01:** GIVEN initialization is pending, WHEN its host is
  disposed or a callback is already dispatched, THEN the old generation never
  changes the viewport or resumes location; a new host can initialize again.

- **B-BR-MAP-OVERLAY-RECOVERY-01:** an owned overlay category has a distinct
  versioned name. After process recreation, replace previous owned categories
  only after the next generation commits; preserve unrelated bookmarks and
  retain the old generation on import failure. Release stops location polling.

- **B-BR-MAP-HOST-02:** create the Android native surface only after the
  engine reports readiness. Delayed initialization must not call native surface
  APIs early; the loading/error presentation belongs to the MAP-17 screen.

- **B-BR-MAP-OVERLAY-RECOVERY-02:** native import success must match the
  requested overlay generation. An older import cannot confirm a newer UUID
  membership set merely because both categories are owned by Abastevo.

- **B-BR-MAP-SURFACE-01:** each surface forwards the SDK create/start/resume/
  pause/stop contract from its AndroidX lifecycle owner. Pause rendering before
  SurfaceView detachment destroys buffers, and remove lifecycle observers on
  detach. A bare Activity without a lifecycle owner is rejected explicitly.

- **B-BR-MAP-SURFACE-02:** Android creates the surface of a map view on a drawn
  frame. While a visible map view has none, ask the window for frames instead
  of relying on an animation, an accessibility service or a touch to cause one.
  Count the wait only while the screen is resumed. After 10 seconds without a
  surface show the startup message with its retry, never an endless
  placeholder. A surface that exists but is still drawing is not a failure.
- **BUC-MAP-SURFACE-02:** GIVEN animations are removed and an accessibility
  service is on, WHEN the map tab is opened from a cold start, THEN the map
  appears without another touch, also after rotation and after returning from
  the background. Tests: `MapSurfaceFramesTest`, `MapInitTest`.

- **B-BR-MAP-AUDIT-01:** expand runtime class/JNI entries inside compressed
  JAR/AAR files when scanning credentials and endpoint constants; scanning the
  compressed container bytes alone is insufficient.

- **B-BR-MAP-SEARCH-SNAPSHOT-01:** a search update replaces the prior SDK
  snapshot; it does not append repeated intermediate results into the final
  callback. Cancellation/generation checks precede snapshot replacement.

### B-BR-MAP-15 — Official point validation (MC-A3)

An official ANP point may become a pin only when every check passes. A failing
point falls to the next location tier; it never pins and is never replaced by
an invented point. Validation removes evidence; it never upgrades a tier.

- **Coordinates:** finite WGS84 numeric latitude/longitude. Latitude in
  `[-33.75, 5.27]`, longitude in `[-73.99, -34.79]` (Brazil), excluding
  `(0, 0)` and sentinel/null values. Accepted SRID is 4674 (SIRGAS2000;
  4326 is treated as the same WGS84-compatible datum).
- **Lat/lon swap:** if the original pair is outside Brazil but the swapped pair
  is inside, the row fails with `lat_lon_swapped`; the validator never silently
  swaps it.
- **Municipality:** the station's UF + municipality name resolves to exactly one
  IBGE municipality code. Unknown or ambiguous names fail with
  `municipality_unknown`.
- **Municipality polygon:** the point must be inside the official IBGE
  municipality polygon or within a 500 m buffer of it. The official simplified
  malha (IBGE, CC BY 4.0) is the geometry source; attribution is retained.
  Outside points fail with `outside_municipality`.
- **Shared-coordinate cluster:** five or more stations at the same rounded
  coordinate (6 decimal places) fail with `shared_coordinate_cluster`; a shared
  address/sentinel is not a station point.
- **Address candidate distance:** when the open geocode/CNEFE candidate exists,
  an ANP point farther than 2,000 m from it fails with
  `address_candidate_too_far`; a candidate closer than that is recorded as
  corroboration, not as a new tier.
- **Provenance:** the ANP values stay verbatim with source, retrieval time and
  "Fonte: ANP"; the validation code/status is an Abastevo-derived value and is
  labelled as such. No personal data, contributor GPS or raw ANP file enters
  Git. A rejected point is retained only as validation evidence and never
  projected as the station pin.
