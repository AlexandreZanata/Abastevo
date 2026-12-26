import XCTest
@testable import AnpFuelCore

/// The averages and the stations of a week are two files, and each may come alone or not at all
/// (B-BR-APP-SURVEY-04 and 05).
final class AnpOneFileWeekTests: XCTestCase {
    private let first = AnpOneFileWeekTests.week("2026-05-24", "2026-05-30")
    private let second = AnpOneFileWeekTests.week("2026-05-31", "2026-06-06")
    private let third = AnpOneFileWeekTests.week("2026-06-07", "2026-06-13")
    private var directory = FileManager.default.temporaryDirectory

    override func setUp() {
        super.setUp()
        directory = FileManager.default.temporaryDirectory.appendingPathComponent("anp-one-file-\(UUID().uuidString)")
    }

    override func tearDown() {
        try? FileManager.default.removeItem(at: directory)
        super.tearDown()
    }

    // MARK: Which week each screen shows (Android `StationSurveyWeekTest`)

    func testAWeekThatHasOnlyStationsIsShownInTheListOfStations() {
        let kept = [manifest(third, averages: false), manifest(second)]
        XCTAssertEqual(AnpOfficialRules.stationWeek(activeWeekId: third.id, manifests: kept), third)
        XCTAssertEqual(AnpOfficialRules.displayWeek(activeWeekId: third.id, manifests: kept), second)
        XCTAssertEqual(AnpOfficialRules.latestWeek(kept), second)
        XCTAssertEqual(AnpOfficialRules.readiness(manifests: kept, scope: .MT, todayIso: "2026-06-08"), .ready)
    }

    func testWithoutTheStationsOfTheNewestWeekTheLastOnesStay() {
        let kept = [manifest(third, stations: false), manifest(second), manifest(first)]
        XCTAssertEqual(AnpOfficialRules.stationWeek(activeWeekId: third.id, manifests: kept), second)
        XCTAssertEqual(AnpOfficialRules.stationWeek(activeWeekId: "", manifests: kept), second)
        XCTAssertEqual(AnpOfficialRules.displayWeek(activeWeekId: third.id, manifests: kept), third)
    }

    func testAnOlderWeekThatWasChosenIsNotReplaced() {
        let kept = [manifest(third), manifest(second, stations: false), manifest(first)]
        XCTAssertEqual(AnpOfficialRules.stationWeek(activeWeekId: second.id, manifests: kept), second)
        XCTAssertEqual(AnpOfficialRules.stationWeek(activeWeekId: first.id, manifests: kept), first)
    }

    func testAWeekThatNeverCameInGivesWayToTheLastGoodOne() {
        func shown(_ kept: [AnpWeekManifest]) -> AnpSurveyWeekRef? {
            AnpOfficialRules.stationWeek(activeWeekId: third.id, manifests: kept)
        }
        XCTAssertEqual(shown([manifest(second), manifest(first)]), second)
        XCTAssertEqual(shown([manifest(second, stations: false)]), second)
        XCTAssertNil(shown([]))
    }

    func testTheMapAsksForAWeekThatTheDeviceHas() {
        let kept = [manifest(second), manifest(first)]
        XCTAssertEqual(AnpOfficialRules.mapWeek(activeWeekId: third.id, manifests: kept), second)
        XCTAssertEqual(AnpOfficialRules.mapWeek(activeWeekId: first.id, manifests: kept), first)
        XCTAssertEqual(AnpOfficialRules.mapWeek(activeWeekId: third.id, manifests: kept + [manifest(third, averages: false)]), third)
        XCTAssertEqual(AnpOfficialRules.mapWeek(activeWeekId: third.id, manifests: []), third)
    }

    // MARK: Which files are brought (Android `PriceTableSyncPlannerTest`)

    func testAWeekWithOneFileLeavesTheOtherOneToTheWeekBeforeIt() {
        func older(_ summary: String?, _ stations: String?) -> AnpSurveyCatalogEntry {
            AnpSurveyCatalogEntry(week: second, summaryUrl: summary, stationUrl: stations, publishedOnIso: "2026-06-09", operationalNote: "n")
        }
        func newest(_ summary: String?, _ stations: String?, wanted: Bool = true) -> [AnpSurveyCatalogEntry] {
            let listed = AnpSurveyCatalogEntry(week: third, summaryUrl: summary, stationUrl: stations)
            return AnpOfficialRules.newestFiles([listed, older("summary", "stations")], stations: wanted)
        }
        XCTAssertEqual(newest("s", "r").map(\.week), [third])
        XCTAssertEqual(newest(nil, "r").dropLast(), [older("summary", nil)])
        XCTAssertEqual(newest("s", nil).dropLast(), [older(nil, "stations")])
        XCTAssertEqual([newest(nil, "r"), newest("s", nil)].map { $0.last?.week }, [third, third])
        // Without the prices by station, the newest week has nothing for this device yet.
        XCTAssertEqual(newest(nil, "r", wanted: false).map(\.week), [second])
        XCTAssertEqual(newest("s", nil, wanted: false).map(\.week), [third])
        XCTAssertTrue(AnpOfficialRules.newestFiles([], stations: true).isEmpty)
    }

    // MARK: What is said about a newer week (Android `NewerSurveyWeekRuleTest`)

    func testANewerWeekIsToldWhileTheLastGoodOneStays() {
        let kept = [manifest(second), manifest(first)]
        func told(_ active: String, _ kept: [AnpWeekManifest], _ refused: [AnpRefusedFile]) -> NewerSurveyWeek? {
            AnpOfficialRules.newerWeek(activeWeekId: active, manifests: kept, refused: refused)
        }
        let unreadable = NewerSurveyWeek(week: third, reason: .unreadable)
        XCTAssertEqual(told(third.id, kept, [refused(third), refused(second)]), unreadable)
        XCTAssertEqual(told("", kept, [refused(third)]), unreadable)
        XCTAssertEqual(told(third.id, kept, []), unreadable, "a chosen newest week without any file")

        let onlyStations = kept + [manifest(third, averages: false)]
        XCTAssertEqual(told(third.id, onlyStations, []), NewerSurveyWeek(week: third, reason: .onlyStations))
        XCTAssertEqual(told(third.id, onlyStations, [refused(third)]), unreadable, "a refused file comes first")

        XCTAssertNil(told(second.id, kept, [refused(second), refused(first)]), "a kept or older week is no news")
        XCTAssertNil(told("", kept, [refused(third, kind: .stationDetail)]))
        XCTAssertNil(told(first.id, kept, [refused(third)]), "the driver went back")
        XCTAssertNil(told(third.id, [], [refused(third)]), "nothing is on the screen yet")
    }

    // MARK: The files of a week

    func testAWeekKeepsTheFileThatCameAndGetsTheOtherOneLater() async throws {
        let source = SurveyFiles(), service = self.service(source)
        let entry = try listed(summary: nil)
        source.files["stations"] = try SharedSurveyCases.file("original.xlsx")
        let alone = try await sync(service, entry)
        XCTAssertEqual(alone.stored, [.stationDetail])
        XCTAssertEqual(alone.manifest?.hasAverages, false)
        XCTAssertNil(service.store.averages(weekId: entry.id))
        XCTAssertEqual(service.store.stations(weekId: entry.id)?.isEmpty, false, "a week without averages is not a damaged one")
        XCTAssertEqual(service.store.manifests().map(\.week), [third])

        let complete = try listed()
        XCTAssertEqual(service.missingFiles(complete, scope: .PR, automatic: true), [.weeklySummary])
        source.files["summary"] = try SharedSurveyCases.file("summary-original.xlsx")
        let second = try await sync(service, complete)
        XCTAssertEqual(second.stored, [.weeklySummary])
        XCTAssertEqual(source.asked, ["stations", "summary"], "the stations are not downloaded again")
        XCTAssertEqual(service.store.averages(weekId: entry.id)?.count, 7)
        XCTAssertEqual(service.store.stations(weekId: entry.id)?.isEmpty, false)
        XCTAssertTrue(service.missingFiles(complete, scope: .PR, automatic: true).isEmpty)
        let unchanged = try await sync(service, complete)
        XCTAssertTrue(unchanged.stored.isEmpty)
        XCTAssertEqual(unchanged.manifest?.hasAverages, true)
    }

    func testOneFileThatFailsDoesNotHoldTheOther() async throws {
        let source = SurveyFiles(), service = self.service(source), entry = try listed()
        source.files["summary"] = try SharedSurveyCases.file("summary-average-unknown.xlsx")
        source.files["stations"] = try SharedSurveyCases.file("original.xlsx")
        let refusedAverages = try await sync(service, entry)
        XCTAssertEqual(refusedAverages.stored, [.stationDetail])
        XCTAssertEqual(refusedAverages.failures[.weeklySummary] as? AnpSurveyRefusal, .missingColumn)
        XCTAssertEqual(service.store.loadState().refusedFiles, [refused(third)])

        // A refused summary is asked for again, and the good one replaces what was said of it.
        XCTAssertEqual(service.missingFiles(entry, scope: .PR, automatic: true), [.weeklySummary])
        source.files["summary"] = try SharedSurveyCases.file("summary-original.xlsx")
        let complete = try await sync(service, entry)
        XCTAssertEqual(complete.stored, [.weeklySummary])
        XCTAssertTrue(service.store.loadState().refusedFiles.isEmpty)
    }

    func testARefusedStationFileIsAskedForAgainOnlyByHand() async throws {
        let source = SurveyFiles(), service = self.service(source), entry = try listed()
        source.files["summary"] = try SharedSurveyCases.file("summary-original.xlsx")
        source.files["stations"] = try SharedSurveyCases.file("price-unknown.xlsx")
        let outcome = try await sync(service, entry)
        XCTAssertEqual(outcome.stored, [.weeklySummary])
        XCTAssertEqual(outcome.failures[.stationDetail] as? AnpSurveyRefusal, .missingColumn)
        XCTAssertTrue(service.missingFiles(entry, scope: .PR, automatic: true).isEmpty)
        XCTAssertEqual(service.missingFiles(entry, scope: .PR, automatic: false), [.stationDetail])
        // ANP corrects a file under another link.
        let corrected = AnpSurveyCatalogEntry(week: third, summaryUrl: "summary", stationUrl: "stations-1")
        XCTAssertEqual(service.missingFiles(corrected, scope: .PR, automatic: true), [.stationDetail])
    }

    func testAWeekWithoutAnyGoodFileChangesNothing() async throws {
        let source = SurveyFiles(), service = self.service(source), entry = try listed()
        source.files["summary"] = try SharedSurveyCases.file("format-html.bin")
        do {
            _ = try await sync(service, entry)
            XCTFail("nothing came")
        } catch {
            XCTAssertEqual(error as? AnpSurveyRefusal, .unreadableFormat, "a page instead of the file reached the device")
        }
        XCTAssertTrue(service.store.manifests().isEmpty)
        XCTAssertEqual(service.store.loadState().refusedFiles, [refused(third)], "a file that never arrived is not refused")
    }

    func testAWeekThatOnlyHadStationsGoesAwayWithThem() throws {
        let store = AnpDownloadStore(directory: directory)
        let digest = AnpSourceFileDigest(url: "stations", sha256: "", bytes: 1)
        for week in [first, second] {
            _ = try store.save(
                entry: AnpSurveyCatalogEntry(week: week, summaryUrl: nil, stationUrl: "stations"), summary: nil, summarySource: nil,
                stations: AnpWeekImporter.importStations(xlsx: SharedSurveyCases.file("original.xlsx"), week: third, scope: .PR),
                stationSource: digest, scope: .PR
            )
        }
        XCTAssertEqual(try store.applyStationRetention(weeks: 1), 1)
        XCTAssertEqual(store.manifests().map(\.week), [second])
        XCTAssertEqual(try FileManager.default.contentsOfDirectory(atPath: directory.path).count, 2)
    }

    func testTheWeeksOfAnInstalledAppAreStillRead() throws {
        let digest = { (name: String) in "{\"url\":\"\(name)\",\"sha256\":\"a\",\"bytes\":10}" }
        let saved = """
        {"manifests":[{"week":{"startIso":"2026-06-07","endIso":"2026-06-13"},"summarySource":\(digest("s")),
          "stationSource":\(digest("r")),"stationScope":"MT","averageRowCount":3,"stationRowCount":2,"quarantinedRowCount":0,
          "averagesFileSha256":"b","averagesFileBytes":5,"stationsFileSha256":"c","stationsFileBytes":6,
          "downloadedAtEpochSeconds":1}],"notifiedWeekByAlert":{}}
        """
        let state = try JSONDecoder().decode(AnpStoreState.self, from: Data(saved.utf8))
        let kept = try XCTUnwrap(state.manifests.first)
        XCTAssertEqual(kept.week, third)
        XCTAssertTrue(kept.hasAverages && kept.hasStations(of: .MT))
        XCTAssertEqual(kept.storedBytes, 11)
        XCTAssertTrue(state.refusedFiles.isEmpty)
    }

    // MARK: Helpers

    private static func week(_ start: String, _ end: String) -> AnpSurveyWeekRef {
        AnpSurveyWeekRef(startIso: start, endIso: end)!
    }

    private func manifest(_ week: AnpSurveyWeekRef, averages: Bool = true, stations: Bool = true) -> AnpWeekManifest {
        var manifest = AnpWeekManifest.empty(week, now: Date())
        if averages {
            manifest.averageRowCount = 1
            manifest.averagesFileSha256 = "a"
        }
        if stations {
            manifest.stationScope = .MT
            manifest.stationsFileSha256 = "b"
        }
        return manifest
    }

    private func refused(_ week: AnpSurveyWeekRef, kind: AnpPriceTableKind = .weeklySummary) -> AnpRefusedFile {
        AnpRefusedFile(week: week, kind: kind, url: kind == .weeklySummary ? "summary" : "stations")
    }

    private func listed(summary: String? = "summary") throws -> AnpSurveyCatalogEntry {
        XCTAssertEqual(try SharedSurveyCases.week(), third)
        return AnpSurveyCatalogEntry(week: third, summaryUrl: summary, stationUrl: "stations")
    }

    private func service(_ source: SurveyFiles) -> AnpSurveyService {
        AnpSurveyService(store: AnpDownloadStore(directory: directory), client: source)
    }

    private func sync(_ service: AnpSurveyService, _ entry: AnpSurveyCatalogEntry) async throws -> AnpSyncOutcome {
        try await service.sync(entry: entry, scope: .PR, automatic: false) { _ in }
    }
}

/// Pages and files by their address. An address without one cannot be reached.
final class SurveyFiles: AnpSurveySource, @unchecked Sendable {
    var pages: [String: Result<String, AnpSurveyClientError>] = [:]
    var files: [String: Data] = [:]
    var asked: [String] = []

    func fetchListingHtml(_ page: String, automatic: Bool) async throws -> String {
        asked.append(page)
        return try (pages[page] ?? .failure(.transport)).get()
    }

    func downloadTable(
        _ rawUrl: String, automatic: Bool, progress: @escaping @Sendable (Int64, Int64?) -> Void
    ) async throws -> AnpDownloadedFile {
        asked.append(rawUrl)
        guard let data = files[rawUrl] else { throw AnpSurveyClientError.transport }
        return AnpDownloadedFile(data: data, finalUrl: rawUrl, contentType: nil, sha256: AnpDigest.sha256Hex(data))
    }
}
