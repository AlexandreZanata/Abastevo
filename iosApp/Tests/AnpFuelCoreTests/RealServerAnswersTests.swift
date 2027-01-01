import XCTest
@testable import AnpFuelCore

/// The clients of this app read the answers that the real API process gave. The backend checks the same file against
/// the running process, so a renamed or retyped field fails here before it reaches an installed app.
final class RealServerAnswersTests: XCTestCase {
    private let alfa = "a0000000-0000-4000-8000-000000000001"
    private let beta = "a0000000-0000-4000-8000-000000000002"
    private let generatedAt = "2026-01-20T12:00:00Z"
    private let cursor = "c3ludGhldGlj"
    private let city = Municipality(ibgeCode: "5107925", name: "Cidade Modelo", state: .MT)

    private struct Missing: Error { let request: String }

    /// The recorded body. The recording replaces what changes on every run; the clients need real values there.
    private func answer(_ request: String) throws -> Data {
        #if SWIFT_PACKAGE
        var root = URL(fileURLWithPath: #filePath)
        for _ in 0..<4 { root.deleteLastPathComponent() }
        let url = root.appendingPathComponent("backend/cmd/api/testdata/expected_public_reads.json")
        #else
        let url = try XCTUnwrap(Bundle(for: Self.self).url(forResource: "expected_public_reads", withExtension: "json"))
        #endif
        var text = try String(contentsOf: url, encoding: .utf8)
        for (placeholder, value) in [
            "<generated_at>": generatedAt, "<fetched_at>": generatedAt, "<policy_version>": "mex-exploration-v1",
            "<next_cursor>": cursor, "<trace_id>": String(repeating: "0", count: 32),
            "<citation>": "Abastevo, com dados da ANP.",
            "<month>": "2026-01", "<week_starts_at>": "2026-01-19T03:00:00Z", "<week_ends_at>": "2026-01-26T03:00:00Z",
        ] {
            text = text.replacingOccurrences(of: placeholder, with: value)
        }
        XCTAssertNil(text.range(of: "\"<[a-z_]+>\"", options: .regularExpression), "a new placeholder needs a value here")
        let rows = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(text.utf8)) as? [[String: Any]])
        guard let row = rows.first(where: { $0["request"] as? String == request }), let body = row["body"] else {
            throw Missing(request: request)
        }
        return try JSONSerialization.data(withJSONObject: body)
    }

    func testStationsOfACityAndNearby() throws {
        let page = try AbastevoHttpClient.decodeStations(answer("/v1/stations?state=MT&municipality_code=5107925"), in: city)
        XCTAssertEqual(page.stations.map(\.id), [alfa, beta])
        XCTAssertEqual(page.stations.first?.name, "Posto Alfa")
        XCTAssertEqual(page.stations.first?.cnpj, "11222333000181")
        XCTAssertEqual(page.stations.first?.latitude, -12.54)
        XCTAssertNil(page.nextCursor)

        let first = try AbastevoHttpClient.decodeStations(
            answer("/v1/stations?state=MT&municipality_code=5107925&limit=1"), in: city
        )
        XCTAssertEqual(first.nextCursor, cursor)

        let near = try AbastevoHttpClient.decodeNearby(answer("/v1/stations/nearby?lat=-12.54&lon=-55.71&radius_m=2000"))
        XCTAssertEqual(near.map(\.stationId), [alfa, beta])
        XCTAssertEqual(try XCTUnwrap(near.last).distanceMeters, 1086.81, accuracy: 0.01)
    }

    func testTheStationPageByIdAndByCompanyNumber() throws {
        let byId = try StationDossierCodec.identity(answer("/v1/stations/\(alfa)"), expected: .canonical(alfa))
        XCTAssertEqual(byId.station.name, "Posto Alfa")
        XCTAssertEqual(byId.station.municipalityCode, "5107925")
        XCTAssertEqual(byId.state, .MT)
        let byNumber = try StationDossierCodec.identity(
            answer("/v1/stations/by-cnpj/11222333000181"), expected: .legacyCNPJ("11222333000181")
        )
        XCTAssertEqual(byNumber.station.id, alfa)
    }

    func testPricesOfAStationAndTheirHistory() throws {
        let prices = try AbastevoHttpClient.decodeOfficialPrices(answer("/v1/stations/\(alfa)/prices"), stationId: alfa)
        XCTAssertEqual(prices.map(\.product), [.ethanol, .gasolineRegular])
        XCTAssertEqual(prices.map(\.amountMilli), [4190, 6290])
        XCTAssertEqual(prices.first?.collectedOn, "2026-01-13")
        XCTAssertEqual(prices.first?.surveyStart, "2026-01-11")

        let history = try AbastevoHttpClient.decodeOfficialHistory(
            answer("/v1/stations/\(alfa)/official-prices?fuel_product=GASOLINE_REGULAR"), fuel: .gasolineRegular
        )
        XCTAssertEqual(history.map(\.amountMilli), [6290, 6190])
        XCTAssertEqual(history.first?.sourceUrl, "https://source.test.invalid/week-2.xlsx")
    }

    func testPriceRankingOfStationsAndOfStates() throws {
        let ranking = "/v1/prices/ranking?source=ANP_WEEKLY&survey_week_start=2026-01-11&fuel=GASOLINE_REGULAR&unit=L&geography=COUNTRY"
        let week = AnpSurveyWeekRef(startIso: "2026-01-11", endIso: "2026-01-17")
        let cheapest = try XCTUnwrap(ExploreRankQuery(
            ExploreRankDraft(fuel: .gasolineRegular, metric: .station, ascending: true), week: week, catalog: .empty
        ))
        let stations = try ExploreRanking(
            data: answer("\(ranking)&metric=OBSERVATION_PRICE&group_by=STATION&sort=ASC"), query: cheapest, previous: nil
        )
        XCTAssertEqual(stations.stations.map(\.amountMilliBrl), [5890, 6090, 6290])

        let states = try XCTUnwrap(ExploreRankQuery(
            ExploreRankDraft(fuel: .gasolineRegular, metric: .state, ascending: false), week: week, catalog: .empty
        ))
        let areas = try ExploreRanking(
            data: answer("\(ranking)&metric=AREA_MEAN&group_by=STATE&sort=DESC"), query: states, previous: nil
        )
        XCTAssertEqual(areas.areas.first?.state, .MT)
        XCTAssertEqual(areas.areas.first?.meanMilliBrl, 6190)
    }

    func testTheLatestSurveyOfACityForThePriceRadar() throws {
        var question = URLComponents()
        question.path = ExploreRanking.path
        question.queryItems = RadarSurvey.query(city: city, fuel: .gasolineRegular)
        let survey = try RadarSurvey(data: answer(XCTUnwrap(question.string)), city: city, fuel: .gasolineRegular)
        XCTAssertEqual(survey.week, AnpSurveyWeekRef(startIso: "2026-01-11", endIso: "2026-01-17"))
        XCTAssertEqual(survey.stationsWithPrice, 2)
        XCTAssertEqual(survey.stations.map(\.name), ["Posto Beta", "Posto Alfa"])
        XCTAssertEqual(survey.stations.map(\.amountMilli), [6090, 6290])
    }

    func testCommunitySummaryAndFeedOfACityWithoutPrices() throws {
        let summary = try AbastevoHttpClient.decodeCommunitySummary(
            answer("/v1/community/summary?state=MT&municipality_code=5107925"), state: .MT, code: "5107925"
        )
        XCTAssertTrue(summary.items.isEmpty)
        XCTAssertEqual(summary.generatedAt, AbastevoHttpClient.readIsoDate(generatedAt))

        let feed = try AbastevoHttpClient.decodeCommunityFeedPage(
            answer("/v1/community/feed?state=MT&municipality_code=5107925&fuel_product=GASOLINE_REGULAR"),
            state: .MT, municipalityCode: "5107925", fuel: .gasolineRegular, sort: "recent"
        )
        XCTAssertTrue(feed.items.isEmpty)
    }

    func testForumDriversAndContributors() throws {
        let categories = try AbastevoHttpClient.decodePublicPage(answer("/v1/forum/categories"), as: ForumPublicCategory.self)
        XCTAssertEqual(categories.map(\.code), [
            "FUELS", "ELECTRIC", "TRAFFIC_RULES", "VEHICLES_TECH", "ROADS_MOBILITY", "DRIVER_ECONOMY", "ABASTEVO_DATA",
        ])
        let feed = try ForumReadWire.feed(answer("/v1/forum/posts"), limit: 20)
        XCTAssertTrue(feed.items.isEmpty)
        XCTAssertEqual(feed.snapshot, "rev-0")
        XCTAssertTrue(try CommunityDriverDirectory.decodeRanking(answer("/v1/community/drivers/ranking")).isEmpty)
        XCTAssertTrue(try ProjectContributorWire.publicPage(answer("/v1/contributors")).items.isEmpty)
    }
}
