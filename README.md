![Abastevo](docs/assets/brand/abastevo-readme-banner-v2.svg)

# Abastevo

Fuel prices for every Brazilian city, from the official ANP survey and from
the driver community, with the map, the route and the real cost of the trip.
Android app, website, company panel and data API.

[Website](https://abastevo.com.br) ·
[Google Play](https://play.google.com/store/apps/details?id=com.abastevo) ·
[Data API](https://abastevo.com.br/developers/) ·
[Documentation](docs/README.md)

<p align="center">
  <img src="docs/assets/app-tutorial/choose-city/05-home-with-city.png" width="190" alt="Home screen with the saving on 50 liters in São Paulo">
  <img src="docs/assets/app-tutorial/map/01-stations-on-map.png" width="190" alt="Map of stations in Sorriso">
  <img src="docs/assets/app-tutorial/map/05-route-preview.png" width="190" alt="Route to a station with its time, distance and tolls">
  <img src="docs/assets/app-tutorial/map/08-ev-charger-sheet.png" width="190" alt="Details of a charging point">
</p>
<p align="center">
  <img src="docs/assets/app-tutorial/contribute-price/07-type-price-and-send.png" width="190" alt="Checking the prices read from a photo of the station board">
  <img src="docs/assets/app-tutorial/vehicles/05-tank-fill-cost.png" width="190" alt="Cost to fill the tank of a vehicle">
  <img src="docs/assets/app-tutorial/driver-hub/01-driver-hub.png" width="190" alt="Driver hub with fuelings, charging, shifts and earnings">
  <img src="docs/assets/app-tutorial/forum/01-forum-feed.png" width="190" alt="Abastevo forum">
</p>

## What it does

### For drivers

- **Official prices:** weekly ANP averages per municipality for gasoline,
  ethanol, diesel, CNG and LPG, always labelled with the survey week.
- **Stations:** price, brand and address, cheapest first, with fuel-quality
  and enforcement records and the route to the station.
- **Map:** stations and EV charging points, turn-by-turn directions and
  regional maps that work without internet.
- **Road costs:** tolls on the route, minimum freight and the cost of a trip,
  each value with its source and date.
- **Your vehicles:** cost to fill the tank, fueling and expense log, shifts and
  earnings, and price-drop alerts. The first vehicle is free; Premium brings up
  to three and the trip calculator.
- **Community:** photograph the station board, check the prices the app read
  and send them. Rate stations, comment and join the forum. Browsing needs no
  account, and community data always appears apart from official data.

The app speaks Portuguese, English, Spanish, French, German, Japanese, Russian
and Chinese.

### For companies

| Product | What it is | Status |
|---------|------------|--------|
| [Abastevo Empresas](https://abastevo.com.br/empresas/) | Fleet, trips, fuelings, expenses, approvals, budgets and suppliers in a private panel, with the driver's part in the app | Free pilot, on request |
| [Abastevo API](https://abastevo.com.br/developers/) | ANP prices, stations, tolls and freight for other systems | Free monthly allowance and paid plans |
| [Abastevo Revendas](https://abastevo.com.br/revendas/) | Running-cost comparison between cars, with proposals under the dealer's brand | Free comparison and a paid plan |
| [Abastevo Pauta](https://abastevo.com.br/pauta/) | Local fuel-price stories for newsrooms: graphic, text and radio script | Free preview; sales not open yet |

Abastevo is independent and not affiliated with ANP or any government body.
Payment never changes the trust of a price or the ranking of a station.

## Architecture

```mermaid
flowchart LR
  Sources[Official sources<br/>ANP, ANTT, station registry] --> Prep[Rust preparers<br/>and Go jobs]
  Prep --> DB[(PostgreSQL + PostGIS)]
  Apps[Android and iOS apps] -->|signed writes, public reads| API[Go API and worker]
  Panels[Company panel and backoffice] --> API
  Clients[Data API customers] --> API
  API --> DB
  API --> S3[(Private S3 media)]
  DB --> Portal[Static portal generator]
  Portal --> Web[abastevo.com.br<br/>site and price pages]
```

- **Android** (`app`, `application`, `domain`, `data`, `maps/engine`): Kotlin,
  Jetpack Compose, Room, Hilt, WorkManager, native CoMaps-derived map engine.
- **iOS** (`iosApp`): SwiftUI and MapKit, for iPhone and iPad.
- **Backend** (`backend`): Go modular monolith (chi, pgx, sqlc, slog) with
  PostgreSQL/PostGIS, private S3 media and a job queue in the database.
- **Web:** `landing` (site and tools), `business-web` (company panel),
  `admin-web` (backoffice with staff roles) and `developer-web` (API portal),
  all static builds.
- **Data tools** (`tools/station-prep`): Rust preparers that turn official
  files into verified batches.
- **Infrastructure** (`infra`): k3s on one VPS behind Caddy and Cloudflare. A
  deploy agent applies signed releases built from `main`, after a verified
  backup. [Capacity](docs/operations/capacity.md) records what it serves.

More in [docs/architecture/](docs/architecture/) and the agent guide in
[AGENTS.md](AGENTS.md).

## Getting started

```bash
./gradlew test                                  # Android unit tests
./gradlew :app:assembleDebug                    # debug APK
cd backend && go test ./...                     # backend unit tests
bash scripts/check-backend-fast.sh              # backend fast gate (format, vet, staticcheck, sqlc)
cd landing && npm ci && npm run build && npm test
cd business-web && npm ci && npm run build && npm test
make quick-verify                               # the change-aware gate CI runs
```

Run each line from the repository root.

Backend integration tests need a disposable PostGIS; see
[backend/README.md](backend/README.md). Local Android setup, signing and the
map engine are covered in [docs/android/](docs/android/). The iOS app needs
Xcode; see [iosApp/README.md](iosApp/README.md).

## Documentation

- [docs/README.md](docs/README.md): documentation index.
- [AGENTS.md](AGENTS.md): how to work in this repository (humans and agents).
- [ROADMAP.md](ROADMAP.md): what is planned and not done yet.
- [CONTRIBUTING.md](CONTRIBUTING.md): contribution workflow.

## Status

- The Android app is on
  [Google Play](https://play.google.com/store/apps/details?id=com.abastevo).
  Signed builds of each version are also published as
  [GitHub prereleases](https://github.com/AlexandreZanata/Abastevo/releases);
  they use another package name, so one does not update the other.
- The website, the API and the panels run at
  [abastevo.com.br](https://abastevo.com.br). Every merge to `main` that passes
  the checks is deployed there, and app changes go to Google Play.
- The iOS app builds and passes its tests in CI. It is not on the App Store yet.
- Abastevo Empresas is in a pilot; its open work is in the
  [backlog](docs/enterprise/backlog/INDEX.md).

## License and attribution

Material the owner can license is under the
[Abastevo Visible Attribution License 1.0](LICENSE). Third-party use, including
commercial use, must keep a readable credit visible during normal use:
**Abastevo** with a link to this repository and **Alexandre Zanata
(@AlexandreZanata)** with a link to the creator, plus LICENSE and the
third-party notices. Original MIT notices are kept in [LICENSES/](LICENSES/);
third-party components are listed in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).

Fuel price data is published by [ANP](https://www.gov.br/anp) as open
government data. Abastevo started from
[brazil-fuel-prices-app](https://github.com/AlexandreZanata/brazil-fuel-prices-app).

The Android map uses a modified **[CoMaps](https://github.com/comaps/comaps)**
engine. Abastevo maintains its own navigation layer. See the
[upstream notice](maps/engine/vendor/NOTICE), [Apache License 2.0](maps/engine/vendor/LICENSE)
and [exact sources, build recipe and patches](maps/engine/vendor/SOURCE_OFFER.md).
Map data © [OpenStreetMap contributors](https://www.openstreetmap.org/copyright),
licensed under the [ODbL 1.0](https://opendatacommons.org/licenses/odbl/1-0/).
See the [data offer and regional package verification](maps/engine/vendor/MAP_DATA.md).
On Android, open Settings → About the app → CoMaps map engine to read the
credits offline.
