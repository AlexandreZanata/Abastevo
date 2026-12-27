# Community map reports, route planning and guidance

Scope: complete only community operational reports, native route planning and
explicit foreground guidance. MAP-24–33 and production certification are outside
this batch. The preceding real-data minimum map is local acceptance only.

## MAP-21

B-BR-MAP21-01: operational events are dated contributor observations (`WORKED`,
`DID_NOT_WORK`, `IN_USE`, `ACCESS_RESTRICTED`), never a live feed or a guarantee.
No confidence score, paid trust, fixed expiry or photo requirement is added.
A null event preserves existing price/experience reports.

B-BR-MAP21-02: SITE events require a real charging place. CONNECTOR events
reference an existing connection-group UUID under that place, matching its
connector code. EQUIPMENT targets use a source reference only when that group
reports exactly one unit; unknown/multiple quantities do not identify a physical
unit. The UI describes this reference limitation. No proximity identity or
invented equipment IDs are accepted. The event instant is RFC3339, cannot be in
the future according to the injected server clock, and is separate from the
price survey/report day.

B-BR-MAP21-03: submit/correct/withdraw bind a stable operation UUID to owner,
canonical payload and resulting revision. Identical lost-response retries
converge; changed bodies, wrong owners, stale revisions and attempts to revive a
withdrawn report refuse. Existing hidden/moderated state cannot be cleared by
editing. Quota checks and mutation/receipt publication share the transaction.

B-BR-MAP21-04: persist before network; reject a full existing 50-command queue
without evicting prior work. Serialize enqueue/drain and preserve FIFO when a
command is unavailable/conflicted. Validate owner before/after network, partition
by owner/origin, never store access tokens in queued commands, and never paint a
late private result into another account. Retry via the existing WorkManager/
connectivity conventions with explicit parked errors and owner-scoped discard.
A local discard does not withdraw a report already accepted by the server.

BUC-MAP21: signed free user -> offline operation -> restart/reconnect -> same
operation accepted once -> edit -> lost reply/retry -> public dated history ->
withdraw; cross-account, replay, moderation, storage and timestamp failures.

## MAP-22

B-BR-MAP22-01: origin/destination/stops resolve through manual map/search,
selected admitted station entrance/reference or explicit current fix. Route
geometry, maneuvers, distance and duration come from the pinned native core.
Never substitute straight-line distances or claim live traffic/alternatives
that the core did not return. Unknown entrances are explicitly approximate.

B-BR-MAP22-02: cancellation/generation fences obsolete builds/searches. Native
missing-region/neighbor results produce required-map/download state. Avoidance
options are limited to actual SDK capabilities. Browsing/planning works without
GPS; missing data never becomes a drivable success.

BUC-MAP22: offline route with stops -> preview -> change/cancel; missing maps,
no route, restricted roads/entrances, origin=destination, lifecycle and stale
callbacks. Native fixture execution is distinct from fake-port unit evidence.

## MAP-23

B-BR-MAP23-01: explicit start/stop controls a location foreground service,
notification stop action and native follow/progress/reroute. Permission denied/
revoked, stale/poor GPS, missing maps, process death and OS start restrictions
surface recoverable states. Browsing never starts continuous GPS.

B-BR-MAP23-02: voice uses local Android TTS only, honors audio focus and rejects
network-only voices; guidance remains usable with textual maneuvers if no local
engine/voice is available. Calls/focus loss stop speech appropriately.

B-BR-MAP23-03: no trace recording, telemetry or public upload. Recovery metadata
is private, minimized and owner-bound; recovery requires explicit resume and
never starts tracking at boot. Logout/account switch stops owner guidance.

BUC-MAP23: emulator replay -> progress/maneuver -> wrong turn/reroute -> GPS loss
-> recovery -> stop from app/notification -> location/audio/native resources
released; no TTS, permission and lifecycle failures tested independently.

MAP-23 technical boundary (2026-10-26): car guidance accepts only finite fixes
with reported accuracy >0 and <=50 m, monotonic age 0..15 seconds and positive UTC
sample time. Poor/stale fixes never advance native progress or speech. Guidance
requires precise foreground location, enabled GPS and visible notifications
(API33 notification grant and enabled channel); planning remains permission-free.
Rerouting beyond 60 seconds surfaces a recoverable failure instead of pretending
success. Session/owner changes synchronously fence new fixes and stop resources.
SDK TTS auto-initialization is removed; the host initializes local voice only after
explicit service start. Native track recording is disabled before feeding fixes;
no track save or trace serialization is introduced. Recovery saves only the private
owner-bound planning request, never the sampled stream, and requires explicit resume.

## Direct navigation from map results

B-BR-MAP22-03: the map search action opens a route preview for one routable
match. Multiple matches remain selectable, and list-only places never acquire
a fabricated pin. A station route action brings the actual destination into
the same map. Address-only entries use offline search and explicit selection.
Start a new destination without inheriting the prior origin or stops. Use a
fresh fix only after the user requests a route. Keep manual origin selection
and map downloads available when permission, GPS or a routing map is missing.

B-BR-MAP23-04: the map remains visible during preview and guidance. Show native
distance, time and maneuvers, permission failures and map dependencies. Start
continuous location and local voice only after the user starts navigation.
Leaving the map must preserve an active service-owned trip. Stop explicitly
or when the native core reports arrival. Neither preview nor guidance automatically
opens another app. The explicit public-station action below is available only
before guidance.

BUC-MAP22-23-DIRECT: search a unique pin or select Directions -> calculate
from a fresh fix -> inspect the line and estimate on the map -> start ->
follow native progress -> end. Verify ambiguous results, denied or cancelled
location, missing maps, stale requests and returning to active guidance.

B-BR-MAP22-04: Tapping Directions starts a search for a suitable recent
foreground map fix or device fix. If neither is available, await an accurate
fix from the permitted enabled providers for a bounded interval. Use neither
an expired position nor the camera center as an automatic origin. Automatic
planning still requires the user to start guidance explicitly.

BUC-MAP22-STATION-ORIGIN: tap Directions on a station card with a recent map
fix -> see the route preview without editing the origin. Verify fused and
network fallback, expired and inaccurate fixes, and cancellation before a fix.

### Tolls on the planned route

B-BR-MAP-ROUTE-TOLL-01. A finished preview lists the tolls on the way and their
total for one vehicle class, matched on the device (B-BR-ROAD-03 and 04 in
[road costs](../road-costs.md)). The class is remembered on the device. The
total says how many tolls have no price, are charged by distance or are not
confirmed. Weekend prices apply when today is Saturday or Sunday.

- The route card shows one line with the total; it opens the full list. The
  route editor shows the same list under the estimate. With no toll in the list
  the card says "Sem pedágio na rota"; the full list keeps the longer sentence,
  which says that only known tolls count.
- Fuel is added only when a vehicle has a saved consumption and its city has an
  ANP price; vehicle, consumption, price, city and week are shown.
- "Lançar despesa" opens the ledger form in the `TOLLS` category with the
  total filled in. Nothing is saved until the person confirms.
- The route goes to the trip calculator in memory. It is not written to
  storage, to the navigation address or to a request.
- Without a toll list the section says so; it never reads as "no tolls".
- Tests: `FindRouteTollsUseCaseTest`, `EstimateRouteFuelUseCaseTest`,
  `RouteTollsViewModelTest`, `RoadTollStringsTest`.

### Android station directions

B-BR-MAP-ROUTE-01. A driver selects a pin and taps Directions. Start the
native preview for that pin. In parallel with the location request, allow
one bounded, cancellable public map assertion read around the station for
the selected source. Use an entrance only for the same station UUID in a
complete, active response with one unambiguous reviewed entrance inside the
station viewport. On slow or unavailable networks, missing data or conflicting
entrances, keep the station reference and flag approximate access. No user
location, personal route or trip information belongs in this request.

B-BR-MAP-ROUTE-02. Show travel time and route length only for a valid native
result. Keep manual origin selection available without GPS. Missing regional
data must allow a download or a different navigator. Only the driver can open
another maps app for the public station. Send only the destination through
the system geo handler. If no handler is available, offer a separate explicit
browser action. Never send the origin, stops, search input or private trips.

B-BR-MAP-ROUTE-03. "Manobras" opens the numbered turns in the same sheet before
and during guidance, starting at the first turn. Nothing on the route card can
push them out of sight. Closing the sheet keeps the preview, and a new route
closes the turns of the old one. Test: `MapRouteOverlayInstrumentedTest`.

B-BR-MAP-ROUTE-04. Every "go to this station" action outside the map starts
from the station position, found by its CNPJ: first the directory records kept
on the device, in any scope, then the server within 5 seconds. This covers
"Ir até o posto" on Explorar, "Mais barato perto de mim" in the station list
and "Rota e ir" on the station page, also without internet. Only a pin tier
counts as a position, and two different stations with one CNPJ give none.
Without a position the planner says that no exact position was found, opens in
full with the address search first, and says when the search finds nothing. It
never picks a search result by itself.
Tests: `FindStationPinUseCaseTest`, `ResolveStationByCnpjUseCaseTest`,
`DirectoryStationRoomCacheTest`, `HomeViewModelTest`, `StationsViewModelTest`,
`StationPageViewModelTest`, `NativeRouteViewModelTest`,
`RouteSearchSectionInstrumentedTest`.

BUC-MAP-ROUTE. Select A, then B before A resolves. Verify B is the only route
target. With location denied, use a manual origin or open another navigator.
Return to the map and verify the destination and preview are still present.

### B-BR-NAV-08 · Distinguish places that share a name

When the offline index supplies a locality, show it with the street or place
both in the choices and on the selected route point. Keep the SDK order.
Do not choose silently or infer a locality from the last map position. A
missing locality must leave the original name usable.

#### BUC-NAV-11 · Pick the intended street offline

With two streets of the same name in different localities, choose the second
one and verify the label and point belong together. After restarting in
airplane mode, confirm the rendered center before and after visiting
Downloads. Require a street near the expected center and select it by the
complete label in the route sheet. A different city is not a substitute.

### B-BR-NAV-09 · Recover a slow offline lookup

The pinned search engine can end normally with partial results after its
eight-second soft deadline. Elapsed time alone does not prove truncation.
For a slow result below the SDK's 30-place limit, allow one further local
lookup with the same text and reference point if at least eight seconds
remain before 28 seconds total. Reserve the last two seconds of the existing
30-second UI deadline for delivery. Never extend that deadline or require
network access. Return one completed snapshot in SDK order. Keep the first
if the second cannot start, stalls or returns fewer options. A cancellation
or replacement makes all earlier callbacks ineligible.

Publishing a downloaded map takes the installed ones away for a moment. A
lookup running then would end with little or nothing, so its results are
discarded and it runs once more when the maps are back. If the second lookup
was running, return the first result. If the maps do not come back, the
30-second deadline reports the failure; never report that nothing was found.

#### BUC-NAV-12 · Keep the local street available after a cold start

Check a first snapshot with one distant result after 9.6 seconds, followed
by a snapshot with a nearby namesake. Check refusal, late signals, timeout,
cancellation and fast distant-only queries independently. Preserve the
airplane-mode journey, local street assertion and explicit user selection.

## Native iOS MapKit guidance

A reviewed pin or eligible Apple place can open a MapKit driving preview with an explicit origin or a requested fresh fix. The app uses the provider's route and maneuver text. After Start, guidance admits finite fixes at up to 50 m accuracy and a monotonic age of up to 15 seconds. Three distinct admitted fixes beyond the greater of 30 m and twice the reported accuracy trigger a reroute. Automatic reroutes back off: the next one waits 15 seconds, doubling up to 2 minutes while they keep coming within 3 minutes; the person's explicit retry is immediate. A result received more than 60 seconds after rerouting began is refused and the screen offers recovery. Arrival requires two fixes at 25 m accuracy or better, with both the remaining route distance and the fix-to-endpoint distance at 20 m or less.

When-In-Use authorization starts the active location session with the system indicator. The app can continue that session on the lock screen and ducks audio while speaking through a local app-language voice. Text maneuvers remain available when voice is unavailable. Arrival, explicit stop, permission loss, logout, deletion or origin change release resources. Apple Maps is the explicit driving and offline map handoff. Abastevo regional map packages depend on the Android map engine. Physical-device acceptance covers voice, permission changes, background updates and the Apple Maps handoff.

### Home vehicle route handoff

B-BR-MAP22-HOME: preserve the selected public station point through map startup,
permission denial and screen restoration, even before there is an origin. A
point from the Home estimate is not a verified map selection and cannot enable
external navigation. Ask for a manual origin when a fresh fix is unavailable.
For an address alone show the destination query until the driver picks a match.
Never save a private trip handoff.

On the iPhone the plan offered after an interruption belongs to the person.
Starting any personal trip, a handoff from Home included, replaces the plan
of the older one, and ending it leaves nothing to offer. Whether a trip may
open another maps app does not matter here. A company trip never saves that
plan, never erases it and never offers it as its own.

B-BR-MAP22-PRIVATE: a company address stays in memory while the driver picks
its match. It survives a rotation, also while the map is still starting. It
is never written to a saved state, which only learns that something private
was open. After process death the address is gone on purpose: close the
planner and the route card instead of reopening them empty or on an older
personal route.

BUC-MAP-ROUTE-HOME (iPhone). Tap the station on the tank estimate, background
the app while the directory or the entrance is loading, then resume without
location access. Keep the station and offer manual origin selection. Restore
only a matching public offer in the same account, API origin, city and survey
week. The scene keeps an opaque comparison key, never a route, origin, stops
or search text. A restored offer requires a new action before requesting GPS.
Closing the preview or switching owners discards the handoff.

## Android vehicle marker and dynamic instructions

B-BR-MAP23-05. Render a single original three-dimensional car on the map's
own directional position layer. The native renderer owns projection, heading,
occlusion and transitions between overview, follow and north-up. A position
without direction retains the engine's point. Never pin a second car to the
screen. The directional marker also applies to explicit position following
outside guidance. The map SDK, notices and source offer remain intact.

B-BR-MAP23-06. Use the active offline street geometry for the Abastevo
navigator. Keep CoMaps responsible for legal turns, avoidances, rerouting
and arrival. Match in memory. Never substitute a projected point for the
input position when detecting a departure. Use only fresh, plausible progress
for the progress bar. Keep travel estimates independent of live traffic.
When GPS is poor or silent, or the route changes, remove stale maneuvers,
suspend speech and reopen the updated directions only on explicit request.

BUC-MAP23-VEHICLE. Plan offline, choose Start, see the next instruction,
street, duration, distance and estimated arrival. Tap the instruction for
steps, mute, pan away, inspect the overview, recenter, leave the route and
rejoin it. Lose GPS, receive a new fix, then stop. There must be no leftover
voice, cached turn list or route geometry from the previous trip.

B-BR-MAP22-ALT. Only compare after an explicit request in the planner. Add one
avoidance to the current choice, keeping every previous restriction and stop.
Show the previous estimate alongside the active option. Rank only complete
offline previews by time then length. Never infer that a requested avoidance
guarantees free passage. A failed comparison offers the original request for
a fresh build. Do not let a prior preview start a different route.
The added avoidance belongs to the comparison, not to the driver: never save
it, and drop it when the comparison ends, also when both routes are ready.
Only a tap on a restriction chip changes the driver's choice, starting from
the restrictions shown on screen. A plan that the driver saves by name keeps
the restrictions of the route on screen.

B-BR-MAP22-STOP. Cancel in the planner ends the calculation, not the plan:
origin, destination and stops stay, also for a company address. During a
comparison it brings back the route that was ready. Closing the planner only
stops the calculation and starts no other. Dismissing the route on the map is
what discards a company address or a trip. A trip is also discarded when the
map screen closes.

B-BR-MAP23-07. Suspend the ETA, matched-road flag and both turns together
when the provider goes quiet, the sample is unreliable or a route is being
replaced. Ignore callbacks from a listener after its trip ends. On recovery
show only fresh directions. The first good sample after the interruption
speaks its own announcement, because the engine creates it from that position
and gives it only once (B-BR-NAV-04 in `maps/engine/ROUTING.md`). Announce
nothing during the interruption.
Keep Stop and voice controls available throughout the interruption.

B-BR-MAP23-08. Identify the CoMaps engine separately from OpenStreetMap
contributors and ODbL data. Make the upstream notice and a copyable,
revision-specific source reference available offline in Settings → About.
Opening the credits never sends a location or launches a web request.

BUC-MAP23-CREDITS. In airplane mode open the credits, read the packaged
copyright notice, inspect the engine source reference and dismiss at double
font size. The map and its actions remain usable in all eight languages.

B-BR-MAP23-09. On short, wide displays keep maneuvers and Stop together at
the leading edge. Reserve the rest of the safe viewport for the moving map,
excluding camera actions. Respect layout direction, cutouts and the native
minimum rectangle of 100 pixels per side. Never pass inverted, empty or
partially measured bounds during a rotation to the renderer.

BUC-MAP23-WIDE. Rotate a running trip at large font size, inspect the turn,
mute, recenter and stop. The car belongs in the unobstructed area. Return
to portrait, keeping the current trip and a reachable Stop control.

When the free strip is too small even after measurement (split screen or
large font), restore the current safe full rectangle instead of retaining
the previous orientation's frame. Wait for measurement and never submit
a rectangle smaller than the native minimum.
