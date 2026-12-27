import XCTest
@testable import AnpFuelCore

/// B-BR-APP-SURVEY-07, with the cases of Android's `RankingCityAveragesTest`.
final class PublishedCityAveragesTests: XCTestCase {
    private let week = AnpSurveyWeekRef(startIso: "2026-06-14", endIso: "2026-06-20")!
    private let city = Municipality(ibgeCode: "3550308", name: "São Paulo", state: .SP)

    func testTheAveragesOfTheCityComeWithItsWeekAndFuel() async throws {
        let server = Server { $0.fuel == .cng ? Self.answer($0, areas: "") : Self.answer($0) }
        let prices = await read(server)
        XCTAssertEqual(prices.map(\.product), AnpOfficialRules.productDisplayOrder.filter { $0 != .cng })
        XCTAssertTrue(prices.allSatisfy { $0.matches(city) })
        let first = try XCTUnwrap(prices.first)
        // 18,695 / 3 = 6,231.67 thousandths, shown with two decimals as every ANP price.
        XCTAssertEqual([first.averageMilli, first.minimumMilli, first.maximumMilli], [6_230, 5_990, 6_490])
        XCTAssertEqual(first.stationCount, 3)

        let asked = await server.asked
        XCTAssertEqual(Set(asked.map(\.fuel)), Set(FuelProduct.allCases))
        XCTAssertEqual(asked.count, FuelProduct.allCases.count)
        let query = try Dictionary(uniqueKeysWithValues: XCTUnwrap(asked.first).items(cursor: nil).map { ($0.name, $0.value ?? "") })
        XCTAssertEqual(query["survey_week_start"], "2026-06-14")
        XCTAssertEqual(
            ["geography", "uf", "ibge_code", "metric", "group_by"].map { query[$0] },
            ["MUNICIPALITY", "SP", "3550308", "AREA_MEAN", "MUNICIPALITY"]
        )
    }

    func testAnAverageIsRoundedHalfUpToTheCent() async {
        for (numerator, denominator, milli) in [("18735", "3", 6_250), ("6245", "1", 6_250), ("18732", "3", 6_240)] {
            let server = Server { Self.answer($0, areas: Self.area(numerator: numerator, denominator: denominator)) }
            let prices = await read(server)
            XCTAssertEqual(prices.first?.averageMilli, Int64(milli), "\(numerator)/\(denominator)")
        }
    }

    func testAServerWithoutTheWeekIsAskedOnce() async {
        let answers: [@Sendable (ExploreRankQuery) throws -> Data] = [
            { _ in throw HttpClientError.httpStatus(404, "SURVEY_NOT_FOUND") },
            { Self.answer($0, start: "2026-06-07", end: "2026-06-13") },
        ]
        for answer in answers {
            let server = Server(answer: answer)
            let prices = await read(server)
            XCTAssertTrue(prices.isEmpty)
            let asked = await server.asked
            XCTAssertEqual(asked.count, 1)
        }
    }

    func testARowOfAnotherCityOrWeekIsNotShown() async {
        let server = Server { query in
            switch query.fuel {
            case .gasolinePremium: return Self.answer(query, areas: Self.area(city: "3509502"))
            case .dieselS10: return Self.answer(query, start: "2026-06-21", end: "2026-06-27")
            default: return Self.answer(query)
            }
        }
        let prices = await read(server)
        XCTAssertEqual(Set(prices.map(\.product)), Set(FuelProduct.allCases).subtracting([.gasolinePremium, .dieselS10]))
    }

    func testAFailureLeavesThePageAsItIs() async {
        let offline = Server { _ in throw HttpClientError.unavailable }
        let nothing = await read(offline)
        XCTAssertTrue(nothing.isEmpty)
        let interrupted = Server { query in
            guard query.fuel != .cng else { throw HttpClientError.unavailable }
            return Self.answer(query)
        }
        let partial = await read(interrupted)
        XCTAssertTrue(partial.isEmpty, "a part of the fuels would look like the whole survey")
    }

    // MARK: Helpers

    private actor Server {
        private(set) var asked: [ExploreRankQuery] = []
        private let answer: @Sendable (ExploreRankQuery) throws -> Data

        init(answer: @escaping @Sendable (ExploreRankQuery) throws -> Data) { self.answer = answer }

        func rank(_ query: ExploreRankQuery) throws -> ExploreRanking {
            asked.append(query)
            return try ExploreRanking(data: answer(query), query: query, previous: nil)
        }
    }

    private func read(_ server: Server) async -> [AnpMunicipalityAverage] {
        await PublishedCityAverages.read(week: week, city: city) { try await server.rank($0) }
    }

    private static func area(city: String = "3550308", numerator: String = "18695", denominator: String = "3") -> String {
        """
        {"level":"MUNICIPALITY","state":"SP","ibge_code":"\(city)","currency":"BRL","mean":{"numerator":"\(numerator)","denominator":"\(denominator)"},
         "min_milli_brl":5990,"max_milli_brl":6490,"variation_milli_brl":500,"observations":3}
        """
    }

    private static func answer(
        _ query: ExploreRankQuery, areas: String = area(), start: String = "2026-06-14", end: String = "2026-06-20"
    ) -> Data {
        Data("""
        {"interpretation":{"source":{"kind":"ANP_WEEKLY","survey_week_start":"\(start)"},
          "product":{"fuel":"\(query.fuel.wireCode)","unit":"\(query.fuel.unitWire)"},"condition":{"kind":"STANDARD"},
          "geography":{"level":"MUNICIPALITY","country":"BR","uf":"SP","ibge_code":"3550308"},
          "metric":{"kind":"AREA_MEAN","group_by":"MUNICIPALITY","sort":"ASC","weighting":"ELIGIBLE_SOURCE_OBSERVATIONS"},
          "policy_version":"mex-exploration-v1"},
         "source":{"kind":"ANP_WEEKLY","survey_week_start":"\(start)","survey_week_end":"\(end)",
          "revision_id":"10000000-0000-4000-8000-000000000001","published_at":"2026-06-23T00:00:00Z",
          "source_url":"https://www.gov.br/anp/","source_checksum":"sample"},
         "coverage":{"source_observations":3,"stations_with_price":3,"source_stations":3,"municipalities":1,"states":1,
          "unlocated_observations":0,"sampled":true,"national_completeness_claimed":false},
         "stations":[],"areas":[\(areas)],"next_cursor":null,"generated_at":"2026-06-24T00:00:00Z"}
        """.utf8)
    }
}
