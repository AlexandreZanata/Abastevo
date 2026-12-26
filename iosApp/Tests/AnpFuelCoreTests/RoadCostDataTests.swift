import XCTest
#if canImport(FoundationNetworking)
import FoundationNetworking
#endif
@testable import AnpFuelCore

/// Same payloads as Android `RoadCostFixtures`.
enum RoadCostFixtures {
    static let tolls = Data("""
    {"format":"abastevo.road-tolls-v1","generated_on":"2026-12-21","license":"ODbL-1.0",
      "attribution":"© colaboradores do OpenStreetMap","tolls":[
      {"id":"osm-1797706004","name":"São Miguel do Iguaçu","kind":"PLAZA","operator":"EPR Iguaçu",
       "operator_id":"epr-iguacu","road":"BR-277","uf":"PR","lat":-25.42703,"lon":-54.36410,
       "points":[[-25.42690,-54.36420,59],[-25.42716,-54.36400,null]],"car":1840,"moto":0,"axle":1840,
       "car_weekend":null,"moto_weekend":null,"axle_weekend":null,"price_source":"ANTT",
       "price_date":"2026-11-08","price_status":"OFFICIAL","by_distance":false},
      {"id":"osm-2","name":"Pórtico","kind":"FREE_FLOW","lat":-25.1,"lon":-49.1,"points":[[-25.1,-49.1,10]],
       "price_status":"UNKNOWN","by_distance":true}]}
    """.utf8)

    static let operators = Data("""
    {"format":"abastevo.road-operators-v1","generated_on":"2026-12-21","operators":[
      {"id":"epr-iguacu","name":"EPR Iguaçu","roads":["BR-277"],"ufs":["PR"],"phone":"0800 277 0163",
       "whatsapp":null,"site":"http://insecure.example.org","free_flow":true,
       "payment_url":"https://example.org/pagar","source_url":"https://example.org","checked_on":"2026-11-09"}],
      "bases":[],"emergency":[{"name":"Polícia Rodoviária Federal","number":"191"}],"free_flow_due_days":30}
    """.utf8)

    static let trip = Data("""
    {"from":{"ibge":"4106902","name":"Curitiba","uf":"PR"},
      "to":{"ibge":"3550308","name":"São Paulo","uf":"SP"},"distance_m":408000,"duration_s":17000,
      "roads":["BR-116"],"ufs":["PR","SP"],"tolls":[{"id":"osm-9","name":"Barra do Turvo","kind":"PLAZA",
      "lat":-24.9,"lon":-48.5,"car":920,"price_status":"OFFICIAL","price_source":"ANTT",
      "price_date":"2026-11-08"}],"totals":{"car":920},"generated_on":"2026-12-21"}
    """.utf8)

    static func seed(_ day: String, id: String = "seed") -> Data {
        Data(#"{"generated_on":"\#(day)","tolls":[{"id":"\#(id)","lat":-25.0,"lon":-49.0}]}"#.utf8)
    }
}

/// Same cases as Android `RoadCostJsonTest`.
final class RoadCostJsonTests: XCTestCase {
    func testTheDateOfAPayloadIsFoundWhereverItIsWritten() {
        let rows = String(repeating: "x", count: 60_000)
        let body = Data(#"{"emergency":"\#(rows)","generated_on": "2026-12-21","operators":[]}"#.utf8)
        XCTAssertEqual(RoadCostJson.generatedOn(body), "2026-12-21")
        XCTAssertNil(RoadCostJson.generatedOn(Data(#"{"operators":[]}"#.utf8)))
        XCTAssertNil(RoadCostJson.generatedOn(Data(#"{"generated_on":"2026""#.utf8)))
    }

    func testTheContractTollKeepsEveryPublishedFact() throws {
        let catalog = try RoadCostJson.tolls(RoadCostFixtures.tolls)
        let toll = try XCTUnwrap(catalog.tolls.first)
        XCTAssertEqual(catalog.generatedOn, "2026-12-21")
        XCTAssertEqual(catalog.attribution, "© colaboradores do OpenStreetMap")
        XCTAssertEqual(toll.id, "osm-1797706004")
        XCTAssertEqual(toll.name, "São Miguel do Iguaçu")
        XCTAssertEqual(toll.kind, .plaza)
        XCTAssertEqual(toll.operatorName, "EPR Iguaçu")
        XCTAssertEqual(toll.operatorId, "epr-iguacu")
        XCTAssertEqual(toll.road, "BR-277")
        XCTAssertEqual(toll.points, [
            TollPoint(latitude: -25.4269, longitude: -54.3642, bearing: 59),
            TollPoint(latitude: -25.42716, longitude: -54.364, bearing: nil),
        ])
        XCTAssertEqual(toll.prices.car, 1840)
        XCTAssertEqual(toll.prices.moto, 0)
        XCTAssertNil(toll.weekendPrices.car)
        XCTAssertEqual(toll.priceSource, "ANTT")
        XCTAssertEqual(toll.priceDate, "2026-11-08")
        XCTAssertEqual(toll.priceStatus, .official)
        XCTAssertFalse(toll.byDistance)
        XCTAssertEqual(catalog.tolls.last?.byDistance, true)
        XCTAssertEqual(catalog.tolls.last?.kind, .freeFlow)
    }

    func testMissingAndUnknownFieldsNeverBecomeAPriceOrACrash() throws {
        let catalog = try RoadCostJson.tolls(Data("""
        {"new_field":{"a":1},"tolls":[
          {"id":"bare","lat":-25.0,"lon":-49.0},
          {"id":"future","name":"X","lat":-25.0,"lon":-49.0,"kind":"TUNNEL","car":-5,"moto":"12","axle":100,
           "car_weekend":true,"price_status":"AUDITED","price_date":"ontem",
           "points":[[1],["a","b",3],[-25.0,-49.0,400]]},
          {"name":"without id","lat":-25.0,"lon":-49.0},
          {"id":"outside","lat":-125.0,"lon":-49.0},
          "text"]}
        """.utf8))
        XCTAssertEqual(catalog.tolls.map(\.id), ["bare", "future"])
        XCTAssertNil(catalog.generatedOn)
        let bare = try XCTUnwrap(catalog.tolls.first)
        let future = try XCTUnwrap(catalog.tolls.last)
        XCTAssertEqual(bare.name, "")
        XCTAssertEqual(bare.priceStatus, .unknown)
        XCTAssertNil(future.prices.car)
        XCTAssertNil(future.prices.moto)
        XCTAssertNil(future.weekendPrices.car)
        XCTAssertEqual(future.prices.axle, 100)
        XCTAssertEqual(future.priceStatus, .unconfirmed)
        XCTAssertNil(future.priceDate)
        XCTAssertEqual(future.points, [TollPoint(latitude: -25, longitude: -49, bearing: nil)])
    }

    func testABodyWithoutTheListIsRefused() {
        XCTAssertThrowsError(try RoadCostJson.tolls(Data("{}".utf8)))
        // Brazil always has tolls: a list without one that can be used is a failure of the source.
        XCTAssertThrowsError(try RoadCostJson.tolls(Data(#"{"tolls":[]}"#.utf8)))
        XCTAssertThrowsError(try RoadCostJson.tolls(Data(#"{"tolls":[{"name":"without id"}]}"#.utf8)))
        XCTAssertThrowsError(try RoadCostJson.operators(Data(#"{"tolls":[]}"#.utf8)))
        XCTAssertThrowsError(try RoadCostJson.cities(Data("[]".utf8)))
        XCTAssertThrowsError(try RoadCostJson.trip(Data(#"{"tolls":[]}"#.utf8)))
    }

    func testOperatorsKeepOnlySecureLinksAndDialableNumbers() throws {
        let directory = try RoadCostJson.operators(RoadCostFixtures.operators)
        let company = try XCTUnwrap(directory.operators.first)
        XCTAssertEqual(company.phone, "0800 277 0163")
        XCTAssertEqual(company.paymentUrl, "https://example.org/pagar")
        XCTAssertNil(company.whatsapp)
        XCTAssertNil(company.site)
        XCTAssertTrue(company.freeFlow)
        XCTAssertEqual(directory.freeFlowDueDays, 30)
        XCTAssertEqual(directory.emergency.map(\.number), ["191"])
        let toll = try XCTUnwrap(try RoadCostJson.tolls(RoadCostFixtures.tolls).tolls.first)
        XCTAssertEqual(directory.operatorOf(toll), company)
    }

    func testCitiesAndTripsFollowTheContract() throws {
        let cities = try RoadCostJson.cities(
            Data(#"{"cities":[["4106902","Curitiba","PR"],["bad"],["3550308","São Paulo","SP"]]}"#.utf8)
        )
        let trip = try RoadCostJson.trip(RoadCostFixtures.trip)
        XCTAssertEqual(cities.map(\.name), ["Curitiba", "São Paulo"])
        XCTAssertEqual(trip.to.uf, "SP")
        XCTAssertEqual(trip.distanceMeters, 408_000)
        XCTAssertEqual(trip.durationSeconds, 17_000)
        XCTAssertEqual(trip.roads, ["BR-116"])
        XCTAssertEqual(trip.tolls.map(\.prices.car), [920])
        XCTAssertEqual(trip.tolls.map(\.points), [[]])
    }

    /// Android `ShippedRoadCostsTest`: an unreadable seed is silent on the device, so it must fail here.
    func testEveryShippedCatalogIsReadableByTheApp() throws {
        func shipped(_ name: String) throws -> Data {
            #if SWIFT_PACKAGE
            let folder = URL(fileURLWithPath: #filePath)
                .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
                .appendingPathComponent("data/src/main/assets/road-costs")
            return try Data(
                contentsOf: folder.appendingPathComponent(name).appendingPathExtension(ShippedRoadCosts.fileExtension)
            )
            #else
            return try XCTUnwrap(ShippedRoadCosts.read(name, bundle: Bundle(for: RoadCostJsonTests.self)))
            #endif
        }
        func rows(_ body: Data, _ key: String) throws -> Int {
            let root = try JSONSerialization.jsonObject(with: body) as? [String: Any]
            return (root?[key] as? [Any])?.count ?? 0
        }
        let tolls = try shipped("tolls")
        let catalog = try RoadCostJson.tolls(tolls)
        XCTAssertEqual(catalog.tolls.count, try rows(tolls, "tolls"))
        XCTAssertGreaterThan(catalog.tolls.count, 400)
        XCTAssertEqual(RoadCostJson.generatedOn(tolls), catalog.generatedOn)
        XCTAssertNotNil(catalog.generatedOn)
        let operators = try shipped("operators")
        XCTAssertEqual(try RoadCostJson.operators(operators).operators.count, try rows(operators, "operators"))
    }
}

/// Answers from a closure and records what was asked.
private final class RoadCostService: RoadCostTransport, @unchecked Sendable {
    typealias Reply = @Sendable (String, String?) throws -> RoadCostAnswer
    private let lock = NSLock()
    private var reply: Reply = { _, _ in throw RoadCostError.unavailable }
    private var asked: [(path: String, etag: String?)] = []

    var requests: [(path: String, etag: String?)] { lock.withLock { asked } }

    func answer(_ next: @escaping Reply) { lock.withLock { reply = next } }

    func catalogs(_ tolls: Data) {
        answer { path, _ in
            switch path {
            case "tolls": return RoadCostAnswer(body: tolls, etag: "\"t1\"")
            case "operators": return RoadCostAnswer(body: RoadCostFixtures.operators, etag: "\"o1\"")
            default: throw RoadCostError.unavailable
            }
        }
    }

    func get(_ route: String, query: [URLQueryItem], etag: String?) async throws -> RoadCostAnswer {
        let suffix = query.isEmpty ? "" : "?" + query.map { "\($0.name)=\($0.value ?? "")" }.joined(separator: "&")
        let current: Reply = lock.withLock {
            asked.append((route + suffix, etag))
            return reply
        }
        return try current(route + suffix, etag)
    }
}

private final class RoadCostClock: @unchecked Sendable {
    private let lock = NSLock()
    private var value: Int64 = 20_000 * 86_400_000
    var now: Int64 { lock.withLock { value } }
    func advance(hours: Int64) { lock.withLock { value += hours * 3_600_000 } }
}

/// Same cases as Android `HttpRoadCostRepositoryTest`.
final class RoadCostRepositoryTests: XCTestCase {
    private let service = RoadCostService()
    private let clock = RoadCostClock()
    private var directory = FileManager.default.temporaryDirectory

    override func setUpWithError() throws {
        directory = FileManager.default.temporaryDirectory.appendingPathComponent("road-costs-\(UUID().uuidString)")
    }

    override func tearDownWithError() throws { try? FileManager.default.removeItem(at: directory) }

    private func repository(_ seed: Data = RoadCostFixtures.seed("2026-12-01")) -> RoadCostRepository {
        let clock = clock
        return RoadCostRepository(
            transport: service, store: RoadCostStore(directory: directory),
            seed: { $0 == "tolls" ? seed : RoadCostFixtures.operators }, now: { clock.now }
        )
    }

    private func ids(_ repository: RoadCostRepository) async -> [String] { await repository.tolls().tolls.map(\.id) }

    func testTheFirstRunAnswersFromTheSeedWithoutNetwork() async {
        let repository = repository()
        let tolls = await ids(repository)
        let operators = await repository.operators()
        XCTAssertEqual(tolls, ["seed"])
        XCTAssertEqual(operators.operators.map(\.id), ["epr-iguacu"])
        XCTAssertTrue(service.requests.isEmpty)
    }

    func testARefreshReplacesTheCatalogAndHappensOnceADay() async {
        service.catalogs(RoadCostFixtures.tolls)
        let repository = repository()
        _ = await repository.tolls()
        let first = await repository.refreshIfDue()
        XCTAssertTrue(first)
        let refreshed = await ids(repository)
        XCTAssertEqual(refreshed.first, "osm-1797706004")
        XCTAssertEqual(service.requests.map(\.path), ["tolls", "operators"])
        XCTAssertEqual(service.requests.map(\.etag), [nil, nil])

        clock.advance(hours: 23)
        let sameDay = await repository.refreshIfDue()
        XCTAssertFalse(sameDay)
        XCTAssertEqual(service.requests.count, 2)

        clock.advance(hours: 2)
        service.answer { _, etag in RoadCostAnswer(body: nil, etag: etag) }
        let unchanged = await repository.refreshIfDue()
        XCTAssertFalse(unchanged)
        XCTAssertEqual(service.requests.dropFirst(2).map(\.etag), ["\"t1\"", "\"o1\""])
        let kept = await ids(self.repository())
        XCTAssertEqual(kept.first, "osm-1797706004")
    }

    func testANewerSeedWinsOverAnOlderCopy() async {
        service.catalogs(RoadCostFixtures.seed("2026-12-10", id: "cached"))
        _ = await repository().refreshIfDue()
        let older = await ids(repository(RoadCostFixtures.seed("2026-12-01")))
        let newer = await ids(repository(RoadCostFixtures.seed("2026-12-20")))
        XCTAssertEqual(older, ["cached"])
        XCTAssertEqual(newer, ["seed"])
    }

    func testABrokenAnswerKeepsTheLastGoodCopy() async {
        service.answer { _, _ in RoadCostAnswer(body: Data(#"{"error":"nope"}"#.utf8), etag: nil) }
        let repository = repository()
        let broken = await repository.refreshIfDue()
        XCTAssertFalse(broken)
        let kept = await ids(repository)
        XCTAssertEqual(kept, ["seed"])
        let sent = service.requests.count
        let waiting = await repository.refreshIfDue()
        XCTAssertFalse(waiting)
        XCTAssertEqual(service.requests.count, sent)
        clock.advance(hours: 1)
        service.catalogs(RoadCostFixtures.tolls)
        let recovered = await repository.refreshIfDue()
        XCTAssertTrue(recovered)
    }

    func testAnEmptyTollListNeverReplacesTheStoredOne() async {
        service.catalogs(RoadCostFixtures.seed("2026-12-10", id: "stored"))
        _ = await repository().refreshIfDue()
        clock.advance(hours: 24)
        let sent = service.requests.count
        service.catalogs(Data(#"{"generated_on":"2026-12-20","tolls":[]}"#.utf8))
        let repository = repository()
        let refreshed = await repository.refreshIfDue()
        XCTAssertFalse(refreshed)
        let held = await ids(repository), stored = await ids(self.repository())
        XCTAssertEqual(held, ["stored"])
        XCTAssertEqual(stored, ["stored"])
        // The operators do not wait for the tolls.
        XCTAssertEqual(service.requests.dropFirst(sent).map(\.path), ["tolls", "operators"])
    }

    func testAnEmptyTollListKeptByAnOlderVersionGivesWayToTheSeed() async throws {
        let empty = Data(#"{"generated_on":"2026-12-20","tolls":[]}"#.utf8)
        try RoadCostStore(directory: directory).save("tolls", body: empty, etag: nil, checkedAt: clock.now)
        let tolls = await ids(repository())
        XCTAssertEqual(tolls, ["seed"])
    }

    func testACorruptedCopyOnDiskFallsBackToTheSeed() async throws {
        service.catalogs(RoadCostFixtures.tolls)
        _ = await repository().refreshIfDue()
        for file in try FileManager.default.contentsOfDirectory(at: directory, includingPropertiesForKeys: nil) {
            try Data("broken".utf8).write(to: file)
        }
        let tolls = await ids(repository())
        XCTAssertEqual(tolls, ["seed"])
    }

    func testATripSendsOnlyTheTwoMunicipalityCodesAndIsKeptForTheDay() async throws {
        service.answer { _, _ in RoadCostAnswer(body: RoadCostFixtures.trip, etag: nil) }
        let first = try await repository().trip(from: "4106902", to: "3550308")
        XCTAssertEqual(first.distanceMeters, 408_000)
        XCTAssertEqual(service.requests.map(\.path), ["trip?from=4106902&to=3550308"])

        service.answer { _, _ in throw RoadCostError.unavailable }
        let sameDay = try await repository().trip(from: "4106902", to: "3550308")
        XCTAssertEqual(sameDay.distanceMeters, 408_000)
        XCTAssertEqual(service.requests.count, 1)
        clock.advance(hours: 48)
        let offline = try await repository().trip(from: "4106902", to: "3550308")
        XCTAssertEqual(offline.distanceMeters, 408_000)
        XCTAssertEqual(service.requests.count, 2)
    }

    func testNoRoadAndNoServiceAreDifferentAnswers() async {
        service.answer { _, _ in throw RoadCostError.noRoute }
        await expect(.noRoute) { _ = try await self.repository().trip(from: "4106902", to: "2605459") }
        service.answer { _, _ in throw RoadCostError.unavailable }
        await expect(.unavailable) { _ = try await self.repository().trip(from: "4106902", to: "2605459") }
        await expect(.unavailable) { _ = try await self.repository().cities() }
        let sent = service.requests.count
        await expect(.unavailable) { _ = try await self.repository().trip(from: "41069", to: "2605459") }
        XCTAssertEqual(service.requests.count, sent)
    }

    private func expect(_ failure: RoadCostError, _ work: () async throws -> Void) async {
        do {
            try await work()
            XCTFail("answered")
        } catch {
            XCTAssertEqual(error as? RoadCostError, failure)
        }
    }

    func testOldTripsArePruned() throws {
        let store = RoadCostStore(directory: directory)
        for number in 0..<(RoadCostStore.maxTrips + 5) {
            try store.save("trip-\(number)", body: Data("{}".utf8), etag: nil, checkedAt: Int64(number))
        }
        let kept = try FileManager.default.contentsOfDirectory(atPath: directory.path)
        XCTAssertEqual(kept.filter { $0.hasSuffix(".json") }.count, RoadCostStore.maxTrips)
        XCTAssertEqual(kept.filter { $0.hasSuffix(".meta") }.count, RoadCostStore.maxTrips)
    }

    // MARK: - Request and answer of the service

    func testARequestIsAnonymousAndFixedToTheOrigin() throws {
        let client = RoadCostHttpClient(environment: .staging)
        let plain = try client.request("tolls", query: [], etag: nil)
        XCTAssertEqual(plain.url?.absoluteString, ApiEnvironment.staging.origin + "/v1/road-costs/tolls")
        XCTAssertEqual(plain.allHTTPHeaderFields, ["Accept": "application/json"])
        let trip = try client.request(
            "trip", query: [URLQueryItem(name: "from", value: "4106902"), URLQueryItem(name: "to", value: "3550308")],
            etag: "\"t1\""
        )
        XCTAssertEqual(trip.url?.query, "from=4106902&to=3550308")
        XCTAssertEqual(trip.value(forHTTPHeaderField: "If-None-Match"), "\"t1\"")
        XCTAssertNil(trip.value(forHTTPHeaderField: "Authorization"))
    }

    func testAnswersAreReadByStatus() throws {
        func answer(_ status: Int, _ body: String = "{}", etag: String? = nil, sent: String? = nil) throws -> RoadCostAnswer {
            try RoadCostHttpClient.answer(status: status, body: Data(body.utf8), etag: etag, sentEtag: sent)
        }
        XCTAssertEqual(try answer(200, etag: "\"a\""), RoadCostAnswer(body: Data("{}".utf8), etag: "\"a\""))
        XCTAssertNil(try answer(200, etag: String(repeating: "a", count: 257)).etag)
        XCTAssertEqual(try answer(304, sent: "\"a\""), RoadCostAnswer(body: nil, etag: "\"a\""))
        XCTAssertThrowsError(try answer(304)) { XCTAssertEqual($0 as? RoadCostError, .unavailable) }
        for code in ["road-costs.no-route", "road-costs.unknown-municipality"] {
            XCTAssertThrowsError(try answer(404, #"{"error":{"code":"\#(code)"}}"#)) {
                XCTAssertEqual($0 as? RoadCostError, .noRoute)
            }
        }
        for status in [302, 404, 503] {
            XCTAssertThrowsError(try answer(status)) { XCTAssertEqual($0 as? RoadCostError, .unavailable) }
        }
    }
}

/// Same cases as Android `RoadCostPreferenceStoreTest`.
final class RoadCostPreferenceStoreTests: XCTestCase {
    private var directory = FileManager.default.temporaryDirectory

    override func setUpWithError() throws {
        directory = FileManager.default.temporaryDirectory.appendingPathComponent("road-prefs-\(UUID().uuidString)")
    }

    override func tearDownWithError() throws { try? FileManager.default.removeItem(at: directory) }

    func testTheVehicleClassIsRememberedAndStartsAsACar() {
        let store = RoadCostPreferenceStore(directory: directory)
        XCTAssertEqual(store.tollVehicleClass, .car)
        store.tollVehicleClass = .commercial6
        XCTAssertEqual(RoadCostPreferenceStore(directory: directory).tollVehicleClass, .commercial6)
    }

    func testTheLastPlanComesBackAsItWasTyped() {
        var plan = TripPlan()
        plan.from = RoadCity(ibge: "4106902", name: "Curitiba", uf: "PR")
        plan.to = RoadCity(ibge: "3550308", name: "São Paulo", uf: "SP")
        plan.roundTrip = true
        plan.vehicleClass = .motorcycle
        plan.energy = .ethanol
        plan.cityConsumption = "8,1"
        plan.highwayConsumption = "10,4"
        plan.cityShare = "20"
        plan.price = "4,199"
        plan.margin = "5"
        plan.tank = "50"
        plan.food = "120,00"
        plan.people = "3"
        let store = RoadCostPreferenceStore(directory: directory)
        XCTAssertNil(store.tripPlan)
        store.tripPlan = plan
        XCTAssertEqual(RoadCostPreferenceStore(directory: directory).tripPlan, plan)
        XCTAssertEqual(store.tollVehicleClass, .car)
        plan.from = nil
        plan.to = nil
        store.tripPlan = plan
        XCTAssertEqual(store.tripPlan, plan)
        XCTAssertNil(store.tripPlan?.from)
    }

    func testUnknownOrBrokenValuesFallBack() throws {
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
        let file = directory.appendingPathComponent("road-cost-preferences-v1.json")
        try Data(#"{"toll_vehicle_class":"SPACESHIP","trip_plan":"broken"}"#.utf8).write(to: file)
        let store = RoadCostPreferenceStore(directory: directory)
        XCTAssertEqual(store.tollVehicleClass, .car)
        XCTAssertNil(store.tripPlan)
        try Data(#"{"trip_plan":{"energy":"STEAM","price":"6,00","people":4}}"#.utf8).write(to: file)
        XCTAssertEqual(store.tripPlan?.energy, .gasoline)
        XCTAssertEqual(store.tripPlan?.price, "6,00")
        XCTAssertEqual(store.tripPlan?.people, "")
        try Data("broken".utf8).write(to: file)
        XCTAssertNil(store.tripPlan)
    }
}
