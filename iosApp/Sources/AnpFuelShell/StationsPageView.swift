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

    private var product: FuelProduct { app.snapshot.selectedFuel }

    private struct Scope: Equatable {
        let owner: MapStationRoute.LocationRequest?
        let city: Municipality?
        let week: String?
        let radius: Int
        let offline: Bool
    }

    private var scope: Scope {
        Scope(
            owner: app.mapLocationRequest, city: app.selectedMunicipality, week: anp.displayWeek?.id,
            radius: NearbySurveyRule.radii.contains(radius) ? radius : 3,
            offline: app.isOfflineSimulation || app.snapshot.apiEnvironment == .preview
        )
    }

    var body: some View {
        NavigationStack {
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 12) {
                    Text(String(localized: "android.history_fuel_product_label"))
                        .font(.titleSmall)
                        .foregroundStyle(AbastevoTheme.muted(scheme))
                    FuelSelectorMenu(selected: product) { fuel in
                        cancelLookup()
                        app.selectFuel(fuel)
                    }
                    if let city = scope.city {
                        SearchField(placeholder: String(localized: "android.stations_search_placeholder"), text: $query)
                        summary(city)
                        if anp.hasHomeStatus { AnpSyncStatusView(anp: anp) }
                        official(city)
                    } else {
                        EmptyStateCard(
                            icon: "location_on_outlined",
                            message: String(localized: "android.home_no_location_message"),
                            hint: String(localized: "android.home_no_location_hint"),
                            actionLabel: String(localized: "android.onboarding_setup_manual")
                        ) { app.activeSheet = .locationPicker }
                    }
                    StationDirectorySection(viewModel: app, query: query) { details = $0 }
                    Button { app.activeSheet = .suggestStation } label: {
                        Text(String(localized: "android.suggest_open_action")).frame(maxWidth: .infinity)
                    }
                    .buttonStyle(.abastevoOutlined)
                    Button { app.activeSheet = .masterFaq } label: {
                        Text(String(localized: "android.master_explore_open")).frame(maxWidth: .infinity)
                    }
                    .buttonStyle(.abastevoOutlined)
                    Button { app.activeSheet = .qualityReports } label: {
                        Text(String(localized: "explore.quality")).frame(maxWidth: .infinity)
                    }
                    .buttonStyle(.abastevoOutlined)
                }
                .frame(maxWidth: 820)
                .padding(.horizontal, 16)
                .padding(.vertical, 12)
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
                    PageWeekChip(anp: anp) { showWeeks = true }
                }
            }
        }
        .onChange(of: query) { _, _ in limit = 30 }
        .onChange(of: scope) { _, _ in
            cancelLookup()
            limit = 30
            route = nil
            details = nil
        }
        .onChange(of: anp.displayStations) { _, _ in cancelLookup() }
        .onChange(of: phase) { _, state in if state == .background { cancelLookup() } }
        .onDisappear { cancelLookup() }
        .sheet(isPresented: $showWeeks) { WeekPickerSheetView(viewModel: app, inSheet: true).abastevoDefaults() }
        .pageCover(item: $details) { StationDetailSheetView(viewModel: app, station: $0) }
        .pageCover(item: $route) { NativeRouteSheetView(viewModel: app, station: $0) }
        .task(id: pending) {
            guard let token = pending else { return }
            await nearest(token, in: scope)
        }
    }

    private func summary(_ city: Municipality) -> some View {
        EnergiaCard {
            VStack(alignment: .leading, spacing: 8) {
                Text(String(localized: "android.stations_list_summary"))
                    .font(.labelMedium)
                    .foregroundStyle(AbastevoTheme.muted(scheme))
                Text(city.displayTitle).font(.titleLarge)
                HStack(spacing: 8) {
                    FuelIcon(product, size: 20)
                    Text(product.localizedName).font(.bodyLarge)
                }
                Text(String(format: String(localized: "android.stations_summary_order"), String(localized: "android.stations_sort_by_price")))
                    .font(.bodySmall)
                    .foregroundStyle(AbastevoTheme.muted(scheme))
            }
            .accessibilityElement(children: .combine)
            RowDivider()
            AnpPriceAlertToggle(anp: anp, fuel: product)
        }
    }

    @ViewBuilder
    private func official(_ city: Municipality) -> some View {
        if anp.displayManifest == nil {
            EmptyStateCard(
                icon: "calendar_month_outlined",
                message: String(localized: "android.home_empty_message"),
                hint: String(localized: "android.home_empty_hint"),
                actionLabel: String(localized: "android.home_choose_survey_week")
            ) { app.activeSheet = .weekPicker }
        } else if anp.needsStationDetail {
            EmptyStateCard(message: String(localized: "android.stations_download_prompt"))
            Button { anp.loadStationDetail(for: city, explicit: true) } label: {
                Text(String(localized: "android.stations_download_action")).frame(maxWidth: .infinity)
            }
            .buttonStyle(.abastevoFilled)
            .disabled(anp.isSyncing || anp.isLoadingCatalog || scope.offline)
            if scope.offline { Text(String(localized: "anp.sync.offline")).font(.bodySmall) }
        } else if anp.readingStations {
            ProgressView().frame(maxWidth: .infinity)
        } else {
            stationRows(city: city)
        }
    }

    @ViewBuilder
    private func stationRows(city: Municipality) -> some View {
        let rows = NearbySurveyRule.prices(anp.displayStations, city: city, product: product)
        let shown = NearbySurveyRule.filtered(rows, query: query)
        if rows.isEmpty {
            EmptyStateCard(message: String(localized: "android.stations_empty"))
        } else if shown.isEmpty {
            EmptyStateCard(message: String(format: String(localized: "android.stations_search_no_match"), query))
        } else {
            nearestControls
            HStack(spacing: 8) {
                AbIcon("info", size: 18)
                Text(String(localized: "android.stations_tap_to_navigate_hint")).font(.titleSmall)
            }
            .foregroundStyle(AbastevoTheme.primary(scheme))
            .padding(.horizontal, 16)
            .padding(.vertical, 10)
            .frame(maxWidth: .infinity, minHeight: 40, alignment: .leading)
            .background(AbastevoTheme.cardBackground(scheme), in: RoundedRectangle(cornerRadius: 16, style: .continuous))
            if scope.offline { Text(String(localized: "stations.nearby.cached")).font(.bodySmall) }
            ForEach(Array(shown.prefix(limit).enumerated()), id: \.offset) { _, row in
                StationPriceCard(
                    name: row.displayName,
                    brand: row.brand.map { String(format: String(localized: "android.stations_brand_label"), $0) },
                    address: row.address,
                    price: AnpPriceRounding.formatBrl(milli: row.priceMilli, locale: .current),
                    footnote: row.collectedOnIso.map { String(format: String(localized: "android.stations_collected_at_label"), AnpWeekText.day($0)) }
                        ?? String(localized: "android.station_detail_unknown_date")
                ) {
                    cancelLookup()
                    details = seed(row, city: city)
                }
                .onAppear { app.engagement.sawPrices() }
            }
            if shown.count > limit {
                Button { limit += 30 } label: {
                    Text(String(localized: "android.feed_load_more")).frame(maxWidth: .infinity)
                }
                .buttonStyle(.abastevoOutlined)
            }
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
            .frame(maxWidth: .infinity)
        }
        .buttonStyle(.abastevoFilled)
        .disabled(scope.owner == nil)
        if let issue { Text(issue).font(.bodyMedium) }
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
        let rows = NearbySurveyRule.prices(anp.displayStations, city: city, product: product)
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

/// Station row: brand mark, identity and the price on the right.
struct StationPriceCard: View {
    @Environment(\.colorScheme) private var scheme
    let name: String
    var brand: String?
    let address: String
    let price: String?
    var footnote: String?
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            HStack(alignment: .top, spacing: 12) {
                AbastevoMark(size: 28).frame(width: 44, height: 44)
                VStack(alignment: .leading, spacing: 4) {
                    Text(name).font(.titleMedium).foregroundStyle(AbastevoTheme.primary(scheme))
                    if let brand { Text(brand).font(.bodyMedium) }
                    if !address.isEmpty { Text(address).font(.bodyMedium) }
                    if let footnote { Text(footnote).font(.bodySmall) }
                }
                .foregroundStyle(AbastevoTheme.muted(scheme))
                .multilineTextAlignment(.leading)
                .frame(maxWidth: .infinity, alignment: .leading)
                if let price {
                    Text(price).font(.titleMedium).foregroundStyle(AbastevoTheme.primary(scheme)).fixedSize()
                }
            }
            .padding(16)
            .background(AbastevoTheme.cardBackground(scheme))
            .abastevoCardOutline(AbastevoTheme.cardBorder(scheme))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(.isButton)
    }
}

/// Outlined search field with a leading icon.
struct SearchField: View {
    @Environment(\.colorScheme) private var scheme
    let placeholder: String
    @Binding var text: String

    var body: some View {
        HStack(spacing: 12) {
            AbIcon("search").foregroundStyle(AbastevoTheme.muted(scheme))
            TextField(placeholder, text: $text, prompt: Text(placeholder).foregroundStyle(AbastevoTheme.muted(scheme)))
                .textFieldStyle(.plain)
                .font(.bodyLarge)
                .autocorrectionDisabled()
                .submitLabel(.search)
            if !text.isEmpty {
                Button { text = "" } label: {
                    AbIcon("close", size: 20)
                        .foregroundStyle(AbastevoTheme.muted(scheme))
                        .frame(minWidth: 44, minHeight: 44)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(String(localized: "android.map_clear_search"))
            }
        }
        .padding(.leading, 12)
        .padding(.trailing, text.isEmpty ? 12 : 0)
        .frame(minHeight: 56)
        .overlay { RoundedRectangle(cornerRadius: 12, style: .continuous).strokeBorder(AbastevoTheme.outline(scheme)) }
    }
}

/// Opt-in notice when the week's official price of one fuel falls.
private struct AnpPriceAlertToggle: View {
    @ObservedObject var anp: AnpSurveyModel
    let fuel: FuelProduct
    @State private var problem: String?

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            Toggle(isOn: Binding(
                get: { anp.isAlertEnabled(fuel) },
                set: { enabled in
                    Task {
                        let allowed = await anp.setAlert(fuel, enabled: enabled)
                        problem = enabled && !allowed ? String(localized: "anp.alert.settings_permission") : nil
                    }
                }
            )) {
                Text(String(localized: "anp.alert.toggle", defaultValue: "Notify me when the ANP price for \(fuel.localizedName) falls"))
                    .font(.bodyMedium)
            }
            if let problem { Text(problem).font(.bodySmall).foregroundStyle(.orange) }
        }
    }
}

/// Every public station of the city, with the current community price of the chosen fuel.
@MainActor
private struct StationDirectorySection: View {
    @ObservedObject var viewModel: AppStateViewModel
    @Environment(\.colorScheme) private var scheme
    @StateObject private var search = StationCatalogSearchModel()
    let query: String
    let open: (StationRecord) -> Void

    init(viewModel: AppStateViewModel, query: String, open: @escaping (StationRecord) -> Void) {
        self.viewModel = viewModel
        self.query = query
        self.open = open
    }

    private var scope: StationCatalogSearchModel.Scope {
        search.activeScope(for: query, on: viewModel)
    }

    var body: some View {
        let searching = !scope.query.isEmpty
        let current = search.isCurrent(scope)
        let rows = searching ? (current ? viewModel.sortStationRows(search.rows) : []) : viewModel.sortedStations
        VStack(alignment: .leading, spacing: 12) {
            if viewModel.selectedMunicipality != nil {
                Text(String(localized: "android.server_stations_title"))
                    .font(.titleMedium)
                    .accessibilityAddTraits(.isHeader)
                sortMenu
                status(searching: searching, current: current, isEmpty: rows.isEmpty)
                if !searching, let cachedAt = viewModel.directoryCachedAt {
                    Text(viewModel.cachedLabel(cachedAt)).font(.bodySmall).foregroundStyle(.orange)
                }
                if viewModel.sortOrder == .distance && viewModel.recentMapCoordinate(at: .now) == nil {
                    Text(String(localized: "explore.stations.sort_by_location")).font(.bodySmall)
                }
                ForEach(rows) { station in row(station) }
                more(searching: searching, current: current)
            }
        }
        .task(id: scope) {
            guard searching else { return }
            await search.load(scope, host: viewModel, reset: true, debounce: true)
        }
    }

    private var sortMenu: some View {
        Menu {
            Picker(String(localized: "android.home_filter_title"), selection: $viewModel.sortOrder) {
                ForEach(StationSortOrder.allCases) { order in
                    Text(order.localizedLabel).tag(order)
                }
            }
        } label: {
            SelectorCard(title: viewModel.sortOrder.localizedLabel) {
                AbIcon("filter_list").foregroundStyle(AbastevoTheme.muted(scheme))
            }
        }
        .buttonStyle(.plain)
        .accessibilityLabel(String(localized: "android.home_filter_title"))
        .accessibilityValue(viewModel.sortOrder.localizedLabel)
    }

    @ViewBuilder
    private func status(searching: Bool, current: Bool, isEmpty: Bool) -> some View {
        if searching {
            if !current || search.isLoading {
                ProgressView().frame(maxWidth: .infinity)
            } else if let failure = search.failure {
                if search.showsLoadedFallback && !isEmpty {
                    Text(String(localized: "station.directory.loaded_matches")).font(.bodySmall)
                } else if failure == .httpStatus(400, "station.bad-cursor") {
                    Text(String(localized: "station.directory.cursor_invalid")).font(.bodySmall)
                } else {
                    Text(String(localized: "explore.stations.unavailable")).font(.bodyMedium)
                }
            } else if isEmpty {
                Text(String(localized: "explore.stations.no_match")).font(.bodyMedium)
            }
        } else if viewModel.stationReadState == .loading {
            ProgressView().frame(maxWidth: .infinity)
        } else if viewModel.stationReadState == .unavailable {
            Text(String(localized: "explore.stations.unavailable")).font(.bodyMedium)
            retry { viewModel.reloadCityData() }
        } else if isEmpty {
            Text(String(localized: "explore.stations.no_match")).font(.bodyMedium)
        }
    }

    @ViewBuilder
    private func more(searching: Bool, current: Bool) -> some View {
        if searching {
            if current, let failure = search.failure {
                let staleCursor = failure == .httpStatus(400, "station.bad-cursor")
                retry {
                    Task { await search.load(scope, host: viewModel, reset: staleCursor || search.cursor == nil) }
                }
                .disabled(search.isLoading)
            } else if current, !search.isLoading, search.cursor != nil {
                next { Task { await search.load(scope, host: viewModel, reset: false) } }
            }
        } else {
            if viewModel.stationPageUnavailable {
                Text(String(localized: "explore.stations.next_failed")).font(.bodySmall)
            }
            if viewModel.isLoadingMoreStations {
                ProgressView().frame(maxWidth: .infinity)
            } else if viewModel.nextStationCursor != nil {
                next { Task { await viewModel.loadMoreStations() } }
            }
        }
    }

    private func retry(_ action: @escaping () -> Void) -> some View {
        Button(String(localized: "android.feed_retry"), action: action).buttonStyle(.abastevoText)
    }

    private func next(_ action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Text(String(localized: "explore.stations.load_more")).frame(maxWidth: .infinity)
        }
        .buttonStyle(.abastevoOutlined)
    }

    private func row(_ station: StationRecord) -> some View {
        let price = viewModel.communityObservation(stationId: station.id, product: viewModel.snapshot.selectedFuel)
        return StationPriceCard(
            name: station.name,
            brand: station.ownerPromotionText,
            address: [station.address, station.neighborhood].filter { !$0.isEmpty }.joined(separator: " – "),
            price: price.map { AbastevoTheme.formatBrlMilli($0.amountMilli) },
            footnote: price.map {
                String(localized: "station.price.confirmations_short", defaultValue: "Confirmations: \($0.confirmations.formatted())")
            }
        ) { open(station) }
    }
}
