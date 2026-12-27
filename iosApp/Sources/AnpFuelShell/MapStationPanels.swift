import AnpFuelCore
import CoreLocation
import SwiftUI

/// The annotation reflects only a quote already admitted by the visible station panel.
struct FocusedStationPrice: Equatable {
    let station: String
    let source: MapStationSource
    let fuel: FuelProduct
    let amount: String
}

/// What the map tells every panel about its size.
struct StationPanelSpace: Equatable {
    let height: CGFloat
    let compact: Bool

    func limit(expanded: Bool, routable: Bool) -> CGFloat {
        CGFloat(MapPanelLayout.limit(height: Double(height), expanded: expanded, compact: compact, routable: routable))
    }
}

/// Non-modal station panel (Android `StationPanel.kt`). A single dossier read supplies all products and both sources.
@MainActor
struct StationMapPanel: View {
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var survey: AnpSurveyModel
    let seed: StationRecord
    let space: StationPanelSpace
    @Binding var source: MapStationSource
    @Binding var expanded: Bool
    @Binding var focusedPrice: FocusedStationPrice?
    let openList: (() -> Void)?
    let close: () -> Void
    @State private var tab = StationPanelTab.prices
    @StateObject private var dossier = StationDossierModel()
    @State private var retry = UUID()
    @State private var route: StationRecord?
    @State private var report: StationRecord?
    @Environment(\.colorScheme) private var scheme

    private struct Read: Equatable {
        let origin: String
        let stationId: String
        let offline: Bool
        let retry: UUID
    }

    struct Row: Identifiable {
        let product: FuelProduct
        let price: MapStationPrice
        let cached: Date?
        let downloaded: Bool

        var id: FuelProduct { product }
    }

    private var read: Read {
        Read(origin: viewModel.snapshot.apiEnvironment.origin, stationId: seed.id,
             offline: viewModel.isOfflineSimulation, retry: retry)
    }

    private var station: StationRecord { dossier.canonicalStation ?? seed }
    private var fuel: FuelProduct { viewModel.snapshot.selectedFuel }
    private var notFound: Bool { dossier.identityState == .notFound }
    private var canRoute: Bool { !notFound && MapStationRoute.pin(for: station) != nil }
    private var brand: String {
        let name = StationText.display(station.brand)
        let known = name.isEmpty ? StationText.display(seed.brand) : name
        return known.isEmpty ? String(localized: "android.station_brand_unknown") : known
    }

    var body: some View {
        let local = survey.stationWeekPrices(cnpj: station.cnpj)
        TimelineView(.periodic(from: .now, by: 1)) { tick in
            let now = max(tick.date, Date())
            let rows = prices(local: local, now: now)
            let current = rows.first { $0.product == fuel }
            // A saved or undated price stays in the panel. Over the map it would read as today's.
            let quote = current.flatMap { row in
                row.cached == nil && row.price.observedDay != nil
                    ? FocusedStationPrice(station: seed.id, source: source, fuel: fuel, amount: Self.amount(row)) : nil
            }
            panel(rows, current: current, now: now)
                .onChange(of: quote, initial: true) { _, value in focusedPrice = value }
        }
        .task(id: seed.id) { await viewModel.refreshAuthorizedMapLocation() }
        .task(id: read) {
            do { try await Task.sleep(for: .milliseconds(100)) } catch { return }
            guard !Task.isCancelled else { return }
            await dossier.load(seed, on: viewModel)
        }
        .fullScreenCover(item: $route) { target in
            NativeRouteSheetView(viewModel: viewModel, station: target, source: source).abastevoDefaults()
        }
        .pageCover(item: $report, onDismiss: { retry = UUID() }) { target in
            CapturePriceSheetView(viewModel: viewModel, station: target)
        }
    }

    private func panel(_ rows: [Row], current: Row?, now: Date) -> some View {
        let metres = distance(at: now)
        return StationPanelFrame(
            title: StationText.display(station.name),
            subtitle: [brand, metres.map(MapPanelText.straightLine)].compactMap { $0 }.joined(separator: " · "),
            limit: space.limit(expanded: expanded, routable: canRoute), compact: space.compact, routable: canRoute,
            expanded: $expanded, tab: tab, favorite: favorite, close: close
        ) {
            hero(current, now: now)
            if expanded {
                StationPanelTabs(selection: $tab, compact: space.compact)
                    .padding(.top, 8)
                    .padding(.bottom, 4)
                details(rows, current: current, metres: metres)
            }
        } actions: {
            StationPanelActions(
                compact: space.compact, expanded: expanded, canRoute: canRoute,
                canReport: !notFound && CommunityWire.isUuid(station.id),
                reportLabel: String(localized: "android.map_sheet_report"),
                expand: { withAnimation(.easeOut(duration: 0.2)) { expanded = true } },
                report: { report = station }, profile: { viewModel.selectedStation = station }, route: openRoute
            )
        }
    }

    private var favorite: StationPanelFavorite {
        StationPanelFavorite(
            isSaved: viewModel.visibleSavedMap.hasStation(station.id),
            isEnabled: canRoute && viewModel.currentSavedMapScope != nil
        ) { viewModel.toggleSavedStation(station) }
    }

    /// Android draws the route over the same map, so this one opens without a page animation.
    private func openRoute() {
        var instant = Transaction()
        instant.disablesAnimations = true
        withTransaction(instant) { route = station }
    }

    // MARK: Price

    @ViewBuilder
    private func hero(_ current: Row?, now: Date) -> some View {
        StationPriceHero(
            caption: fuel.localizedName + " · " + source.title, quote: current.map(quote), message: missingPrice(now: now)
        )
        if current == nil, dossier.priceState == .unavailable, !notFound {
            Button(String(localized: "android.feed_retry")) { retry = UUID() }.buttonStyle(.abastevoText)
        }
        if !canRoute, dossier.identityState != .loading {
            Text(String(localized: "android.map_sheet_route_unavailable"))
                .font(.bodySmall)
                .foregroundStyle(AbastevoTheme.muted(scheme))
        }
        if let message = viewModel.savedMapMessage {
            Text(message).font(.bodySmall).foregroundStyle(AbastevoTheme.muted(scheme))
        }
    }

    private func quote(_ row: Row) -> StationPriceHero.Quote {
        StationPriceHero.Quote(
            amount: Self.amount(row), unit: Self.unit(row.product),
            condition: PriceConditionKind.standard.localizedLabel, date: date(row)
        )
    }

    private func missingPrice(now: Date) -> String {
        if notFound { return String(localized: "station.dossier.not_found") }
        if dossier.priceState == .loading { return String(localized: "android.map_sheet_loading_price") }
        if source == .community, let quote = dossier.community[fuel] {
            if quote.availability == .disputed { return String(localized: "station.dossier.community_disputed") }
            if quote.freshness == "STALE" || quote.expiryDate.map({ $0 <= now }) == true {
                return String(localized: "station.dossier.community_expired")
            }
        }
        if dossier.priceState == .unavailable { return String(localized: "android.map_sheet_price_load_failed") }
        return String(localized: "android.map_sheet_no_price")
    }

    /// Never round away the third decimal of a pump price. The survey file often has only two.
    static func amount(_ row: Row) -> String {
        guard row.downloaded else { return AbastevoTheme.formatBrlMilli(row.price.amountMilli) }
        return (Decimal(row.price.amountMilli) / 1_000).formatted(.currency(code: "BRL").precision(.fractionLength(2...3)))
    }

    static func unit(_ product: FuelProduct) -> String { product == .cng ? "m³" : product.shortUnitLabel }

    private func date(_ row: Row) -> String {
        let day = row.price.observedDay.map(AnpWeekText.day) ?? String(localized: "android.station_date_unknown")
        if row.cached != nil { return day + " · " + String(localized: "android.map_sheet_cached_price") }
        if let week = row.price.week, week.endIso < AnpCalendar.localTodayIso() {
            return day + " · " + String(localized: "android.station_past_survey")
        }
        return day
    }

    // MARK: Tabs

    @ViewBuilder
    private func details(_ rows: [Row], current: Row?, metres: Int?) -> some View {
        switch tab {
        case .prices: pricesTab(rows, current: current)
        case .place:
            StationPlaceTab(
                address: StationText.address(station.address.isEmpty ? seed.address : station.address),
                details: [
                    dossier.identity?.secondaryLegalName.map(StationText.display), metres.map(MapPanelText.straightLine),
                    canRoute ? MapPanelText.quality(station.pinTier) : String(localized: "android.map_location_unknown"),
                ].compactMap { $0 },
                openList: openList
            )
        case .source: sourceTab(current)
        }
    }

    private func pricesTab(_ rows: [Row], current: Row?) -> some View {
        let ordered = rows.filter { $0.product == fuel } + rows.filter { $0.product != fuel }
        return VStack(alignment: .leading, spacing: 8) {
            StationSourceChips(source: $source, showsLabel: true)
            if ordered.isEmpty {
                Text(emptyRows).font(.bodyLarge).foregroundStyle(AbastevoTheme.muted(scheme))
            }
            ForEach(ordered) { row in
                if row.id != ordered.first?.id { RowDivider() }
                Button { viewModel.selectFuel(row.product) } label: { priceRow(row) }.buttonStyle(.plain)
            }
            if source == .anp, let week = current?.price.week {
                Text(String(format: String(localized: "android.station_detail_survey_week"), AnpWeekText.range(week)))
                    .font(.bodySmall)
                    .foregroundStyle(AbastevoTheme.muted(scheme))
            }
            if let current { tankCost(current) }
        }
        .padding(.bottom, 4)
    }

    private var emptyRows: String {
        switch dossier.priceState {
        case .loading: return String(localized: "android.map_sheet_loading_price")
        case .unavailable: return String(localized: "android.map_sheet_price_load_failed")
        default: return String(localized: "android.station_no_other_prices")
        }
    }

    private func priceRow(_ row: Row) -> some View {
        HStack(spacing: 12) {
            VStack(alignment: .leading, spacing: 0) {
                Text(row.product.localizedName).font(.bodyLarge).foregroundStyle(AbastevoTheme.primary(scheme))
                Text(date(row)).font(.bodySmall).foregroundStyle(AbastevoTheme.muted(scheme))
            }
            .multilineTextAlignment(.leading)
            .frame(maxWidth: .infinity, alignment: .leading)
            Text(verbatim: Self.amount(row) + " / " + Self.unit(row.product))
                .font(.titleMedium.monospacedDigit())
                .foregroundStyle(AbastevoTheme.primary(scheme))
                .multilineTextAlignment(.trailing)
        }
        .padding(.vertical, 4)
        .frame(minHeight: 44)
        .contentShape(Rectangle())
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(row.product == fuel ? .isSelected : [])
    }

    /// Cost of a full tank of each vehicle that takes this fuel. Only the iPhone shows it here.
    private func tankCost(_ row: Row) -> some View {
        ForEach(viewModel.snapshot.vehicles) { vehicle in
            if let total = MapStationPrice.tankMilli(vehicle: vehicle, product: row.product, unitMilli: row.price.amountMilli) {
                let capacity = (Decimal(vehicle.tankCapacityMilliLiters) / 1_000).formatted()
                RowDivider()
                HStack(spacing: 12) {
                    VStack(alignment: .leading, spacing: 0) {
                        Text(String(localized: "android.home_tank_fill_cost_title")).font(.bodyLarge)
                        Text(String(format: String(localized: "android.home_tank_fill_cost_vehicle_format"), vehicle.name, capacity))
                            .font(.bodySmall)
                            .foregroundStyle(AbastevoTheme.muted(scheme))
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                    Text((Decimal(total) / 1_000).formatted(.currency(code: "BRL").precision(.fractionLength(2))))
                        .font(.titleMedium.monospacedDigit())
                }
                .foregroundStyle(AbastevoTheme.primary(scheme))
                .padding(.vertical, 4)
                .accessibilityElement(children: .combine)
            }
        }
    }

    private func sourceTab(_ current: Row?) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            if source == .community {
                Text(String(localized: "android.map_sheet_source_label", defaultValue: "Source: \(source.title)")).font(.titleSmall)
            }
            Group {
                if let day = current?.price.observedDay.map(AnpWeekText.day) {
                    Text(source == .anp
                         ? String(format: String(localized: "android.stations_collected_at_label"), day)
                         : String(format: String(localized: "android.map_sheet_observed_on"), day))
                }
                if let cached = current?.cached { Text(viewModel.cachedLabel(cached)) }
                if current?.downloaded == true { Text(String(localized: "map.station.downloaded")) }
            }
            .font(.bodySmall)
            .foregroundStyle(AbastevoTheme.muted(scheme))
            if source == .anp { MapAnpSourceLink() }
            if let identity = dossier.identity { StationDirectorySourcesCard(dossier: identity) }
        }
        .padding(.bottom, 4)
    }

    // MARK: Data

    private func distance(at now: Date) -> Int? {
        guard canRoute else { return nil }
        return MapPanelText.metres(
            from: viewModel.recentMapCoordinate(at: now), latitude: station.latitude, longitude: station.longitude
        )
    }

    private func prices(local: [AnpStationWeekPrice], now: Date) -> [Row] {
        guard !notFound, dossier.matches(seed: seed, origin: read.origin) else { return [] }
        return FuelProduct.allCases.compactMap { product in
            switch source {
            case .anp:
                if let week = survey.stationWeek, week == survey.mapWeek,
                   let price = MapStationPrice.downloaded(local, product: product, week: week) {
                    return Row(product: product, price: price, cached: nil, downloaded: true)
                }
                guard let official = dossier.officialRead,
                      let price = MapStationPrice.official(official.prices, product: product, week: survey.mapWeek)
                else { return nil }
                switch official.source {
                case .live: return Row(product: product, price: price, cached: nil, downloaded: false)
                case .cached(let date): return Row(product: product, price: price, cached: date, downloaded: false)
                case .anpDownload: return nil
                }
            case .community:
                guard let price = MapStationPrice.community(dossier.community[product], now: now) else { return nil }
                return Row(product: product, price: price, cached: nil, downloaded: false)
            }
        }
    }
}

/// Panel of a charging place, in the same frame. ANP never supplies an electric tariff, so only the community can.
@MainActor
struct ChargingMapPanel: View {
    @ObservedObject var app: AppStateViewModel
    let place: ChargingPlace
    let space: StationPanelSpace
    /// Connector of the map's filters, which the price has to match.
    let connector: ChargingConnector?
    @Binding var source: MapStationSource
    @Binding var expanded: Bool
    @Binding var focusedAmount: String?
    let openList: (() -> Void)?
    let close: () -> Void
    @State private var tab = StationPanelTab.prices
    @State private var reports: [ChargingReport]?
    @State private var failed = false
    @State private var retry = UUID()
    @State private var profile = false
    @State private var community = false
    @Environment(\.colorScheme) private var scheme

    private struct Read: Equatable {
        let origin: String
        let offline: Bool
        let wanted: Bool
        let retry: UUID
    }

    private var read: Read {
        Read(origin: app.snapshot.apiEnvironment.origin, offline: app.isOfflineSimulation, wanted: source == .community, retry: retry)
    }

    private var canRoute: Bool { place.coordinate != nil }
    private var best: ChargingReport? {
        guard source == .community, let reports else { return nil }
        return MapChargingPrice.best(reports, connector: connector)
    }
    private var metres: Int? {
        place.coordinate.flatMap {
            MapPanelText.metres(from: app.recentMapCoordinate(at: .now), latitude: $0.latitude, longitude: $0.longitude)
        }
    }

    var body: some View {
        StationPanelFrame(
            title: StationText.display(place.displayName),
            subtitle: [String(localized: "android.map_filter_charging"), metres.map(MapPanelText.straightLine)]
                .compactMap { $0 }.joined(separator: " · "),
            limit: space.limit(expanded: expanded, routable: canRoute), compact: space.compact, routable: canRoute,
            expanded: $expanded, tab: tab, favorite: favorite, close: close
        ) {
            hero
            if expanded {
                StationPanelTabs(selection: $tab, compact: space.compact)
                    .padding(.top, 8)
                    .padding(.bottom, 4)
                details
            }
        } actions: {
            StationPanelActions(
                compact: space.compact, expanded: expanded, canRoute: canRoute,
                reportLabel: String(localized: "android.map_sheet_charge_report"),
                expand: { withAnimation(.easeOut(duration: 0.2)) { expanded = true } },
                report: { community = true }, profile: { profile = true }, route: openRoute
            )
        }
        .task(id: read) { await load() }
        .onChange(of: quote?.conditional == false ? quote?.amount : nil, initial: true) { _, amount in focusedAmount = amount }
        .pageCover(isPresented: $profile) {
            EvPlaceDetailSheet(app: app, place: place, snapshot: app.evCatalog.snapshot)
        }
        .pageCover(isPresented: $community, onDismiss: { retry = UUID() }) {
            ChargingCommunitySheet(app: app, place: place)
        }
    }

    private var favorite: StationPanelFavorite {
        StationPanelFavorite(
            isSaved: app.visibleSavedMap.hasStation(place.id),
            isEnabled: canRoute && app.currentSavedMapScope != nil && CommunityWire.isUuid(place.id)
        ) { app.toggleSavedCharger(place) }
    }

    private func load() async {
        reports = nil
        failed = false
        guard read.wanted else { return }
        guard !app.isOfflineSimulation else {
            failed = true
            return
        }
        let answer = try? await app.publicClient.chargingReports(placeId: place.id)
        guard !Task.isCancelled else { return }
        reports = answer
        failed = answer == nil
    }

    private func openRoute() {
        guard let point = place.coordinate else { return }
        var instant = Transaction()
        instant.disablesAnimations = true
        withTransaction(instant) {
            app.navigationDestination = NavigationDestination(
                title: StationText.display(place.displayName), latitude: point.latitude, longitude: point.longitude, allowsWaze: true
            )
        }
    }

    @ViewBuilder private var hero: some View {
        let product = best?.connector.label ?? String(localized: "android.map_filter_charging")
        StationPriceHero(caption: product + " · " + source.title, quote: quote, message: message)
        if source == .anp {
            Button(String(localized: "android.map_sheet_show_community")) { source = .community }
                .buttonStyle(.abastevoText)
        } else if failed {
            Button(String(localized: "android.feed_retry")) { retry = UUID() }.buttonStyle(.abastevoText)
        }
        if !canRoute {
            Text(String(localized: "android.map_sheet_route_unavailable"))
                .font(.bodySmall)
                .foregroundStyle(AbastevoTheme.muted(scheme))
        }
        if let message = app.savedMapMessage {
            Text(message).font(.bodySmall).foregroundStyle(AbastevoTheme.muted(scheme))
        }
    }

    private var quote: StationPriceHero.Quote? {
        guard let best, let milli = best.priceMilliBrlPerKwh else { return nil }
        return StationPriceHero.Quote(
            amount: (Decimal(milli) / 1_000).formatted(.currency(code: "BRL").precision(.fractionLength(3))), unit: "kWh",
            condition: ChargingReportText.condition(best.condition), conditional: best.condition != .standard,
            date: AnpWeekText.day(best.observedDay)
        )
    }

    private var message: String {
        if source == .anp { return String(localized: "android.map_sheet_anp_no_tariff") }
        if failed { return String(localized: "android.map_sheet_price_load_failed") }
        return reports == nil ? String(localized: "android.map_sheet_loading_price") : String(localized: "android.map_sheet_no_price")
    }

    @ViewBuilder private var details: some View {
        switch tab {
        case .prices:
            VStack(alignment: .leading, spacing: 8) {
                StationSourceChips(source: $source, showsLabel: true)
                if place.groups.isEmpty {
                    Text(String(localized: "android.charging_explore_no_groups")).foregroundStyle(AbastevoTheme.muted(scheme))
                }
                ForEach(place.groups) { group in EvGroupLine(group: group) }
            }
            .font(.bodyMedium)
            .padding(.bottom, 4)
        case .place:
            StationPlaceTab(
                address: StationText.address(place.addressLine ?? ""),
                details: [
                    metres.map(MapPanelText.straightLine),
                    canRoute ? String(localized: "android.map_location_charging_source") : String(localized: "android.map_location_unknown"),
                    place.publicAccess == .publicAccess
                        ? String(localized: "ev.site.public_access") : String(localized: "android.ev_access_unknown"),
                ].compactMap { $0 },
                openList: openList
            )
        case .source: sourceTab
        }
    }

    private var sourceTab: some View {
        VStack(alignment: .leading, spacing: 8) {
            if let day = best?.observedDay {
                Text(String(format: String(localized: "android.map_sheet_observed_on"), AnpWeekText.day(day)))
            }
            Text(String(localized: "android.charging_open_sources"))
            if place.confirmedByTwoSources { Text(String(localized: "android.charging_place_two_sources")) }
            ForEach(Array(place.sources.enumerated()), id: \.offset) { _, source in
                Text(verbatim: [source.source, source.attribution, source.license].joined(separator: " · "))
            }
            Text(String(localized: "android.ev_operation_unknown"))
        }
        .font(.bodySmall)
        .foregroundStyle(AbastevoTheme.muted(scheme))
        .padding(.bottom, 4)
    }
}

/// Texts both panels share.
enum MapPanelText {
    static func metres(from fix: CLLocationCoordinate2D?, latitude: Double, longitude: Double) -> Int? {
        guard let fix else { return nil }
        let metres = CLLocation(latitude: fix.latitude, longitude: fix.longitude)
            .distance(from: CLLocation(latitude: latitude, longitude: longitude))
        guard metres.isFinite, metres >= 0 else { return nil }
        return Int(metres)
    }

    static func straightLine(_ metres: Int) -> String {
        String(localized: "android.station_straight_line", defaultValue: "\(metres) m straight-line distance")
    }

    static func quality(_ tier: CoordinatePinTier) -> String {
        switch tier {
        case .reviewed: return String(localized: "android.map_location_reviewed")
        case .osmMapped: return String(localized: "android.map_location_osm_mapped")
        case .anpReported: return String(localized: "android.map_location_anp_reported")
        case .addressPoint: return String(localized: "android.map_location_address_point")
        case .cityCentroid: return String(localized: "android.map_location_city_centroid")
        }
    }
}

/// Names the source of the ANP prices and opens its page (Android `AnpSourceLink.kt`).
struct MapAnpSourceLink: View {
    var body: some View {
        if let url = URL(string: AnpEndpoints.listingPageUrl) {
            Link(destination: url) { Text(String(localized: "android.prices_anp_attribution")) }
                .buttonStyle(.abastevoText)
        }
    }
}
