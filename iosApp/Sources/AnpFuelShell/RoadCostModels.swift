import AnpFuelCore
import Combine
import Foundation
import MapKit

/// Road costs of the app: one toll catalog, one set of choices and the route planned on the map, shared by every
/// screen that shows them.
@MainActor
final class RoadCostCenter {
    let repository: any RoadCostReading
    let preferences: any RoadCostPreferences
    let planned: PlannedRouteHolder
    let routeTolls: RouteTollsModel
    let mapTolls: MapTollsModel

    init(host: AppStateViewModel) {
        let repository = Self.makeRepository(host)
        let preferences = RoadCostPreferenceStore()
        let planned = PlannedRouteHolder()
        let route = RouteTollsModel(host: host, repository: repository, preferences: preferences, planned: planned)
        self.repository = repository
        self.preferences = preferences
        self.planned = planned
        routeTolls = route
        mapTolls = MapTollsModel(repository: repository, route: route)
    }

    private static func makeRepository(_ host: AppStateViewModel) -> any RoadCostReading {
        #if DEBUG && targetEnvironment(simulator)
        if InterfaceTestData.isActive { return InterfaceRoadCosts() }
        #endif
        let clients = RoadCostClients(host: host)
        return RoadCostRepository(transport: RoadCostConnection { clients.current() })
    }
}

/// The client of the server in use.
@MainActor
private final class RoadCostClients {
    private weak var host: AppStateViewModel?
    private var kept: (environment: ApiEnvironment, client: RoadCostHttpClient)?

    init(host: AppStateViewModel) { self.host = host }

    /// Nil keeps the app offline: the copies on the device still answer.
    func current() -> RoadCostHttpClient? {
        guard let host, host.hasAcceptedTerms, !host.isOfflineSimulation else { return nil }
        let environment = host.snapshot.apiEnvironment
        guard environment != .preview else { return nil }
        if let kept, kept.environment == environment { return kept.client }
        let client = RoadCostHttpClient(environment: environment)
        kept = (environment, client)
        return client
    }
}

/// Asks for the connection on every request, so a changed setting counts at once.
private struct RoadCostConnection: RoadCostTransport {
    let client: @MainActor @Sendable () -> RoadCostHttpClient?

    func get(_ route: String, query: [URLQueryItem], etag: String?) async throws -> RoadCostAnswer {
        guard let client = await client() else { throw RoadCostError.unavailable }
        return try await client.get(route, query: query, etag: etag)
    }
}

extension AppStateViewModel {
    /// Fuel of a route with the person's own vehicle, or nil while a fact is missing (B-BR-ROAD-05).
    func routeFuel(distanceMeters: Double) -> RouteFuelEstimate? {
        guard let city = selectedMunicipality, let week = anpSurvey.displayWeek else { return nil }
        let rows = AnpWeekRows(week: week, averages: anpSurvey.cityAverages, stations: anpSurvey.displayStations)
        let owner = vehicleEditorContext.scope
        return RouteFuelRule.estimate(distanceMeters: distanceMeters, cars: snapshot.vehicles.map(routeFuelCar)) { car in
            guard let product = car.product else { return nil }
            let station = (try? vehicleDetails.load(id: car.id, scope: owner))?.preference.stationCNPJ
            return RouteFuelRule.price(of: product, station: station, city: city, rows: rows)
        }
    }

    private func routeFuelCar(_ vehicle: VehicleRecord) -> RouteFuelCar {
        RouteFuelCar(
            id: vehicle.id, name: vehicle.name, product: vehicle.propulsion.supportsFuel ? vehicle.primaryFuel : nil,
            measured: ledger.estimateScope.flatMap { ledger.estimatedEfficiency(for: vehicle.id, in: $0) },
            table: RouteFuelTable(vehicle.consumption, for: vehicle.primaryFuel)
        )
    }

    var expenseVehicles: [ExpenseVehicle] { snapshot.vehicles.map { ExpenseVehicle(id: $0.id, name: $0.name) } }
}

/// Tolls and fuel of the route planned on the map. It follows the route planner by itself.
@MainActor
final class RouteTollsModel: ObservableObject {
    @Published private(set) var state: RouteTollsState
    private let engine: RouteTollsEngine
    private weak var planner: NavigationCoordinator?
    private var watch: AnyCancellable?

    init(
        host: AppStateViewModel, repository: any RoadCostReading, preferences: any RoadCostPreferences,
        planned: PlannedRouteHolder
    ) {
        let engine = RouteTollsEngine(
            repository: repository, preferences: preferences, planned: planned,
            garage: RouteTollsEngine.Garage(
                fuel: { [weak host] meters in host?.routeFuel(distanceMeters: meters) },
                vehicles: { [weak host] in host?.expenseVehicles }
            )
        )
        self.engine = engine
        state = engine.state
        planner = host.navigation
        engine.onChange = { [weak self] next in self?.state = next }
        #if DEBUG && targetEnvironment(simulator)
        if InterfaceTestData.showsRoadCosts {
            engine.show(InterfaceTestData.plannedRoute)
            return
        }
        #endif
        // A published value arrives before it is stored, so the route is read on the next turn.
        watch = host.navigation.$legs.receive(on: DispatchQueue.main).sink { [weak self] _ in self?.follow() }
    }

    func selectClass(_ value: TollVehicleClass) { engine.selectClass(value) }

    private func follow() {
        guard let planner, !planner.legs.isEmpty else {
            engine.show(nil)
            return
        }
        engine.show(RouteOnMap(
            revision: planner.routeRevision, geometry: planner.legs.flatMap { Self.points($0.polyline) },
            distanceMeters: planner.distance, from: planner.origin?.label ?? "", to: planner.destination?.title ?? ""
        ))
    }

    private static func points(_ line: MKPolyline) -> [EvRoutePoint] {
        var coordinates = [CLLocationCoordinate2D](repeating: CLLocationCoordinate2D(), count: line.pointCount)
        line.getCoordinates(&coordinates, range: NSRange(location: 0, length: coordinates.count))
        return coordinates.map { EvRoutePoint(latitude: $0.latitude, longitude: $0.longitude) }
    }
}

/// The toll pins of the map and the toll whose sheet is open.
@MainActor
final class MapTollsModel: ObservableObject {
    @Published private(set) var state = MapTollsState()
    /// Width of the map in front. MapKit has no zoom level, so it comes from this and the visible span.
    var width: CGFloat = 0
    private let engine: MapTollsEngine
    private var watch: AnyCancellable?

    init(repository: any RoadCostReading, route: RouteTollsModel) {
        let engine = MapTollsEngine(repository: repository)
        self.engine = engine
        engine.onChange = { [weak self] next in self?.state = next }
        watch = route.$state.sink { [weak engine] next in engine?.setRouteTolls(next.tolls?.outbound ?? []) }
    }

    /// The map stopped here.
    func show(_ region: MKCoordinateRegion) {
        engine.show(MapTollCamera(
            latitude: region.center.latitude, longitude: region.center.longitude,
            longitudeSpan: region.span.longitudeDelta, viewWidth: Double(width)
        ))
    }

    func setShown(_ shown: Bool) { engine.setShown(shown) }
    func select(_ toll: Toll) { engine.select(toll) }
    func clearSelection() { engine.clearSelection() }
}

/// The Premium trip calculator (B-BR-ROAD-05).
@MainActor
final class TripCalculatorModel: ObservableObject {
    private static let capability: Set<String> = ["professional.report"]

    @Published private(set) var state: TripCalculatorState
    /// The monthly plan of the App Store, shown while the calculator is closed.
    @Published private(set) var teaser: PremiumPlan?
    private let engine: TripCalculatorEngine
    private weak var host: AppStateViewModel?
    private var offer: Task<Void, Never>?

    /// `fromRoute` starts with the route planned on the map.
    init(host: AppStateViewModel, fromRoute: Bool) {
        let center = host.roadCosts
        let engine = TripCalculatorEngine(
            route: fromRoute ? center.planned.route : nil, repository: center.repository, preferences: center.preferences,
            gate: TripCalculatorEngine.Gate(
                read: { [weak host] in await TripCalculatorModel.access(host) },
                isAllowed: { [weak host] in TripCalculatorModel.isAllowed(host) }
            ),
            fuel: { [weak host] meters in host?.routeFuel(distanceMeters: meters) }
        )
        self.engine = engine
        self.host = host
        state = engine.state
        engine.onChange = { [weak self] next in self?.changed(next) }
    }

    deinit { offer?.cancel() }

    func refreshAccess() { engine.refreshAccess() }
    func loadCities() { engine.loadCities() }
    func selectSource(_ source: TripSource) { engine.selectSource(source) }
    func setWeekend(_ weekend: Bool) { engine.setWeekend(weekend) }
    func selectEnergy(_ energy: TripEnergy) { engine.selectEnergy(energy) }
    func edit(_ block: (inout TripPlan) -> Void) { engine.edit(block) }
    func calculate() { engine.calculate() }

    private func changed(_ next: TripCalculatorState) {
        let answered = next.access != state.access
        state = next
        guard answered else { return }
        offer?.cancel()
        teaser = nil
        guard next.access == .locked || next.access == .signedOut, let host else { return }
        offer = Task { [weak self] in
            let plan = PlanPreview.preferred(await PlanPreview.load(host))
            guard !Task.isCancelled else { return }
            self?.teaser = plan
        }
    }

    private static func access(_ host: AppStateViewModel?) async -> TripAccess {
        #if DEBUG && targetEnvironment(simulator)
        if InterfaceTestData.showsRoadCosts { return .allowed }
        #endif
        guard let host, let account = host.currentAccountIdOrNil else { return .signedOut }
        guard !host.isOfflineSimulation, let scope = host.accountDataExportScope else { return .offline }
        if await host.premiumStore.verifiedAccess(capability, for: scope) != nil { return .allowed }
        guard host.currentAccountIdOrNil == account else { return .signedOut }
        // A failed reading leaves no status; an answer without the benefit does.
        return host.premiumStore.status == nil ? .offline : .locked
    }

    /// The last verified answer, still bounded by its paid-through date.
    private static func isAllowed(_ host: AppStateViewModel?) -> Bool {
        #if DEBUG && targetEnvironment(simulator)
        if InterfaceTestData.showsRoadCosts { return true }
        #endif
        guard let host, host.currentAccountIdOrNil != nil else { return false }
        return host.premiumStore.status?.permits(capability, at: LedgerCoordinator.nowMillis()) == true
    }
}
