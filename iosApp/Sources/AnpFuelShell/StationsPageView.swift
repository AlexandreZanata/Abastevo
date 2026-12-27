import SwiftUI
import AnpFuelCore

/// Android's Postos: the fuel, a search, the city's ANP prices in order, then the public directory.
@MainActor
struct StationsPageView: View {
    @ObservedObject var app: AppStateViewModel
    @ObservedObject var anp: AnpSurveyModel
    @Environment(\.dismiss) private var dismiss
    @Environment(\.colorScheme) private var scheme
    @Environment(\.scenePhase) private var phase
    @AppStorage("stations.nearby.radius.km") private var radius = 3
    @State private var query = ""
    @State private var limit = 30
    @State private var details: StationRecord?
    @State private var route: StationRecord?
    @State private var pending: UUID?
    @State private var issue: String?
    @State private var showWeeks = false
    @StateObject private var connection = ConnectionWatch()

    private var product: FuelProduct { app.snapshot.selectedFuel }
    /// The simulated switch, the preview server, or a phone without any connection.
    private var isOffline: Bool { scope.offline || !connection.isOnline }

    private struct Scope: Equatable {
        let owner: MapStationRoute.LocationRequest?
        let city: Municipality?
        let week: String?
        let radius: Int
        let offline: Bool

        /// The owner is also empty while a sign-in runs, which must not close the station it was opened from.
        var list: Scope { Scope(owner: nil, city: city, week: week, radius: radius, offline: offline) }
    }

    private var scope: Scope {
        Scope(
            owner: app.mapLocationRequest, city: app.selectedMunicipality, week: anp.stationWeek?.id,
            radius: NearbySurveyRule.radii.contains(radius) ? radius : 3,
            offline: app.isOfflineSimulation || app.snapshot.apiEnvironment == .preview
        )
    }

    /// The ANP rows of the city, and those that answer the search. None while the page shows a prompt instead.
    private var survey: (all: [AnpStationWeekPrice], matching: [AnpStationWeekPrice]) {
        guard let city = scope.city, anp.stationWeek != nil, !anp.needsStationDetail, !anp.readingStations else { return ([], []) }
        let rows = NearbySurveyRule.prices(anp.listedStations, city: city, product: product)
        return (rows, NearbySurveyRule.filtered(rows, query: query))
    }

    var body: some View {
        let rows = survey
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 12) {
                    if app.isOfflineSimulation || !connection.isOnline {
                        StatusBanner(text: String(localized: "android.banner_offline"), tone: .warning)
                    }
                    if let awaited = anp.awaitedWeek, let shown = anp.stationWeek, !anp.needsStationDetail {
                        SurveyWeekNotice(text: String(
                            format: String(localized: "android.stations_awaited_week"),
                            AnpWeekText.compact(awaited), AnpWeekText.compact(shown)
                        ))
                    }
                    Text(String(localized: "android.history_fuel_product_label"))
                        .font(.titleSmall)
                        .foregroundStyle(AbastevoTheme.muted(scheme))
                    FuelSelectorMenu(selected: product) { fuel in
                        cancelLookup()
                        app.selectFuel(fuel)
                    }
                    cityContent(all: rows.all, matching: rows.matching)
                    StationDirectorySection(
                        viewModel: app, query: query, shownCnpjs: rows.matching.prefix(limit).map(\.cnpj)
                    ) { details = $0 }
                    links
                }
                .frame(maxWidth: 820, alignment: .leading)
                .padding(.horizontal, 16)
                .padding(.vertical, 8)
                .frame(maxWidth: .infinity)
            }
            .scrollDismissesKeyboard(.interactively)
            .refreshable {
                await app.refreshCityData()
                await anp.manualSync()
            }
            .rootPageTitle(String(localized: "android.stations_title"))
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    PageBackButton { dismiss() }
                }
                ToolbarItem(placement: .primaryAction) {
                    PageWeekChip(anp: anp, week: anp.stationWeek) { showWeeks = true }
                }
            }
        }
        .onChange(of: query) { _, _ in limit = 30 }
        .onChange(of: scope) { old, new in
            cancelLookup()
            route = nil
            guard old.list != new.list else { return }
            limit = 30
            details = nil
        }
        .onChange(of: app.currentAccountIdOrNil) { old, new in
            if !AccountChange.keepsWork(from: old, to: new) { details = nil }
        }
        .onChange(of: anp.listedStations) { _, _ in cancelLookup() }
        .onChange(of: phase) { _, state in if state == .background { cancelLookup() } }
        .onAppear { connection.start() }
        .onDisappear {
            cancelLookup()
            connection.stop()
        }
        .sheet(isPresented: $showWeeks) { WeekPickerSheetView(viewModel: app, inSheet: true).abastevoDefaults() }
        .pageCover(item: $details) { StationDetailSheetView(viewModel: app, station: $0) }
        .pageCover(item: $route) { NativeRouteSheetView(viewModel: app, station: $0) }
        .task(id: pending) {
            guard let token = pending else { return }
            await nearest(token, in: scope)
        }
    }

    @ViewBuilder
    private func cityContent(all: [AnpStationWeekPrice], matching: [AnpStationWeekPrice]) -> some View {
        if let city = scope.city {
            SearchField(placeholder: String(localized: "android.stations_search_placeholder"), text: $query)
            StationsSummaryCard(city: city, product: product)
            if anp.hasHomeStatus { AnpSyncStatusView(anp: anp) }
            official(city, all: all, matching: matching)
        } else {
            EmptyStateCard(
                icon: "location_on_outlined",
                message: String(localized: "android.home_no_location_message"),
                hint: String(localized: "android.home_no_location_hint"),
                actionLabel: String(localized: "android.onboarding_setup_manual")
            ) { app.activeSheet = .locationPicker }
        }
    }

    @ViewBuilder
    private var links: some View {
        Button(String(localized: "android.suggest_open_action")) { app.activeSheet = .suggestStation }.buttonStyle(.abastevoWideOutlined)
        Button(String(localized: "android.master_explore_open")) { app.activeSheet = .masterFaq }.buttonStyle(.abastevoWideOutlined)
    }

    @ViewBuilder
    private func official(_ city: Municipality, all: [AnpStationWeekPrice], matching: [AnpStationWeekPrice]) -> some View {
        if anp.stationWeek == nil {
            if anp.firstSurvey.holdsCityChoice {
                FirstSurveyStatus(survey: anp.firstSurvey, retry: { anp.firstRun.retry() }, chooseWeek: { showWeeks = true })
            } else {
                EmptyStateCard(
                    icon: "calendar_month_outlined",
                    message: String(localized: "android.home_empty_message"),
                    hint: String(localized: "android.home_empty_hint"),
                    actionLabel: String(localized: "android.home_choose_survey_week")
                ) { showWeeks = true }
            }
        } else if anp.needsStationDetail, anp.isSyncing {
            StationsSkeleton()
        } else if anp.needsStationDetail {
            EmptyStateCard(message: String(localized: "android.stations_download_prompt"))
            Button(String(localized: "android.stations_download_action")) { anp.loadStationDetail(for: city, explicit: true) }
                .buttonStyle(.abastevoWideFilled)
                .disabled(anp.isLoadingCatalog || isOffline)
            if isOffline { Text(String(localized: "anp.sync.offline")).font(.bodySmall) }
        } else if anp.readingStations {
            StationsSkeleton()
        } else {
            stationRows(city: city, all: all, matching: matching)
        }
    }

    @ViewBuilder
    private func stationRows(city: Municipality, all: [AnpStationWeekPrice], matching: [AnpStationWeekPrice]) -> some View {
        if all.isEmpty {
            EmptyStateCard(message: String(localized: "android.stations_empty"))
        } else if matching.isEmpty {
            EmptyStateCard(message: String(format: String(localized: "android.stations_search_no_match"), query))
        } else {
            nearestControls
            StationsNavigateHint()
            if scope.offline { Text(String(localized: "stations.nearby.cached")).font(.bodySmall) }
            AnpSourceLink()
            LongRows {
                ForEach(Array(matching.prefix(limit).enumerated()), id: \.offset) { _, row in
                    AnpStationRow(row: row) {
                        cancelLookup()
                        details = seed(row, city: city)
                    }
                    .onAppear { app.engagement.sawPrices() }
                }
            }
            if matching.count > limit {
                Button(String(localized: "android.feed_load_more")) { limit += 30 }.buttonStyle(.abastevoWideOutlined)
            }
            GeocodingAttribution().padding(.top, 12)
        }
    }

    @ViewBuilder
    private var nearestControls: some View {
        Button {
            if pending == nil { pending = UUID() } else { cancelLookup() }
        } label: {
            HStack(spacing: 8) {
                if pending == nil { AbIcon("my_location", size: 20) } else { ProgressView() }
                Text(pending == nil ? String(localized: "android.stations_nearest_action") : String(localized: "android.action_cancel"))
            }
        }
        .buttonStyle(.abastevoWideFilled)
        .disabled(scope.owner == nil)
        .padding(.top, 4)
        if let issue { Text(issue).font(.bodyMedium).foregroundStyle(AbastevoTheme.primary(scheme)) }
    }

    private func localMatches(_ row: AnpStationWeekPrice, city: Municipality) -> [StationRecord] {
        guard let key = BrazilianCNPJ.normalized(row.cnpj) else { return [] }
        return app.stations.filter {
            $0.municipalityCode == city.ibgeCode && BrazilianCNPJ.normalized($0.cnpj) == key
        }
    }

    private func seed(_ row: AnpStationWeekPrice, city: Municipality) -> StationRecord {
        let local = localMatches(row, city: city)
        if local.count == 1, let match = local.first { return match }
        // A legacy identity has no location. The dossier checks the CNPJ before allowing any action.
        return StationRecord(
            id: row.cnpj, cnpj: row.cnpj, name: row.displayName, brand: row.brand ?? "",
            address: row.address, neighborhood: "", municipalityCode: city.ibgeCode,
            latitude: 0, longitude: 0, pinTier: .cityCentroid, officialPricesMilli: [:],
            officialDateLabel: "", communityObservations: []
        )
    }

    private func cancelLookup() {
        pending = nil
        issue = nil
    }

    private func nearest(_ token: UUID, in context: Scope) async {
        guard let city = context.city, context.owner != nil, !Task.isCancelled else { return }
        defer { if pending == token { pending = nil } }
        issue = nil
        let rows = NearbySurveyRule.prices(anp.listedStations, city: city, product: product)
        let unavailable = String(localized: "android.stations_nearest_failed")
        var matches: [(AnpStationWeekPrice, StationRecord)] = []
        for row in NearbySurveyRule.candidates(rows) {
            guard !Task.isCancelled, context == scope, pending == token else { return }
            guard let cnpj = BrazilianCNPJ.normalized(row.cnpj) else { continue }
            let cached = localMatches(row, city: city)
            if cached.count > 1 { continue }
            let station: StationRecord
            if let local = cached.first, MapStationRoute.pin(for: local) != nil {
                station = local
            } else if !context.offline {
                do {
                    let client = try app.socialReadClient()
                    station = try await client.fetchStationDossier(.legacyCNPJ(cnpj)).station
                } catch HttpClientError.httpStatus(404, _) {
                    continue
                } catch {
                    guard !Task.isCancelled, context == scope, pending == token else { return }
                    issue = unavailable
                    return
                }
            } else {
                continue
            }
            guard station.municipalityCode == city.ibgeCode, MapStationRoute.pin(for: station) != nil else { continue }
            matches.append((row, station))
        }
        guard !Task.isCancelled, context == scope, pending == token else { return }
        guard !matches.isEmpty else { issue = String(localized: "map.route.destination_unverified"); return }
        let point = await app.requestRouteOrigin()
        guard !Task.isCancelled, context == scope, pending == token, phase == .active else { return }
        guard let point else {
            issue = app.isRouteLocationAuthorized
                ? String(localized: "android.stations_nearest_no_fix")
                : String(localized: "android.stations_nearest_needs_location")
            return
        }
        let distances = matches.map { row, station in
            NearbySurveyRule.PriceDistance(
                cnpj: row.cnpj, milli: row.priceMilli,
                metres: station.distanceKm(fromLat: point.latitude, fromLon: point.longitude) * 1000
            )
        }
        guard let result = NearbySurveyRule.winner(distances, radiusKm: context.radius),
              let selection = matches.first(where: { $0.0.cnpj == result.cnpj }) else {
            issue = String(localized: "stations.nearby.no_match")
            return
        }
        route = selection.1
    }
}
