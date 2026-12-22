import SwiftUI
import MapKit
import AnpFuelCore

/// Admitted EV charging catalog: Explore list, filters, place detail and the trip planner.
public struct EvChargingExploreSheetView: View {
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var viewModel: AppStateViewModel
    @State private var showingSuggestion = false

    public var body: some View {
        NavigationStack {
            EvExploreContent(app: viewModel, ev: viewModel.evCatalog)
                .rootPageTitle(String(localized: "ev.catalog.title"))
                .toolbar {
                    ToolbarItem(placement: .cancellationAction) {
                        PageBackButton { dismiss() }
                    }
                    ToolbarItem(placement: .primaryAction) {
                        Button {
                            showingSuggestion = true
                        } label: {
                            Label(String(localized: "android.charging_add_site"), systemImage: "plus")
                        }
                    }
                }
        }
        .pageCover(isPresented: $showingSuggestion) {
            SuggestStationSheetView(viewModel: viewModel, chargingSite: true)
        }
    }
}

struct EvExploreContent: View {
    @ObservedObject var app: AppStateViewModel
    @ObservedObject var ev: EvCatalogModel
    @State private var visibleLimit = 100

    private let powerOptions = [0, 7, 22, 50, 150]

    var body: some View {
        let near = app.recentMapCoordinate(at: .now).map { EvCoordinate(latitude: $0.latitude, longitude: $0.longitude) }
        let places = ev.filteredPlaces(city: app.selectedMunicipality, near: near)
        CardPage {
            PageSection(String(localized: "ev.catalog.catalog")) {
                EvCatalogStatusView(ev: ev)
            }
            FormField(String(localized: "ev.catalog.search"), text: $ev.filter.query)
            SegmentedChoice(
                label: String(localized: "ev.catalog.scope"), options: EvCatalogScope.allCases.map { ($0, $0.label) }, selection: $ev.scope
            )
            ChipPicker(
                title: String(localized: "android.charging_explore_connector_label"),
                values: [nil] + ChargingConnector.allCases.map(Optional.some), selection: $ev.filter.connector
            ) { $0?.label ?? String(localized: "android.charging_explore_all") }
            ChipPicker(
                title: String(localized: "ev.catalog.current"), values: [nil, .ac, .dc] as [ChargingCurrent?], selection: $ev.filter.current
            ) { $0.map(EvText.current) ?? String(localized: "android.charging_explore_all_current") }
            PillButton(title: String(localized: "android.charging_explore_public_only"), selected: ev.filter.publicOnly) {
                ev.filter.publicOnly.toggle()
            }
            ChipPicker(
                title: String(localized: "ev.catalog.min_power"), values: powerOptions,
                selection: Binding(
                    get: { ev.filter.minPowerKw ?? 0 },
                    set: { ev.filter.minPowerKw = $0 > 0 ? $0 : nil }
                )
            ) { $0 == 0 ? String(localized: "ev.catalog.any_power") : EvText.power(Int64($0) * 1_000) }
            GroupTitle(text: String(localized: "ev.catalog.site_count", defaultValue: "Charging sites (\(places.count.formatted()))"))
            if ev.isLoading {
                ProgressView().frame(maxWidth: .infinity)
            } else if ev.snapshot == nil {
                EmptyStateCard(icon: "ev_station", message: String(localized: "ev.catalog.not_downloaded"))
            } else if places.isEmpty {
                EmptyStateCard(icon: "ev_station", message: String(localized: "android.charging_explore_empty"))
            }
            ForEach(places.prefix(visibleLimit)) { place in
                LinkCard {
                    EvPlaceDetailView(app: app, place: place, snapshot: ev.snapshot, vehicleConnector: ev.filter.connector)
                } label: {
                    EvPlaceRow(place: place, near: near, connector: ev.filter.connector)
                }
            }
            if places.count > visibleLimit {
                Button(String(localized: "android.charging_explore_more")) { visibleLimit += 100 }
            }
        }
        .onAppear { ev.loadIfNeeded() }
    }
}

struct EvCatalogStatusView: View {
    @ObservedObject var ev: EvCatalogModel

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            if let snapshot = ev.snapshot {
                Text(snapshot.profile == EvCatalogService.nationalProfile ? String(localized: "ev.catalog.national") : String(localized: "ev.catalog.ocm"))
                    .font(.titleSmall)
                Text(String(localized: "ev.catalog.revision", defaultValue: "Sites: \(snapshot.places.count.formatted()) · revision \(String(snapshot.sourceRevision.prefix(12)))"))
                    .font(.bodySmall)
                    .foregroundStyle(.secondary)
                if let savedAt = ev.savedAt {
                    let freshness = ev.age == .stale ? String(localized: "ev.catalog.stale") : String(localized: "ev.catalog.current_snapshot")
                    Text(String(localized: "ev.catalog.saved_status", defaultValue: "Saved \(AnpWeekText.age(since: savedAt)) · \(freshness)"))
                        .font(.bodySmall)
                        .foregroundStyle(ev.age == .stale ? Color.orange : Color.secondary)
                }
                Text(String(localized: "ev.catalog.license", defaultValue: "Source: \(snapshot.license). Reference data only. Live availability is unknown."))
                    .font(.bodySmall)
                    .foregroundStyle(.secondary)
            } else {
                Text(String(localized: "ev.catalog.empty"))
                    .font(.bodyMedium)
            }
            if let progress = ev.refreshProgress {
                HStack {
                    if let expected = progress.expectedPages, expected > 0 {
                        ProgressView(value: Double(min(progress.pages, expected)), total: Double(expected))
                    } else {
                        ProgressView()
                    }
                    Text(String(localized: "ev.catalog.page", defaultValue: "Page \(progress.pages.formatted())"))
                        .font(.bodySmall)
                    Button(String(localized: "android.ev_cancel")) { ev.cancelRefresh() }
                        .font(.bodySmall)
                }
            } else {
                Button {
                    ev.refresh()
                } label: {
                    Text(String(localized: "android.charging_explore_refresh"))
                }
            }
            if let message = ev.errorMessage {
                Text(message)
                    .font(.bodySmall)
                    .foregroundStyle(AbastevoTheme.errorRed)
            }
        }
    }
}

struct EvPlaceRow: View {
    let place: ChargingPlace
    let near: EvCoordinate?
    let connector: ChargingConnector?

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack {
                Text(place.displayName)
                    .font(.titleMedium)
                Spacer()
                if let power = place.maxPowerW {
                    Text(EvText.power(power))
                        .font(.labelMedium)
                        .padding(.horizontal, 8)
                        .padding(.vertical, 3)
                        .background(AbastevoTheme.accentLight.opacity(0.16))
                        .clipShape(Capsule())
                }
            }
            if let operatorName = place.operatorName {
                Text(operatorName)
                    .font(.bodySmall)
                    .foregroundStyle(.secondary)
            }
            if let address = place.addressLine {
                Text(address)
                    .font(.bodySmall)
                    .foregroundStyle(.secondary)
            }
            HStack(spacing: 8) {
                Text(place.connectors.isEmpty ? String(localized: "android.charging_explore_no_groups") : place.connectors.map(\.label).joined(separator: ", "))
                    .font(.bodySmall)
                if let near, let coordinate = place.coordinate {
                    Text(EvText.distance(ChargingRules.distanceMeters(near, coordinate)))
                        .font(.bodySmall)
                        .foregroundStyle(.secondary)
                }
                if place.coordinate == nil {
                    Text(String(localized: "ev.site.unverified_location"))
                        .font(.bodySmall)
                        .foregroundStyle(.secondary)
                }
            }
            if let connector {
                EvCompatibilityBadge(verdict: ChargingRules.assess(vehicleConnector: connector, groups: place.groups))
            }
        }
        .padding(.vertical, 2)
    }
}

struct EvCompatibilityBadge: View {
    let verdict: ChargingCompatibilityVerdict

    var body: some View {
        switch verdict {
        case .compatible:
            Label(String(localized: "android.charging_explore_compatible"), systemImage: "checkmark.circle")
                .font(.bodySmall)
                .foregroundStyle(AbastevoTheme.accentLight)
        case .unknown:
            Label(String(localized: "android.charging_explore_unknown_compat"), systemImage: "questionmark.circle")
                .font(.bodySmall)
                .foregroundStyle(.secondary)
        case .incompatible:
            Label(String(localized: "android.charging_explore_incompatible"), systemImage: "xmark.circle")
                .font(.bodySmall)
                .foregroundStyle(AbastevoTheme.errorRed)
        }
    }
}

struct EvPlaceDetailView: View {
    let app: AppStateViewModel
    let place: ChargingPlace
    let snapshot: EvCatalogSnapshot?
    let vehicleConnector: ChargingConnector?

    var body: some View {
        CardPage {
            PageSection {
                Text(place.displayName).font(.titleLarge)
                if let operatorName = place.operatorName {
                    Text(String(localized: "android.charging_place_operator", defaultValue: "Operator · \(operatorName)"))
                }
                if let address = place.addressLine {
                    Text(address).foregroundStyle(.secondary)
                }
                Text(place.publicAccess == .publicAccess ? String(localized: "ev.site.public_access") : String(localized: "android.ev_access_unknown"))
                    .font(.bodySmall)
                if place.confirmedByTwoSources {
                    Label(String(localized: "android.charging_place_two_sources"), systemImage: "checkmark.seal")
                        .font(.bodySmall)
                }
                if let coordinate = place.coordinate {
                    Text(String(localized: "ev.site.coordinates", defaultValue: "Verified coordinates: \(EvText.coordinate(coordinate))"))
                        .font(.bodySmall)
                        .foregroundStyle(.secondary)
                    Button(String(localized: "map.route.open_apple_maps")) {
                        let item = MKMapItem(placemark: MKPlacemark(coordinate: CLLocationCoordinate2D(latitude: coordinate.latitude, longitude: coordinate.longitude)))
                        item.name = place.displayName
                        item.openInMaps(launchOptions: [MKLaunchOptionsDirectionsModeKey: MKLaunchOptionsDirectionsModeDriving])
                    }
                } else {
                    Text(String(localized: "ev.site.unverified_location_details"))
                        .font(.bodySmall)
                        .foregroundStyle(.secondary)
                }
            }
            NavigationLink(String(localized: "android.charging_place_report_status")) {
                ChargingCommunityView(app: app, place: place)
            }
            .buttonStyle(.abastevoWideFilled)
            PageSection(String(localized: "ev.site.connector_counts", defaultValue: "Connectors (groups: \(place.groups.count.formatted()) · reported points: \(place.reportedPoints.formatted()))")) {
                if place.groups.isEmpty {
                    Text(String(localized: "android.charging_explore_no_groups")).foregroundStyle(.secondary)
                }
                ForEach(place.groups) { group in
                    VStack(alignment: .leading, spacing: 2) {
                        Text("\(group.connector.label) · \(EvText.current(group.current))")
                            .font(.titleSmall)
                        Text(group.powerW.map(EvText.power) ?? String(localized: "ev.site.power_unknown"))
                            .font(.bodySmall)
                        if let quantity = group.reportedQuantity {
                            Text(String(localized: "ev.site.quantity", defaultValue: "Reported quantity: \(quantity.formatted())")).font(.bodySmall)
                        }
                        if group.connector == .unknown {
                            Text(String(localized: "ev.site.source_code", defaultValue: "Source code: \(group.rawConnectorCode)"))
                                .font(.bodySmall)
                                .foregroundStyle(.secondary)
                        }
                    }
                }
                if let vehicleConnector {
                    EvCompatibilityBadge(verdict: ChargingRules.assess(vehicleConnector: vehicleConnector, groups: place.groups))
                }
            }
            PageSection(String(localized: "ev.site.sources")) {
                ForEach(Array(place.sources.enumerated()), id: \.offset) { _, source in
                    VStack(alignment: .leading, spacing: 2) {
                        Text("\(source.source) · \(source.externalId)").font(.labelMedium)
                        Text(source.attribution).font(.bodySmall)
                        Text(source.license).font(.bodySmall).foregroundStyle(.secondary)
                    }
                }
                if let snapshot {
                    Text(String(localized: "ev.site.snapshot", defaultValue: "Catalog \(snapshot.profile), revision \(String(snapshot.sourceRevision.prefix(12))), saved \(AnpWeekText.age(since: Date(timeIntervalSince1970: TimeInterval(snapshot.savedAtEpochSeconds))))."))
                        .font(.bodySmall)
                        .foregroundStyle(.secondary)
                }
                Text(String(localized: "android.ev_operation_unknown"))
                    .font(.bodySmall)
                    .foregroundStyle(.secondary)
            }
        }
        .pageTitle(String(localized: "ev.site.title"))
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

enum EvText {
    static func current(_ current: ChargingCurrent) -> String {
        switch current {
        case .ac: return String(localized: "ev.catalog.ac")
        case .dc: return String(localized: "ev.catalog.dc")
        case .unknown: return String(localized: "android.charging_explore_unknown")
        }
    }

    static func power(_ powerW: Int64) -> String {
        let kw = Double(powerW) / 1_000
        let measurement = Measurement(value: kw, unit: UnitPower.kilowatts)
        return measurement.formatted(.measurement(
            width: .abbreviated,
            usage: .asProvided,
            numberFormatStyle: .number.precision(.fractionLength(kw >= 10 ? 0 : 1))
        ))
    }

    static func distance(_ meters: Double) -> String {
        let longDistance = meters >= 1_000
        let measurement = longDistance
            ? Measurement(value: meters / 1_000, unit: UnitLength.kilometers)
            : Measurement(value: meters, unit: UnitLength.meters)
        return measurement.formatted(.measurement(
            width: .abbreviated,
            usage: .asProvided,
            numberFormatStyle: .number.precision(.fractionLength(longDistance ? 1 : 0))
        ))
    }

    static func coordinate(_ value: EvCoordinate) -> String {
        "\(value.latitude.formatted(.number.precision(.fractionLength(5)))), \(value.longitude.formatted(.number.precision(.fractionLength(5))))"
    }

    static func percent(_ basisPoints: Int64) -> String {
        (Double(basisPoints) / 10_000).formatted(.percent.precision(.fractionLength(0...1)))
    }

    static func energy(_ wattHours: Int64) -> String {
        Measurement(value: Double(wattHours) / 1_000, unit: UnitEnergy.kilowattHours)
            .formatted(.measurement(width: .abbreviated, usage: .asProvided, numberFormatStyle: .number.precision(.fractionLength(1))))
    }

    static func duration(_ seconds: Int64) -> String {
        let minutes = max(1, seconds / 60 + (seconds % 60 == 0 ? 0 : 1))
        if minutes < 60 {
            return String(localized: "android.map_route_minutes", defaultValue: "\(minutes) min")
        }
        return String(localized: "android.map_route_hours_minutes", defaultValue: "\(minutes / 60) h \(minutes % 60) min")
    }

    static func issue(_ code: EvIssueCode) -> String {
        switch code {
        case .snapshotMissing: return String(localized: "ev.trip.snapshot_missing")
        case .coverageUnknown: return String(localized: "ev.trip.coverage_unknown")
        case .noCompatibleCandidate: return String(localized: "android.ev_status_no_candidates")
        case .noRoadRoute: return String(localized: "ev.trip.no_route")
        case .routeBudgetExhausted: return String(localized: "ev.trip.route_budget")
        case .roadWarning: return String(localized: "ev.trip.road_warning")
        case .accessUnknown: return String(localized: "android.ev_access_unknown")
        case .hoursUnknown: return String(localized: "android.ev_hours_unknown")
        case .powerUnknown: return String(localized: "ev.site.power_unknown")
        case .tariffUnknown: return String(localized: "android.ev_tariff_unknown")
        case .stopUnreachable: return String(localized: "ev.trip.stop_unreachable")
        case .destinationUnreachable: return String(localized: "android.ev_status_insufficient_energy")
        case .stopLimitReached: return String(localized: "ev.trip.stop_limit")
        case .noEvidencedAlternative: return String(localized: "android.ev_no_alternative")
        case .vehicleConnectorMissing: return String(localized: "ev.trip.connector_required")
        case .batteryMissing, .invalidBattery: return String(localized: "ev.trip.battery_required")
        case .consumptionMissing, .invalidConsumption: return String(localized: "android.ev_invalid_consumption")
        case .invalidTargetSoc: return String(localized: "android.ev_invalid_target")
        case .invalidRoute: return String(localized: "ev.trip.invalid_route")
        case .energyUnknown: return String(localized: "ev.trip.energy_unknown")
        case .invalidLimits, .invalidFailure: return String(localized: "android.ev_status_invalid")
        case .duplicateCandidate: return String(localized: "ev.trip.excluded")
        case .incompatibleConnector: return String(localized: "android.ev_incompatible")
        case .missingMaps, .routeTimeout, .routeNotReady: return String(localized: "ev.trip.no_route")
        case .routeCancelled: return String(localized: "android.ev_status_cancelled")
        case .accessPrivate: return String(localized: "android.ev_access_private")
        case .hoursClosed: return String(localized: "android.ev_hours_closed")
        case .reportDateUnknown: return String(localized: "android.ev_report_unknown")
        case .chargeTargetAlreadyMet: return String(localized: "ev.trip.reached_target")
        case .alternativeSameSite: return String(localized: "android.ev_alt_same_site")
        case .alternativeUnreachable: return String(localized: "android.ev_alt_unreachable")
        case .alternativeUnknownRoad: return String(localized: "android.ev_no_alternative")
        case .incomplete: return String(localized: "android.ev_status_budget")
        }
    }

    static func status(_ status: EvPlanStatus) -> String {
        switch status {
        case .planned: return String(localized: "android.ev_status_planned")
        case .invalidInput: return String(localized: "android.ev_status_invalid")
        case .noRoute: return String(localized: "ev.trip.no_route")
        case .insufficientData: return String(localized: "ev.trip.insufficient_data")
        case .noCandidates: return String(localized: "android.ev_status_no_candidates")
        case .insufficientEnergy: return String(localized: "android.ev_status_insufficient_energy")
        case .budgetExhausted: return String(localized: "android.ev_status_budget")
        case .cancelled: return String(localized: "android.ev_status_cancelled")
        }
    }
}

/// MAP-28 owner-declared inputs over the MAP-27 planner. Routes come from MapKit
/// (online); chargers come only from the admitted catalog snapshot.
public struct EvTripPlannerSheetView: View {
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var viewModel: AppStateViewModel

    public var body: some View {
        NavigationStack {
            EvPlannerContent(app: viewModel, ev: viewModel.evCatalog)
                .rootPageTitle(String(localized: "ev.trip.title"))
                .toolbar {
                    ToolbarItem(placement: .cancellationAction) {
                        PageBackButton { dismiss() }
                    }
                }
        }
    }
}

struct EvDriveRoute: Equatable {
    let origin: EvRoutePoint
    let waypoints: [EvRoutePoint]
    let destination: EvRoutePoint
    let roads: NavigationRoadChoices
}

#if DEBUG && targetEnvironment(simulator)
/// Predetermined short road for the UI fixture. No MapKit requests or actual device position.
private struct InterfaceDriveRoads: EvRoadRouter {
    func leg(points: [EvRoutePoint]) async -> EvRoadLeg {
        .ready(distanceMeters: 650, durationSeconds: 185, warnings: false, geometry: points)
    }
}
#endif

struct EvPlannerContent: View {
    @ObservedObject var app: AppStateViewModel
    @ObservedObject var ev: EvCatalogModel
    var preview: EvDriveRoute? = nil

    @AppStorage("ev-planner-connector") private var connectorRaw = ChargingConnector.ccs2.rawValue
    @AppStorage("ev-planner-soc") private var socText = "30"
    @AppStorage("ev-planner-reserve") private var reserveText = "10"
    @AppStorage("ev-planner-target") private var targetText = "80"
    @AppStorage("ev-planner-consumption") private var consumptionText = "180"
    @AppStorage("ev-planner-phev-share") private var phevShareText = "100"
    @State private var vehicleId = ""
    @State private var manualBatteryText = ""
    @State private var destinationText = ""
    @State private var originText = ""
    @State private var useCurrentLocation = true
    @State private var requestID: UUID?
    @State private var original: EvDriveRoute?
    @State private var alreadySaved = false
    @State private var plan: EvTripPlan?
    @State private var lastInput: EvTripInput?
    @State private var message: String?
    @State private var savedMessage: String?
    @State private var planTask: Task<Void, Never>?

    private var electricVehicles: [VehicleRecord] {
        app.snapshot.vehicles.filter { $0.propulsion.supportsElectric && $0.batteryCapacityWh > 0 }
    }

    private var selectedVehicle: VehicleRecord? {
        electricVehicles.first { $0.id == vehicleId } ?? electricVehicles.first
    }

    var body: some View {
        CardPage {
            vehicleSection()
            PageSection(String(localized: "ev.trip.energy")) {
                FormField(String(localized: "android.ev_soc"), text: $socText).decimalKeyboard()
                    .accessibilityIdentifier("ev.soc")
                FormField(String(localized: "android.ev_reserve"), text: $reserveText).decimalKeyboard()
                FormField(String(localized: "android.ev_target"), text: $targetText).decimalKeyboard()
                FormField(String(localized: "android.ev_consumption"), text: $consumptionText).decimalKeyboard()
            }
            routeSection()
            if let plan {
                planSections(plan)
            }
            Text(String(localized: "ev.trip.assumptions"))
                .font(.bodySmall)
                .foregroundStyle(.secondary)
        }
        .onAppear {
            ev.loadIfNeeded()
            let ids = electricVehicles.map(\.id)
            if !ids.contains(vehicleId) { vehicleId = ids.first ?? "" }
        }
        .onChange(of: electricVehicles.map(\.id)) { _, ids in
            if !ids.contains(vehicleId) { vehicleId = ids.first ?? "" }
        }
        .onChange(of: [vehicleId, manualBatteryText, connectorRaw, socText, reserveText, targetText,
                       consumptionText, phevShareText, originText, destinationText]) { _, _ in invalidate() }
        .onChange(of: useCurrentLocation) { _, _ in invalidate() }
        .onChange(of: selectedVehicle) { _, _ in invalidate() }
        .onChange(of: app.currentSavedMapScope) { _, _ in invalidate() }
        .onChange(of: ev.snapshot?.sourceRevision) { _, _ in invalidate() }
        .onChange(of: ev.snapshot?.profile) { _, _ in invalidate() }
        .onChange(of: ev.snapshot?.origin) { _, _ in invalidate() }
        .onChange(of: preview) { _, _ in invalidate() }
        .onDisappear { invalidate() }
    }

    private func vehicleSection() -> some View {
        PageSection(String(localized: "android.enterprise_assets_kind_vehicle")) {
            if electricVehicles.isEmpty {
                FormField(String(localized: "ev.trip.battery_kwh"), text: $manualBatteryText)
                    .decimalKeyboard()
                Text(String(localized: "ev.trip.register_vehicle"))
                    .font(.bodySmall)
                    .foregroundStyle(.secondary)
            } else {
                CardPicker(String(localized: "android.enterprise_assets_kind_vehicle"), selection: $vehicleId) {
                    ForEach(electricVehicles) { vehicle in
                        Text(vehicle.name).tag(vehicle.id)
                    }
                }
                if let vehicle = selectedVehicle {
                    Text(String(localized: "ev.trip.battery_value", defaultValue: "Usable battery: \(EvText.energy(vehicle.batteryCapacityWh))"))
                        .font(.bodySmall)
                    if vehicle.propulsion == .plugInHybrid {
                        FormField(String(localized: "android.ev_phev_share"), text: $phevShareText)
                            .decimalKeyboard()
                    }
                }
            }
            if let selectedVehicle {
                if let plug = selectedVehicle.chargeConnector, plug != .unknown {
                    LabeledContent(String(localized: "ev.trip.connector"), value: plug.label)
                } else {
                    Text(String(localized: "android.ev_no_connector")).foregroundStyle(.secondary)
                }
            } else {
                CardPicker(String(localized: "ev.trip.connector"), selection: $connectorRaw) {
                    ForEach(ChargingConnector.vehicleChoices) { connector in
                        Text(connector.label).tag(connector.rawValue)
                    }
                }
            }
        }
    }

    private func routeSection() -> some View {
        PageSection(String(localized: "ev.trip.route")) {
            if let preview {
                Text(preview.origin.label.isEmpty ? String(localized: "ev.trip.my_location") : preview.origin.label)
                ForEach(Array(preview.waypoints.enumerated()), id: \.offset) { index, stop in
                    Label(stop.label.isEmpty ? (index + 1).formatted() : stop.label, systemImage: "mappin")
                }
                Text(preview.destination.label).font(.titleMedium)
                if preview.roads.avoidsMotorways || preview.roads.avoidsTolls {
                    Text(String(localized: "android.map22_avoid")).foregroundStyle(.secondary)
                    if preview.roads.avoidsTolls { Text(String(localized: "android.map22_tolls")) }
                    if preview.roads.avoidsMotorways { Text(String(localized: "android.map22_motorways")) }
                }
            } else {
                Toggle(String(localized: "ev.trip.from_current"), isOn: $useCurrentLocation)
                if !useCurrentLocation {
                    FormField(String(localized: "ev.trip.origin"), text: $originText)
                }
                FormField(String(localized: "ev.trip.destination"), text: $destinationText)
            }
            if requestID != nil {
                ProgressView(String(localized: "ev.trip.calculating"))
                Button(String(localized: "android.ev_cancel")) {
                    invalidate()
                    message = String(localized: "android.ev_status_cancelled")
                }
            } else {
                Button(String(localized: "android.ev_plan"), action: startPlan)
                    .buttonStyle(.abastevoWideFilled)
                    .disabled(preview == nil && destinationText.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                    .accessibilityIdentifier("ev.calculate")
            }
            if ev.snapshot == nil {
                Text(String(localized: "ev.trip.download_catalog"))
                    .font(.bodySmall)
                    .foregroundStyle(.secondary)
            }
            if let message {
                Text(message).font(.bodySmall).foregroundStyle(AbastevoTheme.errorRed)
            }
        }
    }

    @ViewBuilder
    private func planSections(_ plan: EvTripPlan) -> some View {
        resultCard(plan)
        if !plan.stops.isEmpty {
            PageSection(String(localized: "ev.trip.suggested_stops")) {
                ForEach(Array(plan.stops.enumerated()), id: \.offset) { index, stop in
                    stopCard(stop, index: index)
                }
                Button(String(localized: "ev.trip.replan")) { replanWithoutFirstStop(plan) }
            }
        }
        let codes = uniqueCodes(plan.issues)
        if !codes.isEmpty {
            PageSection(String(localized: "ev.trip.warnings")) {
                ForEach(codes, id: \.self) { code in
                    Text(EvText.issue(code)).font(.bodySmall)
                }
            }
        }
    }

    private func stopCard(_ stop: EvPlannedStop, index: Int) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            Text("\((index + 1).formatted()). \(stop.candidate.siteName)").font(.titleMedium)
            Text("\(stop.candidate.connector.label) · \(stop.candidate.powerW.map(EvText.power) ?? String(localized: "ev.site.power_unknown"))")
                .font(.bodySmall)
            Text(String(localized: "ev.trip.stop_charge", defaultValue: "Arrive at \(EvText.percent(stop.arrivalSocBp)) · charge \(EvText.energy(stop.chargeEnergyWh)) to \(EvText.percent(stop.targetSocBp))"))
                .font(.bodySmall)
            if let seconds = stop.minimumChargeSeconds.value {
                Text(String(localized: "android.ev_charge_time", defaultValue: "Minimum charge time: \(EvText.duration(seconds))")).font(.bodySmall)
            }
            if let cost = stop.estimatedCostMilliBrl.value {
                Text(String(localized: "android.ev_charge_cost", defaultValue: "Estimated cost: \(AbastevoTheme.formatBrlMilli(cost))"))
            }
            Text(stop.candidate.observedAt == nil
                 ? String(localized: "android.ev_provenance_static")
                 : String(localized: "android.ev_provenance_community"))
                .font(.bodySmall)
            ForEach(stop.issues, id: \.self) { issue in
                Text(EvText.issue(issue)).font(.bodySmall).foregroundStyle(.secondary)
            }
            if let alternative = stop.alternative {
                Text(String(localized: "android.ev_alternative", defaultValue: "Alternative from failure: \(alternative.candidate.siteName)"))
                    .font(.bodySmall)
                    .foregroundStyle(.secondary)
                if let arrival = alternative.arrivalSocBp.value {
                    Text(String(localized: "android.ev_alternative_arrival", defaultValue: "Charge on arrival: \(EvText.percent(arrival))"))
                        .font(.bodySmall)
                }
                ForEach(alternative.issues, id: \.self) { issue in
                    Text(EvText.issue(issue)).font(.bodySmall).foregroundStyle(.secondary)
                }
            } else {
                Text(String(localized: "android.ev_no_alternative")).font(.bodySmall)
            }
        }
    }

    private func resultCard(_ plan: EvTripPlan) -> some View {
        PageSection(String(localized: "ev.trip.result", defaultValue: "Result: \(EvText.status(plan.status))")) {
            if lastInput?.failures.isEmpty == false {
                Label(String(localized: "android.ev_replanned"), systemImage: "arrow.triangle.2.circlepath")
            }
            if let distance = plan.mainRoute?.road.distanceMeters {
                if let seconds = plan.mainRoute?.road.durationSeconds {
                    Text(DriveFormat.estimate(metres: Double(distance), seconds: Double(seconds)))
                        .font(.titleMedium).accessibilityIdentifier("ev.road")
                } else {
                    Text(String(localized: "ev.trip.distance", defaultValue: "Road distance: \(EvText.distance(Double(distance)))"))
                }
            }
            if let energy = plan.mainRoute?.energyWh.value {
                Text(String(localized: "ev.trip.energy_estimate", defaultValue: "Estimated trip energy: \(EvText.energy(energy))"))
            }
            if let arrival = plan.arrivalSocBp?.value {
                Text(String(localized: "ev.trip.arrival", defaultValue: "Estimated arrival charge: \(EvText.percent(arrival))"))
                    .font(.titleMedium)
            }
            Text(String(localized: "ev.trip.search_counts", defaultValue: "Stops: \(plan.stops.count.formatted()) · chargers checked: \(plan.candidateCount.formatted()) · route requests: \(plan.routeCalls.formatted())"))
                .font(.bodySmall)
                .foregroundStyle(.secondary)
            if plan.scope == .electricPortionOnly {
                Text(String(localized: "ev.trip.electric_share"))
                    .font(.bodySmall)
            }
            if let snapshot = ev.snapshot, snapshot.sourceRevision == plan.sourceRevision {
                Text(String(localized: "ev.site.snapshot", defaultValue: "Catalog \(snapshot.profile), revision \(String(snapshot.sourceRevision.prefix(12))), saved \(AnpWeekText.age(since: Date(timeIntervalSince1970: TimeInterval(snapshot.savedAtEpochSeconds))))."))
                    .font(.bodySmall).foregroundStyle(.secondary)
                if ev.age == .stale { Text(String(localized: "ev.catalog.stale")) }
            }
            Text(String(localized: "android.ev_no_live")).font(.bodySmall)
            Button(String(localized: "android.ev_save"), action: savePlan)
                .buttonStyle(.abastevoWideOutlined)
                .disabled(alreadySaved || app.currentSavedMapScope == nil)
                .accessibilityIdentifier("ev.save")
            if let savedMessage { Text(savedMessage).font(.bodySmall) }
        }
    }

    private func uniqueCodes(_ issues: [EvIssue]) -> [EvIssueCode] {
        var seen: [EvIssueCode] = []
        for issue in issues where !seen.contains(issue.code) { seen.append(issue.code) }
        return seen
    }

    private func batteryInput() -> EvBatteryInput? {
        let capacity: Int64?
        var portion: Int64?
        if let vehicle = selectedVehicle {
            capacity = vehicle.batteryCapacityWh
            if vehicle.propulsion == .plugInHybrid {
                guard let share = EvPlannerInputParser.percentBp(phevShareText, min: 1, max: 100) else { return nil }
                portion = max(1, share / 10)
            }
        } else {
            capacity = try? PortableMoney.parseBatteryCapacityWh(manualBatteryText)
        }
        guard let soc = EvPlannerInputParser.percentBp(socText, min: 0, max: 100),
              let reserve = EvPlannerInputParser.percentBp(reserveText, min: 0, max: 100) else { return nil }
        return EvBatteryInput(capacityWh: capacity, socBp: soc, reserveBp: reserve, usablePermille: portion)
    }

    private var connector: ChargingConnector? {
        if let selectedVehicle { return selectedVehicle.chargeConnector }
        return ChargingConnector(rawValue: connectorRaw)
    }

    private func invalidate() {
        planTask?.cancel()
        planTask = nil
        requestID = nil
        plan = nil
        lastInput = nil
        original = nil
        alreadySaved = false
        message = nil
        savedMessage = nil
    }

    private func startPlan() {
        invalidate()
        guard let connector, connector != .unknown else {
            message = String(localized: "android.ev_no_connector")
            return
        }
        guard EvPlannerInputParser.percentBp(socText, min: 0, max: 100) != nil else {
            message = String(localized: "android.ev_invalid_soc")
            return
        }
        guard let reserve = EvPlannerInputParser.percentBp(reserveText, min: 0, max: 100) else {
            message = String(localized: "android.ev_invalid_reserve")
            return
        }
        if selectedVehicle?.propulsion == .plugInHybrid,
           EvPlannerInputParser.percentBp(phevShareText, min: 1, max: 100) == nil {
            message = String(localized: "android.ev_invalid_phev_share")
            return
        }
        guard let battery = batteryInput(), battery.capacityWh != nil else {
            message = String(localized: "ev.trip.check_energy")
            return
        }
        guard let target = EvPlannerInputParser.percentBp(targetText, min: 0, max: 100), target > reserve else {
            message = String(localized: "android.ev_invalid_target")
            return
        }
        guard let consumption = EvPlannerInputParser.consumptionMilli(consumptionText) else {
            message = String(localized: "android.ev_invalid_consumption")
            return
        }
        let destinationQuery = destinationText
        let originQuery = useCurrentLocation ? nil : originText
        let id = UUID()
        requestID = id
        planTask = Task { @MainActor in
            defer { finish(id) }
            let route: EvDriveRoute
            if let preview {
                route = preview
            } else {
                let start = await resolveOrigin(originQuery)
                guard current(id) else { return }
                guard let start else {
                    message = String(localized: "ev.trip.origin_unavailable")
                    return
                }
                let end = await search(destinationQuery)
                guard current(id) else { return }
                guard let end else {
                    message = String(localized: "ev.trip.destination_not_found")
                    return
                }
                route = EvDriveRoute(origin: start, waypoints: [], destination: end, roads: NavigationRoadChoices())
            }
            guard current(id) else { return }
            var input = EvTripInput(
                origin: route.origin, destination: route.destination, departureAt: Date(), battery: battery,
                consumption: EvConsumptionInput(consMilliWhPerKm: consumption), vehicleConnector: connector,
                chargeTargetSocBp: target
            )
            input.includePersonalWaypoints(route.waypoints)
            original = route
            await calculate(input, route: route, id: id)
        }
    }

    private func current(_ id: UUID) -> Bool {
        !Task.isCancelled && requestID == id
    }

    private func finish(_ id: UUID) {
        guard requestID == id else { return }
        requestID = nil
        planTask = nil
    }

    private func calculate(_ input: EvTripInput, route: EvDriveRoute, id: UUID) async {
        guard current(id), let connector = input.vehicleConnector else { return }
        let source = ev.candidateSource(connector: connector)
        let planner = EvTripPlanner(router: roadRouter(for: route))
        let result = await planner.plan(input, candidates: source)
        guard current(id) else { return }
        lastInput = input
        plan = result
    }

    private func roadRouter(for route: EvDriveRoute) -> any EvRoadRouter {
        #if DEBUG && targetEnvironment(simulator)
        if InterfaceTestData.isActive, ProcessInfo.processInfo.arguments.contains("-AbastevoElectricDrive") {
            return InterfaceDriveRoads()
        }
        #endif
        return MapKitEvRouter(roads: route.roads)
    }

    private func replanWithoutFirstStop(_ previous: EvTripPlan) {
        guard requestID == nil, let original, let next = lastInput?.afterPrimaryFailure(in: previous, at: Date()) else { return }
        let id = UUID()
        requestID = id
        plan = nil
        message = nil
        planTask = Task { @MainActor in
            defer { finish(id) }
            await calculate(next, route: original, id: id)
        }
    }

    /// Save the original itinerary, never the failed site or a predicted charging stop.
    private func savePlan() {
        guard requestID == nil, let original, plan != nil, !alreadySaved else { return }
        do {
            let from = original.origin.label.isEmpty ? String(localized: "ev.trip.my_location") : original.origin.label
            try app.saveRoutePlan(
                name: String("\(from.prefix(80)) - \(original.destination.label.prefix(40))".prefix(120)),
                points: [original.origin] + original.waypoints + [original.destination], roads: original.roads
            )
            alreadySaved = true
            savedMessage = String(localized: "android.ev_saved")
        } catch {
            savedMessage = (error as? SavedMapError ?? .localStorage).savedMessage
        }
    }

    private func resolveOrigin(_ query: String?) async -> EvRoutePoint? {
        if let query {
            return await search(query)
        }
        guard let coordinate = await app.requestRouteOrigin() else { return nil }
        return EvRoutePoint(latitude: coordinate.latitude, longitude: coordinate.longitude, label: String(localized: "ev.trip.my_location"))
    }

    private func search(_ text: String) async -> EvRoutePoint? {
        let query = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !query.isEmpty, !app.isOfflineSimulation else { return nil }
        let request = MKLocalSearch.Request()
        request.naturalLanguageQuery = query
        guard let response = try? await MKLocalSearch(request: request).start(),
              let item = response.mapItems.first else { return nil }
        let coordinate = item.placemark.coordinate
        guard CLLocationCoordinate2DIsValid(coordinate) else { return nil }
        return EvRoutePoint(latitude: coordinate.latitude, longitude: coordinate.longitude, label: item.name ?? query)
    }
}

extension View {
    /// Decimal keypad on iPhone and iPad; a no-op where the modifier does not exist.
    @ViewBuilder
    func decimalKeyboard() -> some View {
        #if os(iOS)
        self.keyboardType(.decimalPad)
        #else
        self
        #endif
    }
}
