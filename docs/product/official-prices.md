# Official price browsing

> **Contract document.** Defines how the ANP Fuel Prices app behaves from the user's perspective.
> Implementation follows this document and [AGENTS.md](../../AGENTS.md).
> In case of conflict, this document and agent core principles prevail.

## Product vision

The user opens the app to **discover official ANP fuel prices** for their city (or any Brazilian municipality), compare products, and optionally see per-station prices — **without an account, without a backend, and without real-time data** (ANP publishes weekly surveys).

All processing happens on the device. The app is a **reader and local index** of public ANP spreadsheets.

---

## Actors

| Actor | Description |
|-------|-------------|
| **End User** | Brazilian consumer or driver looking up fuel prices |
| **System** | Background sync (WorkManager), local database, parsers |
| **ANP (external)** | Publishes weekly XLSX files on gov.br — not controlled by the app |

There is **no authentication** in v1. The End User is anonymous; preferences are stored locally only.

---

## User goals

1. See **current-week average prices** for fuels in my city.
2. **Search** any municipality by name or browse by state.
3. Know **when data was last updated** and whether I am offline.
4. Optionally see **cheapest stations** near my selected city.
5. Optionally see **price history** for my city over past weeks.
6. Trust that data comes from **official ANP sources**.
7. Track **estimated tank fill cost** per registered vehicle on home (UC-011).
8. Get **local alerts** when fuel price drops vs the previous survey week (UC-014).
9. **Skip manual city selection** on first launch by optionally sharing device location (UC-012).
10. **Navigate to a gas station** in Maps or Waze from the station list (UC-013).
11. **Reach the cheapest station near me with one tap** instead of comparing every row (UC-015).

---

## Core user journey

```mermaid
flowchart LR
    A[Launch app] --> B{Active week set?}
    B -->|No| C[Onboarding]
    B -->|Yes| D{Data synced?}
    C --> W[City question]
    C --> S[Newest survey downloads meanwhile]
    W --> D
    S --> D
    D -->|No| C
    D -->|Yes| E[Home]
    E --> F[Select location]
    F --> G[View fuel prices]
    G -->|Tap fuel card| I[Station list for that fuel]
    G -->|View full price details| P[Fuel averages detail]
    P -->|Tap fuel row| I
    I --> J[Done / history / settings]
    P --> J
```

### Journey steps (business language)

1. **Launch** — App checks `activeSurveyWeek` preference and local database for imported `SurveyWeek` records (BR-018, BR-019).
2. **Onboarding (first run)** — The first page offers a direct route to weekly ANP prices and city selection without an account. The optional tour explains station discovery on the map, offline averages, honest community contributions, the optional Premium vehicle limit and the city question. **Skip** jumps to the final page. Both entry points lead to one setup step that asks only for the city ([first setup](#first-setup-one-question-b-br-first-01)). A completed onboarding is never reset by a tour update.
3. **Week selection** — The newest week is already chosen on the first run (BR-020). The driver can change it there or later, from the gov.br catalog; optional operational notes shown per week block.
4. **Sync** — Targeted download/import for the selected week only (UC-001 scoped); progress visible. On the first run it happens beside the city question.
5. **Home** — Show selected city (or prompt to select), **active week chip** (tap to change week), prices per `FuelProduct` with vector icons, and tank fill cost cards (UC-011).
6. **Location selection** — User picks state + municipality, **searches nationally** by name (IBGE catalog + FTS, UC-004), or **uses device location** once after onboarding (UC-012). The first field of the picker takes a city or a state: a city found there is chosen in one tap, without opening its state.
7. **Fuel detail** — Tapping a fuel card on Home opens the **station list for that fuel directly** (UC-007) — one tap, no intermediate fuel selection. The min/avg/max averages view remains one tap away via **View full price details** (UC-005); from there, tapping a fuel row also opens its station list. On the station list, **Cheapest near me** (UC-015) recommends the cheapest station close to the user — within a configurable search radius (Settings) — and opens Maps on it.
8. **Vehicles** — Register cars with tank size and fuel type; choose cheapest or specific station for cost estimates (UC-010).
9. **Settings** — Language, sync preferences, storage management, data attribution, week picker shortcut, geocoding attribution.

### First setup: one question (B-BR-FIRST-01)

Someone who has just installed a price app knows their city and has no opinion
about survey weeks. One screen asks for the city; the survey takes care of
itself and stays visible.

- The newest survey starts downloading when the step opens, with its dates on
  screen. With automatic updates off, nothing downloads until the driver picks
  a week on that same screen (BR-018).
- The driver can choose an earlier week there at any time, confirming it before
  the download (UC-009). It replaces the one in progress and becomes the active
  week (BR-019). Going back to the introduction keeps the week and the download.
- Both answers work at once: pick a city from the list, with no location
  permission, or use the device location. The download continues on the city
  list. A city chosen before the survey is ready waits for it and is then saved
  without another tap; it is never saved against a different week.
- A failed download says so on every screen that waits for it (setup, city list
  and Home), names the week and offers a retry of that same week. The answer
  already given, a tapped city or the device position held in memory, is used
  when the retry succeeds.
- Skipping stops a download in progress and opens Home. That download records
  no import and the next launch asks again. A survey already finished stays.
- Choosing the city by hand suppresses a second location prompt for the session
  (B-BR-LOC-03).

### Week picker journey (v2 — UC-009)

| Step | User action | System response |
|------|-------------|-----------------|
| 1 | Taps the **Survey week** chip, settings, or **Choose ANP week** on an empty Home | Opens week picker (full screen or bottom sheet) |
| 2 | Taps **Use latest week** | Targets the newest catalog week for sync (UC-001). For a returning driver, activates the week once one of its files is on the phone. |
| 3 | Selects historical week (e.g. `31/05–06/06/2026`) | Uses the saved week offline or requests the selected week from the catalog. |
| 4 | Sync completes | Home/prices reflect selected week; chip shows range + “Latest” badge when applicable |
| 5 | Returns later with cached week | Skips picker; chip allows one-tap week change globally |

**Rules:** BR-006, BR-018, BR-019 — default display follows `activeSurveyWeek`, not implicit “newest in DB” when preference is set.

**B-BR-WEEK-LOCAL-01 / BUC-WEEK-LOCAL-01 (UC-009).** If the ANP catalog is
unavailable, the picker offers the survey weeks saved on this device, newest
first. One of the two files is enough, except for the first week of a new
installation, which needs its averages
([B-BR-APP-SURVEY-04](#reading-the-files-of-anp)). The driver can retry the
catalog. Picking a saved date checks that the week is still there, activates
that specific week and refreshes prices without downloading a workbook. The
newest local date alone cannot establish which week ANP published most
recently. If no week is saved, keep the catalog error and retry action.

Serialize the local presence check and activation with imports. Returning
drivers keep their last readable week until a manual or scheduled choice is
ready. A concurrent activation must wait for the current completion event.

For a catalog selection, pass the chosen week and its catalog URLs to
the sync request. Change the active week as soon as one of its files is on the
device, imported now or before. A saved week becomes active although its other
file fails: that file stays pending, and the sync is partial. The selected week
must be visible before the completion event can schedule vehicle price alerts,
including when only one file was imported. The prior selection stays when
nothing of the chosen week is saved and nothing arrives, or when the download is
cancelled. Downloading a workbook for later use keeps the active week. When the
newest week was already the active one and an update stores no file, the update
failed, and the settings screen says so.

When the summary is imported and its URL has a saved checksum, successfully
importing only the outstanding station file completes the sync. This operation
does not announce another weekly import. Activating the saved week still
triggers one price evaluation ([B-BR-NOTIF-05](notifications.md#b-br-notif-05-local-alerts)).

**B-BR-WEEK-IMPORT-01 / BUC-WEEK-IMPORT-01 (UC-001, UC-007, UC-009).**
The catalog URL, survey dates and table type must match the download. Judge
the rows of each workbook against the requested week before writing prices
([B-BR-APP-SURVEY-02 and 03](#reading-the-files-of-anp)). Accept an import only
when its receipt identifies that week and table with at least one row. The two
files are independent: one that fails does not hold the other one, and the file
that was stored makes its week available. Save a checksum after its own import
is confirmed or after that file was read and refused, never for a download or a
write that stopped. On retry, a saved checksum must match that same workbook and
its locally imported dataset. A file that the connection did not bring is
remembered without a checksum: it stays pending, and its week can be told
([B-BR-APP-SURVEY-05](#reading-the-files-of-anp)). When no file of the week is on the device, the
previous selection stays.

**B-BR-WEEK-STATIONS-01 / BUC-WEEK-STATIONS-01 (UC-007).** The rows of a
station workbook say which survey it belongs to. The first and the last day of
the week are inside it, as in
[B-BR-HIST-09](../backend/anp-ingestion.md). A row outside the week or without
a day is left out, and more than 1% of such rows refuse the file, by
[B-BR-APP-SURVEY-02 and 03](#reading-the-files-of-anp); the period in the
heading of the sheet decides nothing. A row with no value in the known columns,
such as one with only borders or spaces, is not a row of the survey, between
prices or after the last one. A row with any value still needs a valid price. A
refused file leaves the averages, the station prices and their availability as
they were.

### National search journey (v2 — UC-004)

| Step | User action | System response |
|------|-------------|-----------------|
| 1 | Types ≥ 2 characters in search (BR-007) | FTS queries `municipality_catalog` (~5 570 IBGE municipalities) |
| 2 | Sees ranked results with **state abbreviation** | BR-017 tiers: exact match → prefix → fuzzy; duplicate names disambiguated |
| 3 | Selects city with no ANP data this week | UC-005 empty state (BR-010), not an error |
| 4 | Works offline | Local FTS only (BR-004); no network required after catalog seed |

**Examples (Appendix A2):** `"san paolo"` → São Paulo (SP); `"Bom Jesus"` → multiple states listed.

---

## Application states (user-visible)

The app exposes a single **DataReadiness** state derived from local storage:

| State | User sees | Transitions to |
|-------|-----------|----------------|
| `EMPTY` | Onboarding: "No data yet. Connect to download ANP tables." | `SYNCING` (first sync started) |
| `SYNCING` | Progress indicator with stage (discover / download / import) | `READY`, `PARTIAL`, or `ERROR` |
| `PARTIAL` | Prices available but station detail missing or sync incomplete | `READY` or `SYNCING` |
| `READY` | Full home experience for latest `SurveyWeek` | `SYNCING` (refresh), `STALE` (time-based) |
| `STALE` | Cached data shown + banner "Data may be outdated" | `SYNCING`, `READY` |
| `ERROR` | Error screen with retry; cached data still shown if any (BR-004) | `SYNCING` |

**Rule:** The UI never blocks reading cached data when sync fails (BR-004, BR-011).

---

## SyncJob state machine

Owned by the **Domain Layer**. UI only observes and displays.

```mermaid
stateDiagram-v2
    [*] --> IDLE
    IDLE --> DISCOVERING: trigger sync
    DISCOVERING --> DOWNLOADING: new files found
    DISCOVERING --> COMPLETED: nothing new
    DOWNLOADING --> PARSING: file saved
    PARSING --> IMPORTING: rows validated
    IMPORTING --> COMPLETED: success
    DISCOVERING --> FAILED: network/scrape error
    DOWNLOADING --> FAILED: download error
    PARSING --> FAILED: parse error
    IMPORTING --> FAILED: db error
    FAILED --> IDLE: acknowledged / retry
    COMPLETED --> IDLE: idle
```

| Transition | Trigger | Allowed actor |
|------------|---------|---------------|
| IDLE → DISCOVERING | Manual refresh, periodic WorkManager, first launch | User, System |
| DISCOVERING → DOWNLOADING | New `PriceTable` URL not in local catalog | System |
| DOWNLOADING → PARSING | File checksum/size validated | System |
| PARSING → IMPORTING | BR-001, BR-002 pass | System |
| * → FAILED | Unrecoverable error after retries | System |
| FAILED → IDLE | User taps Retry or auto-backoff elapsed | User, System |

Terminal states per run: `COMPLETED`, `FAILED`. A new sync starts a new run from `IDLE`.

---

## Reading the files of ANP

The app reads the two workbooks of a week by itself. A strange file never
replaces good data: it is refused as a whole, nothing of it is stored, and the
weeks on the phone stay as they are.

- **B-BR-APP-SURVEY-01.** A column is found by its exact name, from the
  [shared names](../architecture/data-sources.md#shared-names), and never by its
  position. The order of the columns, unknown columns and the row of the header
  change nothing. A file is refused when a needed column has no known name, or
  when two columns carry a name of the same one. In the summary, the state and
  the city are needed too.
- **B-BR-APP-SURVEY-02.** A row is left out when something of it is not certain:
  - a fuel, unit or state with an unknown name, or a fuel name that fits two;
  - a price that is missing or impossible for its fuel, by the limits of the
    shared names;
  - in the summary, a minimum above the average, or a maximum below it;
  - a day outside the week that was asked for, or no day;
  - no city, or a CNPJ whose check digits do not fit after the zeros lost at the
    start are given back. The letters of a CNPJ are kept.

  Case, accents and repeated spaces of a name change nothing. A deviation or a
  minimum that cannot be read is only absent.
- **B-BR-APP-SURVEY-03.** A few such rows are mistakes of the file. More than 1%
  of the rows, or more than half of them outside the week, refuse the file. A
  fuel with a new name does not count while every known fuel keeps its usual
  size: at least 80% of the rows that it has in the last stored week, for the
  fuels with 100 rows or more. Without a stored week, each of the seven fuels
  must be in the file. If a fuel shrinks, the new name may be its own, and its
  rows count. The averages and the stations are two files, each judged alone and
  stored whole or not at all.

- **B-BR-APP-SURVEY-04.** A week needs only one of its two files. The week
  picker says which one it has, and a file that ANP publishes later is downloaded
  by itself. An update brings the newest averages and the newest stations that
  ANP lists, also when they are of two weeks; without the prices by station, only
  the averages. The averages and the stations each show the newest week that has
  them, with its dates: when the newest averages have no stations yet, the list
  keeps the last stations and says so. An older week that the driver chose stays.
  A chosen week that has only its stations opens the home screen too, with the
  last averages. When the driver left the prices by station out, a week that has
  only them brings nothing, so it does not replace the week chosen before, and
  its download says so.
  The first week of a new installation has averages, because the first screen
  shows them.
- **B-BR-APP-SURVEY-05.** The last good week stays on the screen with its dates,
  and the dates are always the ones of the prices below them, also in the week
  chip and on the map. When the averages of a newer week could not be downloaded
  or used, or only its stations came, the home screen says in one sentence what
  happened and which week is shown, also when nothing of the newer week came and
  the chosen week did not change. It says nothing while the file is on its way
  or when the driver went back to an older week. With the automatic update on, a
  refused summary is asked for again at every start of the app and once a day; a
  refused station file only when the driver updates by hand. A file that stopped
  in the middle, because the app was closed or the phone had no space, was not
  refused and is still to come.
- **B-BR-APP-SURVEY-06.** The file of a week is the one that the ANP page links
  under its dates, whatever its name, inside the survey folder. The text of the
  link and the name of the file say which of the two files it is; a link that
  says neither is left out, and nothing outside that folder is asked for. One
  name decides something: a file with the dates of a week that shares no day with
  the heading is not taken, because some sections also link files of past weeks
  ([B-BR-ANP-DATE-01](../architecture/data-sources.md#discovery-strategy-for-syncjob)). When
  the page answers 404 or 410, and only then, the app reads the same page below
  the second root of the
  [contract](../../contracts/testdata/anp-source/source-v1.json), and stays there
  while that page has the files of a week.
- **B-BR-APP-SURVEY-07.** When the averages of the newest week cannot be used and
  the server has published that same week, the home screen also shows the
  averages that the server works out from the station prices of ANP, one per fuel
  of the city. They come above the last good week, under their dates and the
  sentence "Average worked out by Abastevo from ANP's prices by station", and
  each card has the tag of its source. They are not stored, and they enter no
  history, alert or cost. Without an answer, only the last good week is shown.

The names, the limits and the reason codes are the ones of the server. Both apps
prove them with the files of `contracts/testdata/anp-source/cases/app-cases-v1.json`
and the pages of `contracts/testdata/anp-source/listing-v1.json`.

---

## User preferences (local)

Stored on device only. No cloud sync in v1.

| Preference | Type | Default | Business rule |
|------------|------|---------|---------------|
| `preferredState` | `BrazilianState?` | null | BR-012 |
| `preferredMunicipality` | string? | null | BR-012 |
| `preferredFuelProduct` | `FuelProduct?` | null | Highlights on home |
| `locale` | BCP 47 (`en`, `pt-BR`) | system default | i18n rule |
| `syncStationDetail` | boolean | `true` | BR-008 |
| `autoDownloadLatestWeek` | boolean | `true` | BR-020 |
| `stationDetailRetentionWeeks` | int | `12` | BR-013 |
| `autoSyncOnWifi` | boolean | `true` | BR-014 |
| `showPriceHistory` | boolean | `true` | UC-006 |
| `activeSurveyWeek` | `SurveyWeek?` | null | BR-018, BR-019, UC-009 |
| `locationPromptCompleted` | boolean | `false` | UC-012 — show GPS prompt only once |
| `vehicles` | list of `Vehicle` | empty | UC-010, stored in Room (not cloud) |

---

## Feature scope by version

### v1 — MVP (must implement)

- First sync + manual refresh
- Home with municipality averages (latest week)
- Search city (FTS) + filter by state
- Fuel product list with avg/min/max
- Offline read + sync status banner
- Settings: language, data attribution, clear cache
- i18n: `en` + `pt-BR`

### v1.1 — Enhanced

- Station-level prices (included in sync by default; optional opt-out in Settings)
- Price history chart per fuel (last N weeks)
- Compare two `SurveyWeek`s side by side

### v2 — Week picker, national search, polish (shipped v2.0.0)

- **Survey week selection** before sync (UC-009) — gov.br catalog parity, historical weeks on demand
- **National municipality search** — IBGE baseline catalog + FTS ranking (BR-016, BR-017)
- **Edge-to-edge safe areas** — `AnpScaffold` on all screens (Phase 13)
- **Fuel product vector icons** — per-fuel MDI icons with accessible labels (Phase 14)
- Active week chip on app bars; week picker bottom sheet for returning users

### v3 — Vehicles, geolocation, navigation, alerts (shipped v3.0.0)

- **Tank fill cost on home** (UC-011) — per-vehicle estimate below survey week label
- **Vehicle profiles** (UC-010) — up to 3 vehicles, one `FuelProduct` each
- **Optional device location** (UC-012) — Nominatim reverse geocode after first sync
- **Station navigation** (UC-013) — open Maps/Waze from station list
- **Local price drop notifications** (UC-014) — after weekly sync, no backend

### v3.2 — Nearest best-price station (unreleased)

- **Find nearest best-price station** (UC-015) — one-tap recommendation from the station list using device location plus Nominatim forward geocoding of the cheapest candidates, inside a user-configured search radius (3/5/10/15 km, BR-028)

### Out of scope (v1)

- User accounts / login
- Real-time prices
- Backend API
- Server-side push notifications

---

## Use case index



| ID | Name | Actor | Doc |
|----|------|-------|-----|
| UC-001 | Sync price tables | User, System | uc-001-sync-price-tables.md |
| UC-002 | Onboarding and first launch | User | uc-002-onboarding.md |
| UC-003 | Select location (state + city) | User | uc-003-select-location.md |
| UC-004 | Search municipality | User | uc-004-search-municipality.md |
| UC-005 | View municipality fuel prices | User | uc-005-view-municipality-prices.md |
| UC-006 | View price history | User | uc-006-view-price-history.md |
| UC-007 | View station prices | User | uc-007-view-station-prices.md |
| UC-008 | Manage settings and storage | User | uc-008-manage-settings.md |
| UC-009 | Select survey week | User | uc-009-select-survey-week.md |
| UC-010 | Manage vehicles | User | uc-010-manage-vehicles.md |
| UC-011 | Estimate tank fill cost | User | uc-011-estimate-tank-fill-cost.md |
| UC-012 | Resolve location from device | User | uc-012-resolve-location-from-device.md |
| UC-013 | Navigate to station | User | uc-013-navigate-to-station.md |
| UC-014 | Fuel price drop alerts | User, System | uc-014-fuel-price-drop-alerts.md |
| UC-015 | Find nearest best-price station | User | uc-015-find-nearest-best-price-station.md |

---

## Business rules catalog (user-facing)

Rules referenced by use cases. Full list maintained in [glossary.md](glossary.md).

| ID | Summary |
|----|---------|
| BR-001 | Valid `SurveyWeek` date range (≤ 7 days) |
| BR-002 | Normalize ANP product labels to `FuelProduct` |
| BR-003 | One price for each week: a corrected ANP file replaces the values of its week, and no import deletes one |
| BR-004 | Offline read always serves cache + status indicator |
| BR-005 | Prices require ≥ 1 imported `SurveyWeek`; the search for a place does not |
| BR-006 | Default displayed week = most recent successfully imported |
| BR-007 | City search requires ≥ 2 characters |
| BR-008 | Station detail syncs by default; opt-out or on-demand when disabled |
| BR-009 | ANP data attribution visible on every price screen |
| BR-010 | Empty municipality yields empty state, not an error |
| BR-011 | Sync failure must not delete existing local data |
| BR-012 | Preferred location persists across sessions |
| BR-013 | Station detail retention follows rolling window preference |
| BR-014 | Background sync respects Wi‑Fi-only preference |
| BR-015 | Only one active `SyncJob` at a time |
| BR-016 | Municipality catalog completeness (IBGE baseline) |
| BR-017 | Intelligent search ranking tiers |
| BR-018 | Week selection required before sync when auto-download latest is disabled |
| BR-019 | Active survey week overrides default-latest display |
| BR-020 | Newest survey by default, on the first run and in automatic updates |
| BR-021 | Nominatim reverse geocode compliance (rate limit, cache, attribution) |
| BR-022 | One `FuelProduct` per `Vehicle` |
| BR-023 | Tank fill cost and alert price resolution (station → average fallback) |
| BR-024 | Multiple vehicle tank cost cards on home with stable layout |
| BR-025 | Price drop alerts only when price decreases vs previous week |
| BR-026 | Normalized station address for external map navigation |
| BR-027 | Maximum three registered vehicles |
| BR-028 | Nearest best-price station (price band + device distance) |

---

## Domain events (user-triggered)

| Event | Triggered by | Payload |
|-------|--------------|---------|
| `CitySelected` | UC-003, UC-004 | municipality, state, surveyWeekId |
| `FuelProductSelected` | UC-005, UC-007 | fuelProduct, municipality, state |
| `SyncRequested` | UC-001 | source: `MANUAL` \| `SCHEDULED` \| `FIRST_LAUNCH` |
| `StationDetailRequested` | UC-007 | surveyWeekId, municipality, state |
| `PreferencesUpdated` | UC-008 | changed keys |
| `CacheCleared` | UC-008 | scope: `ALL` \| `STATION_DETAIL_ONLY` |
| `SurveyWeekSelected` | UC-009 | surveyWeek, selectionMode: `LATEST` \| `SPECIFIC` |
| `VehicleRegistered` | UC-010 | vehicleId, displayName, fuelProduct |
| `VehicleUpdated` | UC-010 | vehicleId, changed fields |
| `VehicleRemoved` | UC-010 | vehicleId |
| `PriceDropAlertConfigured` | UC-014 | vehicleId, enabled, alertPriceSource |
| `DeviceLocationResolved` | UC-012 | state, municipality |
| `StationNavigationRequested` | UC-013, UC-015 | cnpj, stationNavigationQuery |

---

## Error handling (user experience)

All errors use a **structured error model** in Application layer; UI maps to i18n strings.

| Code | User message (i18n key) | Recovery |
|------|-------------------------|----------|
| `SYNC_NETWORK_ERROR` | `error_sync_network` | Retry button |
| `SYNC_PARSE_ERROR` | `error_sync_parse` | Retry; log for support |
| `SYNC_NO_NEW_DATA` | `info_sync_up_to_date` | Informational, not failure |
| `SEARCH_NO_RESULTS` | `error_search_no_results` | Widen search / pick state |
| `STATION_DETAIL_NOT_SYNCED` | `error_station_detail_missing` | Offer download (UC-007) |
| `STORAGE_FULL` | `error_storage_full` | Link to settings (UC-008) |

---

## Data freshness rules

| Condition | UI behavior |
|-----------|-------------|
| Latest week imported < 8 days ago | Show week range only (normal) |
| Latest week imported ≥ 8 days ago | Show `STALE` banner + refresh CTA |
| No network + cache exists | Show offline banner (BR-004) |
| No network + no cache | Show onboarding/sync required |

ANP typically publishes weekly; the 8-day threshold allows for publication delay.

**B-BR-SYNC-FEEDBACK-01 — manual sync always resolves visibly (Home).**

| Manual sync result | UI behavior |
|--------------------|-------------|
| Running | CTA disabled with "Sincronizando…"; the screen stays responsive (download, parsing and import run off the main thread) |
| `NO_NEW_DATA`, or `SUCCESS`/`PARTIAL` while the newest ANP week is still ≥ 8 days old | The week is verified: the `STALE` banner and the sync CTA disappear. A transient confirmation ("Verificado em … — ANP ainda não publicou semana nova…") shows once and dismisses itself; nothing stays on screen. The week chip keeps "Última disponível" |
| `SUCCESS`/`PARTIAL` with a fresh week | Transient "Sincronização concluída"; normal home, no banner |
| `FAILED`, network error or refused sync | Inline sync error under the CTA with retry; cached prices stay visible (never replaced by a full-screen error) |

The verification is global per survey week and only applies when the
displayed week is the newest imported week.

**B-BR-HOME-SAVINGS-01 — the city's price difference in reais (Home).**

Explorar answers "does choosing the station matter here?" before asking for an
account or a vehicle. Both lines come from the displayed city and week.

| Line | Rule |
|------|------|
| Difference | (municipal average − lowest surveyed price) × 50 L, for regular gasoline. Ethanol, Diesel S10 and Diesel S500 stand in, in that order, when the previous fuel has no usable sample. CNG and LPG never appear |
| Ethanol ratio | Average ethanol ÷ average regular gasoline against the 70% reference, the same relation the public site states (B-BR-SEO-12). The whole percent never rounds across 70%. The simulator labels it as a general reference and, when the active vehicle has both consumptions, answers with that car instead ([B-BR-ROAD-07](road-costs.md)) |

- Each fuel needs at least 5 surveyed stations, a positive price and a lowest
  price below the average. Otherwise the line is absent; there is no estimate.
- The card names the survey week. The simulator asks for a pump check. It
  states a difference in the sample, never a saving already made.
- The button opens the station list of that fuel, lowest price first.
- With a registered vehicle, the tank card stays first and this one follows.
- Share sends the public figures with the city, the ANP week and its
  canonical city link, falling back to Google Play without a city. Neither
  the image nor the message includes the account, GPS, vehicle or driver inputs.

---

## Privacy and compliance

- **No account or cloud sync** — preferences and vehicles stored on device only.
- **Optional device location** (UC-012) — one-shot GPS for municipality resolution; coordinates not persisted.
- **Nominatim** — reverse (UC-012) and forward (UC-015) geocode calls subject to OSM usage policy; results cached locally (BR-021). UC-015 sends candidate station addresses (public ANP data) and uses device coordinates only to pick the nearest station — coordinates are not stored.
- **Local notifications** (UC-014) — generated on device after sync; no push backend.
- CNPJ and station addresses are **public ANP data** — display as-is, no masking required.
- No analytics SDK without explicit future ADR.
- LGPD: location and notifications require transparent disclosure in privacy policy and runtime permission prompts.

---

## Implementation checklist

Before coding a feature:

- [ ] Use case document exists and is approved
- [ ] Business rules referenced are listed in glossary
- [ ] Domain events identified
- [ ] State machine transitions validated (if applicable)
- [ ] i18n keys listed for all user-visible strings
- [ ] Unit tests written (GIVEN/WHEN/THEN) for domain rules
- [ ] Empty, loading, error UI states defined

## B-BR-HOME-SAVINGS-02 / BUC-HOME-SAVINGS-02 — Compare a detour

Keep the difference, volume, fuel, sample basis, ANP week, share and station
list on the compact face. Open a scrollable comparison for the pump reminder,
ethanol parity and a free, offline simulation. Seed the two editable prices
from the same survey. A matching vehicle can supply tank capacity as a shortcut,
never measured consumption. The driver supplies actual km/L and extra round-trip
road distance. Do not infer either from GPS or straight-line distance.

Compare equal litres of the same product and payment condition. Round each fill
and the extra fuel (extra km × alternative BRL/L ÷ km/L) half up to cents.
Show the signed difference after fuel, including loss and tie. No recommendation
with invalid input. Exclude time, tolls and any guarantee about today's prices.
Use the same rule on the web. Never include private inputs in public links.

## B-BR-HOME-SAVINGS-03 / BUC-HOME-SAVINGS-03 — Personal discounts

In the ANP station list, a free optional local comparison uses the loaded
survey rows for one liquid fuel. It assumes the payment method selected by
the driver for the simulation. Check eligibility and today's price at the
pump. Never change the source row or mix in community prices. No discount,
payment selection or route estimate enters a public price, report, share,
analytics event or backup. Saved offers are device preferences, available
without an account and removable by the driver.

Enter integer centavos per litre or a percentage with up to two decimals,
for a full station identity or an exact trimmed case-insensitive brand, a
fuel, payment method and inclusive local expiry date. ANP labels BRANCA
and BANDEIRA BRANCA identify independent sellers. Suppress the brand
option for these labels and ignore previously saved brand offers for them.
A discount attached to the individual station still applies. An undated quote
cannot win. Display collection dates even when sorting by savings. Invalid,
expired or nonmatching offers do not apply. Round the final price per litre
half up to centavos and use the lowest positive result without stacking.
A reduction leaving zero or less is invalid for a pump-price comparison.

Use the same reference, volume, actual efficiency and payment condition
for all stations, plus the round-trip detour the driver enters separately
for each. Compare with B-BR-HOME-SAVINGS-02, including negative results.
Order comparable rows by descending net savings, then most recent survey
date and stable station identity. Keep incomplete rows visible after these
without inventing zero detours, ordered by what the driver would pay per
litre: the personal price when there is one, otherwise the posted price, with
undated quotes last. Show both posted and personal prices. Name a loss after
the detour as more expensive, with its positive amount, never as a saving.

What was typed stays while the station list exists, including after rotation
and after closing the sheet. It is kept in memory for the account that typed
it; another account starts empty. A discount belongs to one payment condition;
the detour distance belongs to the station and is the same under all of them.
Back leaves the offer editor first, then the sheet.
