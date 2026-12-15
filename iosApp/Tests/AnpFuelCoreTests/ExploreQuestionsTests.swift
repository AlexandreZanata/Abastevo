import XCTest
@testable import AnpFuelCore

final class ExploreQuestionsTests: XCTestCase {
    private let week = AnpSurveyWeekRef(startIso: "2026-09-06", endIso: "2026-09-12")!
    private let survey = ExploreRankDraft(fuel: .gasolinePremium, metric: .station, ascending: false)

    func testClarificationKeepsChosenDirectionAndProduct() {
        guard case .prices(let draft) = ExploreIntent.parse("Qual a gasolina mais cara do Brasil?", catalog: .empty) else {
            return XCTFail("Expected a choice")
        }
        XCTAssertNil(draft.metric)
        XCTAssertEqual(draft.ascending, false)
        XCTAssertNil(draft.fuel)
        XCTAssertEqual(draft.fuelChoices, [.gasolineRegular, .gasolinePremium, .gasolinePremiumGrade])
        guard case .prices(let diesel) = ExploreIntent.parse("Menor preço observado do diesel em MT", catalog: .empty) else {
            return XCTFail("Expected a diesel choice")
        }
        XCTAssertEqual(diesel.fuelChoices, [.dieselS10, .dieselS500])
        XCTAssertEqual(diesel.state, .MT)
        XCTAssertEqual(diesel.metric, .station)
        XCTAssertEqual(diesel.ascending, true)
    }

    func testUnsupportedPhrasesCannotInitiateBroadQueries() {
        for input in ["gasolina comum no pix", "ranking de querosene", "menor preço do etanol hoje",
                      "gasolina comum da comunidade", "menor preço em cidade inexistente", "https://invalid/",
                      String(repeating: "a", count: 501)] {
            XCTAssertEqual(ExploreIntent.parse(input, catalog: .empty), .unsupported)
        }
        XCTAssertEqual(ExploreIntent.parse("Ações de fiscalização no Distrito Federal", catalog: .empty), .official(.actions, .DF))
        XCTAssertEqual(ExploreIntent.parse("Infrações informadas no Rio de Janeiro", catalog: .empty), .official(.infractions, .RJ))
        XCTAssertEqual(ExploreIntent.parse("Análises de qualidade em São Paulo", catalog: .empty), .official(.assays, .SP))
        XCTAssertEqual(ExploreIntent.parse("recarga CCS2", catalog: .empty), .charging(.ccs2, nil, false))
        XCTAssertEqual(ExploreIntent.parse("recarga mais barata", catalog: .empty), .costChoice)
        XCTAssertEqual(ExploreIntent.parse("valor do kWh", catalog: .empty), .energy)
    }

    func testWireFilterSetAndCatalogGuard() throws {
        let query = try XCTUnwrap(ExploreRankQuery(survey, week: week, catalog: .empty))
        let items = Dictionary(uniqueKeysWithValues: query.items(cursor: nil).map { ($0.name, $0.value ?? "") })
        XCTAssertEqual(items, [
            "source": "ANP_WEEKLY", "survey_week_start": week.startIso, "fuel": "GASOLINE_ADDITIVED",
            "unit": "L", "condition": "STANDARD", "geography": "COUNTRY", "metric": "OBSERVATION_PRICE",
            "group_by": "STATION", "sort": "DESC", "limit": "20"
        ])
        var city = survey
        city.state = .MT
        city.city = Municipality(ibgeCode: "3550308", name: "São Paulo", state: .SP)
        XCTAssertNil(ExploreRankQuery(city, week: week, catalog: .empty))
        city.state = .SP
        XCTAssertNil(ExploreRankQuery(city, week: week, catalog: .empty))
    }

    private let payload = """
    {
      "interpretation":{
        "source":{"kind":"ANP_WEEKLY","survey_week_start":"2026-09-06"},
        "product":{"fuel":"GASOLINE_ADDITIVED","unit":"L"},"condition":{"kind":"STANDARD"},
        "geography":{"level":"COUNTRY","country":"BR"},
        "metric":{"kind":"OBSERVATION_PRICE","group_by":"STATION","sort":"DESC"},
        "policy_version":"mex-exploration-v1"
      },
      "source":{"kind":"ANP_WEEKLY","survey_week_start":"2026-09-06","survey_week_end":"2026-09-12",
        "revision_id":"10000000-0000-4000-8000-000000000001","published_at":"2026-09-13T12:00:00Z",
        "source_url":"https://www.gov.br/anp/","source_checksum":"sample"},
      "coverage":{"source_observations":2,"stations_with_price":2,"source_stations":3,
        "municipalities":1,"states":1,"unlocated_observations":0,"sampled":true,"national_completeness_claimed":false},
      "stations":[{"station_id":"20000000-0000-4000-8000-000000000001","amount_milli_brl":5800,
         "currency":"BRL","collected_on":"2026-09-07","state":"MT","ibge_code":"5107925"}],
      "areas":[],"next_cursor":"opaque","generated_at":"2026-09-14T12:00:00Z"
    }
    """

    func testPageStabilityAndRejectedContinuationKeepsPrevious() throws {
        let query = try XCTUnwrap(ExploreRankQuery(survey, week: week, catalog: .empty))
        let page = try ExploreRanking(data: Data(payload.utf8), query: query, previous: nil)
        XCTAssertEqual(page.stations.first?.amountMilliBrl, 5800)
        XCTAssertEqual(page.cursor, "opaque")
        let last = payload.replacingOccurrences(of: "20000000-", with: "30000000-")
            .replacingOccurrences(of: "\"opaque\"", with: "null")
        let joined = try ExploreRanking(data: Data(last.utf8), query: query, previous: page)
        XCTAssertEqual(joined.stations.count, 2)
        XCTAssertNil(joined.cursor)
        XCTAssertThrowsError(try ExploreRanking(data: Data(last.utf8), query: query, previous: joined))
        for (target, bad) in [("10000000-", "40000000-"), ("30000000-", "20000000-"),
                              ("5800", "6800"), ("BRL", "USD"), ("2026-09-07", "2026-09-17"),
                              ("ADDITIVED", "PREMIUM_GRADE"), ("null", "\"opaque\""), ("false", "true")] {
            let data = Data(last.replacingOccurrences(of: target, with: bad).utf8)
            XCTAssertThrowsError(try ExploreRanking(data: data, query: query, previous: page))
        }
        XCTAssertEqual(page.stations.count, 1)
    }

    func testRationalMeanPreservesDenominatorAndRejectsImpossibleValues() throws {
        var draft = survey
        draft.metric = .state
        let query = try XCTUnwrap(ExploreRankQuery(draft, week: week, catalog: .empty))
        let source = payload.components(separatedBy: "\"stations\":")[0]
            .replacingOccurrences(of: "OBSERVATION_PRICE", with: "AREA_MEAN")
            .replacingOccurrences(of: "\"STATION\"", with: "\"STATE\",\"weighting\":\"ELIGIBLE_SOURCE_OBSERVATIONS\"")
        let data = source + """
        "stations":[],"areas":[{"level":"STATE","state":"MT","ibge_code":"",
          "mean":{"numerator":"11001","denominator":"2"},"min_milli_brl":5500,"max_milli_brl":5501,
          "variation_milli_brl":1,"observations":2,"currency":"BRL"}],
        "next_cursor":null,"generated_at":"2026-09-14T12:00:00Z"}
        """
        let page = try ExploreRanking(data: Data(data.utf8), query: query, previous: nil)
        XCTAssertEqual(page.areas.first?.meanMilliBrl, Decimal(11001) / 2)
        for (target, bad) in [("11001", "12000"), ("\"2\"", "\"0\""), ("STATE", "MUNICIPALITY")] {
            XCTAssertThrowsError(try ExploreRanking(
                data: Data(data.replacingOccurrences(of: target, with: bad).utf8), query: query, previous: nil
            ))
        }
    }
}

final class ExploreSanctionTests: XCTestCase {
    func testSnapshotsAreSourceOnly() throws {
        let page = """
        {"lease":{"source":"sanctions","stream":"sanction-v1","edition":"2025",
          "revision_id":"10000000-0000-4000-8000-000000000001","published_at":"2026-01-01T00:00:00Z",
          "available":true,"stale":false,"revision_status":"published","provenance_state":"VERIFIED"},
          "items":[{"id":"20000000-0000-4000-8000-000000000001","native_key":"row",
            "proceeding_ref":"reference","status":"reported","as_of":null,
            "source_clock_value":"2025-01","evidence_ref":"evidence"}],
          "next_cursor":null,"generated_at":"2026-01-02T00:00:00Z"}
        """
        let data = Data(page.utf8)
        let result = try ExploreSanctions(data: data, previous: nil, stale: true)
        XCTAssertTrue(result.stale)
        XCTAssertEqual(result.items.first?.sourceClockValue, "2025-01")
        for bad in [page.replacingOccurrences(of: "sanction-v1", with: "enforcement-v1"),
                    page.replacingOccurrences(of: "\"lease\":", with: "\"company_scope\":{},\"lease\":"),
                    page.replacingOccurrences(of: "VERIFIED", with: "UNKNOWN")] {
            XCTAssertThrowsError(try ExploreSanctions(data: Data(bad.utf8), previous: nil, stale: false))
        }
    }
}
