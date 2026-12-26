import XCTest
@testable import AnpFuelCore

final class AnpOfficialRulesTests: XCTestCase {
    private let city = Municipality(ibgeCode: "5107925", name: "Sorriso", state: .MT)

    private func week(_ start: String, _ end: String) -> AnpSurveyWeekRef {
        AnpSurveyWeekRef(startIso: start, endIso: end)!
    }

    private func manifest(_ week: AnpSurveyWeekRef, scope: BrazilianState? = .MT) -> AnpWeekManifest {
        AnpWeekManifest(
            week: week,
            summarySource: AnpSourceFileDigest(url: "https://www.gov.br/anp/s.xlsx", sha256: "a", bytes: 10),
            stationSource: scope == nil ? nil : AnpSourceFileDigest(url: "https://www.gov.br/anp/r.xlsx", sha256: "b", bytes: 20),
            stationScope: scope,
            averageRowCount: 1,
            stationRowCount: scope == nil ? 0 : 1,
            quarantinedRowCount: 0,
            averagesFileSha256: "c",
            averagesFileBytes: 5,
            stationsFileSha256: scope == nil ? nil : "d",
            stationsFileBytes: scope == nil ? nil : 6,
            downloadedAtEpochSeconds: 1,
            publishedOnIso: nil,
            operationalNote: nil
        )
    }

    func testFirstLaunchHasNoAssumedCityAndLegacyChoiceSurvivesUpgrade() throws {
        XCTAssertTrue(PersistedAppSnapshot().selectedMunicipalityCode.isEmpty)
        let legacy = PersistedAppSnapshot(onboardingCompleted: true, selectedMunicipalityCode: city.ibgeCode)
        let data = try JSONEncoder().encode(legacy)
        let restored = try JSONDecoder().decode(PersistedAppSnapshot.self, from: data)
        XCTAssertTrue(restored.onboardingCompleted)
        XCTAssertEqual(restored.selectedMunicipalityCode, city.ibgeCode)
        XCTAssertNil(restored.followsLatestSurvey)
    }

    func testRefreshKeepsHistoricalChoiceEvenWhenItIsTheOnlyDownload() {
        let selected = week("2026-02-01", "2026-02-07")
        let newer = week("2026-02-08", "2026-02-14")
        XCTAssertFalse(AnpOfficialRules.followsLatest(false, selected: selected.id, latest: selected))
        XCTAssertTrue(AnpOfficialRules.followsLatest(true, selected: selected.id, latest: newer))
        XCTAssertTrue(AnpOfficialRules.followsLatest(nil, selected: selected.id, latest: selected))
        XCTAssertFalse(AnpOfficialRules.followsLatest(nil, selected: selected.id, latest: newer))
        XCTAssertTrue(AnpOfficialRules.followsLatest(false, selected: "", latest: nil))
    }

    func testNearbyCityRejectsBadDistanceAndDoesNotTrustResponseOrder() throws {
        let station = #""station_id":"11111111-1111-4111-8111-111111111111","display_name":"Fixture","location_quality":"unknown","state":"MT","municipality_code":"5107925""#
        func page(_ distances: [Int]) -> Data {
            let rows = distances.map { "{\(station),\"distance_m\":\($0)}" }
            return Data("{\"items\":[\(rows.joined(separator: ","))]}".utf8)
        }
        XCTAssertTrue(try AbastevoHttpClient.decodeNearby(page([])).isEmpty)
        XCTAssertThrowsError(try AbastevoHttpClient.decodeNearby(page([-1])))
        XCTAssertThrowsError(try AbastevoHttpClient.decodeNearby(page([15001])))
        XCTAssertThrowsError(try AbastevoHttpClient.decodeNearby(page(Array(1...11))))
        // The map asks for up to 100 rows, and more than it asked for is still refused.
        XCTAssertEqual(try AbastevoHttpClient.decodeNearby(page(Array(1...100)), limit: 100).count, 100)
        XCTAssertThrowsError(try AbastevoHttpClient.decodeNearby(page(Array(1...101)), limit: 100))
        let matches = try AbastevoHttpClient.decodeNearby(page([600, 100]))
        XCTAssertEqual(matches.map(\.distanceMeters), [100, 600])
        XCTAssertEqual(matches.first?.municipalityCode, city.ibgeCode)
        XCTAssertEqual(matches.first?.state, city.state)
    }

    func testPhotoSuggestionRequiresUniqueBranchAccurateRadiusAndSameCity() throws {
        func station(_ id: String, _ meters: Double, quality: String = "reviewed", state: String = "MT") throws -> NearbyStationMatch {
            let json = """
            {"items":[{"station_id":"\(id)","display_name":"Fixture","location_quality":"\(quality)",
            "coordinates":{"lat":0,"lon":0},"state":"\(state)","municipality_code":"5107925","distance_m":\(meters)}]}
            """
            return try XCTUnwrap(AbastevoHttpClient.decodeNearby(Data(json.utf8)).first)
        }
        let id = "11111111-1111-4111-8111-111111111111"
        let branch = try station(id, 50)
        let other = try station("22222222-2222-4222-8222-222222222222", 150, state: "SP")
        func suggestion(_ rows: [NearbyStationMatch], _ accuracy: Double) -> String? {
            PhotoStationChoices(matches: rows, accuracy: accuracy, city: city).suggestion?.stationId
        }
        XCTAssertEqual(suggestion([branch, branch], 50), id)
        XCTAssertNil(suggestion([branch, other], 50))
        XCTAssertNil(suggestion([try station(id, 51)], 50))
        XCTAssertNil(suggestion([try station(id, 2, state: "SP")], 1))
        XCTAssertNil(suggestion([try station(id, 2, quality: "city-centroid")], 1))
        for invalid in [Double.nan, .infinity, 0, -1, 51] { XCTAssertNil(suggestion([branch], invalid)) }
        // A station across the city border is offered, never chosen; a far one only gives its distance.
        let far = try station("33333333-3333-4333-8333-333333333333", 900)
        let choices = PhotoStationChoices(matches: [far, other, branch], accuracy: 50, city: city)
        XCTAssertEqual(choices.candidates.map(\.stationId), [branch.stationId, other.stationId])
        XCTAssertEqual(choices.around.map(\.stationId), [branch.stationId, other.stationId, far.stationId])
    }

    func testStationsMisplacedInTheCentreDoNotNameTheCity() throws {
        // The same cases as DeviceProximityRuleTest on Android, from real pages of 2026-12-24.
        let names = ["3543402": "RIBEIRAO PRETO", "3201308": "CARIACICA", "3550308": "SAO PAULO", "3552809": "TABOAO DA SERRA",
                     "3556206": "VALINHOS", "3526902": "LIMEIRA", "5208707": "GOIANIA"]
        func state(_ code: String) -> BrazilianState { code.hasPrefix("52") ? .GO : code.hasPrefix("32") ? .ES : .SP }
        func matches(_ rows: [(Double, String)], sameSpot: Bool = false) throws -> [NearbyStationMatch] {
            let items = rows.enumerated().map { index, row in
                """
                {"station_id":"00000000-0000-4000-8000-\(String(format: "%012d", index + (sameSpot ? 500 : 0)))",
                "display_name":"Fixture","location_quality":"anp-reported",
                "coordinates":{"lat":\(sameSpot ? -23.0 : -23.5 - Double(index) / 1000),"lon":-46.6},
                "state":"\(state(row.1).rawValue)","municipality_code":"\(row.1)","distance_m":\(row.0)}
                """
            }
            return try AbastevoHttpClient.decodeNearby(Data("{\"items\":[\(items.joined(separator: ","))]}".utf8))
        }
        func city(_ matches: [NearbyStationMatch]) -> String? {
            DeviceCityRule.city(matches) { match in
                match.municipalityCode.flatMap { code in
                    names[code].map { Municipality(ibgeCode: code, name: $0, state: state(code)) }
                }
            }?.ibgeCode
        }
        let paulo = "3550308"
        let centre = try matches([
            (240, "3543402"), (392, "3201308"), (501, paulo), (507, paulo), (535, paulo), (657, paulo), (719, paulo),
        ])
        XCTAssertEqual(city(centre), paulo)
        XCTAssertEqual(city(centre.reversed()), paulo)
        XCTAssertEqual(city(try matches([(164, "3526902"), (231, "5208707"), (266, "5208707"), (299, "5208707")])), "5208707")
        // A second station of the nearest city keeps it, also beside a larger one.
        XCTAssertEqual(city(try matches([(30, "3552809"), (276, paulo), (536, paulo), (564, "3552809"), (758, paulo)])), "3552809")
        // The only station of a town: the larger city has to be within 3 km to contradict it.
        XCTAssertEqual(city(try matches([(300, "3556206"), (5000, paulo), (5100, paulo), (5200, paulo)])), "3556206")
        XCTAssertEqual(city(try matches([(300, "3556206"), (900, paulo), (3000, paulo), (3001, paulo)])), "3556206")
        XCTAssertEqual(city(try matches([(300, "3556206"), (900, paulo), (950, paulo), (3000, paulo)])), paulo)
        // Stations on the same coordinates count once, for the city and against it.
        XCTAssertEqual(city(try matches([(10, "3543402"), (10, "3543402")], sameSpot: true) + centre.filter { $0.municipalityCode == paulo }), paulo)
        XCTAssertEqual(city(try matches([(10, "3543402")]) + matches([(700, paulo), (700, paulo), (700, paulo)], sameSpot: true)), "3543402")
        XCTAssertEqual(city(try matches([(100, "3543402"), (200, "3201308")])), "3543402")
        // A station whose city is not in the catalog neither names a city nor contradicts one.
        XCTAssertEqual(city(try matches([(10, "9999999"), (20, "3543402")])), "3543402")
        XCTAssertNil(city([]))
    }

    func testNoPriceCitiesOnlyAfterReadingTheWeekAndOnlyInTheChosenState() {
        let valid = average(.gasolineRegular, avg: 6_100)
        let missing = average(.ethanol, avg: nil)
        XCTAssertNil(AnpOfficialRules.pricedCities(in: .MT, rows: nil))
        XCTAssertEqual(AnpOfficialRules.pricedCities(in: .MT, rows: [missing]), [])
        XCTAssertEqual(AnpOfficialRules.pricedCities(in: .SP, rows: [valid]), [])
        XCTAssertEqual(AnpOfficialRules.pricedCities(in: .MT, rows: [valid, valid, missing]), ["SORRISO"])
    }

    private func average(_ product: FuelProduct, avg: Int64?, min: Int64? = nil, municipality: String = "SORRISO") -> AnpMunicipalityAverage {
        AnpMunicipalityAverage(state: .MT, municipality: municipality, product: product, stationCount: 5, unit: "R$/l", averageMilli: avg, minimumMilli: min, maximumMilli: nil)
    }

    private func station(_ cnpj: String, _ product: FuelProduct, _ price: Int64) -> AnpStationWeekPrice {
        AnpStationWeekPrice(cnpj: cnpj, tradeName: "Posto", legalName: nil, brand: nil, address: "", municipality: "SORRISO", state: .MT, product: product, priceMilli: price, collectedOnIso: nil)
    }

    func testActiveWeekFallsBackToNewestDownloadAndStalenessUsesEightDays() {
        let older = week("2026-11-02", "2026-11-08")
        let newer = week("2026-11-09", "2026-11-15")
        let manifests = [manifest(older), manifest(newer)]
        XCTAssertEqual(AnpOfficialRules.latestWeek(manifests), newer)
        XCTAssertEqual(AnpOfficialRules.displayWeek(activeWeekId: older.id, manifests: manifests), older)
        XCTAssertEqual(AnpOfficialRules.displayWeek(activeWeekId: "2025-01-01_2025-01-07", manifests: manifests), newer)
        XCTAssertEqual(AnpOfficialRules.displayWeek(activeWeekId: "", manifests: manifests), newer)
        XCTAssertNil(AnpOfficialRules.displayWeek(activeWeekId: "", manifests: []))

        XCTAssertFalse(AnpOfficialRules.isStale(weekEndIso: "2026-11-15", todayIso: "2026-11-22"))
        XCTAssertTrue(AnpOfficialRules.isStale(weekEndIso: "2026-11-15", todayIso: "2026-11-23"))
        XCTAssertEqual(AnpOfficialRules.readiness(manifests: [], scope: .MT, todayIso: "2026-11-16"), .empty)
        XCTAssertEqual(AnpOfficialRules.readiness(manifests: manifests, scope: .MT, todayIso: "2026-11-16"), .ready)
        XCTAssertEqual(AnpOfficialRules.readiness(manifests: manifests, scope: .SP, todayIso: "2026-11-16"), .partial)
        XCTAssertEqual(AnpOfficialRules.readiness(manifests: [manifest(newer, scope: nil)], scope: .MT, todayIso: "2026-11-16"), .partial)
        XCTAssertEqual(AnpOfficialRules.readiness(manifests: manifests, scope: .MT, todayIso: "2026-11-30"), .stale)
    }

    func testCityAveragesAvailabilityAndHistory() {
        let w1 = week("2026-10-26", "2026-11-01")
        let w2 = week("2026-11-02", "2026-11-08")
        let w3 = week("2026-11-09", "2026-11-15")
        let rows = [
            AnpWeekRows(week: w2, averages: [average(.gasolineRegular, avg: 6_190), average(.ethanol, avg: 4_290)]),
            AnpWeekRows(week: w3, averages: [average(.gasolineRegular, avg: 6_290), average(.ethanol, avg: 4_190, municipality: "Sorriso")]),
            AnpWeekRows(week: w1, averages: [average(.ethanol, avg: 4_390)]),
        ]
        XCTAssertEqual(AnpOfficialRules.cityAverages(rows[0].averages, city: city).map(\.product), [.ethanol, .gasolineRegular])
        XCTAssertEqual(AnpOfficialRules.history(weeks: rows, city: city, product: .ethanol),
                       .available([
                           AnpCityHistoryEntry(week: w3, averageMilli: 4_190, minimumMilli: nil, maximumMilli: nil, stationCount: 5),
                           AnpCityHistoryEntry(week: w2, averageMilli: 4_290, minimumMilli: nil, maximumMilli: nil, stationCount: 5),
                           AnpCityHistoryEntry(week: w1, averageMilli: 4_390, minimumMilli: nil, maximumMilli: nil, stationCount: 5),
                       ]))
        XCTAssertEqual(AnpOfficialRules.history(weeks: [rows[0]], city: city, product: .ethanol), .insufficient(weeks: 1))
        XCTAssertEqual(AnpOfficialRules.history(weeks: rows, city: city, product: .cng), .insufficient(weeks: 0))

        let cuiaba = Municipality(ibgeCode: "5103403", name: "Cuiabá", state: .MT)
        XCTAssertEqual(AnpOfficialRules.availability(displayWeek: rows[1], otherWeeks: [rows[0]], city: city), .hasData)
        XCTAssertEqual(AnpOfficialRules.availability(displayWeek: rows[1], otherWeeks: [rows[0]], city: cuiaba), .neverInAnp)
        let cuiabaOnlyBefore = AnpWeekRows(week: w1, averages: [average(.ethanol, avg: 4_000, municipality: "CUIABA")])
        XCTAssertEqual(AnpOfficialRules.availability(displayWeek: rows[1], otherWeeks: [cuiabaOnlyBefore], city: cuiaba), .noDataThisWeek)
    }

    func testTrendBarsFollowAndroidScaling() {
        XCTAssertEqual(AnpOfficialRules.trendBarFractions([]), [])
        XCTAssertEqual(AnpOfficialRules.trendBarFractions([5_000, 5_000]), [0.15, 0.15])
        let bars = AnpOfficialRules.trendBarFractions([3_400, 3_520, 3_460])
        XCTAssertEqual(bars[0], 0.15, accuracy: 1e-9)
        XCTAssertEqual(bars[1], 1.0, accuracy: 1e-9)
        XCTAssertEqual(bars[2], 0.15 + 0.5 * 0.85, accuracy: 1e-9)
    }

    func testPreviousWeekRule() {
        let w1 = week("2026-10-26", "2026-11-01")
        let w2 = week("2026-11-02", "2026-11-08")
        let w3 = week("2026-11-09", "2026-11-15")
        XCTAssertEqual(AnpOfficialRules.previousWeek(current: w3, weeks: [w1, w3, w2, w3]), w2)
        XCTAssertNil(AnpOfficialRules.previousWeek(current: w1, weeks: [w1, w2]))
        let missing = week("2026-11-16", "2026-11-22")
        XCTAssertEqual(AnpOfficialRules.previousWeek(current: missing, weeks: [w1, w3]), w3)
    }

    /// BR-025: cheapest station of the city, else the city minimum; once per alert and week.
    func testPriceDropUsesCheapestStationThenCityMinimum() {
        let previous = AnpWeekRows(
            week: week("2026-11-02", "2026-11-08"),
            averages: [average(.gasolineRegular, avg: 6_300, min: 6_200), average(.ethanol, avg: 4_300, min: 4_100)],
            stations: [station("11111111000111", .gasolineRegular, 6_150), station("22222222000122", .gasolineRegular, 6_250)]
        )
        let current = AnpWeekRows(
            week: week("2026-11-09", "2026-11-15"),
            averages: [average(.gasolineRegular, avg: 6_200, min: 6_100), average(.ethanol, avg: 4_400, min: 4_200)],
            stations: [station("11111111000111", .gasolineRegular, 6_090)]
        )
        XCTAssertEqual(AnpOfficialRules.comparisonPrice(rows: current, city: city, product: .gasolineRegular), 6_090)
        XCTAssertEqual(AnpOfficialRules.comparisonPrice(rows: current, city: city, product: .ethanol), 4_200)
        XCTAssertNil(AnpOfficialRules.comparisonPrice(rows: current, city: city, product: .cng))

        let drops = AnpOfficialRules.priceDrops(
            products: [.gasolineRegular, .ethanol, .cng], city: city, current: current, previous: previous, notifiedWeekByAlert: [:]
        )
        XCTAssertEqual(drops, [AnpPriceDrop(
            alertKey: AnpOfficialRules.alertKey(.gasolineRegular), product: .gasolineRegular,
            weekId: current.week.id, currentMilli: 6_090, previousMilli: 6_150
        )])
        XCTAssertTrue(AnpOfficialRules.priceDrops(
            products: [.gasolineRegular], city: city, current: current, previous: previous,
            notifiedWeekByAlert: [AnpOfficialRules.alertKey(.gasolineRegular): current.week.id]
        ).isEmpty)
        XCTAssertTrue(AnpOfficialRules.priceDrops(products: [.gasolineRegular], city: city, current: current, previous: nil, notifiedWeekByAlert: [:]).isEmpty)
        XCTAssertFalse(AnpOfficialRules.shouldNotify(current: 6_000, previous: 6_000))
        XCTAssertFalse(AnpOfficialRules.shouldNotify(current: nil, previous: 6_000))
    }

    func testAutomaticWeeklyCheckAndStationMatchByCnpj() {
        XCTAssertTrue(AnpOfficialRules.shouldRunAutomaticCheck(lastCheckEpochSeconds: nil, nowEpochSeconds: 100))
        XCTAssertFalse(AnpOfficialRules.shouldRunAutomaticCheck(lastCheckEpochSeconds: 100, nowEpochSeconds: 100 + 86_399))
        XCTAssertTrue(AnpOfficialRules.shouldRunAutomaticCheck(lastCheckEpochSeconds: 100, nowEpochSeconds: 100 + 86_400))
        XCTAssertTrue(AnpOfficialRules.shouldRunAutomaticCheck(lastCheckEpochSeconds: 100, nowEpochSeconds: 100 + 6 * 86_400))
        XCTAssertTrue(AnpOfficialRules.shouldRunAutomaticCheck(lastCheckEpochSeconds: .min, nowEpochSeconds: .max))
        XCTAssertTrue(AnpOfficialRules.shouldRunAutomaticCheck(lastCheckEpochSeconds: 100, nowEpochSeconds: 100 + 7 * 86_400))
        XCTAssertTrue(AnpOfficialRules.shouldRunAutomaticCheck(lastCheckEpochSeconds: 1_000, nowEpochSeconds: 10))

        let rows = AnpWeekRows(week: week("2026-11-09", "2026-11-15"), averages: [], stations: [
            station("04218406000104", .ethanol, 4_190), station("04218406000104", .gasolineRegular, 6_190),
        ])
        XCTAssertEqual(AnpOfficialRules.stationPrices(rows: rows, cnpj: "04.218.406/0001-04").map(\.product), [.ethanol, .gasolineRegular])
        XCTAssertTrue(AnpOfficialRules.stationPrices(rows: rows, cnpj: "").isEmpty)
        let prices = AnpOfficialRules.officialPrices(AnpOfficialRules.stationPrices(rows: rows, cnpj: "04218406000104"), week: rows.week)
        XCTAssertEqual(prices.first?.collectedOn, "2026-11-09")
        XCTAssertEqual(prices.first?.surveyEnd, "2026-11-15")
    }
}

extension AnpOfficialRulesTests {
    func testManualCheckBelongsToTheLatestExactDatePairOnly() throws {
        let selected = week("2026-11-09", "2026-11-15")
        let other = week("2026-11-16", "2026-11-22")
        let saved = AnpManualVerification(weekId: selected.id, verifiedAtEpochSeconds: 1_800_000_000)
        let restored = try JSONDecoder().decode(AnpManualVerification.self, from: JSONEncoder().encode(saved))
        XCTAssertTrue(restored.applies(displayed: selected, imported: selected, listed: nil, now: 1_800_000_001))
        XCTAssertTrue(restored.applies(displayed: selected, imported: selected, listed: selected, now: 1_800_000_001))
        XCTAssertFalse(restored.applies(displayed: selected, imported: other, listed: nil, now: 1_800_000_001))
        XCTAssertFalse(restored.applies(displayed: other, imported: other, listed: other, now: 1_800_000_001))
        XCTAssertFalse(restored.applies(displayed: selected, imported: selected, listed: other, now: 1_800_000_001))
        XCTAssertFalse(restored.applies(displayed: nil, imported: nil, listed: nil, now: 1_800_000_001))
        XCTAssertFalse(restored.applies(displayed: selected, imported: selected, listed: nil, now: 1_799_999_999))
        let invalid = AnpManualVerification(weekId: selected.id, verifiedAtEpochSeconds: 0)
        XCTAssertFalse(invalid.applies(displayed: selected, imported: selected, listed: nil, now: 1_800_000_001))
    }

    func testMalformedOptionalCheckDoesNotDropDownloadedSurveysOrAlertHistory() throws {
        let selected = week("2026-11-09", "2026-11-15")
        let state = AnpStoreState(manifests: [manifest(selected)], notifiedWeekByAlert: ["fixture": selected.id])
        let data = try JSONEncoder().encode(state)
        var object = try XCTUnwrap(JSONSerialization.jsonObject(with: data) as? [String: Any])
        object["verification"] = ["weekId": selected.id, "verifiedAtEpochSeconds": "invalid"]
        let restored = try JSONDecoder().decode(AnpStoreState.self, from: JSONSerialization.data(withJSONObject: object))
        XCTAssertEqual(restored.manifests, state.manifests)
        XCTAssertEqual(restored.notifiedWeekByAlert, state.notifiedWeekByAlert)
        XCTAssertNil(restored.verification)
    }
}

extension AnpOfficialRulesTests {
    func testSurveyPreferencesUseAndroidDefaultsAndKeepExplicitDetailAvailable() throws {
        var snapshot = PersistedAppSnapshot()
        var settings = snapshot.surveyPreferences
        XCTAssertTrue(settings.autoDownloadLatest && settings.syncStations && settings.wifiOnly && settings.showHistory)
        XCTAssertEqual(settings.scope(.MT, explicitDetail: false), .MT)
        settings.syncStations = false
        settings.autoDownloadLatest = false
        settings.wifiOnly = false
        settings.showHistory = false
        XCTAssertNil(settings.scope(.MT, explicitDetail: false))
        XCTAssertEqual(settings.scope(.MT, explicitDetail: true), .MT)
        XCTAssertNil(settings.scope(nil, explicitDetail: true))
        snapshot.anpPreferences = settings
        let saved = try JSONEncoder().encode(snapshot)
        XCTAssertEqual(try JSONDecoder().decode(PersistedAppSnapshot.self, from: saved).surveyPreferences, settings)
    }

    func testTheLegalNameIsShownOnlyWhenItSaysSomethingElse() {
        func legal(_ trade: String?, _ name: String?) -> String? {
            AnpStationWeekPrice(
                cnpj: "04218406000104", tradeName: trade, legalName: name, brand: nil, address: "", municipality: "SORRISO",
                state: .MT, product: .ethanol, priceMilli: 4_190, collectedOnIso: nil
            ).secondaryLegalName
        }
        XCTAssertEqual(legal("Posto Exemplo", " COMERCIO EXEMPLO LTDA "), "COMERCIO EXEMPLO LTDA")
        XCTAssertNil(legal("Posto  Exemplo", "POSTO EXEMPLO"))
        XCTAssertNil(legal(nil, "COMERCIO EXEMPLO LTDA"), "it is already the shown name")
        XCTAssertNil(legal("Posto Exemplo", "  "))
        XCTAssertNil(legal("Posto Exemplo", nil))
    }
}
