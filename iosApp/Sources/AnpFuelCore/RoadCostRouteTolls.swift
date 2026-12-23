import Foundation

/// Tolls and known fuel of the route on the map; everything is worked out on the device (B-BR-ROAD-03).
/// Swift port of Android `RouteTollsViewModel.kt` and `PlannedRoute.kt`.
/// Zero postfix unwrap operators anywhere in this file.

/// The route drawn on the map, reduced to what the trip calculator needs.
public struct PlannedRoute: Equatable, Sendable {
    public let from: String
    public let to: String
    public let distanceMeters: Int64
    public let tolls: RouteTolls

    public init(from: String, to: String, distanceMeters: Int64, tolls: RouteTolls) {
        self.from = from
        self.to = to
        self.distanceMeters = distanceMeters
        self.tolls = tolls
    }
}

/// Hands the route from the map to the calculator in memory only; it is never saved or sent.
@MainActor
public final class PlannedRouteHolder {
    public var route: PlannedRoute?

    public init() {}
}

/// A finished route preview. `revision` tells two previews apart without comparing their lines.
public struct RouteOnMap: Sendable {
    public let revision: UUID
    public let geometry: [EvRoutePoint]
    public let distanceMeters: Double
    public let from: String
    public let to: String

    public init(revision: UUID, geometry: [EvRoutePoint], distanceMeters: Double, from: String, to: String) {
        self.revision = revision
        self.geometry = geometry
        self.distanceMeters = distanceMeters
        self.from = from
        self.to = to
    }
}

public struct ExpenseVehicle: Identifiable, Equatable, Sendable {
    public let id: String
    public let name: String

    public init(id: String, name: String) {
        self.id = id
        self.name = name
    }
}

public struct RouteTollsState: Equatable, Sendable {
    public internal(set) var vehicleClass = TollVehicleClass.car
    public internal(set) var tolls: RouteTolls?
    public internal(set) var summary: RouteTollSummary?
    public internal(set) var directory: RoadOperatorDirectory?
    public internal(set) var fuel: RouteFuelEstimate?
    /// Nil until the garage is read, so the expense action never guesses.
    public internal(set) var vehicles: [ExpenseVehicle]?

    public init(vehicleClass: TollVehicleClass = .car) {
        self.vehicleClass = vehicleClass
    }
}

@MainActor
public final class RouteTollsEngine {
    /// What the route asks of the rest of the app; both answers may be unknown.
    public struct Garage {
        public let fuel: @MainActor (Double) async -> RouteFuelEstimate?
        public let vehicles: @MainActor () async -> [ExpenseVehicle]?

        public init(
            fuel: @escaping @MainActor (Double) async -> RouteFuelEstimate?,
            vehicles: @escaping @MainActor () async -> [ExpenseVehicle]?
        ) {
            self.fuel = fuel
            self.vehicles = vehicles
        }
    }

    public private(set) var state: RouteTollsState {
        didSet { if state != oldValue { onChange?(state) } }
    }
    public var onChange: ((RouteTollsState) -> Void)?

    private let repository: any RoadCostReading
    private let finder: RouteTollFinder
    private let preferences: any RoadCostPreferences
    private let planned: PlannedRouteHolder
    private let garage: Garage
    private let today: () -> String
    private var shown: UUID?
    private var job: Task<Void, Never>?

    public init(
        repository: any RoadCostReading, preferences: any RoadCostPreferences, planned: PlannedRouteHolder,
        garage: Garage, today: @escaping () -> String = { AnpCalendar.localTodayIso() }
    ) {
        self.repository = repository
        self.finder = RouteTollFinder(repository: repository)
        self.preferences = preferences
        self.planned = planned
        self.garage = garage
        self.today = today
        self.state = RouteTollsState(vehicleClass: preferences.tollVehicleClass)
    }

    /// A nil `route` means there is no route on the map any more.
    public func show(_ route: RouteOnMap?) {
        guard route?.revision != shown else { return }
        shown = route?.revision
        job?.cancel()
        planned.route = nil
        state = RouteTollsState(vehicleClass: preferences.tollVehicleClass)
        guard let route else { return }
        job = Task { [weak self, finder, repository, garage] in
            let tolls = await finder.find(route.geometry)
            guard !Task.isCancelled else { return }
            self?.found(tolls, on: route)
            let directory = await repository.operators()
            guard !Task.isCancelled else { return }
            self?.state.directory = directory
            let fuel = await garage.fuel(route.distanceMeters)
            guard !Task.isCancelled else { return }
            self?.state.fuel = fuel
            let vehicles = await garage.vehicles()
            guard !Task.isCancelled else { return }
            self?.state.vehicles = vehicles
        }
    }

    public func selectClass(_ value: TollVehicleClass) {
        preferences.tollVehicleClass = value
        state.vehicleClass = value
        state.summary = state.tolls.map(summary)
    }

    private func found(_ tolls: RouteTolls, on route: RouteOnMap) {
        planned.route = PlannedRoute(
            from: route.from, to: route.to, distanceMeters: Int64(route.distanceMeters.rounded()), tolls: tolls
        )
        state.tolls = tolls
        state.summary = summary(tolls)
    }

    private func summary(_ tolls: RouteTolls) -> RouteTollSummary {
        RouteTollSummary.of(
            tolls.outbound, vehicleClass: state.vehicleClass, weekend: TollChargeRule.isWeekend(isoDay: today())
        )
    }

    /// Everything already asked has an answer.
    func settle() async { await job?.value }
}
