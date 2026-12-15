import SwiftUI
import Network
import AnpFuelCore

/// Explore Tab + Station Detail + Price History + EV Explore + Location/Week Pickers + Quality/Suggest/FAQ.
@MainActor
public struct ExploreRootView: View {
    @ObservedObject var viewModel: AppStateViewModel
    @State private var communitySelected = false
    @State private var metric: ExplorePriceMetric = .average
    @State private var retrySummary = 0
    @State private var tankLitersDouble: Double = 50.0
    @State private var searchStationText: String = ""
    @StateObject private var stationSearch = StationCatalogSearchModel()

    public var body: some View {
        NavigationStack(path: $viewModel.explorePath) {
            ScrollView {
                VStack(alignment: .leading, spacing: 14) {
                    if let city = viewModel.followedCity {
                        EnergiaCard {
                            Text(String(localized: "android.home_city_followed", defaultValue: "Showing \(city.name), \(city.state.rawValue), where you are now"))
                            Button(String(localized: "android.home_city_followed_undo")) { viewModel.undoCityFollow() }
                                .buttonStyle(.bordered)
                        }
                        .padding(.horizontal, 16)
                    }
                    FuelProductChipsBar(
                        selectedFuel: viewModel.snapshot.selectedFuel,
                        onSelect: { viewModel.selectFuel($0) }
                    )

                    VehicleTankCarousel(app: viewModel, survey: viewModel.anpSurvey)
                        .padding(.horizontal, 16)

                    priceControls
                        .padding(.horizontal, 16)
                    if communitySelected {
                        MunicipalPriceCard(app: viewModel, metric: metric, retry: $retrySummary)
                            .padding(.horizontal, 16)
                    } else {
                        AnpCityAverageCard(app: viewModel, anp: viewModel.anpSurvey, metric: metric)
                            .padding(.horizontal, 16)
                    }

                    if communitySelected, viewModel.snapshot.selectedFuel.unitWire == "L" {
                        TimelineView(.explicit(([Date()] + viewModel.communityExpiryDates).sorted())) { _ in
                            tankFillCalculatorCard
                                .padding(.horizontal, 16)
                        }
                    }

                    discoveryShortcutsGrid
                        .padding(.horizontal, 16)

                    stationListSection
                        .padding(.horizontal, 16)
                }
                .padding(.vertical, 12)
            }
            .task { await viewModel.followCityIfDue() }
            .refreshable {
                await viewModel.refreshCityData()
                if !stationSearchScope.query.isEmpty {
                    await stationSearch.load(stationSearchScope, host: viewModel, reset: true)
                }
                if communitySelected { retrySummary &+= 1 }
                else { await viewModel.anpSurvey.manualSync() }
            }
        }
    }

    private var priceControls: some View {
        VStack(alignment: .leading, spacing: 10) {
            Picker(String(localized: "android.map_sheet_price_source"), selection: $communitySelected) {
                Text(String(localized: "android.home_source_anp")).tag(false)
                Text(String(localized: "android.home_source_community")).tag(true)
            }
            .pickerStyle(.segmented)
            .fixedSize(horizontal: false, vertical: true)
            Menu {
                Picker(String(localized: "android.home_filter_title"), selection: $metric) {
                    ForEach(ExplorePriceMetric.allCases, id: \.self) { choice in
                        Text(choice.title).tag(choice)
                    }
                }
            } label: {
                Label(metric.title, systemImage: "line.3.horizontal.decrease.circle")
                    .font(.subheadline.bold())
                    .frame(minHeight: 48)
            }
            .accessibilityLabel(String(localized: "android.home_filter_button"))
            .accessibilityValue(metric.title)
        }
    }

    private var tankFillCalculatorCard: some View {
        let stationPrices = viewModel.standardTankOffers.map { price in
            StationPrice(station: price.stationName, unitMilli: price.amountMilli)
        }
        let capacity = Measurement(value: tankLitersDouble, unit: UnitVolume.liters)
            .formatted(.measurement(width: .abbreviated, usage: .asProvided, numberFormatStyle: .number.precision(.fractionLength(0))))
        let ml = Int64(tankLitersDouble * 1000.0)
        let cheapestFill = try? TankFillUseCase.fillCheapest(prices: stationPrices, capacityMilliLiters: ml)

        return EnergiaCard {
            Text(String(localized: "android.feed_unit_litre"))
                .font(.caption)
                .foregroundStyle(.secondary)
            HStack {
                Text(String(localized: "explore.tank.title", defaultValue: "Tank fill estimate (\(capacity))"))
                    .font(.subheadline.bold())
                Spacer()
                Stepper(String(localized: "android.vehicle_tank_capacity_hint"), value: $tankLitersDouble, in: 10...120, step: 5)
                    .labelsHidden()
                    .accessibilityValue(capacity)
            }
            if let fill = cheapestFill {
                HStack {
                    VStack(alignment: .leading, spacing: 2) {
                        Text(fill.station)
                            .font(.subheadline.weight(.semibold))
                        Text(String(localized: "explore.tank.community_price", defaultValue: "Community price (\(AbastevoTheme.formatBrlMilli(fill.unitMilli))/L)"))
                            .font(.caption)
                            .foregroundStyle(.secondary)
                    }
                    Spacer()
                    Text(AbastevoTheme.formatBrlMilli(fill.totalMilli))
                        .font(.title3.bold())
                }
            } else {
                Text(String(localized: "explore.tank.no_prices"))
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }
        }
    }

    private var discoveryShortcutsGrid: some View {
        LazyVGrid(columns: [GridItem(.flexible()), GridItem(.flexible()), GridItem(.flexible())], spacing: 10) {
            if viewModel.snapshot.surveyPreferences.showHistory {
                shortcutButton(title: String(localized: "android.nav_history"), icon: "chart.line.uptrend.xyaxis") {
                    viewModel.activeSheet = .priceHistory
                }
            }
            shortcutButton(title: String(localized: "ev.catalog.title"), icon: "bolt.car.fill") {
                viewModel.activeSheet = .evExplore
            }
            shortcutButton(title: String(localized: "explore.quality"), icon: "flask.fill") {
                viewModel.activeSheet = .qualityReports
            }
            shortcutButton(title: String(localized: "explore.suggest_station"), icon: "plus.circle.fill") {
                viewModel.activeSheet = .suggestStation
            }
            shortcutButton(title: String(localized: "explore.faq"), icon: "questionmark.circle.fill") {
                viewModel.activeSheet = .masterFaq
            }
            shortcutButton(title: String(localized: "ev.trip.title"), icon: "map.fill") {
                viewModel.activeSheet = .evTripPlanner
            }
        }
    }

    private func shortcutButton(title: String, icon: String, action: @escaping () -> Void) -> some View {
        Button {
            IosHaptics.lightTap()
            action()
        } label: {
            VStack(spacing: 6) {
                Image(systemName: icon)
                    .font(.title3)
                    .foregroundStyle(AbastevoTheme.accentLight)
                Text(title)
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(.primary)
                    .lineLimit(1)
            }
            .frame(maxWidth: .infinity)
            .padding(.vertical, 12)
            .background(Color.secondary.opacity(0.08))
            .clipShape(RoundedRectangle(cornerRadius: 12, style: .continuous))
        }
        .buttonStyle(.plain)
    }

    private var stationSearchScope: StationCatalogSearchModel.Scope {
        stationSearch.activeScope(for: searchStationText, on: viewModel)
    }

    private var stationListSection: some View {
        let searching = !stationSearchScope.query.isEmpty
        let currentSearch = stationSearch.isCurrent(stationSearchScope)
        let rows = searching
            ? (currentSearch ? viewModel.sortStationRows(stationSearch.rows) : [])
            : viewModel.sortedStations
        return VStack(alignment: .leading, spacing: 10) {
            HStack {
                Text(viewModel.selectedMunicipality.map { String(localized: "explore.stations.in_city", defaultValue: "Stations in \($0.name)") } ?? String(localized: "android.nav_stations"))
                    .font(.headline)
                Spacer()
                Picker(String(localized: "android.home_filter_title"), selection: $viewModel.sortOrder) {
                    ForEach(StationSortOrder.allCases) { order in
                        Text(order.localizedLabel).tag(order)
                    }
                }
                .pickerStyle(.menu)
            }

            TextField(String(localized: "explore.stations.filter"), text: $searchStationText)
                .textFieldStyle(.roundedBorder)

            if viewModel.selectedMunicipality == nil {
                Button(String(localized: "android.feed_choose_city")) { viewModel.activeSheet = .locationPicker }
            } else if searching {
                stationSearchStatus(current: currentSearch, hasRows: !rows.isEmpty)
            } else if viewModel.stationReadState == .loading {
                ProgressView()
            } else if viewModel.stationReadState == .unavailable {
                Text(String(localized: "explore.stations.unavailable"))
                Button(String(localized: "android.feed_retry")) { viewModel.reloadCityData() }
            } else if rows.isEmpty {
                Text(String(localized: "explore.stations.no_match"))
            }
            if !searching, let cachedAt = viewModel.directoryCachedAt {
                Text(viewModel.cachedLabel(cachedAt))
                    .font(.caption)
                    .foregroundStyle(.orange)
            }
            if viewModel.sortOrder == .distance && viewModel.recentMapCoordinate(at: .now) == nil {
                Text(String(localized: "explore.stations.sort_by_location"))
                    .font(.caption)
            }
            ForEach(rows) { station in
                Button {
                    viewModel.selectedStation = station
                } label: {
                    stationRowCard(station)
                }
                .buttonStyle(.plain)
            }
            if searching, currentSearch {
                if let failure = stationSearch.failure {
                    let staleCursor = failure == .httpStatus(400, "station.bad-cursor")
                    Button(String(localized: "android.feed_retry")) {
                        Task {
                            await stationSearch.load(
                                stationSearchScope, host: viewModel,
                                reset: staleCursor || stationSearch.cursor == nil
                            )
                        }
                    }
                    .disabled(stationSearch.isLoading)
                } else if !stationSearch.isLoading, stationSearch.cursor != nil {
                    Button(String(localized: "explore.stations.load_more")) {
                        Task { await stationSearch.load(stationSearchScope, host: viewModel, reset: false) }
                    }
                }
            } else if !searching {
                if viewModel.stationPageUnavailable {
                    Text(String(localized: "explore.stations.next_failed")).font(.caption)
                }
                if viewModel.isLoadingMoreStations {
                    ProgressView()
                } else if viewModel.nextStationCursor != nil {
                    Button(String(localized: "explore.stations.load_more")) {
                        Task { await viewModel.loadMoreStations() }
                    }
                }
            }
        }
        .task(id: stationSearchScope) {
            guard searching else { return }
            await stationSearch.load(stationSearchScope, host: viewModel, reset: true, debounce: true)
        }
    }

    @ViewBuilder
    private func stationSearchStatus(current: Bool, hasRows: Bool) -> some View {
        if !current || stationSearch.isLoading {
            ProgressView()
        } else if let failure = stationSearch.failure {
            if stationSearch.showsLoadedFallback && hasRows {
                Text(String(localized: "station.directory.loaded_matches")).font(.caption)
            } else if failure == .httpStatus(400, "station.bad-cursor") {
                Text(String(localized: "station.directory.cursor_invalid")).font(.caption)
            } else {
                Text(String(localized: "explore.stations.unavailable"))
            }
        } else if !hasRows {
            Text(String(localized: "explore.stations.no_match"))
        }
    }

    private func stationRowCard(_ station: StationRecord) -> some View {
        let fuel = viewModel.snapshot.selectedFuel
        let community = viewModel.communityObservation(stationId: station.id, product: fuel)
        return EnergiaCard {
            HStack(alignment: .top) {
                VStack(alignment: .leading, spacing: 4) {
                    Text(station.name)
                        .font(.headline)
                    Text(station.neighborhood)
                        .font(.caption)
                        .foregroundStyle(.secondary)
                    Text(station.address)
                        .font(.caption2)
                        .foregroundStyle(.secondary)
                    if let promo = station.ownerPromotionText {
                        Text(promo)
                            .font(.caption2.bold())
                            .foregroundStyle(AbastevoTheme.accentLight)
                    }
                }
                Spacer()
                VStack(alignment: .trailing, spacing: 4) {
                    if let comm = community {
                        Text(AbastevoTheme.formatBrlMilli(comm.amountMilli))
                            .font(.title3.bold())
                        SourceTrustBadge(isOfficial: false, label: String(localized: "station.price.confirmations_short", defaultValue: "Confirmations: \(comm.confirmations.formatted())"))
                    }
                    if community == nil {
                        Text(String(localized: "android.home_view_price_details"))
                            .font(.caption)
                            .foregroundStyle(.secondary)
                    }
                }
            }
        }
    }
}

@MainActor
public struct StationDetailSheetView: View {
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var viewModel: AppStateViewModel
    let station: StationRecord

    @StateObject private var dossier = StationDossierModel()
    @State private var readAttempt = 0
    @State private var showRoute = false
    @State private var captureTarget: StationRecord?

    private struct ReadScope: Hashable {
        let stationId: String
        let origin: String
        let attempt: Int
    }

    public var body: some View {
        let read = ReadScope(stationId: station.id, origin: viewModel.snapshot.apiEnvironment.origin, attempt: readAttempt)
        let current = dossier.matches(seed: station, origin: read.origin)
        let verified = current ? dossier.canonicalStation : nil
        let identityState: StationDossierModel.IdentityState = current ? dossier.identityState : .loading
        let displayStation = verified ?? station
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 14) {
                    identityCard(displayStation, state: identityState)
                    if let canonical = verified, let registry = dossier.identity {
                        StationCorrectionEntry(app: viewModel, dossier: registry)
                            .id(canonical.id + read.origin)
                    }
                    if current, let registry = dossier.identity {
                        StationDirectorySourcesCard(dossier: registry)
                    }

                    if current, identityState != .notFound {
                        StationDossierPricesCard(viewModel: viewModel, dossier: dossier, retry: retry)
                        StationOfficialHistoryCard(viewModel: viewModel, station: displayStation)
                    }

                    if let canonical = verified {
                        StationLinkedPlacesCard(evCatalog: viewModel.evCatalog, stationId: canonical.id)
                        StationQualityCard(viewModel: viewModel, station: canonical, fuel: viewModel.snapshot.selectedFuel)
                        StationFeedbackCard(app: viewModel, station: canonical, fuel: viewModel.snapshot.selectedFuel)
                            .id(canonical.id + viewModel.snapshot.selectedFuel.wireCode)
                        StationCommentComposerCard(viewModel: viewModel, station: canonical)
                        StationBusinessProfileCard(
                            viewModel: viewModel, canonicalStationId: canonical.id, fuel: viewModel.snapshot.selectedFuel
                        )
                    } else {
                        if identityState == .unavailable && CommunityWire.isUuid(station.id) {
                            StationLinkedPlacesCard(evCatalog: viewModel.evCatalog, stationId: station.id)
                        }
                        EnergiaCard {
                            Text(String(localized: "android.station_page_experience_title"))
                                .font(.headline)
                            Text(String(localized: "android.station_page_participation_pending"))
                                .font(.caption)
                                .foregroundStyle(.secondary)
                        }
                    }
                }
                .padding(16)
            }
            .task(id: read) {
                await dossier.load(station, on: viewModel)
            }
            .sheet(item: $captureTarget) { target in
                CapturePriceSheetView(viewModel: viewModel, station: target)
            }
            .sheet(isPresented: $showRoute) {
                let station = displayStation
                NativeRouteSheetView(viewModel: viewModel, station: station)
            }
            .navigationTitle(String(localized: "station.details.title"))
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button(String(localized: "android.feed_close")) { dismiss() }
                }
            }
        }
    }

    private func retry() { readAttempt += 1 }

    private func identityCard(_ displayStation: StationRecord, state: StationDossierModel.IdentityState) -> some View {
        EnergiaCard {
            if state == .loading { ProgressView() }
            HStack {
                Text(displayStation.pinTier.localizedLabel)
                    .font(.caption2)
                    .foregroundStyle(.secondary)
                Spacer()
                let saved = viewModel.visibleSavedMap.hasStation(displayStation.id)
                Button {
                    viewModel.toggleSavedStation(displayStation)
                } label: {
                    Image(systemName: saved ? "bookmark.fill" : "bookmark")
                }
                .accessibilityLabel(saved ? String(localized: "station.dossier.remove_saved")
                                    : String(localized: "station.dossier.save"))
                .disabled(state == .notFound || viewModel.currentSavedMapScope == nil)
            }
            Text(displayStation.name)
                .font(.title3.bold())
                .accessibilityAddTraits(.isHeader)
            let address = [displayStation.address, displayStation.neighborhood].filter { !$0.isEmpty }.joined(separator: " — ")
            if !address.isEmpty {
                Text(address).font(.subheadline).foregroundStyle(.secondary)
            }
            if state != .resolved, let cnpj = BrazilianCNPJ.normalized(displayStation.cnpj) {
                Text(String(localized: "station.price.tax_id", defaultValue: "CNPJ: \(cnpj)"))
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }
            if let promotion = displayStation.ownerPromotionText {
                Text(String(localized: "station.price.promotion", defaultValue: "Reported promotion: \(promotion)"))
                    .font(.caption.bold())
                    .foregroundStyle(AbastevoTheme.accentLight)
            }
            if state == .unavailable || state == .notFound {
                Text(state == .notFound ? String(localized: "station.dossier.not_found")
                     : String(localized: "android.station_profile_unavailable"))
                    .font(.caption)
                    .foregroundStyle(.secondary)
                Button(String(localized: "android.feed_retry"), action: retry)
            }
            HStack(spacing: 10) {
                Button {
                    captureTarget = displayStation
                } label: {
                    Label(String(localized: "explore.capture_photo"), systemImage: "camera.fill")
                        .frame(maxWidth: .infinity)
                }
                .buttonStyle(.borderedProminent)
                .tint(AbastevoTheme.accentLight)
                .disabled(state != .resolved)

                Button {
                    showRoute = true
                } label: {
                    Label(String(localized: "android.stations_navigate_action"), systemImage: "arrow.triangle.turn.up.right.diamond.fill")
                        .frame(maxWidth: .infinity)
                }
                .buttonStyle(.bordered)
                .disabled(state == .notFound || !displayStation.pinTier.allowsMapPin)
            }
        }
    }
}

public struct LocationPickerSheetView: View {
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var viewModel: AppStateViewModel
    @State private var showWeeks = false
    @State private var query = ""
    @State private var selectedState: BrazilianState?
    @State private var resolving = false
    @State private var failure: String?
    @State private var lookup: Task<Void, Never>?

    private func choose(_ city: Municipality) {
        lookup?.cancel()
        resolving = false
        if viewModel.selectMunicipality(city) { dismiss() }
        else { failure = viewModel.anpSurvey.displayWeek == nil ? nil : String(localized: "anp.error.save") }
    }

    public var body: some View {
        NavigationStack {
            VStack(spacing: 12) {
                if viewModel.anpSurvey.displayWeek != nil {
                    Button {
                        guard !resolving else { return }
                        failure = nil
                        resolving = true
                        lookup = Task {
                            let city = await viewModel.deviceCity()
                            guard !Task.isCancelled else { return }
                            resolving = false
                            if let city { choose(city) }
                            else { failure = String(localized: "android.onboarding_location_failed") }
                        }
                    } label: {
                        Label(resolving ? String(localized: "android.onboarding_location_resolving") : String(localized: "android.onboarding_location_use_device"),
                              systemImage: "location")
                    }
                    .buttonStyle(.bordered)
                    .disabled(resolving)
                } else {
                    Text(String(localized: "anp.week.no_downloads_full")).font(.footnote)
                    Button(String(localized: "anp.week.picker")) { showWeeks = true }
                        .buttonStyle(.borderedProminent)
                }
                if let failure { Text(failure).font(.footnote).foregroundStyle(.secondary) }
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 6) {
                        Button(String(localized: "android.map_filter_all")) { selectedState = nil }
                            .buttonStyle(.bordered)
                        ForEach(BrazilianState.allCases) { uf in
                            Button(uf.rawValue) { selectedState = uf }
                                .buttonStyle(.bordered)
                                .tint(selectedState == uf ? AbastevoTheme.accentLight : .secondary)
                        }
                    }
                    .padding(.horizontal, 16)
                }

                TextField(String(localized: "city.search.filter"), text: $query)
                    .textFieldStyle(.roundedBorder)
                    .padding(.horizontal, 16)

                let cities = viewModel.municipalityCatalog.search(query: query, state: selectedState)
                if viewModel.municipalityCatalog.count == 0 {
                    ContentUnavailableView(String(localized: "city.search.unavailable"), systemImage: "building.2")
                } else if cities.isEmpty {
                    ContentUnavailableView(String(localized: "android.location_search_no_matches"), systemImage: "magnifyingglass")
                } else {
                    List(cities) { city in
                        Button {
                            choose(city)
                        } label: {
                            HStack {
                                VStack(alignment: .leading) {
                                    Text(city.name).font(.headline)
                                    Text(String(localized: "city.search.row", defaultValue: "\(city.state.fullName) · IBGE \(String(city.ibgeCode))"))
                                        .font(.caption)
                                        .foregroundStyle(.secondary)
                                }
                                Spacer()
                                if city.ibgeCode == viewModel.selectedMunicipality?.ibgeCode {
                                    Image(systemName: "checkmark.circle.fill")
                                        .foregroundStyle(AbastevoTheme.accentLight)
                                }
                            }
                        }
                        .disabled(viewModel.anpSurvey.displayWeek == nil)
                    }
                }
            }
            .sheet(isPresented: $showWeeks) { WeekPickerSheetView(viewModel: viewModel) }
            .onDisappear { lookup?.cancel() }
            .navigationTitle(String(localized: "android.feed_choose_city"))
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button(String(localized: "android.feed_close")) { dismiss() }
                }
            }
        }
    }
}

public struct MasterFaqSheetView: View {
    @Environment(\.dismiss) private var dismiss

    public var body: some View {
        NavigationStack {
            List {
                faqRow(q: String(localized: "explore.faq.sources_question"), a: String(localized: "explore.faq.sources_answer"))
                faqRow(q: String(localized: "explore.faq.payment_question"), a: String(localized: "explore.faq.payment_answer"))
                faqRow(q: String(localized: "explore.faq.offline_question"), a: String(localized: "explore.faq.offline_answer"))
                faqRow(q: String(localized: "explore.faq.photos_question"), a: String(localized: "explore.faq.photos_answer"))
            }
            .navigationTitle(String(localized: "explore.faq"))
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button(String(localized: "android.feed_close")) { dismiss() }
                }
            }
        }
    }

    private func faqRow(q: String, a: String) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(q).font(.headline)
            Text(a).font(.subheadline).foregroundStyle(.secondary)
        }
        .padding(.vertical, 4)
    }
}

private struct VehicleTankRow: Identifiable, Sendable {
    let vehicle: VehicleRecord
    let details: VehicleLocalDetails?
    let estimate: VehicleTankEstimate?
    var id: String { vehicle.id }
}

private struct VehicleTankInput: Equatable, Sendable {
    let owner: VehicleEditorContext
    let revision: UUID
    let vehicles: [VehicleRecord]
    let city: Municipality?
    let week: AnpSurveyWeekRef?
    let averages: [AnpMunicipalityAverage]
    let stations: [AnpStationWeekPrice]
    let inBackground: Bool
    let readingStations: Bool

    func read(from store: VehicleDetailsStore) -> [VehicleTankRow] {
        let rows = week.map { AnpWeekRows(week: $0, averages: averages, stations: stations) }
        var cards: [VehicleTankRow] = []
        for vehicle in vehicles {
            guard !Task.isCancelled else { return [] }
            let details = try? store.load(id: vehicle.id, scope: owner.scope)
            var estimate: VehicleTankEstimate?
            if let details, let city, let rows {
                estimate = TankFillUseCase.vehicleEstimate(
                    vehicle: vehicle, preference: details.preference, city: city, rows: rows
                )
            }
            cards.append(VehicleTankRow(vehicle: vehicle, details: details, estimate: estimate))
        }
        return cards
    }
}

/// BR-024. Vehicle pricing always follows the displayed ANP survey, even on the Community feed.
@MainActor
private struct VehicleTankCarousel: View {
    @ObservedObject var app: AppStateViewModel
    @ObservedObject var survey: AnpSurveyModel
    @Environment(\.dynamicTypeSize) private var typeSize
    @Environment(\.scenePhase) private var phase
    @Environment(\.locale) private var locale
    @State private var loaded: (input: VehicleTankInput, cards: [VehicleTankRow])?
    @State private var routeTarget: StationRecord?
    @State private var pendingRouteID: String?
    @State private var failedRouteID: String?

    private var input: VehicleTankInput {
        VehicleTankInput(
            owner: app.vehicleEditorContext, revision: app.vehicleDetailsRevision,
            vehicles: app.snapshot.vehicles.filter { $0.propulsion.supportsFuel },
            city: app.selectedMunicipality, week: survey.displayWeek,
            averages: survey.cityAverages, stations: survey.displayStations,
            inBackground: phase == .background, readingStations: survey.readingStations
        )
    }

    var body: some View {
        let request = input
        VStack(alignment: .leading, spacing: 0) {
            if request.vehicles.isEmpty {
                communityHero
            } else if let loaded, loaded.input == request {
                ScrollView(.horizontal) {
                    HStack(alignment: .top, spacing: 12) {
                        ForEach(loaded.cards) { row in
                            card(row, city: request.city, week: request.week)
                                .containerRelativeFrame(.horizontal) { width, _ in
                                    loaded.cards.count == 1 ? width : width * 0.85
                                }
                        }
                    }
                    .scrollTargetLayout()
                }
                .scrollTargetBehavior(.viewAligned)
                .scrollIndicators(.hidden)
            } else {
                ProgressView(String(localized: "android.home_tank_fill_cost_title"))
                    .frame(maxWidth: .infinity, minHeight: 202)
            }
        }
        .task(id: request) {
            pendingRouteID = nil
            failedRouteID = nil
            loaded = nil
            guard !request.vehicles.isEmpty, !request.inBackground, !request.readingStations else { return }
            let store = app.vehicleDetails
            let worker = Task.detached(priority: .userInitiated) { request.read(from: store) }
            let cards = await withTaskCancellationHandler(operation: { await worker.value }, onCancel: { worker.cancel() })
            guard !Task.isCancelled, input == request else { return }
            loaded = (request, cards)
        }
        .task(id: pendingRouteID) { await resolvePendingRoute() }
        .sheet(item: $routeTarget) { target in
            NativeRouteSheetView(viewModel: app, station: target, source: .anp)
        }
    }

    private var communityHero: some View {
        VStack(alignment: .leading, spacing: 10) {
            (Text(String(localized: "android.home_hero_title")) + Text(" ") +
                Text(String(localized: "android.home_hero_title_accent")).foregroundColor(AbastevoTheme.accentDark))
                .font(.title2.bold())
            Text(String(localized: "android.home_hero_description")).font(.subheadline)
            ViewThatFits(in: .horizontal) {
                HStack { communityActions }.fixedSize(horizontal: true, vertical: false)
                VStack(alignment: .leading) { communityActions }
            }
        }
        .padding(16)
        .frame(maxWidth: .infinity, minHeight: 202, alignment: .leading)
        .foregroundStyle(AbastevoTheme.paper)
        .background(AbastevoTheme.chromeControl, in: RoundedRectangle(cornerRadius: 20))
    }

    @ViewBuilder
    private var communityActions: some View {
        Button { app.activeSheet = .capturePrice } label: {
            Label(String(localized: "android.home_hero_contribute"), systemImage: "camera.fill").frame(minHeight: 44)
        }
        .buttonStyle(.borderedProminent)
        .tint(AbastevoTheme.accentLight)
        Button { app.activeSheet = .vehiclesLedger } label: {
            Label(String(localized: "android.profile_tool_vehicles_title"), systemImage: "car.fill").frame(minHeight: 44)
        }
        .buttonStyle(.bordered)
    }

    private func card(_ row: VehicleTankRow, city: Municipality?, week: AnpSurveyWeekRef?) -> some View {
        let total = row.estimate.map { LedgerFormat.money($0.totalCentavos) }
            ?? String(localized: "android.home_tank_fill_cost_unavailable")
        let volume = LedgerUnits.formatScaled(row.vehicle.tankCapacityMilliLiters, fractionDigits: 3, locale: locale)
        return VStack(alignment: .leading, spacing: 8) {
            Button { app.activeSheet = .vehiclesLedger } label: {
                let layout = typeSize.isAccessibilitySize
                    ? AnyLayout(VStackLayout(alignment: .leading, spacing: 8))
                    : AnyLayout(HStackLayout(spacing: 12))
                layout {
                    thumbnail(row).accessibilityHidden(true)
                    VStack(alignment: .leading, spacing: 4) {
                        Text(String(localized: "android.home_tank_fill_cost_title")).font(.caption)
                        Text(total).font(.title2.bold()).monospacedDigit()
                        Text(String(
                            format: String(localized: "android.home_tank_fill_cost_vehicle_format"),
                            row.vehicle.name, volume
                        ))
                        .font(.headline)
                        Text(row.vehicle.primaryFuel.localizedName).font(.subheadline)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityElement(children: .combine)
            .accessibilityHint(String(localized: "android.profile_tool_vehicles_title"))
            if let week {
                Text(String(localized: "android.home_source_anp") + " · " + AnpWeekText.compact(week))
                    .font(.caption)
            }
            priceDetails(row, city: city, week: week)
            NavigationLink {
                VehicleEditorView(viewModel: app, existing: row.vehicle)
            } label: {
                Label(String(localized: "android.vehicle_edit"), systemImage: "pencil").frame(minHeight: 44)
            }
            .buttonStyle(.plain)
            .foregroundStyle(AbastevoTheme.accentDark)
        }
        .multilineTextAlignment(.leading)
        .fixedSize(horizontal: false, vertical: true)
        .padding(16)
        .frame(maxWidth: .infinity, minHeight: 202, alignment: .leading)
        .foregroundStyle(AbastevoTheme.paper)
        .background(AbastevoTheme.chromeControl, in: RoundedRectangle(cornerRadius: 20))
        .privacySensitive()
    }

    @ViewBuilder
    private func thumbnail(_ row: VehicleTankRow) -> some View {
        if let jpeg = row.details?.jpeg {
            VehiclePhotoPreview(data: jpeg)
                .frame(width: 80, height: 80)
                .clipped()
        } else {
            Image(systemName: "car.fill").font(.largeTitle)
                .frame(width: 80, height: 80)
                .background(AbastevoTheme.darkElevated, in: RoundedRectangle(cornerRadius: 14))
        }
    }

    @ViewBuilder
    private func priceDetails(_ row: VehicleTankRow, city: Municipality?, week: AnpSurveyWeekRef?) -> some View {
        if row.details == nil {
            Text(String(localized: "vehicle.storage_unavailable")).font(.footnote)
        } else if row.vehicle.primaryFuel.unitWire != "L" {
            Text(String(localized: "tank.vehicle.incompatible_unit")).font(.footnote)
        } else if city == nil {
            Button(String(localized: "android.feed_choose_city")) { app.activeSheet = .locationPicker }
                .buttonStyle(.bordered)
        } else if week == nil {
            Button(String(localized: "anp.survey")) { app.activeSheet = .weekPicker }
                .buttonStyle(.bordered)
        } else if let estimate = row.estimate, let city {
            if row.details?.preference.stationCNPJ != nil, estimate.source != .specific {
                Text(String(localized: "tank.vehicle.preferred_missing")).font(.footnote)
            }
            Text(sourceLabel(estimate.source) + " · " + String(
                format: String(localized: "tank.vehicle.unit_price"), AbastevoTheme.formatBrlMilli(estimate.unitMilli)
            ))
                .font(.footnote)
            if let station = estimate.station {
                Text(String(format: String(localized: "android.home_tank_fill_cost_station_name"), station.displayName))
                    .font(.subheadline)
                routeControl(row, estimate: estimate, city: city)
            }
        } else {
            Text(String(localized: "tank.vehicle.no_observation")).font(.footnote)
        }
    }

    @ViewBuilder
    private func routeControl(_ row: VehicleTankRow, estimate: VehicleTankEstimate, city: Municipality) -> some View {
        let local = estimate.routeStation(in: app.stations, city: city)
        if local != nil || (!app.isOfflineSimulation && estimate.needsDirectoryLookup(in: app.stations, city: city)) {
            Button {
                guard input == loaded?.input else { return }
                failedRouteID = nil
                if let target = estimate.routeStation(in: app.stations, city: city) {
                    routeTarget = target
                } else if estimate.needsDirectoryLookup(in: app.stations, city: city) {
                    pendingRouteID = row.id
                }
            } label: {
                HStack {
                    if pendingRouteID == row.id { ProgressView() }
                    Label(String(localized: "android.home_tank_fill_cost_go_to_station"), systemImage: "location.fill")
                }
                .frame(maxWidth: .infinity, minHeight: 44)
            }
            .buttonStyle(.borderedProminent)
            .tint(AbastevoTheme.accentLight)
            .disabled(pendingRouteID != nil)
            if failedRouteID == row.id {
                Text(String(localized: "map.route.destination_unverified")).font(.footnote)
            }
        } else {
            Text(String(localized: "map.route.destination_unverified")).font(.footnote)
        }
    }

    /// A page can omit the selected public CNPJ. Resolve only on a tap, with no vehicle or GPS data.
    private func resolvePendingRoute() async {
        guard let id = pendingRouteID else { return }
        defer {
            if !Task.isCancelled, pendingRouteID == id { pendingRouteID = nil }
        }
        guard let loaded, input == loaded.input, let city = loaded.input.city,
              let estimate = loaded.cards.first(where: { $0.id == id })?.estimate,
              let station = estimate.station, let cnpj = BrazilianCNPJ.normalized(station.cnpj),
              estimate.needsDirectoryLookup(in: app.stations, city: city), !app.isOfflineSimulation else { return }
        let dossier = try? await app.socialReadClient().fetchStationDossier(.legacyCNPJ(cnpj))
        guard !Task.isCancelled, pendingRouteID == id, input == loaded.input, !app.isOfflineSimulation else { return }
        guard let dossier, dossier.state == nil || dossier.state == city.state,
              let target = estimate.routeStation(in: [dossier.station], city: city),
              estimate.needsDirectoryLookup(in: app.stations, city: city) ||
                estimate.routeStation(in: app.stations, city: city)?.id == target.id else {
            failedRouteID = id
            return
        }
        routeTarget = target
    }

    private func sourceLabel(_ source: VehicleTankEstimate.Source) -> String {
        switch source {
        case .specific: return String(localized: "android.vehicle_price_source_specific")
        case .cheapest: return String(localized: "android.vehicle_price_source_cheapest")
        case .minimum: return String(localized: "tank.vehicle.minimum")
        }
    }
}

private extension ExplorePriceMetric {
    var title: String {
        switch self {
        case .average: return String(localized: "android.home_filter_default")
        case .minimum: return String(localized: "android.home_filter_lowest")
        case .maximum: return String(localized: "android.home_filter_highest")
        }
    }
}

/// The first feed page is scoped to one product and cannot stand in for this projection.
@MainActor
private struct MunicipalPriceCard: View {
    @ObservedObject var app: AppStateViewModel
    let metric: ExplorePriceMetric
    @Binding var retry: Int
    @Environment(\.colorScheme) private var colors
    @Environment(\.scenePhase) private var phase

    private struct Scope: Equatable {
        let environment: ApiEnvironment
        let city: Municipality
    }
    private struct Request: Equatable {
        let scope: Scope
        let offline: Bool
        let retry: Int
    }

    @State private var displayed: Scope?
    @State private var summary: CommunityCityPrices?
    @State private var loading = false
    @State private var failed = false
    @State private var cached = false
    @State private var connected = true
    @State private var generation = UUID()
    @State private var monitor: NWPathMonitor?

    private var scope: Scope? {
        app.selectedMunicipality.map { Scope(environment: app.snapshot.apiEnvironment, city: $0) }
    }

    private var active: Bool {
        phase == .active && app.hasAcceptedTerms && app.selectedTab == .explore &&
            app.explorePath.isEmpty && app.activeSheet == nil
    }

    private var request: Request? {
        guard active, let scope else { return nil }
        return Request(scope: scope, offline: !connected || app.isOfflineSimulation || scope.environment == .preview, retry: retry)
    }

    var body: some View {
        EnergiaCard {
            SourceTrustBadge(isOfficial: false, label: String(localized: "android.home_source_community"))
            Text(String(localized: "android.home_community_prices_title")).font(.headline)
            if scope == nil {
                Button(String(localized: "android.feed_choose_city")) { app.activeSheet = .locationPicker }
            } else if displayed == scope {
                if loading { ProgressView() }
                if let summary {
                    let dates = summary.items.map(\.expiresAt) + [summary.generatedAt.addingTimeInterval(60), Date()]
                    TimelineView(.explicit(dates.sorted())) { _ in
                        prices(summary, at: Date())
                    }
                } else if failed {
                    Text(String(localized: "android.home_community_unavailable"))
                }
                if failed {
                    Button(String(localized: "android.feed_retry")) { retry &+= 1 }
                }
            } else {
                ProgressView()
            }
            Button {
                app.activeSheet = .capturePrice
            } label: {
                Label(String(localized: "explore.capture_photo"), systemImage: "camera.fill")
            }
            .buttonStyle(.borderedProminent)
        }
        .task(id: request) { await reload(request) }
        .onChange(of: active, initial: true) { _, visible in watchNetwork(visible) }
        .onDisappear {
            generation = UUID()
            watchNetwork(false)
        }
    }

    @ViewBuilder
    private func prices(_ page: CommunityCityPrices, at now: Date) -> some View {
        let live = page.live(at: now)
        if let updated = live.map(\.updatedAt).max() {
            Text(String(localized: "android.home_community_updated", defaultValue: "Community · updated \(updated.formatted(date: .abbreviated, time: .shortened))"))
                .font(.caption)
                .foregroundStyle(.secondary)
            if cached || failed || now.timeIntervalSince(page.generatedAt) >= 60 {
                Text(String(localized: "android.feed_cached_hint")).font(.caption)
            }
            ForEach(live, id: \.product) { row in
                Divider()
                Button {
                    app.selectFuel(row.product)
                    app.selectTab(.community)
                } label: {
                    VStack(alignment: .leading, spacing: 3) {
                        Text(row.product.localizedName).font(.subheadline.weight(.medium))
                        Text(AbastevoTheme.formatBrlMilli(row.featured(metric)))
                            .font(.title2.bold())
                            .foregroundStyle(AbastevoTheme.fuelColor(row.product, colorScheme: colors))
                        Text(unit(row.product)).font(.caption)
                        Text(String(localized: "anp.week.station_count", defaultValue: "Stations: \(row.stationCount.formatted())"))
                            .font(.caption).foregroundStyle(.secondary)
                        if let count = row.confirmations(metric) {
                            Label(String(localized: "community.confirmation_count", defaultValue: "Confirmations: \(count.formatted())"), systemImage: "hand.thumbsup")
                                .font(.caption)
                        }
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityElement(children: .combine)
            }
        } else if failed {
            Text(String(localized: "android.home_community_unavailable"))
        } else if !loading {
            Text(String(localized: "android.home_community_empty"))
            Text(String(localized: "android.home_community_empty_hint")).font(.caption)
        }
    }

    private func unit(_ product: FuelProduct) -> String {
        switch product {
        case .lpgP13: return String(localized: "android.feed_unit_cylinder")
        case .cng: return String(localized: "android.feed_unit_m3")
        default: return String(localized: "android.feed_unit_litre")
        }
    }

    private func watchNetwork(_ visible: Bool) {
        monitor?.cancel()
        monitor = nil
        guard visible else { return }
        let next = NWPathMonitor()
        monitor = next
        next.pathUpdateHandler = { [weak next] path in
            let online = path.status != .unsatisfied
            Task { @MainActor [weak next] in
                guard let next, monitor === next else { return }
                connected = online
            }
        }
        next.start(queue: DispatchQueue(label: "com.anpfuel.municipal-prices"))
    }

    private func reload(_ target: Request?) async {
        guard !Task.isCancelled else { return }
        let token = UUID()
        generation = token
        loading = false
        guard let target else { return }
        let city = target.scope.city
        let origin = target.scope.environment.origin
        let cache = app.publicReadCache
        let snapshot = await Task.detached {
            cache.summary(origin: origin, state: city.state, code: city.ibgeCode)
        }.value
        guard !Task.isCancelled, token == generation, target == request else { return }
        summary = snapshot
        displayed = target.scope
        cached = summary != nil
        failed = target.offline
        guard !target.offline else { return }
        let client = AbastevoHttpClient(environment: target.scope.environment)
        var failures = 0
        while !Task.isCancelled && token == generation && target == request {
            loading = true
            do {
                let fresh = try await client.fetchCommunitySummary(city: city)
                guard !Task.isCancelled, token == generation, target == request else { return }
                summary = fresh
                failed = false
                cached = false
                failures = 0
                loading = false
                cache.saveSummary(fresh, origin: origin)
            } catch {
                guard !Task.isCancelled, token == generation, target == request else { return }
                failed = true
                loading = false
                failures += 1
                if failures >= 5 { return }
            }
            let delay: TimeInterval
            if failures > 0 {
                delay = TimeInterval(15 << (failures - 1))
            } else {
                let now = Date()
                let staleIn = (summary?.generatedAt.timeIntervalSince(now) ?? 0) + 60
                let expiresIn = summary?.live(at: now).map(\.expiresAt).min()?.timeIntervalSince(now) ?? 60
                delay = max(5, min(60, staleIn, expiresIn))
            }
            do { try await Task.sleep(for: .seconds(delay)) } catch { return }
        }
    }
}
