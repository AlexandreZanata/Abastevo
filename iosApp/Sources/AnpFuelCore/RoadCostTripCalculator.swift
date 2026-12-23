import Foundation

/// B-BR-ROAD-05 and B-BR-ROAD-12: the Premium calculator that joins every cost of a trip. Swift port of Android
/// `TripCalculatorViewModel.kt`. Access comes only from the server's Premium status.
/// Zero postfix unwrap operators anywhere in this file.

public enum TripAccess: Equatable, Sendable {
    case checking, allowed, locked, signedOut, offline
}

public enum TripSource: Equatable, Sendable {
    case route, cities
}

public enum TripProblem: Equatable, Sendable {
    case cities, noRoute, unavailable
}

public struct TripCalculation: Equatable, Sendable {
    public let cost: TripCostResult
    public let energy: TripEnergy
    public let roads: [String]
    public let generatedOn: String?
    public let attribution: String?
    public let directory: RoadOperatorDirectory?
}

public struct TripCalculatorState: Equatable, Sendable {
    public internal(set) var access = TripAccess.checking
    public internal(set) var source = TripSource.cities
    public internal(set) var route: PlannedRoute?
    public internal(set) var plan = TripPlan()
    public internal(set) var weekend = false
    public internal(set) var cities: [RoadCity]?
    public internal(set) var citiesFailed = false
    /// The facts behind values the person has not typed; gone after the first change to them.
    public internal(set) var prefilledFrom: RouteFuelEstimate?
    public internal(set) var invalid: Set<TripField> = []
    public internal(set) var problem: TripProblem?
    public internal(set) var calculating = false
    public internal(set) var result: TripCalculation?

    public init() {}
}

@MainActor
public final class TripCalculatorEngine {
    /// Premium answers of the server. `isAllowed` reads the last verified one and is asked again on every total.
    public struct Gate {
        public let read: @MainActor () async -> TripAccess
        public let isAllowed: @MainActor () -> Bool

        public init(read: @escaping @MainActor () async -> TripAccess, isAllowed: @escaping @MainActor () -> Bool) {
            self.read = read
            self.isAllowed = isAllowed
        }
    }

    /// Distance used to read the city and highway values of a vehicle.
    static let referenceMeters = 100_000.0

    private struct Road {
        let meters: Int64
        let returnMeters: Int64
        let tolls: RouteTollSummary?
        var roads: [String] = []
        var generatedOn: String?
        var attribution: String?
    }

    public private(set) var state: TripCalculatorState {
        didSet { if state != oldValue { onChange?(state) } }
    }
    public var onChange: ((TripCalculatorState) -> Void)?

    private let repository: any RoadCostReading
    private let preferences: any RoadCostPreferences
    private let gate: Gate
    private let fuel: @MainActor (Double) async -> RouteFuelEstimate?
    private var access: Task<Void, Never>?
    private var cityList: Task<Void, Never>?
    private var calculation: Task<Void, Never>?

    /// `route` is the one planned on the map when the calculator was opened from it.
    public init(
        route: PlannedRoute?, repository: any RoadCostReading, preferences: any RoadCostPreferences, gate: Gate,
        fuel: @escaping @MainActor (Double) async -> RouteFuelEstimate?, today: String = AnpCalendar.localTodayIso()
    ) {
        self.repository = repository
        self.preferences = preferences
        self.gate = gate
        self.fuel = fuel
        var first = TripCalculatorState()
        let saved = preferences.tripPlan
        first.plan = saved ?? TripPlan()
        if route != nil || saved == nil { first.plan.vehicleClass = preferences.tollVehicleClass }
        first.route = route
        first.source = route == nil ? .cities : .route
        first.weekend = TollChargeRule.isWeekend(isoDay: today)
        self.state = first
    }

    // MARK: - Access

    /// Called whenever the screen comes back, so a purchase or a sign-in shows at once.
    public func refreshAccess() {
        access?.cancel()
        access = Task { [weak self, gate] in
            let answer = await gate.read()
            guard let self, !Task.isCancelled else { return }
            self.state.access = answer
            if answer != .allowed { self.state.result = nil }
            guard answer == .allowed else { return }
            if self.state.source == .cities { self.loadCities() }
            await self.prefillFromVehicle()
        }
    }

    public func loadCities() {
        guard state.cities == nil, cityList == nil else { return }
        state.citiesFailed = false
        cityList = Task { [weak self, repository] in
            let cities = (try? await repository.cities()) ?? []
            self?.cityList = nil
            self?.state.cities = cities.isEmpty ? nil : cities
            self?.state.citiesFailed = cities.isEmpty
        }
    }

    // MARK: - Edits

    public func selectSource(_ source: TripSource) {
        if source == .route, state.route == nil { return }
        change { $0.source = source }
        if source == .cities { loadCities() }
    }

    public func setWeekend(_ weekend: Bool) { change { $0.weekend = weekend } }

    public func edit(_ block: (inout TripPlan) -> Void) {
        let before = state.plan
        var after = before
        block(&after)
        if after.vehicleClass != before.vehicleClass { preferences.tollVehicleClass = after.vehicleClass }
        let keepsFacts = after.price == before.price && after.energy == before.energy
            && after.highwayConsumption == before.highwayConsumption && after.cityConsumption == before.cityConsumption
        change {
            $0.plan = after
            if !keepsFacts { $0.prefilledFrom = nil }
        }
    }

    /// Another energy has another price and consumption, so the old numbers go away.
    public func selectEnergy(_ energy: TripEnergy) {
        guard energy != state.plan.energy else { return }
        edit {
            if $0.energy.unit != energy.unit { $0.tank = "" }
            $0.energy = energy
            $0.price = ""
            $0.cityConsumption = ""
            $0.highwayConsumption = ""
        }
    }

    private func change(_ block: (inout TripCalculatorState) -> Void) {
        calculation?.cancel()
        var next = state
        block(&next)
        next.calculating = false
        next.invalid = []
        next.problem = nil
        next.result = nil
        state = next
    }

    private var isUntouched: Bool {
        TripPlanInput.isBlank(state.plan.cityConsumption) && TripPlanInput.isBlank(state.plan.highwayConsumption)
            && TripPlanInput.isBlank(state.plan.price)
    }

    private func prefillFromVehicle() async {
        guard isUntouched, let known = await fuel(Self.referenceMeters), let energy = TripPlanInput.energy(of: known.product),
              // The person may have started typing while the vehicle was being read.
              !Task.isCancelled, isUntouched else { return }
        var next = state
        next.plan.energy = energy
        next.plan.cityConsumption = known.cityKmPerLitre.replacingOccurrences(of: ".", with: ",")
        next.plan.highwayConsumption = known.highwayKmPerLitre.replacingOccurrences(of: ".", with: ",")
        next.plan.price = Self.typedPrice(known.price.unitMilli)
        next.prefilledFrom = known
        state = next
    }

    /// "4,20" for 4 200 thousandths; the third decimal shows only when it was published.
    static func typedPrice(_ milli: Int64) -> String {
        let decimals = String(milli % 1_000 + 1_000).dropFirst()
        return "\(milli / 1_000)," + (milli % 10 == 0 ? decimals.dropLast() : decimals)
    }

    // MARK: - Total

    public func calculate() {
        guard !state.calculating else { return }
        guard gate.isAllowed() else {
            refreshAccess()
            return
        }
        let current = state
        let values: TripPlanValues
        switch TripPlanInput.read(current.plan) {
        case .invalid(let fields):
            stop(invalid: fields, problem: nil)
            return
        case .valid(let read):
            values = read
        }
        let cities = current.plan.from.flatMap { from in current.plan.to.map { (from: from, to: $0) } }
        if current.source == .cities, cities.map({ $0.from.ibge == $0.to.ibge }) ?? true {
            stop(invalid: [], problem: .cities)
            return
        }
        preferences.tripPlan = current.plan
        stop(invalid: [], problem: nil)
        state.calculating = true
        calculation = Task { [weak self, repository] in
            var problem: TripProblem?
            var result: TripCalculation?
            do {
                let road = try await Self.road(current, cities: cities, repository: repository)
                result = try await Self.total(road, values: values, energy: current.plan.energy, repository: repository)
            } catch RoadCostError.noRoute {
                problem = .noRoute
            } catch {
                problem = .unavailable
            }
            guard let self, !Task.isCancelled else { return }
            self.state.calculating = false
            self.state.result = result
            self.state.problem = problem
        }
    }

    private func stop(invalid: Set<TripField>, problem: TripProblem?) {
        var next = state
        next.invalid = invalid
        next.problem = problem
        next.result = nil
        state = next
    }

    private static func total(
        _ road: Road, values: TripPlanValues, energy: TripEnergy, repository: any RoadCostReading
    ) async throws -> TripCalculation {
        let cost = TripCostCalculator.calculate(try TripCostInput(
            distanceMeters: road.meters, returnMeters: road.returnMeters, citySharePercent: values.citySharePercent,
            consumption: values.consumption, priceMilli: values.priceMilli, marginPercent: values.marginPercent,
            tolls: road.tolls, extras: values.extras, people: values.people, tankMilliUnits: values.tankMilliUnits
        ))
        return TripCalculation(
            cost: cost, energy: energy, roads: road.roads, generatedOn: road.generatedOn,
            attribution: road.attribution, directory: await repository.operators()
        )
    }

    private static func road(
        _ input: TripCalculatorState, cities: (from: RoadCity, to: RoadCity)?, repository: any RoadCostReading
    ) async throws -> Road {
        if input.source == .route, let route = input.route { return routeRoad(route, input) }
        guard let cities else { throw RoadCostError.unavailable }
        return try await cityRoad(cities.from, cities.to, input, repository)
    }

    private static func routeRoad(_ route: PlannedRoute, _ input: TripCalculatorState) -> Road {
        let roundTrip = input.plan.roundTrip
        let tolls = route.tolls.catalogAvailable ? RouteTollSummary.of(
            route.tolls.outbound, vehicleClass: input.plan.vehicleClass, weekend: input.weekend,
            returning: roundTrip ? route.tolls.returning : []
        ) : nil
        return Road(
            meters: route.distanceMeters, returnMeters: roundTrip ? route.distanceMeters : 0, tolls: tolls,
            generatedOn: route.tolls.generatedOn, attribution: route.tolls.attribution
        )
    }

    private static func cityRoad(
        _ from: RoadCity, _ to: RoadCity, _ input: TripCalculatorState, _ repository: any RoadCostReading
    ) async throws -> Road {
        let out = try await repository.trip(from: from.ibge, to: to.ibge)
        let back = input.plan.roundTrip ? try await repository.trip(from: to.ibge, to: from.ibge) : nil
        let tolls = RouteTollSummary.of(
            out.tolls, vehicleClass: input.plan.vehicleClass, weekend: input.weekend, returning: back?.tolls ?? []
        )
        return Road(
            meters: out.distanceMeters, returnMeters: back?.distanceMeters ?? 0, tolls: tolls, roads: out.roads,
            attribution: await repository.tolls().attribution
        )
    }

    /// Everything already asked has an answer.
    func settle() async {
        await access?.value
        await cityList?.value
        await calculation?.value
    }
}
