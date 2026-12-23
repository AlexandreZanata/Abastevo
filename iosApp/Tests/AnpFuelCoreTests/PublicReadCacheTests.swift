import XCTest
@testable import AnpFuelCore

final class PublicReadCacheTests: XCTestCase {
    private let origin = "https://abastevo.com.br"
    private let stationId = "00000000-0000-4000-8000-000000000001"

    private func makeCache() -> (PublicReadCache, URL) {
        let directory = FileManager.default.temporaryDirectory.appendingPathComponent("public-cache-\(UUID().uuidString)")
        return (PublicReadCache(directory: directory), directory)
    }

    private func observation(_ id: String, amount: Int64) -> CommunityPriceObservation {
        CommunityPriceObservation(
            id: id, stationId: id, stationName: "Posto", municipalityCode: "5107925", product: .gasolineRegular,
            amountMilli: amount, condition: .standard, confirmations: 1, disputes: 0, helpfulCount: 0,
            notHelpfulCount: 0, observedAtLabel: "2026-11-23T10:00:00Z", observedEpochSeconds: 1_800_000_000,
            hasPhotoEvidence: false
        )
    }

    func testCommunityFeedItemsKeepServerExpiryAndScope() throws {
        let body = Data("""
        {"items":[
          {"station_id":"\(stationId)","station_name":"Posto A","fuel_product":"GASOLINE_REGULAR","amount_milli_brl":5999,
           "unit":"L","currency":"BRL","source":"COMMUNITY","condition":"STANDARD",
           "updated_at":"2026-11-23T10:00:00Z","expires_at":"2026-11-24T10:00:00Z","confirmations":2},
          {"station_id":"00000000-0000-4000-8000-000000000002","station_name":"Posto B","fuel_product":"GASOLINE_REGULAR","amount_milli_brl":6099,
           "unit":"L","currency":"BRL","source":"COMMUNITY","condition":"PIX",
           "updated_at":"2026-11-20T10:00:00Z","expires_at":"2026-11-21T10:00:00Z","confirmations":0}
        ],"state":"MT","municipality_code":"5107925","fuel_product":"GASOLINE_REGULAR"}
        """.utf8)
        let items = try AbastevoHttpClient.decodeCommunityFeedItems(body, state: .MT, municipalityCode: "5107925", fuel: .gasolineRegular)
        XCTAssertEqual(items.count, 2)
        let now = try XCTUnwrap(AbastevoHttpClient.readIsoDate("2026-11-23T12:00:00Z"))
        let nowSeconds = Int64(now.timeIntervalSince1970)
        XCTAssertEqual(items.filter { $0.isLive(nowEpochSeconds: nowSeconds) }.map(\.observation.amountMilli), [5_999])
        XCTAssertEqual(items.last?.observation.condition, .pix)
        let live = try AbastevoHttpClient.decodeCommunityFeed(body, state: .MT, municipalityCode: "5107925", fuel: .gasolineRegular, now: now)
        XCTAssertEqual(live.map(\.amountMilli), [5_999], "same validation as the live feed decoder")
        XCTAssertThrowsError(try AbastevoHttpClient.decodeCommunityFeedItems(body, state: .MT, municipalityCode: "5103403", fuel: .gasolineRegular))
        XCTAssertThrowsError(try AbastevoHttpClient.decodeCommunityFeedItems(body, state: .MT, municipalityCode: "5107925", fuel: .ethanol))
    }

    func testFeedCarriesStarsAddressAndADifferentLegalName() throws {
        func feed(_ extra: String) -> Data {
            Data("""
            {"items":[
              {"station_id":"\(stationId)","station_name":"Posto A","fuel_product":"GASOLINE_REGULAR","amount_milli_brl":5999,
               "unit":"L","currency":"BRL","source":"COMMUNITY","condition":"STANDARD",
               "updated_at":"2026-11-23T10:00:00Z","expires_at":"2026-11-24T10:00:00Z","confirmations":2\(extra)}
            ],"state":"MT","municipality_code":"5107925","fuel_product":"GASOLINE_REGULAR"}
            """.utf8)
        }
        func row(_ extra: String) throws -> CommunityPriceObservation {
            // Decoded first: XCTUnwrap records a failure when its own expression throws, even where that is expected.
            let items = try AbastevoHttpClient.decodeCommunityFeedItems(
                feed(extra), state: .MT, municipalityCode: "5107925", fuel: .gasolineRegular
            )
            return try XCTUnwrap(items.first).observation
        }
        let full = try row(#","ratings_avg":4.5,"ratings_count":8,"station_legal_name":"Exemplo Ltda","station_address":{"street":"Rua Modelo","number":"10","district":null,"municipio":"Sorriso","uf":"MT"}"#)
        XCTAssertEqual(full.ratingsAverage, 4.5)
        XCTAssertEqual(full.ratingsCount, 8)
        XCTAssertEqual(full.stationLegalName, "Exemplo Ltda")
        XCTAssertTrue(try XCTUnwrap(full.stationAddress).hasPrefix("Rua Modelo, 10"))
        let plain = try row(#","ratings_avg":null,"ratings_count":0,"station_legal_name":" POSTO  a ""#)
        XCTAssertNil(plain.ratingsAverage)
        XCTAssertNil(plain.ratingsCount)
        XCTAssertNil(plain.stationLegalName, "the same name is not repeated")
        XCTAssertNil(try row("").stationAddress)
        for bad in [
            #","ratings_avg":4.5,"ratings_count":0"#, #","ratings_avg":4.5"#, #","ratings_count":3"#,
            #","ratings_avg":5.1,"ratings_count":2"#, #","ratings_avg":0.5,"ratings_count":2"#, #","ratings_count":-1"#,
        ] {
            XCTAssertThrowsError(try row(bad), bad)
        }
        let kept = try JSONDecoder().decode(CommunityPriceObservation.self, from: JSONEncoder().encode(full))
        XCTAssertEqual(kept, full)
        XCTAssertEqual(FeedSortOrder.allCases.map(\.wireCode), ["recent", "cheapest", "best", "worst"])
    }

    func testAnOpenFeedReadsAgainAfterAMinuteAndBacksOffAfterFailures() {
        let start = Date(timeIntervalSince1970: 1_000)
        var refresh = CommunityFeedRefresh()
        XCTAssertTrue(refresh.isDue(at: start))
        refresh.succeeded(at: start)
        XCTAssertFalse(refresh.isDue(at: start.addingTimeInterval(59)))
        XCTAssertTrue(refresh.isDue(at: start.addingTimeInterval(60)))
        XCTAssertTrue(refresh.isDue(at: start.addingTimeInterval(-1)), "a clock set back does not stop the feed")
        for wait in [15.0, 30, 60, 120] {
            refresh.failed(at: start)
            XCTAssertFalse(refresh.isDue(at: start.addingTimeInterval(wait - 1)))
            XCTAssertTrue(refresh.isDue(at: start.addingTimeInterval(wait)))
        }
        refresh.failed(at: start)
        XCTAssertFalse(refresh.isDue(at: start.addingTimeInterval(86_400)), "five failures in a row stop the reads")
        refresh.succeeded(at: start)
        XCTAssertTrue(refresh.isDue(at: start.addingTimeInterval(60)))
    }

    func testCachedCommunityPricesExpireAndAreNeverPresentedAsCurrent() {
        let (cache, directory) = makeCache()
        defer { try? FileManager.default.removeItem(at: directory) }
        let saveTime = Date(timeIntervalSince1970: 1_000)
        let items = [
            CachedCommunityItem(observation: observation("a", amount: 5_999), expiresAtEpochSeconds: 2_000),
            CachedCommunityItem(observation: observation("b", amount: 6_099), expiresAtEpochSeconds: 3_000),
            CachedCommunityItem(observation: observation("c", amount: 6_199), expiresAtEpochSeconds: 900),
        ]
        cache.saveCommunityFeed(origin: origin, municipalityCode: "5107925", fuel: .gasolineRegular, items: items, now: saveTime)
        let cached = cache.communityFeed(origin: origin, municipalityCode: "5107925", fuel: .gasolineRegular)
        XCTAssertEqual(cached?.savedAtEpochSeconds, 1_000)
        XCTAssertEqual(cached?.items.count, 2, "already expired rows are never stored")
        XCTAssertEqual(cached?.liveObservations(nowEpochSeconds: 1_500).map(\.id), ["a", "b"])
        XCTAssertEqual(cached?.liveObservations(nowEpochSeconds: 2_500).map(\.id), ["b"])
        XCTAssertEqual(cached?.expiredCount(nowEpochSeconds: 2_500), 1)
        XCTAssertEqual(cached?.liveObservations(nowEpochSeconds: 3_000).count, 0)
        XCTAssertNil(cache.communityFeed(origin: "https://other.example", municipalityCode: "5107925", fuel: .gasolineRegular))
        XCTAssertNil(cache.communityFeed(origin: origin, municipalityCode: "5107925", fuel: .ethanol))
    }

    func testCommunityCacheRestartsWithSeparateRecentAndCheapestPages() throws {
        let (cache, directory) = makeCache()
        defer { try? FileManager.default.removeItem(at: directory) }
        let now = Date(timeIntervalSince1970: 1_000)
        let recent = CachedCommunityItem(observation: observation("recent", amount: 6_099), expiresAtEpochSeconds: 2_000)
        let cheapest = CachedCommunityItem(observation: observation("cheapest", amount: 5_999), expiresAtEpochSeconds: 2_000)
        cache.saveCommunityFeed(origin: origin, municipalityCode: "5107925", fuel: .gasolineRegular,
                                sort: .recent, items: [recent], now: now)
        cache.saveCommunityFeed(origin: origin, municipalityCode: "5107925", fuel: .gasolineRegular,
                                sort: .cheapest, items: [cheapest], now: now)
        let reopened = PublicReadCache(directory: directory)
        XCTAssertEqual(reopened.communityFeed(origin: origin, municipalityCode: "5107925", fuel: .gasolineRegular)?.items, [recent])
        XCTAssertEqual(reopened.communityFeed(origin: origin, municipalityCode: "5107925", fuel: .gasolineRegular,
                                              sort: .cheapest)?.items, [cheapest])
    }

    func testDirectoryAndOfficialPricesAreScopedAndBounded() {
        let (cache, directory) = makeCache()
        defer { try? FileManager.default.removeItem(at: directory) }
        let station = StationRecord(
            id: stationId, cnpj: "04218406000104", name: "Posto", brand: "", address: "Rua 1", neighborhood: "Centro",
            municipalityCode: "5107925", latitude: -12.5, longitude: -55.7, pinTier: .osmMapped,
            officialPricesMilli: [:], officialDateLabel: "", communityObservations: []
        )
        cache.saveDirectory(origin: origin, municipalityCode: "5107925", stations: [station], now: Date(timeIntervalSince1970: 50))
        XCTAssertEqual(cache.directory(origin: origin, municipalityCode: "5107925")?.stations, [station])
        XCTAssertEqual(cache.directory(origin: origin, municipalityCode: "5107925")?.savedAtEpochSeconds, 50)
        XCTAssertNil(cache.directory(origin: origin, municipalityCode: "5103403"))
        cache.saveDirectory(origin: origin, municipalityCode: "5103403", stations: Array(repeating: station, count: 601))
        XCTAssertEqual(cache.directory(origin: origin, municipalityCode: "5103403")?.stations.count, PublicReadCache.maxStations)
        for index in 0..<(PublicReadCache.maxDirectories + 2) {
            cache.saveDirectory(origin: origin, municipalityCode: "code-\(index)", stations: [])
        }
        XCTAssertNil(cache.directory(origin: origin, municipalityCode: "5107925"), "oldest cities are evicted")

        let price = OfficialStationPrice(product: .ethanol, amountMilli: 4_190, collectedOn: "2026-11-10", surveyStart: "2026-11-09", surveyEnd: "2026-11-15")
        cache.saveStationPrices(origin: origin, stationId: stationId, municipalityCode: "5107925", prices: [price])
        let stored = cache.stationPrices(origin: origin, stationId: stationId)
        XCTAssertEqual(stored?.prices.map(\.officialPrice.amountMilli), [4_190])
        XCTAssertEqual(stored?.prices.first?.officialPrice.surveyEnd, "2026-11-15")
        XCTAssertNil(cache.stationPrices(origin: "https://other.example", stationId: stationId))
        cache.clear()
        XCTAssertNil(cache.stationPrices(origin: origin, stationId: stationId))
    }

    func testCorruptCacheFileReadsAsEmpty() throws {
        let (cache, directory) = makeCache()
        defer { try? FileManager.default.removeItem(at: directory) }
        try Data("{not json".utf8).write(to: directory.appendingPathComponent("public-read-cache-v1.json"))
        XCTAssertNil(cache.directory(origin: origin, municipalityCode: "5107925"))
        try Data(#"{"directories":[]}"#.utf8).write(to: directory.appendingPathComponent("public-read-cache-v1.json"))
        XCTAssertNil(cache.communityFeed(origin: origin, municipalityCode: "5107925", fuel: .ethanol))
    }
}

extension PublicReadCacheTests {
    func testSeparateMunicipalStatisticsAreScopedValidatedAndExpire() throws {
        let payload = """
        {"state":"SP","municipality_code":"3550308","refresh_after_seconds":15,"generated_at":"2026-10-10T10:00:00Z",
         "items":[{"fuel_product":"GASOLINE_ADDITIVED","condition":"STANDARD","unit":"L","source":"COMMUNITY",
          "currency":"BRL","average_milli_brl":5530,"minimum_milli_brl":5100,"maximum_milli_brl":5960,
          "station_count":4,"updated_at":"2026-10-10T09:59:59Z","expires_at":"2026-10-10T10:01:00Z",
          "confirmation_counts":{"total":8,"minimum_price":5,"maximum_price":1}}]}
        """
        func decode(_ text: String) throws -> CommunityCityPrices {
            try AbastevoHttpClient.decodeCommunitySummary(Data(text.utf8), state: .SP, code: "3550308")
        }
        let page = try decode(payload)
        let row = try XCTUnwrap(page.items.first)
        XCTAssertEqual(row.product, .gasolinePremium)
        XCTAssertEqual(row.featured(.minimum), 5100)
        XCTAssertEqual(row.confirmations(.maximum), 1)
        XCTAssertEqual(row.confirmations(.average), 8)
        XCTAssertEqual(ExplorePriceMetric.maximum.featured(average: 5001, minimum: 4999, maximum: nil), 5001)
        XCTAssertTrue(page.live(at: row.expiresAt).isEmpty)
        XCTAssertEqual(page.live(at: page.generatedAt), [row])
        for (before, after) in [("STANDARD","APP"), ("COMMUNITY","ANP"), ("BRL","USD"), ("3550308","5103403"),
                                ("5530","6100"), ("5100","0"), ("10:01:00","10:00:00"), ("09:59:59","10:00:01"),
                                ("\"L\"","\"M3\""), ("\"total\":8","\"total\":4")] {
            XCTAssertThrowsError(try decode(payload.replacingOccurrences(of: before, with: after)))
        }
        let (cache, directory) = makeCache()
        defer { try? FileManager.default.removeItem(at: directory) }
        cache.saveSummary(page, origin: origin)
        XCTAssertEqual(PublicReadCache(directory: directory).summary(origin: origin, state: .SP, code: "3550308"), page)
        XCTAssertNil(cache.summary(origin: origin, state: .MT, code: "3550308"))
        XCTAssertNil(cache.summary(origin: "another", state: .SP, code: "3550308"))
        XCTAssertNil(cache.summary(origin: origin, state: .SP, code: "5103403"))
        cache.clear()
        XCTAssertNil(cache.summary(origin: origin, state: .SP, code: "3550308"))
    }
}

extension PublicReadCacheTests {
    private func catalogStation(_ suffix: Int) throws -> StationRecord {
        let id = "00000000-0000-4000-8000-" + String(repeating: "0", count: 10) + String(format: "%02d", suffix)
        let body = Data("""
        {"items":[{"station_id":"\(id)","display_name":"Posto \(suffix)","state":"MT","municipality_code":"5107925",
          "location_quality":"unknown","coordinates":null}],"next_cursor":null}
        """.utf8)
        return try XCTUnwrap(AbastevoHttpClient.decodeStations(body, in: city()).stations.first)
    }

    private func city() -> Municipality { Municipality(ibgeCode: "5107925", name: "Sorriso", state: .MT) }

    @MainActor
    func testOfflineDirectoryIsSavedOnlyAfterTheWholeCityWasRead() async throws {
        let first = try catalogStation(1)
        let second = try catalogStation(2)
        let pages: [String?: StationDirectoryPage] = [
            nil: StationDirectoryPage(stations: [first], nextCursor: "b"),
            "b": StationDirectoryPage(stations: [first, second], nextCursor: nil),
        ]
        let whole = try await PublicCatalogRule.collect(page: { try XCTUnwrap(pages[$0]) }, current: { true })
        XCTAssertEqual(whole?.map(\.id), [first.id, second.id])
        let capped = try await PublicCatalogRule.collect(maxPages: 1, page: { try XCTUnwrap(pages[$0]) }, current: { true })
        XCTAssertNil(capped)
        let changed = try await PublicCatalogRule.collect(page: { try XCTUnwrap(pages[$0]) }, current: { false })
        XCTAssertNil(changed)
        do {
            _ = try await PublicCatalogRule.collect(page: { _ in StationDirectoryPage(stations: [first], nextCursor: "b") }, current: { true })
            XCTFail("A repeated cursor must stop the traversal")
        } catch {
            XCTAssertEqual(error as? HttpClientError, .invalidJson)
        }

        let (cache, directory) = makeCache()
        defer { try? FileManager.default.removeItem(at: directory) }
        let store = PublicCatalogStore(directory: directory)
        try store.save(origin: origin, municipalityCode: "5107925", stations: [first, second], now: Date(timeIntervalSince1970: 1_000))
        cache.saveDirectory(origin: origin, municipalityCode: "5107925", stations: [first])
        XCTAssertEqual(store.directory(origin: origin, municipalityCode: "5107925")?.stations.count, 2)
        XCTAssertNil(store.directory(origin: origin, municipalityCode: "5103403"))
        XCTAssertNil(store.directory(origin: "https://staging.invalid", municipalityCode: "5107925"))
        XCTAssertGreaterThan(store.storedBytes(), 0)
        store.clear()
        cache.clearDirectories()
        XCTAssertNil(store.directory(origin: origin, municipalityCode: "5107925"))
        XCTAssertNil(cache.directory(origin: origin, municipalityCode: "5107925"))
        XCTAssertEqual(store.storedBytes(), 0)
    }

    func testOfflineDirectoryIsOptInAndRefreshesDaily() throws {
        XCTAssertTrue(PublicCatalogRule.isDue(savedAt: nil, now: 1_000))
        XCTAssertFalse(PublicCatalogRule.isDue(savedAt: 1_000, now: 87_399))
        XCTAssertTrue(PublicCatalogRule.isDue(savedAt: 1_000, now: 87_400))
        XCTAssertTrue(PublicCatalogRule.isDue(savedAt: 2_000, now: 1_000), "a clock moved back must not freeze the copy")
        let saved = Data(#"{"autoDownloadLatest":true,"syncStations":true,"wifiOnly":true,"showHistory":true}"#.utf8)
        var settings = try JSONDecoder().decode(AnpPreferences.self, from: saved)
        XCTAssertFalse(settings.keepsOfflineDirectory)
        XCTAssertEqual(settings.stationRetention, 12)
        settings.keepsOfflineDirectory = true
        XCTAssertEqual(try JSONDecoder().decode(AnpPreferences.self, from: JSONEncoder().encode(settings)), settings)
    }
}
