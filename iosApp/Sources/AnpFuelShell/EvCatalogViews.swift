import SwiftUI
import MapKit
import AnpFuelCore

enum EvText {
    static func verdict(_ verdict: ChargingCompatibilityVerdict) -> String {
        switch verdict {
        case .compatible: return String(localized: "android.charging_explore_compatible")
        case .unknown: return String(localized: "android.charging_explore_unknown_compat")
        case .incompatible: return String(localized: "android.charging_explore_incompatible")
        }
    }

    static func catalog(_ snapshot: EvCatalogSnapshot) -> String {
        snapshot.profile == EvCatalogService.nationalProfile
            ? String(localized: "ev.catalog.national") : String(localized: "ev.catalog.ocm")
    }

    static func day(_ epochSeconds: Int64) -> String {
        Date(timeIntervalSince1970: TimeInterval(epochSeconds)).formatted(date: .numeric, time: .omitted)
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

    /// The number alone, for texts that write the percent sign themselves.
    static func points(_ basisPoints: Int64) -> String {
        (Double(basisPoints) / 100).formatted(.number.precision(.fractionLength(0...2)))
    }

    static func kilowattHours(_ wattHours: Int64) -> String {
        (Double(wattHours) / 1_000).formatted(.number.precision(.fractionLength(0...1)))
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
                .rootPageTitle(String(localized: "android.ev_title"))
                .lightsTab(.map)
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
    @Environment(\.colorScheme) private var scheme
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
        CardPage(spacing: 8) {
            itinerary
            Divider()
            Text(String(localized: "android.ev_title")).font(.titleMedium).accessibilityAddTraits(.isHeader)
            Text(String(localized: "ev.trip.assumptions")).font(.bodySmall)
            vehicleSection
            energyFields
            actions
            if let plan { planSection(plan) }
        }
        .onAppear {
            ev.loadIfNeeded()
            let ids = electricVehicles.map(\.id)
            if !ids.contains(vehicleId) { vehicleId = ids.first ?? "" }
        }
        // The planner needs the catalog as much as the charging page does.
        .task(id: ev.isLoading) { ev.refreshIfMissing() }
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

    // MARK: Route

    @ViewBuilder private var itinerary: some View {
        if let preview {
            line(String(localized: "android.map22_origin"),
                 preview.origin.label.isEmpty ? String(localized: "ev.trip.my_location") : preview.origin.label)
            ForEach(Array(preview.waypoints.enumerated()), id: \.offset) { index, stop in
                Text(stop.label.isEmpty ? (index + 1).formatted() : stop.label).font(.bodyLarge)
            }
            line(String(localized: "android.map22_destination"), preview.destination.label)
            if preview.roads.avoidsMotorways || preview.roads.avoidsTolls {
                Text(String(localized: "android.map22_avoid")).font(.bodyLarge)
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
    }

    private func line(_ title: String, _ value: String) -> some View {
        Text(verbatim: title + ": " + value).font(.bodyLarge)
    }

    // MARK: Vehicle

    @ViewBuilder private var vehicleSection: some View {
        if electricVehicles.isEmpty {
            Text(String(localized: "ev.trip.register_vehicle")).foregroundStyle(AbastevoTheme.error(scheme))
            FormField(String(localized: "ev.trip.battery_kwh"), text: $manualBatteryText).decimalKeyboard()
        } else {
            Text(String(localized: "android.ev_vehicle")).font(.labelLarge)
            FlowRow(spacing: 8, lineSpacing: 4) {
                ForEach(electricVehicles) { vehicle in
                    MapChip(title: vehicle.name, isSelected: vehicle.id == selectedVehicle?.id) { vehicleId = vehicle.id }
                }
            }
        }
        if let vehicle = selectedVehicle {
            Text(String(
                localized: "android.ev_capacity", defaultValue: "Usable battery: \(EvText.kilowattHours(vehicle.batteryCapacityWh)) kWh"
            ))
            let plug = vehicle.chargeConnector == .unknown ? nil : vehicle.chargeConnector
            let plugName = plug?.label ?? String(localized: "android.ev_unknown")
            Text(String(localized: "android.ev_connector", defaultValue: "Connector: \(plugName)"))
            HomeChargingAction(viewModel: app, vehicleId: vehicle.id)
            if plug == nil {
                Text(String(localized: "android.ev_no_connector")).foregroundStyle(AbastevoTheme.error(scheme))
            }
        } else {
            CardPicker(String(localized: "ev.trip.connector"), selection: $connectorRaw) {
                ForEach(ChargingConnector.vehicleChoices) { connector in
                    Text(connector.label).tag(connector.rawValue)
                }
            }
        }
    }

    @ViewBuilder private var energyFields: some View {
        FormField(String(localized: "android.ev_soc"), text: $socText).decimalKeyboard()
            .accessibilityIdentifier("ev.soc")
        FormField(String(localized: "android.ev_reserve"), text: $reserveText).decimalKeyboard()
        FormField(String(localized: "android.ev_consumption"), text: $consumptionText).decimalKeyboard()
        FormField(String(localized: "android.ev_target"), text: $targetText).decimalKeyboard()
        if selectedVehicle?.propulsion == .plugInHybrid {
            FormField(String(localized: "android.ev_phev_share"), text: $phevShareText).decimalKeyboard()
        }
    }

    @ViewBuilder private var actions: some View {
        FlowRow(spacing: 8, lineSpacing: 8) {
            Button(String(localized: "android.ev_plan"), action: startPlan)
                .buttonStyle(.abastevoFilled)
                .disabled(requestID != nil
                    || (preview == nil && destinationText.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty))
                .accessibilityIdentifier("ev.calculate")
            if requestID != nil {
                Button(String(localized: "android.ev_cancel")) {
                    invalidate()
                    message = String(localized: "android.ev_status_cancelled")
                }
                .buttonStyle(.abastevoOutlined)
            }
        }
        if requestID != nil {
            ProgressView().progressViewStyle(.linear).accessibilityLabel(String(localized: "ev.trip.calculating"))
        }
        if ev.snapshot == nil { missingCatalog }
        if let message { Text(message).foregroundStyle(AbastevoTheme.error(scheme)) }
        if plan != nil, lastInput?.failures.isEmpty == false {
            Text(String(localized: "android.ev_replanned")).font(.bodySmall)
        }
    }

    /// Android's button opens the offline maps, which hold no charging catalog. This one downloads the catalog.
    @ViewBuilder private var missingCatalog: some View {
        Text(String(localized: "ev.trip.download_catalog")).font(.bodySmall)
        if ev.isLoading || ev.isRefreshing {
            ProgressView().progressViewStyle(.linear)
        } else {
            if let failure = ev.errorMessage { Text(failure).foregroundStyle(AbastevoTheme.error(scheme)) }
            Button(String(localized: "android.map_download")) { ev.refresh() }
                .buttonStyle(.abastevoOutlined)
                .accessibilityIdentifier("ev.downloadCatalog")
        }
    }

    // MARK: Plan

    @ViewBuilder
    private func planSection(_ plan: EvTripPlan) -> some View {
        if plan.status != .planned {
            Text(EvText.status(plan.status)).foregroundStyle(AbastevoTheme.error(scheme))
        }
        roadLine(plan)
        ForEach(uniqueCodes(plan.issues).prefix(8), id: \.self) { code in
            Text(EvText.issue(code)).font(.bodySmall)
        }
        ForEach(Array(plan.stops.enumerated()), id: \.offset) { index, stop in
            EvStopCard(index: index, stop: stop, fail: index == 0 ? { replanWithoutFirstStop(plan) } : nil)
        }
        if let arrival = (plan.arrivalSocBp ?? plan.mainRoute?.arrivalSocBp)?.value {
            Text(String(localized: "android.ev_final_arrival", defaultValue: "Estimated arrival charge: \(EvText.points(arrival))%"))
        }
        planNotes(plan)
        Button(String(localized: "android.ev_save"), action: savePlan)
            .buttonStyle(.abastevoOutlined)
            .disabled(alreadySaved || app.currentSavedMapScope == nil)
            .accessibilityIdentifier("ev.save")
        if let savedMessage { Text(savedMessage) }
    }

    @ViewBuilder
    private func roadLine(_ plan: EvTripPlan) -> some View {
        if let distance = plan.mainRoute?.road.distanceMeters {
            if let seconds = plan.mainRoute?.road.durationSeconds {
                let kilometres = (Double(distance) / 1_000).formatted(.number.precision(.fractionLength(0...1)))
                let minutes = ((seconds + 59) / 60).formatted()
                Text(String(localized: "android.ev_route", defaultValue: "Road route: \(kilometres) km · \(minutes) min"))
                    .accessibilityIdentifier("ev.road")
            } else {
                Text(String(localized: "ev.trip.distance", defaultValue: "Road distance: \(EvText.distance(Double(distance)))"))
            }
        }
    }

    /// What the estimate used. The energy and the count of checked chargers are iPhone lines.
    @ViewBuilder
    private func planNotes(_ plan: EvTripPlan) -> some View {
        Group {
            if let energy = plan.mainRoute?.energyWh.value {
                Text(String(localized: "ev.trip.energy_estimate", defaultValue: "Estimated trip energy: \(EvText.energy(energy))"))
            }
            Text(String(localized: "ev.trip.search_counts", defaultValue: "Stops: \(plan.stops.count.formatted()) · chargers checked: \(plan.candidateCount.formatted()) · route requests: \(plan.routeCalls.formatted())"))
            if plan.scope == .electricPortionOnly { Text(String(localized: "ev.trip.electric_share")) }
            if let snapshot = ev.snapshot, snapshot.sourceRevision == plan.sourceRevision {
                Text(String(localized: "ev.site.snapshot", defaultValue: "Catalog \(snapshot.profile), revision \(String(snapshot.sourceRevision.prefix(12))), saved \(AnpWeekText.age(since: Date(timeIntervalSince1970: TimeInterval(snapshot.savedAtEpochSeconds))))."))
                if ev.age == .stale { Text(String(localized: "android.charging_explore_source_stale")) }
            }
            Text(String(localized: "android.ev_no_live"))
        }
        .font(.bodySmall)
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

/// A charging stop of the plan, with everything the source does not say.
private struct EvStopCard: View {
    @Environment(\.colorScheme) private var scheme
    let index: Int
    let stop: EvPlannedStop
    let fail: (() -> Void)?

    private var unknown: String { String(localized: "android.ev_unknown") }

    /// Codes Android writes as facts of the stop, never twice.
    private var otherIssues: [EvIssueCode] {
        let facts: [EvIssueCode] = [.accessUnknown, .hoursUnknown, .powerUnknown, .tariffUnknown, .reportDateUnknown]
        return stop.issues.filter { !facts.contains($0) }
    }

    var body: some View {
        RowsCard {
            VStack(alignment: .leading, spacing: 4) {
                Text(String(localized: "android.ev_stop", defaultValue: "Charging stop \(index + 1)"))
                    .font(.titleSmall)
                    .accessibilityAddTraits(.isHeader)
                Text(stop.candidate.siteName).font(.bodyLarge)
                charge
                facts
                alternative
                if let fail {
                    Button(String(localized: "android.ev_fail_primary"), action: fail)
                        .buttonStyle(.abastevoOutlined)
                        .accessibilityIdentifier("ev.failPrimary")
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(12)
        }
    }

    @ViewBuilder private var charge: some View {
        Text(String(localized: "android.ev_arrival_soc", defaultValue: "Charge on arrival: \(EvText.points(stop.arrivalSocBp))%"))
        Text(String(localized: "android.ev_target_soc", defaultValue: "Charge target: \(EvText.points(stop.targetSocBp))%"))
        Text(String(
            localized: "android.ev_charge_energy", defaultValue: "Energy to the target: \(EvText.kilowattHours(stop.chargeEnergyWh)) kWh"
        ))
        let time = stop.minimumChargeSeconds.value.map(EvText.duration) ?? unknown
        Text(String(localized: "android.ev_charge_time", defaultValue: "Minimum charge time: \(time)"))
        let cost = stop.estimatedCostMilliBrl.value.map(AbastevoTheme.formatBrlMilli) ?? "?"
        Text(String(localized: "android.ev_charge_cost", defaultValue: "Estimated cost: \(cost)"))
        let power = stop.candidate.powerW.map(EvText.power) ?? unknown
        Text(String(localized: "android.ev_power", defaultValue: "Declared power: \(power)"))
        let tariff = stop.candidate.tariffMilliBrlPerKwh.map { AbastevoTheme.formatBrlMilli($0) + "/kWh" } ?? "?"
        Text(String(localized: "android.ev_tariff", defaultValue: "Tariff: \(tariff)"))
    }

    @ViewBuilder private var facts: some View {
        if stop.candidate.access == .unknown { Text(String(localized: "android.ev_access_unknown")) }
        if stop.candidate.hours == .unknown { Text(String(localized: "android.ev_hours_unknown")) }
        if stop.candidate.observedAt == nil {
            Text(String(localized: "android.ev_report_unknown"))
            Text(String(localized: "android.ev_provenance_static"))
        } else {
            Text(String(localized: "android.ev_provenance_community"))
        }
        ForEach(otherIssues, id: \.self) { issue in Text(EvText.issue(issue)).font(.bodySmall) }
    }

    @ViewBuilder private var alternative: some View {
        if let alternative = stop.alternative {
            Text(String(localized: "android.ev_alternative", defaultValue: "Alternative from failure: \(alternative.candidate.siteName)"))
                .font(.titleSmall)
            let arrival = alternative.arrivalSocBp.value.map(EvText.points) ?? unknown
            Text(String(localized: "android.ev_alternative_arrival", defaultValue: "Charge on arrival: \(arrival)%"))
            Text(String(localized: "android.ev_operation_unknown")).font(.bodySmall)
            ForEach(alternative.issues, id: \.self) { issue in Text(EvText.issue(issue)).font(.bodySmall) }
        } else {
            Text(String(localized: "android.ev_no_alternative")).foregroundStyle(AbastevoTheme.error(scheme))
        }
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
