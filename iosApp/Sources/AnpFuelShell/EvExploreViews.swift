import AnpFuelCore
import MapKit
import SwiftUI

/// Admitted charging catalog as a list (Android `ChargingExploreScreen.kt`).
public struct EvChargingExploreSheetView: View {
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var viewModel: AppStateViewModel
    @State private var showingSuggestion = false
    /// The vehicle whose card opened the page. The page then carries its name, as on Android.
    @State private var vehicleId: String?

    private var vehicle: VehicleRecord? {
        viewModel.snapshot.vehicles.first { $0.id == vehicleId }
    }

    public var body: some View {
        NavigationStack {
            EvExploreContent(app: viewModel, ev: viewModel.evCatalog, vehicle: vehicle) { showingSuggestion = true }
                .rootPageTitle(vehicle?.name ?? String(localized: "android.charging_explore_title"))
                .toolbar {
                    ToolbarItem(placement: .cancellationAction) {
                        PageBackButton { dismiss() }
                    }
                }
        }
        .onFirstAppear { vehicleId = viewModel.evCatalog.takeOpeningVehicle() }
        .pageCover(isPresented: $showingSuggestion) {
            SuggestStationSheetView(viewModel: viewModel, chargingSite: true)
        }
    }
}

struct EvExploreContent: View {
    @ObservedObject var app: AppStateViewModel
    @ObservedObject var ev: EvCatalogModel
    let vehicle: VehicleRecord?
    let addSite: () -> Void
    @State private var visibleLimit = 100

    /// Android opens this page from a vehicle and answers for its plug. Opened from the map, the iPhone does so when
    /// only one car has a plug.
    private var vehicleConnector: ChargingConnector? {
        if let vehicle { return vehicle.chargeConnector }
        let plugs = app.snapshot.vehicles.filter { $0.propulsion.supportsElectric }.compactMap(\.chargeConnector)
        return plugs.count == 1 ? plugs.first : nil
    }

    var body: some View {
        let near = app.recentMapCoordinate(at: .now).map { EvCoordinate(latitude: $0.latitude, longitude: $0.longitude) }
        let places = ev.filteredPlaces(city: app.selectedMunicipality, near: near)
        CardPage(spacing: 8) {
            EvCatalogSourceView(ev: ev, isOffline: app.isOfflineSimulation)
            FormField(String(localized: "ev.catalog.search"), text: $ev.filter.query)
            SegmentedChoice(
                label: String(localized: "ev.catalog.scope"), options: EvCatalogScope.allCases.map { ($0, $0.label) }, selection: $ev.scope
            )
            EvExploreFilters(filter: $ev.filter)
            EvCatalogRefresh(app: app, ev: ev, vehicle: vehicle)
            if ev.isLoading || (ev.snapshot == nil && ev.isRefreshing) {
                ProgressView().controlSize(.large).frame(maxWidth: .infinity).padding(.vertical, 24)
            } else if places.isEmpty {
                EmptyStateCard(
                    icon: "ev_station",
                    message: ev.snapshot == nil
                        ? String(localized: "android.charging_catalog_unavailable") : String(localized: "android.charging_explore_empty")
                )
            }
            LongRows(spacing: 8) {
                ForEach(places.prefix(visibleLimit)) { place in row(place, near: near) }
            }
            if places.count > visibleLimit {
                Button(String(localized: "android.charging_explore_more")) { visibleLimit += 100 }
                    .buttonStyle(.abastevoWideFilled)
            }
            if let message = ev.errorMessage {
                ErrorStateView(message: message) { ev.refresh() }
            } else {
                Button(String(localized: "android.charging_add_site"), action: addSite)
                    .buttonStyle(.abastevoWideText)
                    .accessibilityIdentifier("ev.addSite")
            }
        }
        .onAppear { ev.loadIfNeeded() }
        // Android downloads the catalog on the first visit.
        .task(id: ev.isLoading) { ev.refreshIfMissing() }
    }

    private func row(_ place: ChargingPlace, near: EvCoordinate?) -> some View {
        let connector = ev.filter.connector ?? vehicleConnector
        return LinkCard {
            EvPlaceDetailView(app: app, place: place, snapshot: ev.snapshot, vehicleConnector: connector)
        } label: {
            EvPlaceRow(place: place, snapshot: ev.snapshot, near: near, connector: connector)
        }
    }
}

/// Where the list comes from and how old it is.
struct EvCatalogSourceView: View {
    @ObservedObject var ev: EvCatalogModel
    let isOffline: Bool

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            if isOffline { PageNotice(text: String(localized: "android.banner_offline")) }
            Text(String(localized: "android.charging_explore_cached_notice"))
            if let snapshot = ev.snapshot {
                Text(String(localized: "android.charging_open_sources"))
                Text(String(
                    localized: "android.charging_explore_source",
                    defaultValue: "Source \(String(snapshot.sourceRevision.prefix(12))) · updated \(EvText.day(snapshot.savedAtEpochSeconds))"
                ))
                Text(snapshot.license)
            }
            if ev.age == .stale { Text(String(localized: "android.charging_explore_source_stale")) }
        }
        .font(.bodySmall)
        .foregroundStyle(.secondary)
    }
}

private struct EvExploreFilters: View {
    @Binding var filter: ChargingFilter

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            title(String(localized: "android.charging_explore_connector_label"))
            FlowRow {
                pill(String(localized: "android.charging_explore_all"), filter.connector == nil) { filter.connector = nil }
                ForEach(ChargingConnector.allCases) { connector in
                    pill(connector.label, filter.connector == connector) {
                        filter.connector = filter.connector == connector ? nil : connector
                    }
                }
            }
            FlowRow {
                pill(String(localized: "android.charging_explore_all_current"), filter.current == nil) { filter.current = nil }
                ForEach([ChargingCurrent.ac, .dc], id: \.self) { current in
                    pill(current.rawValue, filter.current == current) { filter.current = filter.current == current ? nil : current }
                }
                pill(String(localized: "android.charging_explore_public_only"), filter.publicOnly) { filter.publicOnly.toggle() }
            }
            title(String(localized: "android.map_filter_min_power"))
            FlowRow {
                pill(String(localized: "android.charging_explore_all"), filter.minPowerKw == nil) { filter.minPowerKw = nil }
                ForEach([22, 50, 150], id: \.self) { power in
                    pill("\(power) kW", filter.minPowerKw == power) { filter.minPowerKw = power }
                }
            }
        }
    }

    private func title(_ text: String) -> some View {
        Text(text).font(.titleSmall).accessibilityAddTraits(.isHeader)
    }

    private func pill(_ title: String, _ isSelected: Bool, action: @escaping () -> Void) -> some View {
        PillButton(title: title, selected: isSelected) {
            IosHaptics.lightTap()
            action()
        }
    }
}

/// Updates the saved list. Beside it, what charging at home costs.
private struct EvCatalogRefresh: View {
    @ObservedObject var app: AppStateViewModel
    @ObservedObject var ev: EvCatalogModel
    let vehicle: VehicleRecord?

    var body: some View {
        if let progress = ev.refreshProgress {
            HStack(spacing: 8) {
                if let expected = progress.expectedPages, expected > 0 {
                    ProgressView(value: Double(min(progress.pages, expected)), total: Double(expected))
                } else {
                    ProgressView().progressViewStyle(.linear)
                }
                Button(String(localized: "android.ev_cancel")) { ev.cancelRefresh() }.buttonStyle(.abastevoText)
            }
        } else {
            MapEqualRow {
                Button(String(localized: "android.charging_explore_refresh")) { ev.refresh() }
                    .buttonStyle(.abastevoWideOutlined)
                    .disabled(ev.isLoading)
                homeCharging
            }
        }
    }

    /// For the vehicle that opened the page. Opened from the map, it offers the cars that charge.
    @ViewBuilder private var homeCharging: some View {
        let cars = vehicle.map { [$0] } ?? app.snapshot.vehicles.filter(\.propulsion.supportsElectric)
        if cars.count > 1 {
            HomeChargingChoice(app: app, cars: cars)
        } else if let car = cars.first {
            HomeChargingAction(viewModel: app, vehicleId: car.id)
        }
    }
}

/// `HomeChargingAction` for more than one car: asks which one first.
private struct HomeChargingChoice: View {
    @ObservedObject var app: AppStateViewModel
    let cars: [VehicleRecord]
    @State private var isAsking = false
    @State private var shown: VehicleRecord?

    var body: some View {
        Button { isAsking = true } label: {
            Text(String(localized: "android.home_charging_action")).multilineTextAlignment(.center)
        }
            .buttonStyle(.abastevoWideOutlined)
            .accessibilityIdentifier("home_charging")
            .confirmationDialog(
                String(localized: "android.home_charging_action"), isPresented: $isAsking, titleVisibility: .visible
            ) {
                ForEach(cars) { car in
                    Button(car.name) { shown = car }
                }
                Button(String(localized: "android.action_cancel"), role: .cancel) {}
            }
            .sheet(item: $shown) { car in
                HomeChargingSheet(client: app.vehicleReferences.homeEnergy, isOffline: app.isOfflineSimulation, vehicle: car)
            }
    }
}

struct EvPlaceRow: View {
    @Environment(\.colorScheme) private var scheme
    let place: ChargingPlace
    let snapshot: EvCatalogSnapshot?
    let near: EvCoordinate?
    let connector: ChargingConnector?

    private var groups: String {
        if place.groups.isEmpty { return String(localized: "android.charging_explore_no_groups") }
        return place.groups.map { $0.connector.label + "/" + $0.current.rawValue }.joined(separator: ", ")
    }

    /// Distance and an unverified position stay on the iPhone, in the line of the source.
    private var meta: String {
        var parts: [String] = []
        if let near, let coordinate = place.coordinate { parts.append(EvText.distance(ChargingRules.distanceMeters(near, coordinate))) }
        if place.coordinate == nil { parts.append(String(localized: "ev.site.unverified_location")) }
        if let snapshot {
            parts.append(String(
                localized: "android.charging_explore_row_meta",
                defaultValue: "\(EvText.catalog(snapshot)) · updated \(EvText.day(snapshot.savedAtEpochSeconds))"
            ))
        }
        return parts.joined(separator: " · ")
    }

    var body: some View {
        Text(place.displayName).font(.titleMedium)
        if place.confirmedByTwoSources {
            Text(String(localized: "android.charging_place_two_sources")).font(.labelMedium)
        }
        Group {
            Text(EvText.verdict(ChargingRules.assess(vehicleConnector: connector, groups: place.groups)))
            Text(groups)
            if let address = place.addressLine { Text(address) }
            if !meta.isEmpty { Text(meta) }
        }
        .font(.bodySmall)
        .foregroundStyle(AbastevoTheme.muted(scheme))
    }
}

/// One connector group: plug, current, power, how many and who says so.
struct EvGroupLine: View {
    let group: ChargingConnectionGroup
    var owner: String?

    private var text: String {
        let plug = group.connector == .unknown && !group.rawConnectorCode.isEmpty ? group.rawConnectorCode : group.connector.label
        let power = group.powerW.map(EvText.power) ?? String(localized: "android.charging_explore_unknown")
        let count = group.reportedQuantity.map { "×" + $0.formatted() }
        return [plug, group.current.rawValue, power, count, owner].compactMap { $0 }.joined(separator: " · ")
    }

    var body: some View {
        Text(text).font(.bodyMedium).fixedSize(horizontal: false, vertical: true)
    }
}

/// A charging place (Android `ChargingPlaceDetailDialog`), as a page.
struct EvPlaceDetailView: View {
    let app: AppStateViewModel
    let place: ChargingPlace
    let snapshot: EvCatalogSnapshot?
    let vehicleConnector: ChargingConnector?

    var body: some View {
        CardPage {
            PageSection {
                Text(place.displayName).font(.titleLarge).accessibilityAddTraits(.isHeader)
                facts
                groups
                sources
            }
            NavigationLink(String(localized: "android.charging_place_report_status")) {
                ChargingCommunityView(app: app, place: place)
            }
            .buttonStyle(.abastevoWideFilled)
            if let coordinate = place.coordinate {
                Button(String(localized: "map.route.open_apple_maps")) { openAppleMaps(coordinate) }
            }
        }
        .pageTitle(String(localized: "ev.site.title"))
        .lightsTab(app.selectedTab == .map ? .map : nil)
    }

    @ViewBuilder private var facts: some View {
        if place.confirmedByTwoSources { Text(String(localized: "android.charging_place_two_sources")) }
        if let operatorName = place.operatorName {
            Text(String(localized: "android.charging_place_operator", defaultValue: "Operator · \(operatorName)"))
        }
        if let address = place.addressLine { Text(address) }
        Text(place.publicAccess == .publicAccess
             ? String(localized: "ev.site.public_access") : String(localized: "android.ev_access_unknown"))
        if let coordinate = place.coordinate {
            Text(String(localized: "ev.site.coordinates", defaultValue: "Verified coordinates: \(EvText.coordinate(coordinate))"))
        } else {
            Text(String(localized: "ev.site.unverified_location_details"))
        }
        if place.confidence == nil {
            Text(String(
                localized: "android.charging_explore_detail_points",
                defaultValue: "Reported points: \(Int(place.reportedPoints)) (equipment count may differ from connectors)"
            ))
        }
    }

    @ViewBuilder private var groups: some View {
        if place.groups.isEmpty { Text(String(localized: "android.charging_explore_no_groups")) }
        ForEach(place.groups) { group in
            EvGroupLine(group: group, owner: place.sources.first { $0.sourceKey == group.sourceKey }?.attribution)
        }
        if let vehicleConnector {
            Text(EvText.verdict(ChargingRules.assess(vehicleConnector: vehicleConnector, groups: place.groups)))
        }
    }

    private var sources: some View {
        VStack(alignment: .leading, spacing: 4) {
            if let snapshot {
                Text(String(
                    localized: "android.charging_explore_detail_source",
                    defaultValue: "Source revision: \(String(snapshot.sourceRevision.prefix(12)))"
                ))
            }
            if !place.sources.isEmpty {
                Text(String(localized: "android.settings_attribution_section")).font(.labelMedium)
                ForEach(credits, id: \.self) { credit in Text(credit) }
            }
            Text(String(localized: "android.charging_explore_detail_no_tariff"))
            Text(String(localized: "android.ev_operation_unknown"))
        }
        .font(.bodySmall)
        .fixedSize(horizontal: false, vertical: true)
    }

    private var credits: [String] {
        var seen: [String] = []
        for source in place.sources {
            let credit = source.attribution + " · " + source.license
            if !seen.contains(credit) { seen.append(credit) }
        }
        return seen
    }

    private func openAppleMaps(_ coordinate: EvCoordinate) {
        NavigationCoordinator.mapItem(
            EvRoutePoint(latitude: coordinate.latitude, longitude: coordinate.longitude, label: place.displayName)
        )
        .openInMaps(launchOptions: [MKLaunchOptionsDirectionsModeKey: MKLaunchOptionsDirectionsModeDriving])
    }
}

/// Map pin detail sheet.
struct EvPlaceDetailSheet: View {
    @Environment(\.dismiss) private var dismiss
    let app: AppStateViewModel
    let place: ChargingPlace
    let snapshot: EvCatalogSnapshot?

    var body: some View {
        NavigationStack {
            EvPlaceDetailView(app: app, place: place, snapshot: snapshot, vehicleConnector: nil)
                .environment(\.isRootPage, true)
                .toolbar {
                    ToolbarItem(placement: .cancellationAction) {
                        PageBackButton { dismiss() }
                    }
                }
        }
    }
}

/// Reports about a charging place, opened from its panel on the map.
struct ChargingCommunitySheet: View {
    @Environment(\.dismiss) private var dismiss
    let app: AppStateViewModel
    let place: ChargingPlace

    var body: some View {
        NavigationStack {
            ChargingCommunityView(app: app, place: place)
                .environment(\.isRootPage, true)
                .toolbar {
                    ToolbarItem(placement: .cancellationAction) {
                        PageBackButton { dismiss() }
                    }
                }
        }
    }
}
