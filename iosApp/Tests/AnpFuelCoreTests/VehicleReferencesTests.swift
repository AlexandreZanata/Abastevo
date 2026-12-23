import XCTest
@testable import AnpFuelCore

/// Shared read of the B-BR-ROAD-07/10/11 documents, with the cases of Android's `VehicleReferenceHttpClientTest`,
/// `VehicleReferenceJsonTest`, `HomeChargingRuleTest`, `HomeEnergyChoicePreferenceStoreTest` and `MotorOilReportTest`.
final class VehicleReferencesTests: XCTestCase {
    private var folder = FileManager.default.temporaryDirectory

    override func setUpWithError() throws {
        folder = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString, isDirectory: true)
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
    }

    override func tearDown() { try? FileManager.default.removeItem(at: folder) }

    /// Answers in order; without one left the device is offline.
    private final class Server: @unchecked Sendable {
        private let lock = NSLock()
        private var answers: [ReferenceAnswer] = []
        private var seen: [URLRequest] = []
        private var clock = Date(timeIntervalSince1970: 1_000)

        var requests: [URLRequest] { lock.withLock { seen } }
        var now: Date { lock.withLock { clock } }
        func advance(_ seconds: TimeInterval) { lock.withLock { clock += seconds } }
        func enqueue(_ status: Int, _ body: String = "", etag: String? = nil) {
            lock.withLock { answers.append(ReferenceAnswer(status: status, etag: etag, body: Data(body.utf8))) }
        }
        func answer(_ request: URLRequest) throws -> ReferenceAnswer {
            try lock.withLock {
                seen.append(request)
                if answers.isEmpty { throw HttpClientError.unavailable }
                return answers.removeFirst()
            }
        }
    }

    private var cache: URL { folder.appendingPathComponent("road-costs/doc.cache") }

    private func body(_ edition: String) -> String { "{\"edition\":\"\(edition)\"}" }

    private func client(_ server: Server, bundled: String? = nil) -> VehicleReferenceClient<String> {
        VehicleReferenceClient(
            url: URL(string: "https://example.test/v1/road-costs/vehicles"), file: cache, budget: 200,
            parse: { data in
                guard let fields = try JSONSerialization.jsonObject(with: data) as? [String: Any],
                      let edition = fields["edition"] as? String else { throw HttpClientError.invalidJson }
                return edition
            },
            bundled: { bundled.map { Data($0.utf8) } }, edition: { $0 }, now: { server.now },
            fetch: { request, _ in try server.answer(request) }
        )
    }

    func testAnAnonymousReadIsKeptAndOnlyAskedAgainAfterAnHourByItsETag() async {
        let server = Server()
        server.enqueue(200, body("2026"), etag: "\"v1\"")
        server.enqueue(304)
        server.enqueue(200, body("2027"), etag: "\"v2\"")
        let empty = await client(server).local()
        XCTAssertNil(empty)
        let first = await client(server).refresh()
        XCTAssertEqual(first?.value, "2026")
        XCTAssertEqual(server.requests[0].url?.path, "/v1/road-costs/vehicles")
        XCTAssertNil(server.requests[0].value(forHTTPHeaderField: "Authorization"))
        XCTAssertNil(server.requests[0].value(forHTTPHeaderField: "If-None-Match"))

        server.advance(3_599)
        let reopened = client(server)
        let kept = await reopened.local()
        let early = await reopened.refresh()
        XCTAssertEqual(kept?.value, "2026")
        XCTAssertNil(early)
        XCTAssertEqual(server.requests.count, 1)

        server.advance(1)
        let confirmed = await reopened.refresh()
        XCTAssertEqual(confirmed?.checkedAt, server.now)
        XCTAssertEqual(server.requests[1].value(forHTTPHeaderField: "If-None-Match"), "\"v1\"")
        // The confirmation itself is stored.
        let stored = await client(server).local()
        XCTAssertEqual(stored?.checkedAt, server.now)

        server.advance(3_600)
        let newer = await client(server).refresh()
        let last = await client(server).local()
        XCTAssertEqual(newer?.value, "2027")
        XCTAssertEqual(last?.value, "2027")
    }

    func testErrorsOversizedAndUnreadableAnswersKeepTheCopyAlreadyHere() async {
        let server = Server()
        server.enqueue(200, body("2026"))
        _ = await client(server).refresh()
        server.advance(3_600)
        server.enqueue(503)
        server.enqueue(302)
        server.enqueue(200, body(String(repeating: "2", count: 300)))
        server.enqueue(200, "not json")
        server.enqueue(200, "{\"other\":1}")
        for _ in 0..<6 {
            let answer = await client(server).refresh()
            XCTAssertNil(answer)
        }
        let kept = await client(server).local()
        XCTAssertEqual(kept, DatedReference(value: "2026", checkedAt: Date(timeIntervalSince1970: 1_000)))
    }

    func testOfflineOrWithABrokenFileTheShippedCopyAnswersWithoutADate() async throws {
        let server = Server()
        let offline = client(server, bundled: body("2026"))
        let shipped = await offline.local()
        let refreshed = await offline.refresh()
        XCTAssertEqual(shipped, DatedReference(value: "2026", checkedAt: nil))
        XCTAssertNil(refreshed)
        try FileManager.default.createDirectory(at: cache.deletingLastPathComponent(), withIntermediateDirectories: true)
        for broken in ["not a cache", "1\n\nnot json", ""] {
            try Data(broken.utf8).write(to: cache)
            let answer = await client(server, bundled: body("2026")).local()
            XCTAssertEqual(answer?.value, "2026")
        }
    }

    func testAnAppUpdateWithANewerEditionWinsOverAnOlderDownload() async {
        let server = Server()
        server.enqueue(200, body("2026"), etag: "\"v1\"")
        _ = await client(server).refresh()
        let updated = await client(server, bundled: body("2027")).local()
        let older = await client(server, bundled: body("2025")).local()
        XCTAssertEqual(updated?.value, "2027")
        XCTAssertEqual(older?.value, "2026")
        server.enqueue(200, body("2027"))
        let fresh = await client(server, bundled: body("2027")).refresh()
        XCTAssertEqual(fresh?.value, "2027")
        // The etag belongs to the older download, not to the shipped copy.
        XCTAssertNil(server.requests[1].value(forHTTPHeaderField: "If-None-Match"))
    }

    // MARK: - Documents

    private func vehicle(_ id: String, _ extra: String) -> String {
        "{\"id\":\"\(id)\",\"category\":\"Compacto\",\"brand\":\"HYUNDAI\",\"model\":\"HB20\",\"version\":\"Sense\","
            + "\"engine\":\"1.0-12V\",\"transmission\":\"M-5\",\(extra)}"
    }

    private func vehicles(_ rows: [String]) throws -> FuelEconomyCatalog {
        try VehicleReferenceJson.vehicles(Data((
            "{\"format\":\"abastevo.fuel-economy-v1\",\"edition\":\"2026\",\"source_url\":\"https://www.gov.br/inmetro\",\"vehicles\":["
                + rows.joined(separator: ",") + "]}"
        ).utf8))
    }

    func testVehiclesKeepNullAsNotPublished() throws {
        let row = vehicle("a", "\"propulsion\":\"COMBUSTION\",\"fuel\":\"FLEX\",\"ethanol_city\":99,\"ethanol_highway\":107,"
            + "\"gasoline_city\":133,\"gasoline_highway\":null,\"mj_km\":148,\"range_km\":null")
        let model = try XCTUnwrap(vehicles([row]).vehicles.first)
        XCTAssertEqual(model.propulsion, .combustion)
        XCTAssertEqual(model.fuel, .flex)
        XCTAssertEqual(model.ethanolCity, 99)
        XCTAssertNil(model.gasolineHighway)
        XCTAssertNil(model.rangeKm)
        XCTAssertEqual(model.name, "HYUNDAI HB20 Sense")
        let unnamed = try XCTUnwrap(vehicles([row.replacingOccurrences(of: "\"Sense\"", with: "\"\"")]).vehicles.first)
        XCTAssertEqual(unnamed.version, "")
        XCTAssertEqual(unnamed.name, "HYUNDAI HB20 1.0-12V")
    }

    func testAnUnreadableVersionIsLeftOutAndAForeignDocumentRefused() throws {
        let kind = "\"propulsion\":\"COMBUSTION\",\"fuel\":\"FLEX\","
        let good = vehicle("good", kind + "\"gasoline_city\":133")
        let catalog = try vehicles([
            good, vehicle("unknown", "\"propulsion\":\"STEAM\",\"fuel\":\"FLEX\",\"gasoline_city\":133"),
            vehicle("zero", kind + "\"gasoline_city\":0"), vehicle("text", kind + "\"gasoline_city\":\"13,3\""),
            vehicle("decimal", kind + "\"gasoline_city\":13.3"), vehicle("flag", kind + "\"gasoline_city\":true"), "7", good,
        ])
        XCTAssertEqual(catalog.vehicles.map(\.id), ["good"])
        XCTAssertThrowsError(try vehicles([]))
        XCTAssertThrowsError(try VehicleReferenceJson.vehicles(Data("{\"format\":\"other\",\"edition\":\"2026\",\"vehicles\":[\(good)]}".utf8)))
    }

    private func shippedFile() -> URL {
        URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().appendingPathComponent("data/src/main/assets/road-costs/vehicles.seed")
    }

    func testTheCopyShippedWithTheAppFollowsTheContract() async throws {
        let data = try Data(contentsOf: shippedFile())
        let rows = try XCTUnwrap((JSONSerialization.jsonObject(with: data) as? [String: Any])?["vehicles"] as? [Any])
        let references = VehicleReferences(environment: .preview, directory: folder, shippedFuelEconomy: { data })
        let local = await references.fuelEconomy.local()
        let catalog = try XCTUnwrap(local?.value)
        XCTAssertEqual(catalog.vehicles.count, rows.count)
        XCTAssertEqual(catalog.sourceUrl?.host, "www.gov.br")
        let found = FuelEconomySearch(catalog).find("hyundai hb20", propulsion: .flex, fuel: .gasolineRegular)
        XCTAssertFalse(found.isEmpty)
        let energy = await references.homeEnergy.local()
        XCTAssertNil(energy)
    }

    func testEnergyNeedsItsFlagAndLeavesOutADistributorWithoutATariff() throws {
        let energy = try VehicleReferenceJson.energy(Data("""
        {"format":"abastevo.home-energy-v1","flag":{"name":"Amarela","month":"2026-12","surcharge_e4":189},"distributors":[
        {"id":"copel","name":"Copel-DIS","cnpj":"04368898000106","kwh_e4":6750,"valid_from":"2026-06-24","valid_to":"2027-06-23","act":"REH 1"},
        {"id":"none","name":"Nenhuma","kwh_e4":0},{"id":"day","name":"Dia","kwh_e4":10,"valid_to":"2026-02-30"},
        {"id":"ambar","name":"Âmbar Amazonas","cnpj":null,"kwh_e4":8000,"valid_from":null,"valid_to":null,"act":null}]}
        """.utf8))
        XCTAssertEqual(energy.flag, EnergyFlag(name: "Amarela", month: "2026-12", surchargeE4: 189))
        // Accents do not push a name to the end of the list.
        XCTAssertEqual(energy.distributors.map(\.id), ["ambar", "copel"])
        XCTAssertEqual(energy.distributors[1].validTo, "2027-06-23")
        XCTAssertEqual(energy.distributors[1].act, "REH 1")
        XCTAssertNil(energy.distributors[0].act)
        let withoutFlag = "{\"format\":\"abastevo.home-energy-v1\",\"distributors\":[{\"id\":\"a\",\"name\":\"A\",\"kwh_e4\":1}]}"
        XCTAssertThrowsError(try VehicleReferenceJson.energy(Data(withoutFlag.utf8)))
    }

    func testMotorOilCountsMustAddUp() throws {
        let report = try VehicleReferenceJson.motorOils(Data("""
        {"format":"abastevo.motor-oils-v1","years":[{"year":2024,"samples":10,"nonconforming":1},{"year":2025,"samples":20,"nonconforming":2}],
        "brands":[{"brand":"Alfa","holder":"Alfa SA","samples":6,"nonconforming":1,"last_year":2025},{"brand":"Beta","samples":2,"nonconforming":3}],
        "recent_nonconforming":[{"brand":"Alfa","holder":"Alfa SA","grade":"15W40","level":"SL","batch":"L1","bulletin":"3","year":2025,"summary":null}]}
        """.utf8))
        XCTAssertEqual(report.years.map(\.year), [2025, 2024])
        XCTAssertEqual(report.brands.map(\.brand), ["Alfa"])
        XCTAssertEqual(report.recentNonconforming.count, 1)
        XCTAssertNil(report.recentNonconforming[0].summary)
    }

    // MARK: - Home charging

    private let eac = EnergyDistributor(
        id: "eac", name: "EAC", cnpj: "04065033000170", kwhE4: 8_906, validFrom: "2026-12-12", validTo: "2027-12-11", act: "REH 3.622/2026"
    )
    private var reference: HomeEnergyReference {
        HomeEnergyReference(flag: EnergyFlag(name: "Amarela", month: "2026-12", surchargeE4: 189), distributors: [eac])
    }

    func testTheBillWinsAndTheReferenceAddsTheFlag() {
        XCTAssertEqual(
            HomeChargingRule.price(HomeEnergyChoice(distributorId: "eac"), reference: reference),
            .reference(e4: 9_095, distributor: eac, flag: reference.flag)
        )
        XCTAssertEqual(HomeChargingRule.price(HomeEnergyChoice(distributorId: "eac", billE4: 10_250), reference: reference), .bill(e4: 10_250))
        XCTAssertEqual(HomeChargingRule.price(HomeEnergyChoice(billE4: 10_250), reference: nil), .bill(e4: 10_250))
        // Nothing is assumed without a choice or for a distributor that left the table.
        XCTAssertNil(HomeChargingRule.price(HomeEnergyChoice(), reference: reference))
        XCTAssertNil(HomeChargingRule.price(HomeEnergyChoice(distributorId: "other"), reference: reference))
        XCTAssertNil(HomeChargingRule.price(HomeEnergyChoice(distributorId: "eac"), reference: nil))
    }

    func testCostIsRoundedToTheCentavoOnce() {
        // 38 kWh x R$ 0.9095 = R$ 34.561.
        XCTAssertEqual(HomeChargingRule.costCentavos(energyWh: 38_000, priceE4: 9_095), 3_456)
        // 11.4 kWh x R$ 0.9095 = R$ 10.3683.
        XCTAssertEqual(HomeChargingRule.costPer100KmCentavos(kwhPer100KmTenths: 114, priceE4: 9_095), 1_037)
        // Half a centavo rounds up.
        XCTAssertEqual(HomeChargingRule.costCentavos(energyWh: 5, priceE4: 10_000), 1)
        XCTAssertEqual(HomeChargingRule.costCentavos(energyWh: 4, priceE4: 10_000), 0)
        XCTAssertNil(HomeChargingRule.costCentavos(energyWh: -1, priceE4: 9_095))
        XCTAssertNil(HomeChargingRule.costCentavos(energyWh: 1, priceE4: 0))
        XCTAssertNil(HomeChargingRule.costCentavos(energyWh: .max, priceE4: 9_095))
    }

    func testReadsTheBillValueAsTypedUpToFourDecimals() {
        XCTAssertEqual(HomeChargingRule.parseBill("0,95"), 9_500)
        XCTAssertEqual(HomeChargingRule.parseBill(" 1.025 "), 10_250)
        XCTAssertEqual(HomeChargingRule.parseBill("0,8906"), 8_906)
        XCTAssertEqual(HomeChargingRule.parseBill("10"), 100_000)
        for text in ["", "0", "abc", "-1", "0,95001", "10,01", "95", "1,0.2"] { XCTAssertNil(HomeChargingRule.parseBill(text), text) }
    }

    func testKeepsTheDistributorAndTheBillAndDropsACorruptOne() throws {
        let store = HomeEnergyChoiceStore(directory: folder)
        XCTAssertEqual(store.load(), HomeEnergyChoice())
        store.save(HomeEnergyChoice(distributorId: "copel", billE4: 9_500))
        XCTAssertEqual(HomeEnergyChoiceStore(directory: folder).load(), HomeEnergyChoice(distributorId: "copel", billE4: 9_500))
        store.save(HomeEnergyChoice(distributorId: "copel"))
        XCTAssertEqual(store.load(), HomeEnergyChoice(distributorId: "copel"))
        try Data("{\"distributorId\":\"copel\",\"billE4\":-4}".utf8).write(to: folder.appendingPathComponent("home-energy-v1.json"))
        XCTAssertEqual(store.load(), HomeEnergyChoice(distributorId: "copel"))
    }

    // MARK: - Motor oil

    private func brand(_ name: String, _ samples: Int, _ bad: Int) -> MotorOilBrand {
        MotorOilBrand(brand: name, holder: "Detentor \(name)", samples: samples, nonconforming: bad, lastYear: 2025)
    }

    private func failure(_ brand: String, _ batch: String) -> NonconformingOil {
        NonconformingOil(
            brand: brand, holder: "Detentor \(brand)", grade: "15W40", level: "SL", batch: batch, bulletin: "3", year: 2025, summary: nil
        )
    }

    func testMotorOilShowsCountsWithoutARankingAndNoRateBelowFiveSamples() {
        let report = MotorOilReport(
            years: [MotorOilYear(year: 2025, samples: 400, nonconforming: 20), MotorOilYear(year: 2024, samples: 380, nonconforming: 42)],
            brands: [brand("Zeta", 40, 0), brand("Óleo Alfa", 9, 9), brand("alfa sul", 4, 4)],
            recentNonconforming: [failure("Óleo Alfa", "L1"), failure("Zeta", "L2")]
        )
        XCTAssertNil(MotorOilRule.nonconformingTenths(samples: 4, nonconforming: 4))
        XCTAssertNil(MotorOilRule.nonconformingTenths(samples: 0, nonconforming: 0))
        XCTAssertEqual(MotorOilRule.nonconformingTenths(samples: 5, nonconforming: 0), 0)
        XCTAssertEqual(MotorOilRule.nonconformingTenths(samples: 9, nonconforming: 9), 1_000)
        XCTAssertEqual(MotorOilRule.nonconformingTenths(samples: 380, nonconforming: 42), 111)
        XCTAssertEqual(MotorOilRule.find(report, query: "").map(\.brand), ["alfa sul", "Óleo Alfa", "Zeta"])
        XCTAssertEqual(MotorOilRule.find(report, query: "ALFA").map(\.brand), ["alfa sul", "Óleo Alfa"])
        XCTAssertEqual(MotorOilRule.find(report, query: "beta"), [])
        XCTAssertEqual(report.period, 2024...2025)
        XCTAssertNil(MotorOilReport(years: [], brands: [], recentNonconforming: []).period)
        XCTAssertEqual(MotorOilRule.failures(of: report.brands[1], in: report).map(\.batch), ["L1"])
    }
}
