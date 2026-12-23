import XCTest
@testable import AnpFuelCore

/// Same cases as Android `TollChargeRuleTest`, `RouteTollSummaryTest` and `TripCostCalculatorTest`.
enum RoadCostSample {
    static func toll(
        _ id: String = "t", car: Int64? = nil, moto: Int64? = nil, axle: Int64? = nil,
        weekend: TollPrices = TollPrices(), status: TollPriceStatus = .official, kind: TollKind = .plaza,
        byDistance: Bool = false, points: [TollPoint] = [TollPoint(latitude: -25, longitude: -49)]
    ) -> Toll {
        Toll(
            id: id, name: "Praça \(id)", kind: kind, latitude: points.first?.latitude ?? 0,
            longitude: points.first?.longitude ?? 0, points: points,
            prices: TollPrices(car: car, moto: moto, axle: axle), weekendPrices: weekend,
            priceStatus: status, byDistance: byDistance
        )
    }

    static func line(_ from: (Double, Double), _ to: (Double, Double), steps: Int) -> [EvRoutePoint] {
        (0...steps).map { step in
            let t = Double(step) / Double(steps)
            return EvRoutePoint(latitude: from.0 + (to.0 - from.0) * t, longitude: from.1 + (to.1 - from.1) * t)
        }
    }
}

final class TollChargeRuleTests: XCTestCase {
    private func charge(_ toll: Toll, _ vehicleClass: TollVehicleClass) -> Int64? {
        TollChargeRule.charge(toll, vehicleClass: vehicleClass, weekend: false)
    }

    func testEachClassChargesItsOwnBase() {
        let toll = RoadCostSample.toll(car: 1840, moto: 920, axle: 1700)
        XCTAssertEqual(charge(toll, .motorcycle), 920)
        XCTAssertEqual(charge(toll, .car), 1840)
        XCTAssertEqual(charge(toll, .carTrailer3Axles), 2760)
        XCTAssertEqual(charge(toll, .carTrailer4Axles), 3680)
        XCTAssertEqual(charge(toll, .commercial2), 3400)
        XCTAssertEqual(charge(toll, .commercial9), 15300)
    }

    func testHalfACentavoRoundsUp() {
        XCTAssertEqual(charge(RoadCostSample.toll(car: 855), .carTrailer3Axles), 1283)
    }

    func testAPublishedZeroIsAPriceAndAMissingBaseIsUnknown() {
        let toll = RoadCostSample.toll(car: 1840, moto: 0)
        XCTAssertEqual(charge(toll, .motorcycle), 0)
        XCTAssertNil(charge(toll, .commercial5))
        XCTAssertNil(charge(RoadCostSample.toll(car: 1840, status: .unknown), .car))
    }

    func testTheWeekendPriceAppliesOnSaturdayAndSundayOnly() {
        let toll = RoadCostSample.toll(car: 1000, axle: 900, weekend: TollPrices(car: 1500))
        XCTAssertEqual(TollChargeRule.charge(toll, vehicleClass: .car, weekend: true), 1500)
        XCTAssertEqual(TollChargeRule.charge(toll, vehicleClass: .car, weekend: false), 1000)
        XCTAssertEqual(TollChargeRule.charge(toll, vehicleClass: .commercial2, weekend: true), 1800)
        XCTAssertTrue(TollChargeRule.isWeekend(isoDay: "2026-12-19"))
        XCTAssertTrue(TollChargeRule.isWeekend(isoDay: "2026-12-20"))
        XCTAssertFalse(TollChargeRule.isWeekend(isoDay: "2026-12-21"))
    }

    /// The class table is the one of Android `TollVehicleClass`: multiplier in halves and axles.
    func testTheClassTableMatchesAndroid() {
        let table = TollVehicleClass.allCases.map { "\($0.rawValue):\($0.halves):\($0.axles)" }
        XCTAssertEqual(table, [
            "MOTORCYCLE:2:2", "CAR:2:2", "CAR_TRAILER_3_AXLES:3:3", "CAR_TRAILER_4_AXLES:4:4", "COMMERCIAL_2:4:2",
            "COMMERCIAL_3:6:3", "COMMERCIAL_4:8:4", "COMMERCIAL_5:10:5", "COMMERCIAL_6:12:6", "COMMERCIAL_7:14:7",
            "COMMERCIAL_8:16:8", "COMMERCIAL_9:18:9",
        ])
    }
}

final class RouteTollSummaryTests: XCTestCase {
    private let priced = RoadCostSample.toll("priced", car: 1000)
    private let unconfirmed = RoadCostSample.toll("unconfirmed", car: 500, status: .unconfirmed)
    private let unknown = RoadCostSample.toll("unknown", status: .unknown)
    private let distance = RoadCostSample.toll("distance", car: 9900, kind: .freeFlow, byDistance: true)

    func testUnknownAndByDistanceTollsAreCountedAndNeverAdded() {
        let summary = RouteTollSummary.of([priced, unconfirmed, unknown, distance], vehicleClass: .car)
        XCTAssertEqual(summary.totalCentavos, 1500)
        XCTAssertEqual(summary.charges.count, 4)
        XCTAssertEqual(summary.priced, 2)
        XCTAssertEqual(summary.unconfirmed, 1)
        XCTAssertEqual(summary.unknown, 1)
        XCTAssertEqual(summary.byDistance, 1)
        XCTAssertEqual(summary.charges.last?.toll.id, "distance")
        XCTAssertNil(summary.charges.last?.centavos)
        XCTAssertTrue(summary.hasFreeFlow)
        XCTAssertFalse(summary.isComplete)
    }

    func testTheReturnAddsItsOwnPasses() {
        let summary = RouteTollSummary.of([priced], vehicleClass: .car, returning: [priced, unknown])
        XCTAssertEqual(summary.totalCentavos, 2000)
        XCTAssertEqual(summary.charges.map(\.returning), [false, true, true])
        XCTAssertEqual(summary.unknown, 1)
    }

    func testAClassWithoutAPublishedBaseMakesTheTollUnknown() {
        let summary = RouteTollSummary.of([priced], vehicleClass: .commercial3)
        XCTAssertEqual(summary.totalCentavos, 0)
        XCTAssertEqual(summary.unknown, 1)
        XCTAssertFalse(summary.isComplete)
    }

    func testAnEmptyRouteIsCompleteAndFree() {
        let summary = RouteTollSummary.of([], vehicleClass: .car)
        XCTAssertEqual(summary.totalCentavos, 0)
        XCTAssertTrue(summary.isComplete)
        XCTAssertFalse(summary.hasFreeFlow)
    }

    func testWeekendPricesFollowTheDayOfEachLeg() {
        let beach = RoadCostSample.toll("beach", car: 1000, weekend: TollPrices(car: 1600))
        let summary = RouteTollSummary.of(
            [beach], vehicleClass: .car, weekend: true, returning: [beach], returningWeekend: false
        )
        XCTAssertEqual(summary.charges.map(\.centavos), [1600, 1000])
        XCTAssertEqual(summary.charges.map(\.weekendPrice), [true, false])
    }
}

final class TripCostCalculatorTests: XCTestCase {
    private func result(
        distance: Int64 = 420_000, back: Int64 = 0, city: Int = 0, energy: TripEnergy = .gasoline,
        tenths: (Int, Int) = (100, 140), price: Int64 = 6_000, margin: Int = 0,
        tolls: RouteTollSummary? = RouteTollSummary.of([], vehicleClass: .car), extras: TripExtras = .none,
        people: Int = 1, tank: Int64? = nil
    ) throws -> TripCostResult {
        TripCostCalculator.calculate(try TripCostInput(
            distanceMeters: distance, returnMeters: back, citySharePercent: city,
            consumption: try TripConsumption(energy: energy, cityTenths: tenths.0, highwayTenths: tenths.1),
            priceMilli: price, marginPercent: margin, tolls: tolls, extras: extras, people: people, tankMilliUnits: tank
        ))
    }

    func testHighwayEnergyIsDistanceOverConsumptionTimesPrice() throws {
        let trip = try result()
        XCTAssertEqual(trip.energyMilliUnits, 30_000)
        XCTAssertEqual(trip.energyCentavos, 18_000)
        XCTAssertEqual(trip.totalCentavos, 18_000)
        XCTAssertEqual(trip.distanceMeters, 420_000)
        XCTAssertEqual(trip.centavosPerKm, 43)
    }

    func testCityAndHighwaySharesUseTheirOwnConsumption() throws {
        // 210 km at 10 km/l plus 210 km at 14 km/l.
        let trip = try result(city: 50)
        XCTAssertEqual(trip.energyMilliUnits, 36_000)
        XCTAssertEqual(trip.energyCentavos, 21_600)
    }

    func testTheMarginIsZeroUnlessThePersonChoosesOne() throws {
        let consumption = try TripConsumption(energy: .gasoline, cityTenths: 100, highwayTenths: 140)
        XCTAssertEqual(try TripCostInput(distanceMeters: 1_000, consumption: consumption, priceMilli: 6_000).marginPercent, 0)
        XCTAssertEqual(try result(margin: 10).energyCentavos, 19_800)
    }

    func testTollsAndTypedCostsCompleteTheTotalAndTheShares() throws {
        let tolls = RouteTollSummary.of([RoadCostSample.toll(car: 5_000), RoadCostSample.toll()], vehicleClass: .car)
        let extras = try TripExtras(parking: 1_000, food: 3_000, lodging: 2_000, other: 1_000)
        let trip = try result(tolls: tolls, extras: extras, people: 4)
        XCTAssertEqual(trip.totalCentavos, 30_000)
        XCTAssertEqual(trip.centavosPerPerson, 7_500)
        XCTAssertEqual(trip.energyShareBp, 6_000)
        XCTAssertEqual(trip.tollShareBp, 1_667)
        XCTAssertEqual(trip.extrasShareBp, 2_333)
        XCTAssertEqual(trip.tolls?.unknown, 1)
    }

    func testTollsThatWereNotLookedUpStayMissing() throws {
        let trip = try result(tolls: nil)
        XCTAssertNil(trip.tolls)
        XCTAssertEqual(trip.totalCentavos, 18_000)
    }

    func testTheReturnDoublesEnergyWithItsOwnDistance() throws {
        let trip = try result(back: 434_000)
        XCTAssertEqual(trip.distanceMeters, 854_000)
        XCTAssertEqual(trip.energyMilliUnits, 61_000)
    }

    func testRefuelStopsStartFromAFullTank() throws {
        XCTAssertNil(try result().refuelStops)
        XCTAssertEqual(try result(tank: 30_000).refuelStops, 0)
        XCTAssertEqual(try result(tank: 29_999).refuelStops, 1)
        XCTAssertEqual(try result(tank: 10_000).refuelStops, 2)
    }

    func testElectricCarsUseKilometresPerKilowattHour() throws {
        let trip = try result(energy: .electric, tenths: (80, 60), price: 950)
        XCTAssertEqual(trip.energyMilliUnits, 70_000)
        XCTAssertEqual(trip.energyCentavos, 6_650)
    }

    func testTheLongestValidTripDoesNotOverflow() throws {
        // 40,000 km at 0.1 km/l with double the use: 800,000 l at R$ 100.
        let trip = try result(
            distance: TripCostInput.maxDistanceMeters, back: TripCostInput.maxDistanceMeters, energy: .diesel,
            tenths: (1, 1), price: TripCostInput.maxPriceMilli, margin: TripCostInput.maxMarginPercent
        )
        XCTAssertEqual(trip.energyMilliUnits, 800_000_000)
        XCTAssertEqual(trip.energyCentavos, 8_000_000_000)
    }

    func testValuesOutOfRangeAreRefused() {
        XCTAssertThrowsError(try result(distance: 0))
        XCTAssertThrowsError(try result(city: 101))
        XCTAssertThrowsError(try result(price: 0))
        XCTAssertThrowsError(try result(margin: -1))
        XCTAssertThrowsError(try result(people: 0))
        XCTAssertThrowsError(try TripConsumption(energy: .cng, cityTenths: 0, highwayTenths: 100))
        XCTAssertThrowsError(try TripExtras(parking: -1))
    }
}
