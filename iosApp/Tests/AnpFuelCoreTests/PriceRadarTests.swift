import Foundation
import XCTest
@testable import AnpFuelCore

/// B-BR-NOTIF-11. The picks and the typed price are in `SharedRulesTests`, with the cases of Android.
final class PriceRadarTests: XCTestCase {
    private let sorriso = Municipality(ibgeCode: "5107925", name: "Sorriso", state: .MT)
    private let sinop = Municipality(ibgeCode: "5107909", name: "Sinop", state: .MT)
    private let week = AnpSurveyWeekRef(startIso: "2026-12-13", endIso: "2026-12-19")!
    private let earlier = AnpSurveyWeekRef(startIso: "2026-12-06", endIso: "2026-12-12")!
    private let today = "2026-12-24"
    private let now: Int64 = 1_798_113_600_000
    private let day: Int64 = 86_400_000

    private func radar(_ fuel: FuelProduct, _ amount: String = "5,99", in city: Municipality? = nil) throws -> PriceRadar {
        try XCTUnwrap(PriceRadar(city: city ?? sorriso, fuel: fuel, amount: amount))
    }

    private func saved(_ radars: PriceRadar...) -> PriceRadars {
        var state = PriceRadars()
        for radar in radars { XCTAssertTrue(state.save(radar)) }
        return state
    }

    private func survey(_ rows: [(String, Int64)], _ week: AnpSurveyWeekRef? = nil) -> RadarSurvey {
        RadarSurvey(week: week ?? self.week, stationsWithPrice: Int64(rows.count), stations: rows.map {
            RadarStation(id: $0.0, name: "Posto \($0.0)", amountMilli: $0.1, seen: .collected(on: "2026-12-16"))
        })
    }

    private func report(
        _ id: String, _ amount: Int64, name: String = "Posto", fuel: FuelProduct = .ethanol,
        condition: PriceConditionKind = .standard, minutesAgo: Int64 = 10
    ) -> CachedCommunityItem {
        CachedCommunityItem(observation: CommunityPriceObservation(
            id: id, stationId: id, stationName: name, municipalityCode: sorriso.ibgeCode, product: fuel, amountMilli: amount,
            condition: condition, confirmations: 0, disputes: 0, helpfulCount: 0, notHelpfulCount: 0, observedAtLabel: "",
            observedEpochSeconds: now / 1_000 - minutesAgo * 60, hasPhotoEvidence: false
        ), expiresAtEpochSeconds: now / 1_000 + 3_600)
    }

    // MARK: - Saved radars

    func testOneRadarPerCityAndFuelAndAtMostFive() throws {
        var state = saved(try radar(.ethanol, "3,99"), try radar(.gasolineRegular), try radar(.ethanol, in: sinop))
        XCTAssertTrue(state.save(try radar(.ethanol, "4,199")))
        XCTAssertEqual(state.list.map(\.limitMilli), [4_199, 5_990, 5_990])
        XCTAssertEqual(state.due(now: now), [sorriso, sinop], "each city once")
        XCTAssertEqual(state.of(sorriso).map(\.fuel), [.ethanol, .gasolineRegular])

        XCTAssertTrue(state.save(try radar(.cng)))
        XCTAssertTrue(state.save(try radar(.gasolinePremium)))
        let full = state
        XCTAssertFalse(state.save(try radar(.dieselS10)))
        XCTAssertEqual(state, full)
        XCTAssertTrue(state.save(try radar(.cng, "4,5")), "a saved pair can change also when the list is full")

        state.remove(id: "5107925:CNG")
        XCTAssertEqual(state.list.count, 4)
        XCTAssertFalse(state.list.contains { $0.fuel == .cng })
    }

    func testAnEditedRadarKeepsItsPlaceAndTakesTheOneOfItsNewPair() throws {
        var state = saved(
            try radar(.ethanol), try radar(.gasolineRegular), try radar(.cng), try radar(.gasolinePremium), try radar(.dieselS10)
        )
        let old = state.list[1].id
        XCTAssertTrue(state.save(try radar(.gasolineRegular, "6", in: sinop), replacing: old), "an edit is not a sixth radar")
        XCTAssertEqual(state.list.map(\.id)[1], "5107909:GASOLINE_REGULAR")
        XCTAssertEqual(state.list.count, 5)
        XCTAssertTrue(state.save(try radar(.ethanol, "4"), replacing: state.list[2].id))
        XCTAssertEqual(state.list.map(\.fuel), [.ethanol, .gasolineRegular, .gasolinePremium, .dieselS10])
        XCTAssertEqual(state.list[0].limitMilli, 4_000)
    }

    func testTheTypedLimitComesBackAsItWasTyped() throws {
        for (typed, shown) in [("5,99", "5,99"), ("5.999", "5,999"), ("120", "120,00"), ("1000", "1000,00"), ("4,5", "4,50")] {
            let saved = try radar(.ethanol, typed)
            XCTAssertEqual(saved.typedLimit, shown)
            XCTAssertEqual(PriceRadar.limit(saved.typedLimit), saved.limitMilli)
        }
        XCTAssertNil(PriceRadar(city: sorriso, fuel: .ethanol, amount: "0"))
    }

    func testRadarsAreCheckedEveryThreeHoursAndAtOnceAfterAChange() throws {
        var state = PriceRadars()
        XCTAssertEqual(state.due(now: now), [], "nothing runs without a radar")
        XCTAssertTrue(state.save(try radar(.ethanol)))
        XCTAssertEqual(state.due(now: now), [sorriso])
        state.checked(sorriso, now: now)
        XCTAssertEqual(state.due(now: now + 3 * 3_600_000 - 1), [])
        XCTAssertEqual(state.due(now: now + 3 * 3_600_000), [sorriso])
        XCTAssertEqual(state.due(now: now - 1), [sorriso], "a clock that went back must not stop the radar")
        XCTAssertTrue(state.save(try radar(.gasolineRegular)))
        XCTAssertEqual(state.due(now: now), [sorriso])
    }

    func testACheckThatIsCutShortGoesOnWithTheOtherCities() throws {
        var state = saved(try radar(.ethanol), try radar(.ethanol, in: sinop), try radar(.gasolineRegular))
        XCTAssertEqual(state.due(now: now), [sorriso, sinop])
        state.checked(sorriso, now: now)
        XCTAssertEqual(state.due(now: now + 60_000), [sinop])
        state.checked(sinop, now: now + 60_000)
        XCTAssertEqual(state.due(now: now + 60_000), [])
        XCTAssertTrue(state.save(try radar(.cng, in: sinop)))
        XCTAssertEqual(state.due(now: now + 60_000), [sinop], "a new radar does not check the other cities again")
    }

    func testACityWithAFailedReadingIsDueAgainAMinuteLater() throws {
        var state = saved(try radar(.ethanol), try radar(.ethanol, in: sinop))
        state.checked(sorriso, complete: false, now: now)
        state.checked(sinop, now: now)
        XCTAssertEqual(state.due(now: now + 59_999), [], "the same check does not ask again in a loop")
        XCTAssertEqual(state.due(now: now + 60_000), [sorriso])
        state.checked(sorriso, now: now + 60_000)
        XCTAssertEqual(state.due(now: now + 60_000), [])
    }

    func testTheCityThatWaitsLongestIsCheckedFirst() throws {
        var state = saved(try radar(.ethanol), try radar(.ethanol, in: sinop))
        let period = PriceRadar.periodHours * 3_600_000
        // The system ends every background run after its first city.
        let reached = (0..<4).compactMap { run -> Municipality? in
            let time = now + Int64(run) * period
            let first = state.due(now: time).first
            if let first { state.checked(first, now: time) }
            return first
        }
        XCTAssertEqual(reached, [sorriso, sinop, sorriso, sinop])
        XCTAssertEqual(state.due(now: now - 1), [sorriso, sinop], "a clock that was wrong does not stop the checks")
    }

    func testRadarsStayWithTheirAccountUntilItIsErased() throws {
        let folder = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: folder) }
        let origin = "https://example.test", store = PriceRadarStore(directory: folder)
        func scope(_ family: String, key: String) throws -> AccountDataExportScope {
            try XCTUnwrap(AccountDataExportScope(origin: origin, ownerScope: "account:driver-1:\(key)", sessionFamilyId: family))
        }
        let before = try scope("10000000-0000-4000-8000-000000000001", key: "a")
        let after = try scope("10000000-0000-4000-8000-000000000002", key: "b")
        XCTAssertEqual(before.accountId, "driver-1")
        XCTAssertEqual(try store.load(origin: origin, account: before.accountId), PriceRadars())

        var radars = saved(try radar(.ethanol))
        radars.told(week, in: sorriso)
        radars.checked(sorriso, now: now)
        try store.save(radars, origin: origin, account: before.accountId)
        PersonalInboxStore(directory: folder).purgePrivate()
        XCTAssertEqual(try store.load(origin: origin, account: after.accountId), radars, "the next sign-in finds them again")
        XCTAssertEqual(try store.load(origin: origin, account: "driver-2"), PriceRadars())
        XCTAssertEqual(try store.load(origin: "https://other.test", account: "driver-1"), PriceRadars())

        try store.save(radars, origin: origin, account: "driver-2")
        store.erase(origin: origin, account: "driver-1")
        XCTAssertEqual(try store.load(origin: origin, account: "driver-1"), PriceRadars())
        XCTAssertEqual(try store.load(origin: origin, account: "driver-2"), radars)
    }

    func testRadarNoticesStandBesideTheOlderOnesInTheInbox() throws {
        let old = """
        {"local":[{"id":"local.vehicle:v","created":\(now),"read":false,"content":{"vehicle":{"name":"Example","price":5100}}}],
        "cached":[],"latestEnd":"2026-12-19","lastRefresh":1}
        """
        var state = try JSONDecoder().decode(PersonalInboxState.self, from: Data(old.utf8))
        let notice = RadarNotice(city: sorriso, fuels: [.init(fuel: .ethanol, limitMilli: 5_990, stations: survey([("a", 5_490)]).stations)])
        state.recordRadar(notice, survey: week, now: now)
        state.recordCommunityRadar(notice, now: now)
        let again = try JSONDecoder().decode(PersonalInboxState.self, from: JSONEncoder().encode(state))
        XCTAssertEqual(again.local, state.local)
        XCTAssertEqual(again.local.count, 3)
    }

    // MARK: - ANP notice

    func testTheAnpNoticeJoinsTheFuelsOfTheCity() throws {
        let state = saved(try radar(.gasolineRegular), try radar(.ethanol, "3,99"), try radar(.cng, "4"), try radar(.ethanol, in: sinop))
        let found = try XCTUnwrap(state.official(in: sorriso, surveys: [
            .gasolineRegular: survey([("a", 5_490), ("b", 5_590), ("c", 6_090)]),
            .ethanol: survey([("a", 3_890)]),
            .cng: survey([]),
        ], today: today))
        XCTAssertEqual(found.week, week)
        XCTAssertEqual(found.notice.city, sorriso)
        XCTAssertEqual(found.notice.fuels.map(\.fuel), [.gasolineRegular, .ethanol])
        XCTAssertEqual(found.notice.fuels.map(\.limitMilli), [5_990, 3_990])
        XCTAssertEqual(found.notice.fuels.first?.stations.map(\.id), ["a", "b"])
    }

    func testAFailedReadingOrTwoSurveysLeaveTheCityForTheNextRun() throws {
        let state = saved(try radar(.gasolineRegular), try radar(.ethanol))
        let good = survey([("a", 5_490)])
        XCTAssertNotNil(state.official(in: sorriso, surveys: [.gasolineRegular: good, .ethanol: good], today: today))
        XCTAssertNil(state.official(in: sorriso, surveys: [.gasolineRegular: good], today: today))
        XCTAssertNil(state.official(
            in: sorriso, surveys: [.gasolineRegular: good, .ethanol: survey([("a", 5_490)], earlier)], today: today
        ))
        XCTAssertNil(state.official(in: sorriso, surveys: [.gasolineRegular: survey([]), .ethanol: survey([])], today: today))
        XCTAssertNil(state.official(in: sinop, surveys: [.gasolineRegular: good, .ethanol: good], today: today))
    }

    func testASurveyIsToldOncePerCityEvenWhenTheRadarIsMadeAgain() throws {
        var inbox = PersonalInboxState()
        var state = saved(try radar(.ethanol), try radar(.ethanol, in: sinop))
        let found = try XCTUnwrap(state.official(in: sorriso, surveys: [.ethanol: survey([("a", 5_490)])], today: today))
        inbox.recordRadar(found.notice, survey: found.week, now: now)
        inbox.recordRadar(found.notice, survey: found.week, now: now + 1)
        XCTAssertEqual(inbox.local.map(\.id), ["local.price_radar:5107925:2026-12-19"])
        XCTAssertEqual(inbox.local.first?.content, .radar(found.notice, week))
        XCTAssertEqual(inbox.local.first?.local, true)

        state.told(found.week, in: sorriso)
        state.remove(id: "5107925:ETHANOL")
        XCTAssertTrue(state.save(try radar(.ethanol, "6")))
        XCTAssertNil(state.official(in: sorriso, surveys: [.ethanol: survey([("a", 5_490)])], today: today))
        XCTAssertNotNil(state.official(in: sinop, surveys: [.ethanol: survey([("a", 5_490)])], today: today))
        let next = try XCTUnwrap(AnpSurveyWeekRef(startIso: "2026-12-20", endIso: "2026-12-26"))
        XCTAssertNotNil(state.official(in: sorriso, surveys: [.ethanol: survey([("a", 5_490)], next)], today: "2026-12-28"))
    }

    // MARK: - Community notice

    func testACommunityPriceIsToldOnceInThirtyDays() throws {
        var inbox = PersonalInboxState()
        var state = saved(try radar(.ethanol), try radar(.gasolineRegular))
        let rows = [report("a", 3_790), report("b", 3_890, minutesAgo: 5), report("c", 3_690, condition: .pix), report("d", 3_590, name: " ")]
        let found = try XCTUnwrap(state.community(in: sorriso, prices: [.ethanol: rows], now: now))
        let first = found.notice
        XCTAssertEqual(first.fuels.map(\.fuel), [.ethanol], "a fuel that did not load does not hold the others")
        XCTAssertEqual(first.fuels.first?.stations.map(\.id), ["a", "b"])
        XCTAssertEqual(first.fuels.first?.stations.first?.seen, .reported(at: now / 1_000 - 600))
        XCTAssertEqual(first.latestReport, now / 1_000 - 300)
        inbox.recordCommunityRadar(first, now: now)
        XCTAssertEqual(inbox.local.first?.id, "local.price_radar_community:5107925:\(now)")
        XCTAssertEqual(inbox.local.first?.content, .communityRadar(first))
        XCTAssertEqual(inbox.local.first?.local, true)

        state.told(found.told, now: now)
        XCTAssertNil(state.community(in: sorriso, prices: [.ethanol: rows], now: now))
        let gasoline = [report("a", 3_790, fuel: .gasolineRegular)]
        XCTAssertNotNil(state.community(in: sorriso, prices: [.gasolineRegular: gasoline], now: now), "another fuel is news")
        XCTAssertEqual(
            state.community(in: sorriso, prices: [.ethanol: [report("a", 3_690), report("b", 3_890)]], now: now)?.notice.fuels.first?.stations.map(\.id), ["a"]
        )
        func later(_ days: Int64, less millis: Int64 = 0) -> RadarNotice? {
            let row = CachedCommunityItem(observation: rows[0].observation, expiresAtEpochSeconds: now)
            return state.community(in: sorriso, prices: [.ethanol: [row]], now: now + days * day - millis)?.notice
        }
        XCTAssertNil(later(30, less: 1))
        XCTAssertNotNil(later(30))
    }

    func testPricesThatTheNoticeDoesNotListAreNotNewsLater() throws {
        var state = saved(try radar(.ethanol))
        let rows = (0..<13).map { report("s\($0)", 3_700 + Int64($0)) }
        let found = try XCTUnwrap(state.community(in: sorriso, prices: [.ethanol: rows], now: now))
        XCTAssertEqual(found.notice.fuels.first?.stations.count, 10)
        XCTAssertEqual(found.told.count, 13)
        state.told(found.told, now: now)
        XCTAssertNil(state.community(in: sorriso, prices: [.ethanol: rows], now: now))
    }

    func testOnlyTheLastTwoHundredCommunityPricesAreRemembered() throws {
        var state = saved(try radar(.ethanol))
        for index in 0..<21 {
            state.told((0..<10).map { RadarAnnouncement(station: "s\(index)-\($0)", fuel: .ethanol, amountMilli: 3_790, at: now) }, now: now)
        }
        XCTAssertNotNil(state.community(in: sorriso, prices: [.ethanol: [report("s0-9", 3_790)]], now: now))
        XCTAssertNil(state.community(in: sorriso, prices: [.ethanol: [report("s1-0", 3_790)]], now: now))
    }

    // MARK: - Words of a notice

    func testTheHeadlineNamesThreeStationsOrTheCheapestOfEachFuel() throws {
        func fuel(_ fuel: FuelProduct, _ rows: [(String, Int64)]) -> RadarNotice.Fuel {
            RadarNotice.Fuel(fuel: fuel, limitMilli: 200_000, stations: survey(rows).stations)
        }
        let one = RadarNotice(city: sorriso, fuels: [fuel(.ethanol, [("a", 1), ("b", 2), ("c", 3), ("d", 4)])])
        XCTAssertEqual(one.headline.map(\.station.id), ["a", "b", "c"])
        XCTAssertEqual(one.headline.map(\.fuel), [nil, nil, nil])
        let many = RadarNotice(city: sorriso, fuels: [
            fuel(.gasolinePremium, [("g", 6_990)]), fuel(.gasolineRegular, [("a", 5_490), ("b", 5_590)]), fuel(.ethanol, [("e", 3_890)]),
            fuel(.dieselS10, [("d", 5_990)]),
        ])
        XCTAssertEqual(many.headline.map(\.station.id), ["e", "a", "d"])
        XCTAssertEqual(many.headline.map(\.fuel), [.ethanol, .gasolineRegular, .dieselS10])
    }
}

/// `GET /v1/prices/ranking` without a week: the latest published survey, with the name of each station.
final class RadarSurveyTests: XCTestCase {
    private let city = Municipality(ibgeCode: "5107925", name: "Sorriso", state: .MT)

    private let answer = """
    {"interpretation":{"source":{"kind":"ANP_WEEKLY","survey_week_start":"2026-12-13"},
       "product":{"fuel":"CNG","unit":"M3"},"condition":{"kind":"STANDARD"},
       "geography":{"level":"MUNICIPALITY","country":"BR","uf":"MT","ibge_code":"5107925"},
       "metric":{"kind":"OBSERVATION_PRICE","group_by":"STATION","sort":"ASC"},"policy_version":"mex-exploration-v1"},
     "source":{"kind":"ANP_WEEKLY","survey_week_start":"2026-12-13","survey_week_end":"2026-12-19",
       "revision_id":"10000000-0000-4000-8000-000000000001","published_at":"2026-12-21T12:00:00Z",
       "source_url":"https://www.gov.br/anp/","source_checksum":"sample"},
     "coverage":{"source_observations":2,"stations_with_price":2,"source_stations":3,"municipalities":1,"states":1,
       "unlocated_observations":0,"sampled":true,"national_completeness_claimed":false},
     "stations":[{"station_id":"20000000-0000-4000-8000-000000000001","name":" Posto Alfa ","amount_milli_brl":3890,
         "currency":"BRL","collected_on":"2026-12-15","state":"MT","ibge_code":"5107925"},
       {"station_id":"20000000-0000-4000-8000-000000000002","name":"Posto Beta","amount_milli_brl":3990,
         "currency":"BRL","collected_on":"2026-12-16","state":"MT","ibge_code":"5107925"}],
     "areas":[],"next_cursor":null,"generated_at":"2026-12-24T12:00:00Z"}
    """

    func testTheRequestCarriesOnlyThePublicQuestion() {
        let items = RadarSurvey.query(city: city, fuel: .cng)
        XCTAssertEqual(Dictionary(uniqueKeysWithValues: items.map { ($0.name, $0.value ?? "") }), [
            "source": "ANP_WEEKLY", "fuel": "CNG", "unit": "M3", "condition": "STANDARD", "geography": "MUNICIPALITY",
            "uf": "MT", "ibge_code": "5107925", "metric": "OBSERVATION_PRICE", "group_by": "STATION", "sort": "ASC", "limit": "20",
        ])
    }

    func testTheAnswerSaysWhichSurveyItIs() throws {
        let survey = try RadarSurvey(data: Data(answer.utf8), city: city, fuel: .cng)
        XCTAssertEqual(survey.week, AnpSurveyWeekRef(startIso: "2026-12-13", endIso: "2026-12-19"))
        XCTAssertEqual(survey.stationsWithPrice, 2)
        XCTAssertEqual(survey.stations.map(\.name), ["Posto Alfa", "Posto Beta"])
        XCTAssertEqual(survey.stations.first, RadarStation(
            id: "20000000-0000-4000-8000-000000000001", name: "Posto Alfa", amountMilli: 3_890, seen: .collected(on: "2026-12-15")
        ))
        let start = try XCTUnwrap(answer.range(of: "\"stations\":[")), end = try XCTUnwrap(answer.range(of: "],\n \"areas\""))
        let empty = answer.replacingCharacters(in: start.upperBound..<end.lowerBound, with: "")
        XCTAssertTrue(try RadarSurvey(data: Data(empty.utf8), city: city, fuel: .cng).stations.isEmpty)
    }

    func testAnAnswerThatCannotBeTrustedIsAFailure() {
        for (part, bad) in [
            ("\"name\":\"Posto Beta\",", ""), ("Posto Beta", " "), ("\"Posto Beta\"", "null"), ("Posto Beta", "Posto\\nBeta"),
            ("\"survey_week_end\":\"2026-12-19\"", "\"survey_week_end\":\"2026-12-12\""),
            ("\"kind\":\"ANP_WEEKLY\",\"survey_week_start\":\"2026-12-13\"},", "\"kind\":\"ANP_WEEKLY\",\"survey_week_start\":\"2026-12-06\"},"),
            ("\"ibge_code\":\"5107925\"}]", "\"ibge_code\":\"5107909\"}]"), ("3990", "3790"), ("3990", "0"), ("BRL", "USD"),
            ("2026-12-16", "2026-12-20"), ("\"ASC\"", "\"DESC\""), ("\"CNG\"", "\"ETHANOL\""),
        ] {
            let text = answer.replacingOccurrences(of: part, with: bad)
            XCTAssertNotEqual(text, answer, part)
            XCTAssertThrowsError(try RadarSurvey(data: Data(text.utf8), city: city, fuel: .cng), bad)
        }
    }
}
