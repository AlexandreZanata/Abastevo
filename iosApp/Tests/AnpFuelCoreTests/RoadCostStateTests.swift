import XCTest
@testable import AnpFuelCore

final class RoadCostMemoryPreferences: RoadCostPreferences, @unchecked Sendable {
    var tollVehicleClass = TollVehicleClass.car
    var tripPlan: TripPlan?
}

private func pricedToll(_ id: String, car: Int64?, weekendCar: Int64? = nil) -> Toll {
    Toll(
        id: id, name: id, kind: .plaza, latitude: -25, longitude: -49, prices: TollPrices(car: car, axle: car),
        weekendPrices: TollPrices(car: weekendCar), priceStatus: car == nil ? .unknown : .official
    )
}

private func juneWeek() throws -> AnpSurveyWeekRef {
    try XCTUnwrap(AnpSurveyWeekRef(startIso: "2026-06-07", endIso: "2026-06-13"))
}

/// Same cases as Android `EstimateRouteFuelUseCaseTest`.
final class RouteFuelRuleTests: XCTestCase {
    private func car(
        _ product: FuelProduct? = .gasolineRegular, measured: String? = nil, table: RouteFuelTable? = nil
    ) -> RouteFuelCar {
        RouteFuelCar(
            id: "car", name: "Carro", product: product, measured: measured.flatMap(LedgerEstimatedEfficiency.init),
            table: table
        )
    }

    private func estimate(_ meters: Double, _ cars: RouteFuelCar..., milli: Int64? = 6_200) throws -> RouteFuelEstimate? {
        let week = try juneWeek()
        return RouteFuelRule.estimate(distanceMeters: meters, cars: cars) { _ in
            milli.map { RouteFuelPrice(unitMilli: $0, municipality: "Curitiba", week: week) }
        }
    }

    func testFuelUsesTheSavedConsumptionAndThePublishedPrice() throws {
        let fuel = try XCTUnwrap(try estimate(100_000, car(measured: "12.5")))
        XCTAssertEqual(fuel.centavos, 4_960)
        XCTAssertEqual(fuel.kmPerLitre, "12.5")
        XCTAssertEqual(fuel.price.municipality, "Curitiba")
        XCTAssertEqual(fuel.basis, .measured)
    }

    func testThePriceIsTheOneOfTheVehicleCard() throws {
        let city = Municipality(ibgeCode: "4106902", name: "Curitiba", state: .PR)
        let week = try juneWeek()
        func station(_ cnpj: String, _ milli: Int64) -> AnpStationWeekPrice {
            AnpStationWeekPrice(
                cnpj: cnpj, tradeName: "POSTO EXEMPLO", legalName: nil, brand: "BRANCA", address: "RUA MODELO, 1",
                municipality: "CURITIBA", state: .PR, product: .cng, priceMilli: milli, collectedOnIso: week.startIso
            )
        }
        let rows = AnpWeekRows(week: week, averages: [], stations: [
            station("00000000000101", 4_590), station("00000000000102", 4_290),
        ])
        func price(_ product: FuelProduct, station: String? = nil) -> RouteFuelPrice? {
            RouteFuelRule.price(of: product, station: station, city: city, rows: rows)
        }
        XCTAssertEqual(price(.cng), RouteFuelPrice(unitMilli: 4_290, municipality: "Curitiba", week: week))
        XCTAssertNil(price(.ethanol))
    }

    func testTheCarsOwnTableAnswersWhenNothingWasMeasured() throws {
        let gasoline = car(table: RouteFuelTable(cityTenths: 121, highwayTenths: 147))
        let trip = try XCTUnwrap(try estimate(100_000, gasoline))
        XCTAssertEqual(trip.kmPerLitre, "14.7")
        XCTAssertEqual(trip.basis, .highway)
        XCTAssertEqual([trip.cityKmPerLitre, trip.highwayKmPerLitre], ["12.1", "14.7"])
        // 100 km / 14.7 km/l x R$ 6.20
        XCTAssertEqual(trip.centavos, 4_218)
        let errand = try XCTUnwrap(try estimate(30_000, gasoline))
        XCTAssertEqual(errand.kmPerLitre, "12.1")
        XCTAssertEqual(errand.basis, .city)
    }

    func testTheTableIsTheOneOfTheFuelTheCarRunsOn() throws {
        let own = try VehicleConsumption(
            ethanol: RoadEfficiency(cityTenths: 83, highwayTenths: 102),
            gasoline: RoadEfficiency(cityTenths: 121, highwayTenths: nil)
        )
        XCTAssertEqual(RouteFuelTable(own, for: .ethanol), RouteFuelTable(cityTenths: 83, highwayTenths: 102))
        XCTAssertEqual(RouteFuelTable(own, for: .gasolinePremium), RouteFuelTable(cityTenths: 121, highwayTenths: nil))
        XCTAssertNil(RouteFuelTable(own, for: .dieselS10))
        XCTAssertNil(RouteFuelTable(own, for: .cng))
        XCTAssertNil(RouteFuelTable(nil, for: .ethanol))
    }

    func testOnePublishedRoadAnswersForTheOtherAndAMeasuredValueWins() throws {
        let table = RouteFuelTable(cityTenths: 121, highwayTenths: nil)
        let measured = try XCTUnwrap(try estimate(100_000, car(measured: "12.5", table: table)))
        XCTAssertEqual(measured.kmPerLitre, "12.5")
        XCTAssertEqual(measured.basis, .measured)
        let published = try XCTUnwrap(try estimate(100_000, car(table: table)))
        XCTAssertEqual(published.kmPerLitre, "12.1")
        XCTAssertEqual(published.basis, .city)
        XCTAssertNil(try estimate(100_000, car(table: RouteFuelTable(cityTenths: nil, highwayTenths: nil))))
        XCTAssertNil(try estimate(100_000, car(.cng, table: table)))
    }

    func testAMissingFactKeepsTheFuelUnknown() throws {
        XCTAssertNil(try estimate(100_000, car(measured: "12.5"), milli: nil))
        XCTAssertNil(try estimate(.nan, car(measured: "12.5")))
        XCTAssertNil(try estimate(0, car(measured: "12.5")))
        XCTAssertNil(try estimate(100_000, car()))
        XCTAssertNil(try estimate(100_000, car(measured: "zero")))
        XCTAssertNil(try estimate(100_000, car(nil, measured: "12.5")))
        XCTAssertEqual(try estimate(100_000, car(), car(measured: "10"))?.kmPerLitre, "10")
    }
}

/// Same cases as Android `TripPlanInputTest`.
final class TripPlanInputTests: XCTestCase {
    private func plan(_ edit: (inout TripPlan) -> Void = { _ in }) -> TripPlan {
        var plan = TripPlan()
        plan.highwayConsumption = "12,4"
        plan.price = "6,199"
        edit(&plan)
        return plan
    }

    private func valid(_ plan: TripPlan) throws -> TripPlanValues {
        guard case .valid(let values) = TripPlanInput.read(plan) else { throw TripCostRangeError() }
        return values
    }

    private func invalid(_ plan: TripPlan) -> Set<TripField> {
        guard case .invalid(let fields) = TripPlanInput.read(plan) else { return [] }
        return fields
    }

    func testDecimalsFollowTheSeparatorsPeopleType() {
        XCTAssertEqual(TripPlanInput.parseDecimal("12,4", maxDecimals: 2), Decimal(string: "12.4"))
        XCTAssertEqual(TripPlanInput.parseDecimal(" 12.4 ", maxDecimals: 2), Decimal(string: "12.4"))
        XCTAssertEqual(TripPlanInput.parseDecimal("1.234,56", maxDecimals: 2), Decimal(string: "1234.56"))
        XCTAssertEqual(TripPlanInput.parseDecimal("1,234.56", maxDecimals: 2), Decimal(string: "1234.56"))
        // Could be a thousand or three decimals: money refuses it instead of guessing.
        XCTAssertNil(TripPlanInput.parseDecimal("1.200", maxDecimals: 2))
        for text in ["", "-1", "1e3", "12,", ",5", "abc", "1 0"] {
            XCTAssertNil(TripPlanInput.parseDecimal(text, maxDecimals: 3), text)
        }
    }

    func testEmptyOptionalFieldsAddNothing() throws {
        let values = try valid(plan())
        XCTAssertEqual(values.consumption, try TripConsumption(energy: .gasoline, cityTenths: 124, highwayTenths: 124))
        XCTAssertEqual(values.priceMilli, 6_199)
        XCTAssertEqual(values.extras, .none)
        XCTAssertEqual(values.people, 1)
        XCTAssertNil(values.tankMilliUnits)
    }

    func testTypedValuesKeepTheirPrecision() throws {
        let values = try valid(plan {
            $0.cityConsumption = "9"
            $0.cityShare = "30"
            $0.margin = "10"
            $0.tank = "50,5"
            $0.food = "1.250,90"
            $0.people = "4"
        })
        XCTAssertEqual(values.consumption, try TripConsumption(energy: .gasoline, cityTenths: 90, highwayTenths: 124))
        XCTAssertEqual(values.citySharePercent, 30)
        XCTAssertEqual(values.marginPercent, 10)
        XCTAssertEqual(values.tankMilliUnits, 50_500)
        XCTAssertEqual(values.extras.food, 125_090)
        XCTAssertEqual(values.people, 4)
    }

    func testWhatCannotBeReadIsPointedOut() {
        XCTAssertEqual(invalid(TripPlan()), [.highwayConsumption, .price])
        XCTAssertEqual(invalid(plan { $0.cityShare = "10" }), [.cityConsumption])
        XCTAssertEqual(invalid(plan {
            $0.cityShare = "101"
            $0.margin = "1,5"
            $0.people = "0"
            $0.parking = "x"
            $0.tank = "0"
            $0.cityConsumption = "9"
        }), [.cityShare, .margin, .people, .parking, .tank])
        XCTAssertEqual(invalid(plan { $0.price = "0" }), [.price])
    }

    func testATripOnlyInTheCityNeedsOnlyThatConsumption() throws {
        var city = TripPlan()
        city.cityConsumption = "8"
        city.cityShare = "100"
        city.price = "4"
        XCTAssertEqual(try valid(city).consumption, try TripConsumption(energy: .gasoline, cityTenths: 80, highwayTenths: 80))
    }

    func testCitiesAreFoundWithoutAccentsAndByTheStartFirst() {
        let search = RoadCitySearch([
            RoadCity(ibge: "1", name: "Nova São Paulo", uf: "XX"), RoadCity(ibge: "2", name: "São Paulo", uf: "SP"),
            RoadCity(ibge: "3", name: "Curitiba", uf: "PR"),
        ])
        XCTAssertEqual(search.find("sao pa").map(\.ibge), ["2", "1"])
        XCTAssertEqual(search.find("rio").map(\.ibge), [])
        XCTAssertEqual(search.find(" ").count, 3)
    }
}

/// Same cases as Android `RouteTollsViewModelTest`. The catalog holds "a" and "b" on the way there and "c" back.
@MainActor
final class RouteTollsEngineTests: XCTestCase {
    private let preferences = RoadCostMemoryPreferences()
    private let planned = PlannedRouteHolder()
    private let geometry = [EvRoutePoint(latitude: -25, longitude: -49), EvRoutePoint(latitude: -24, longitude: -49)]

    private func onRoad(_ toll: Toll, _ latitude: Double, _ bearing: Int) -> Toll {
        Toll(
            id: toll.id, name: toll.name, kind: toll.kind, latitude: latitude, longitude: -49,
            points: [TollPoint(latitude: latitude, longitude: -49, bearing: bearing)], prices: toll.prices,
            weekendPrices: toll.weekendPrices, priceStatus: toll.priceStatus
        )
    }

    private func engine(
        day: String = "2026-12-21", fuel: RouteFuelEstimate? = nil, vehicles: [ExpenseVehicle]? = []
    ) -> RouteTollsEngine {
        let tolls = [
            onRoad(pricedToll("a", car: 1_000, weekendCar: 1_500), -24.8, 0), onRoad(pricedToll("b", car: nil), -24.5, 0),
            onRoad(pricedToll("c", car: 700), -24.2, 180),
        ]
        let repository = RoadCostStub(
            catalogs: [TollCatalog(generatedOn: nil, attribution: "OSM", tolls: tolls)],
            directory: RoadOperatorDirectory(generatedOn: nil, operators: [], emergency: [], freeFlowDueDays: 30)
        )
        return RouteTollsEngine(
            repository: repository, preferences: preferences, planned: planned,
            garage: RouteTollsEngine.Garage(fuel: { _ in fuel }, vehicles: { vehicles }), today: { day }
        )
    }

    private func route(_ from: String = "", _ to: String = "") -> RouteOnMap {
        RouteOnMap(revision: UUID(), geometry: geometry, distanceMeters: 110_000.4, from: from, to: to)
    }

    func testTheTotalCoversTheWayThereOnlyAndReachesTheCalculator() async {
        let engine = engine()
        engine.show(route("Aqui", "Lá"))
        await engine.settle()
        XCTAssertEqual(engine.state.summary?.totalCentavos, 1_000)
        XCTAssertEqual(engine.state.summary?.unknown, 1)
        XCTAssertEqual(engine.state.directory?.freeFlowDueDays, 30)
        XCTAssertEqual(engine.state.vehicles, [])
        XCTAssertEqual(planned.route?.from, "Aqui")
        XCTAssertEqual(planned.route?.to, "Lá")
        XCTAssertEqual(planned.route?.distanceMeters, 110_000)
        XCTAssertEqual(planned.route?.tolls.returning.map(\.id), ["c"])
    }

    func testTheVehicleClassIsRememberedAndPricesTheSameTollsAgain() async {
        let engine = engine()
        engine.show(route())
        await engine.settle()
        engine.selectClass(.commercial3)
        XCTAssertEqual(engine.state.summary?.totalCentavos, 3_000)
        XCTAssertEqual(preferences.tollVehicleClass, .commercial3)
        XCTAssertEqual(self.engine().state.vehicleClass, .commercial3)
    }

    func testSaturdayUsesTheWeekendPrice() async {
        let engine = engine(day: "2026-12-19")
        engine.show(route())
        await engine.settle()
        XCTAssertEqual(engine.state.summary?.totalCentavos, 1_500)
    }

    func testClosingTheRouteForgetsIt() async {
        let engine = engine()
        engine.show(route("Aqui", "Lá"))
        await engine.settle()
        engine.show(nil)
        XCTAssertNil(engine.state.summary)
        XCTAssertNil(planned.route)
    }

    func testAMissingExtraKeepsTheTolls() async {
        let engine = engine(vehicles: [ExpenseVehicle(id: "car", name: "Gol")])
        engine.show(route())
        await engine.settle()
        XCTAssertEqual(engine.state.summary?.totalCentavos, 1_000)
        XCTAssertNil(engine.state.fuel)
        XCTAssertEqual(engine.state.vehicles?.map(\.name), ["Gol"])
    }

    /// The calculator opened from the profile may have changed the class since the last route.
    func testANewRouteStartsWithTheRememberedClass() async {
        let engine = engine()
        preferences.tollVehicleClass = .motorcycle
        engine.show(route())
        await engine.settle()
        XCTAssertEqual(engine.state.vehicleClass, .motorcycle)
        XCTAssertEqual(engine.state.summary?.unknown, 2)
    }
}

/// Same cases as Android `TripCalculatorViewModelTest`.
@MainActor
final class TripCalculatorEngineTests: XCTestCase {
    private let curitiba = RoadCity(ibge: "4106902", name: "Curitiba", uf: "PR")
    private let saoPaulo = RoadCity(ibge: "3550308", name: "São Paulo", uf: "SP")
    private let preferences = RoadCostMemoryPreferences()
    private var access = TripAccess.allowed
    private var fuel: RouteFuelEstimate?

    private var typed: TripPlan {
        var plan = TripPlan()
        plan.from = curitiba
        plan.to = saoPaulo
        plan.highwayConsumption = "10"
        plan.price = "6"
        plan.food = "50"
        plan.people = "2"
        return plan
    }

    private func repository(failing: RoadCostError? = nil) -> RoadCostStub {
        let curitiba = curitiba, saoPaulo = saoPaulo
        return RoadCostStub(
            catalogs: [TollCatalog(generatedOn: nil, attribution: "OSM", tolls: [])],
            directory: RoadOperatorDirectory(generatedOn: nil, operators: [], emergency: [], freeFlowDueDays: 30),
            cities: .success([curitiba, saoPaulo]),
            trip: { from, _ in
                if let failing { throw failing }
                let there = from == curitiba.ibge
                return RoadTrip(
                    from: there ? curitiba : saoPaulo, to: there ? saoPaulo : curitiba,
                    distanceMeters: there ? 400_000 : 410_000, durationSeconds: 1, roads: ["BR-116"], ufs: ["PR"],
                    tolls: [there ? pricedToll("a", car: 1_000) : pricedToll("b", car: 300)]
                )
            }
        )
    }

    private func engine(_ repository: RoadCostStub, route: PlannedRoute? = nil) -> TripCalculatorEngine {
        TripCalculatorEngine(
            route: route, repository: repository, preferences: preferences,
            gate: TripCalculatorEngine.Gate(read: { self.access }, isAllowed: { self.access == .allowed }),
            fuel: { _ in self.fuel }, today: "2026-12-21"
        )
    }

    private func opened(_ repository: RoadCostStub, route: PlannedRoute? = nil) async -> TripCalculatorEngine {
        let engine = engine(repository, route: route)
        engine.refreshAccess()
        await engine.settle()
        return engine
    }

    func testTwoCitiesGiveTheWholeCostOfTheTrip() async throws {
        preferences.tripPlan = typed
        let engine = await opened(repository())
        engine.calculate()
        XCTAssertTrue(engine.state.calculating)
        await engine.settle()
        let cost = try XCTUnwrap(engine.state.result?.cost)
        XCTAssertEqual(cost.energyCentavos, 24_000)
        XCTAssertEqual(cost.tollCentavos, 1_000)
        XCTAssertEqual(cost.totalCentavos, 30_000)
        XCTAssertEqual(cost.centavosPerPerson, 15_000)
        XCTAssertEqual(engine.state.result?.roads, ["BR-116"])
        XCTAssertEqual(engine.state.result?.attribution, "OSM")
        XCTAssertFalse(engine.state.calculating)
    }

    func testARoundTripAsksForTheWayBackInsteadOfDoublingTheTolls() async throws {
        var plan = typed
        plan.roundTrip = true
        preferences.tripPlan = plan
        let engine = await opened(repository())
        engine.calculate()
        await engine.settle()
        let cost = try XCTUnwrap(engine.state.result?.cost)
        XCTAssertEqual(cost.distanceMeters, 810_000)
        XCTAssertEqual(cost.tollCentavos, 1_300)
    }

    func testTheRouteOnTheMapStaysOnTheDevice() async throws {
        let route = PlannedRoute(from: "Aqui", to: "Lá", distanceMeters: 100_000, tolls: RouteTolls(
            outbound: [pricedToll("a", car: 1_000)], returning: [pricedToll("b", car: 300)], attribution: "OSM"
        ))
        preferences.tollVehicleClass = .carTrailer4Axles
        var plan = typed
        plan.roundTrip = true
        preferences.tripPlan = plan
        let repository = repository()
        let engine = await opened(repository, route: route)
        XCTAssertEqual(engine.state.source, .route)
        engine.calculate()
        await engine.settle()
        let cost = try XCTUnwrap(engine.state.result?.cost)
        XCTAssertEqual(cost.distanceMeters, 200_000)
        XCTAssertEqual(cost.tollCentavos, 2_600)
        XCTAssertFalse(repository.calls.contains { $0.hasPrefix("trip") || $0 == "cities" })
    }

    func testOnlyACurrentGrantOpensTheCalculator() async {
        preferences.tripPlan = typed
        let repository = repository()
        for refused in [TripAccess.locked, .offline, .signedOut] {
            access = refused
            let engine = await opened(repository)
            XCTAssertEqual(engine.state.access, refused)
            engine.calculate()
            await engine.settle()
            XCTAssertNil(engine.state.result)
        }
        XCTAssertEqual(repository.calls, [])
    }

    func testAnEndedGrantTakesTheResultAway() async {
        preferences.tripPlan = typed
        let engine = await opened(repository())
        engine.calculate()
        await engine.settle()
        XCTAssertNotNil(engine.state.result)
        access = .locked
        engine.refreshAccess()
        await engine.settle()
        XCTAssertNil(engine.state.result)
    }

    func testProblemsAreNamedAndAnEditClearsTheOldResult() async {
        let engine = await opened(repository(failing: .noRoute))
        engine.calculate()
        XCTAssertEqual(engine.state.invalid, [.highwayConsumption, .price])
        XCTAssertNil(preferences.tripPlan)

        engine.edit {
            $0 = self.typed
            $0.to = self.curitiba
        }
        engine.calculate()
        XCTAssertEqual(engine.state.problem, .cities)

        engine.edit { $0 = self.typed }
        engine.calculate()
        await engine.settle()
        XCTAssertEqual(engine.state.problem, .noRoute)

        let offline = await opened(repository(failing: .unavailable))
        offline.calculate()
        await offline.settle()
        XCTAssertEqual(offline.state.problem, .unavailable)
        XCTAssertEqual(preferences.tripPlan, typed)
        offline.edit { $0.people = "3" }
        XCTAssertNil(offline.state.problem)
    }

    private func estimate(
        _ product: FuelProduct, _ kmPerLitre: String, milli: Int64, city: String? = nil
    ) throws -> RouteFuelEstimate {
        RouteFuelEstimate(
            vehicleName: "Gol", product: product, kmPerLitre: kmPerLitre,
            price: RouteFuelPrice(unitMilli: milli, municipality: "Curitiba", week: try juneWeek()), centavos: 1,
            basis: city == nil ? .measured : .highway, cityKmPerLitre: city
        )
    }

    func testASavedVehicleFillsAnEmptyFormAndSaysSo() async throws {
        fuel = try estimate(.ethanol, "8.5", milli: 4_200)
        let engine = await opened(repository())
        XCTAssertEqual(engine.state.plan.energy, .ethanol)
        XCTAssertEqual(engine.state.plan.highwayConsumption, "8,5")
        XCTAssertEqual(engine.state.plan.price, "4,20")
        XCTAssertNotNil(engine.state.prefilledFrom)
        engine.edit { $0.people = "2" }
        XCTAssertNotNil(engine.state.prefilledFrom)
        engine.selectEnergy(.gasoline)
        XCTAssertEqual(engine.state.plan.price, "")
        XCTAssertNil(engine.state.prefilledFrom)
    }

    func testTheCarsCityAndHighwayValuesStartTheFormButNeverReplaceTyping() async throws {
        fuel = try estimate(.gasolineRegular, "14.7", milli: 6_200, city: "12.1")
        let engine = await opened(repository())
        XCTAssertEqual(engine.state.plan.cityConsumption, "12,1")
        XCTAssertEqual(engine.state.plan.highwayConsumption, "14,7")
        engine.edit { $0.cityConsumption = "9" }
        engine.refreshAccess()
        await engine.settle()
        XCTAssertEqual(engine.state.plan.cityConsumption, "9")
    }

    func testAnotherEnergyKeepsATankOfTheSameUnit() async {
        var plan = typed
        plan.tank = "50"
        preferences.tripPlan = plan
        let engine = await opened(repository())
        engine.selectEnergy(.diesel)
        XCTAssertEqual(engine.state.plan.tank, "50")
        engine.selectEnergy(.electric)
        XCTAssertEqual(engine.state.plan.tank, "")
    }

    func testThePublishedPriceIsWrittenAsAPersonTypesIt() {
        XCTAssertEqual(TripCalculatorEngine.typedPrice(4_200), "4,20")
        XCTAssertEqual(TripCalculatorEngine.typedPrice(6_050), "6,05")
        XCTAssertEqual(TripCalculatorEngine.typedPrice(6_199), "6,199")
    }
}

/// Same cases as Android `MapTollLayerTest`; stations stay with the map itself.
@MainActor
final class MapTollsEngineTests: XCTestCase {
    private let plaza = Toll(
        id: "osm-1", name: "Praça", kind: .plaza, latitude: -25.43, longitude: -49.28, operatorId: "op"
    )
    private let gantry = Toll(id: "osm-2", name: "Pórtico", kind: .freeFlow, latitude: -25.60, longitude: -49.28)
    private let distant = Toll(id: "osm-3", name: "Longe", kind: .plaza, latitude: -10, longitude: -49.28)

    private func repository(refresh: [Bool] = []) -> RoadCostStub {
        RoadCostStub(
            catalogs: [TollCatalog(generatedOn: nil, attribution: "OSM", tolls: [plaza, gantry, distant])],
            refresh: refresh,
            directory: RoadOperatorDirectory(
                generatedOn: nil, operators: [RoadOperator(id: "op", name: "Concessionária", phone: "0800 000 0000")],
                emergency: [], freeFlowDueDays: 30
            )
        )
    }

    private func camera(_ zoom: Int) -> MapTollCamera { MapTollCamera(latitude: -25.43, longitude: -49.28, zoom: zoom) }

    private func names(_ engine: MapTollsEngine) -> [String] { engine.state.pins.map(\.name) }

    func testTollsJoinTheMapAndLeaveItWhenTurnedOff() async {
        let engine = MapTollsEngine(repository: repository())
        engine.show(camera(11))
        await engine.settle()
        XCTAssertEqual(names(engine), ["Praça", "Pórtico"])
        engine.setShown(false)
        XCTAssertEqual(names(engine), [])
        engine.setShown(true)
        await engine.settle()
        XCTAssertEqual(names(engine), ["Praça", "Pórtico"])
    }

    func testAWideViewHidesTheLayerButKeepsTheTollsOfTheRoute() async {
        let engine = MapTollsEngine(repository: repository())
        engine.show(camera(MapTollLayer.minZoom - 1))
        await engine.settle()
        XCTAssertEqual(names(engine), [])
        engine.setRouteTolls([distant])
        XCTAssertEqual(names(engine), ["Longe"])
        engine.setRouteTolls([])
        XCTAssertEqual(names(engine), [])
    }

    func testATollOfTheRouteIsDrawnOnce() async {
        let engine = MapTollsEngine(repository: repository())
        engine.setRouteTolls([plaza])
        engine.show(camera(11))
        await engine.settle()
        XCTAssertEqual(names(engine), ["Praça", "Pórtico"])
    }

    func testATappedTollOpensItsOwnPanel() async {
        let engine = MapTollsEngine(repository: repository())
        engine.show(camera(13))
        await engine.settle()
        engine.select(plaza)
        XCTAssertEqual(engine.state.selection, MapTollSelection(toll: plaza))
        await engine.settle()
        XCTAssertEqual(engine.state.selection?.roadOperator?.phone, "0800 000 0000")
        XCTAssertEqual(engine.state.selection?.freeFlowDueDays, 30)
        XCTAssertEqual(engine.state.selection?.attribution, "OSM")
        engine.clearSelection()
        XCTAssertNil(engine.state.selection)
    }

    func testAnAnswerForAClosedPanelIsDropped() async {
        let engine = MapTollsEngine(repository: repository())
        engine.select(plaza)
        engine.clearSelection()
        await engine.settle()
        XCTAssertNil(engine.state.selection)
    }

    func testTheZoomFollowsTheVisibleWorld() {
        func zoom(_ span: Double, _ width: Double = 393) -> Int {
            MapTollCamera(latitude: 0, longitude: 0, longitudeSpan: span, viewWidth: width).zoom
        }
        XCTAssertEqual(zoom(360 * 393 / 256), 0)
        XCTAssertEqual(zoom(1.05), 9)
        XCTAssertEqual(zoom(1.10), 8)
        XCTAssertEqual(zoom(0.05), 13)
        XCTAssertEqual(zoom(0), MapTollCamera.fallbackZoom)
        XCTAssertEqual(zoom(1, 0), MapTollCamera.fallbackZoom)
    }

    func testOnlyTheNearestTollsAreDrawn() {
        let many = (0..<400).map { number in
            Toll(id: "t\(number)", name: "", kind: .plaza, latitude: -25.43 + Double(number) * 0.0005, longitude: -49.28)
        }
        let shown = MapTollLayer.tolls(many.reversed(), in: camera(9))
        XCTAssertEqual(shown.count, MapTollLayer.maxInView)
        XCTAssertEqual(shown.first?.id, "t0")
        XCTAssertEqual(shown.last?.id, "t149")
    }
}
