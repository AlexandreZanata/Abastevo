import XCTest
@testable import AnpFuelCore

/// Same cases as Android `TollRouteMatcherTest` and `FindRouteTollsUseCaseTest` (B-BR-ROAD-03).
final class RoadCostRouteMatcherTests: XCTestCase {
    /// Northbound along the -49 meridian; 0.01 degree of latitude is about 1,112 m.
    private let north = RoadCostSample.line((-25, -49), (-24.8, -49), steps: 200)

    /// A point `east` metres from the -49 meridian.
    private func at(_ latitude: Double, _ east: Double, _ bearing: Int?) -> TollPoint {
        TollPoint(latitude: latitude, longitude: -49 + east / (111_195 * cos(latitude * .pi / 180)), bearing: bearing)
    }

    private func toll(_ id: String, _ points: TollPoint...) -> Toll { RoadCostSample.toll(id, points: points) }

    private func ids(_ tolls: [Toll], _ route: [EvRoutePoint]) -> [String] {
        TollRouteMatcher(tolls: tolls).match(route).map(\.toll.id)
    }

    func testATollWithinSixtyMetresAndAlongTheBearingIsOnTheRoute() {
        XCTAssertEqual(ids([toll("near", at(-24.9, 50, 10)), toll("far", at(-24.9, 75, 0))], north), ["near"])
    }

    func testBearingFurtherThanSixtyDegreesDoesNotMatch() {
        let tolls = [
            toll("aligned", at(-24.95, 5, 300)), toll("crossing", at(-24.90, 5, 90)), toll("opposite", at(-24.85, 5, 180)),
        ]
        XCTAssertEqual(ids(tolls, north), ["aligned"])
        XCTAssertEqual(ids(tolls, north.reversed()), ["opposite"])
    }

    func testAPointWithoutBearingChargesBothDirections() {
        let tolls = [toll("both", at(-24.9, 0, nil))]
        XCTAssertEqual(ids(tolls, north), ["both"])
        XCTAssertEqual(ids(tolls, north.reversed()), ["both"])
    }

    func testSeveralPointsOfOneTollAreOnePassAndComeInTravelOrder() {
        let tolls = [
            toll("second", at(-24.85, 0, 0), at(-24.8497, 20, 5), at(-24.85, 30, 180)), toll("first", at(-24.95, 0, 0)),
        ]
        XCTAssertEqual(ids(tolls, north), ["first", "second"])
        XCTAssertEqual(ids(tolls, north.reversed()), ["second"])
    }

    /// B-BR-ROAD-01: a plaza being replaced by gantries can have both, 1.4 km apart here.
    func testBoothsOfOneTollFarApartOnTheSameRoadAreOnePass() {
        XCTAssertEqual(ids([toll("one", at(-24.9, 0, 0), at(-24.9 + 1_400 / 111_195, 0, 0))], north), ["one"])
    }

    /// The way back runs 10 m east, closer to the point, but against its bearing.
    func testTurningBackSoonAfterATollKeepsTheChargeOfTheFirstDirection() {
        let east = -49 + 10 / (111_195 * cos(-24.9 * .pi / 180))
        let route = RoadCostSample.line((-24.92, -49), (-24.89, -49), steps: 30)
            + RoadCostSample.line((-24.89, east), (-24.92, east), steps: 30)
        XCTAssertEqual(ids([toll("north", at(-24.9, 10, 0))], route), ["north"])
    }

    func testDrivingThroughTheSameTollAgainIsASecondPass() {
        let there = RoadCostSample.line((-25, -49), (-24.8, -49), steps: 50)
        XCTAssertEqual(ids([toll("both", at(-24.9, 0, 0), at(-24.9, 15, 180))], there + there.reversed()), ["both", "both"])
    }

    func testALongStraightSegmentStillFindsTheTollInItsMiddle() {
        let sparse = [EvRoutePoint(latitude: -25, longitude: -49), EvRoutePoint(latitude: -23, longitude: -49)]
        XCTAssertEqual(ids([toll("middle", at(-24, 10, 0))], sparse), ["middle"])
    }

    func testDegenerateRoutesMatchNothing() {
        let tolls = [toll("both", at(-25, 0, nil))]
        let point = EvRoutePoint(latitude: -25, longitude: -49)
        XCTAssertEqual(ids(tolls, []), [])
        XCTAssertEqual(ids(tolls, [point]), [])
        XCTAssertEqual(ids(tolls, [point, point]), [])
        XCTAssertEqual(ids([], north), [])
    }

    /// A 3,000 km route against the whole catalog. Comparing every point with every plaza takes minutes in a
    /// debug build; the bound leaves room for a busy machine.
    func testALongRouteAgainstTheWholeCatalogIsFast() {
        let route: [EvRoutePoint] = (0..<60_000).map { step in
            let t = Double(step) / 60_000
            return EvRoutePoint(
                latitude: -30 + 22 * t + 0.05 * sin(t * 90), longitude: -52 + 14 * t + 0.05 * cos(t * 70)
            )
        }
        let tolls: [Toll] = (0..<1_500).map { number in
            let on = route[(number * 37) % route.count]
            let shift = number % 3 == 0 ? 0.0 : 0.5
            return RoadCostSample.toll("t\(number)", points: (0..<6).map { index in
                TollPoint(latitude: on.latitude + Double(index) * 0.0001 + shift, longitude: on.longitude)
            })
        }
        let matcher = TollRouteMatcher(tolls: tolls)
        let start = Date()
        XCTAssertGreaterThanOrEqual(matcher.match(route).count, 400)
        XCTAssertLessThan(Date().timeIntervalSince(start), 10)
    }

    func testOneWayTollsStayOnTheirOwnLeg() async {
        let source = RoadCostStub(catalogs: [catalog(["up": 0, "down": 180, "both": nil])])
        let tolls = await RouteTollFinder(repository: source).find([
            EvRoutePoint(latitude: -25, longitude: -49), EvRoutePoint(latitude: -24.8, longitude: -49),
        ])
        XCTAssertEqual(Set(tolls.outbound.map(\.id)), ["up", "both"])
        XCTAssertEqual(Set(tolls.returning.map(\.id)), ["down", "both"])
        XCTAssertEqual(tolls.generatedOn, "2026-12-21")
        XCTAssertTrue(tolls.catalogAvailable)
    }

    func testANewCatalogReplacesTheIndex() async {
        let finder = RouteTollFinder(repository: RoadCostStub(catalogs: [catalog(["old": 0]), catalog(["new": 0])]))
        let first = await finder.find(north)
        let second = await finder.find(north)
        XCTAssertEqual(first.outbound.map(\.id), ["old"])
        XCTAssertEqual(second.outbound.map(\.id), ["new"])
    }

    func testAnEmptyCatalogIsNotARouteWithoutTolls() async {
        let tolls = await RouteTollFinder(repository: RoadCostStub(catalogs: [.empty])).find(north)
        XCTAssertFalse(tolls.catalogAvailable)
    }

    private func catalog(_ bearings: [String: Int?]) -> TollCatalog {
        TollCatalog(generatedOn: "2026-12-21", attribution: "OSM", tolls: bearings.map { id, bearing in
            RoadCostSample.toll(id, points: [TollPoint(latitude: -24.9, longitude: -49, bearing: bearing)])
        })
    }
}

/// Answers each `tolls()` call with the next catalog and keeps the last one.
final class RoadCostStub: RoadCostReading, @unchecked Sendable {
    private let lock = NSLock()
    private var catalogs: [TollCatalog]
    private var refreshAnswers: [Bool]
    private let directory: RoadOperatorDirectory
    private let cityAnswer: Result<[RoadCity], RoadCostError>
    private let tripAnswer: @Sendable (String, String) throws -> RoadTrip
    private var asked: [String] = []

    init(
        catalogs: [TollCatalog] = [.empty], refresh: [Bool] = [], directory: RoadOperatorDirectory = .empty,
        cities: Result<[RoadCity], RoadCostError> = .success([]),
        trip: @escaping @Sendable (String, String) throws -> RoadTrip = { _, _ in throw RoadCostError.unavailable }
    ) {
        self.catalogs = catalogs
        self.refreshAnswers = refresh
        self.directory = directory
        self.cityAnswer = cities
        self.tripAnswer = trip
    }

    var calls: [String] { lock.withLock { asked } }

    func tolls() async -> TollCatalog {
        lock.withLock {
            asked.append("tolls")
            return catalogs.count > 1 ? catalogs.removeFirst() : (catalogs.first ?? .empty)
        }
    }

    func operators() async -> RoadOperatorDirectory { directory }

    func refreshIfDue() async -> Bool {
        lock.withLock {
            asked.append("refresh")
            return refreshAnswers.isEmpty ? false : refreshAnswers.removeFirst()
        }
    }

    func cities() async throws -> [RoadCity] {
        lock.withLock { asked.append("cities") }
        return try cityAnswer.get()
    }

    func trip(from: String, to: String) async throws -> RoadTrip {
        lock.withLock { asked.append("trip \(from) \(to)") }
        return try tripAnswer(from, to)
    }
}
