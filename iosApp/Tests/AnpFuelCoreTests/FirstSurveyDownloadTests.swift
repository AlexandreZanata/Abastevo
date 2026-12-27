import XCTest
@testable import AnpFuelCore

/// B-BR-FIRST-01, with the cases of Android's `FirstSurveyDownloadTest`.
@MainActor
final class FirstSurveyDownloadTests: XCTestCase {
    private struct Offline: Error {}

    private final class Fixture {
        var catalog: [AnpSurveyCatalogEntry] = []
        var catalogFails = false
        var automatic = true
        var failures: [String: Int] = [:]
        var imported: [String] = []
        var order: [String] = []
        /// Weeks whose download only ends when it is cancelled.
        var endless: Set<String> = []
    }

    private func entry(_ start: String, _ end: String) -> AnpSurveyCatalogEntry {
        AnpSurveyCatalogEntry(week: AnpSurveyWeekRef(startIso: start, endIso: end)!, summaryUrl: "", stationUrl: "")
    }

    private lazy var latest = entry("2026-06-07", "2026-06-13")
    private lazy var older = entry("2026-05-31", "2026-06-06")

    private func download(_ fixture: Fixture, changed: @escaping @MainActor (FirstSurveyState) -> Void = { _ in }) -> FirstSurveyDownload {
        fixture.catalog = [latest, older]
        return FirstSurveyDownload(FirstSurveyDownload.Source(
            discover: {
                if fixture.catalogFails { throw Offline() }
                return fixture.catalog
            },
            startsAlone: { fixture.automatic },
            importWeek: { entry in
                fixture.imported.append(entry.id)
                fixture.order.append("start " + entry.id)
                if fixture.endless.contains(entry.id) {
                    while !Task.isCancelled { await Task.yield() }
                    // A cancelled transfer still takes a moment to let go of its files.
                    for _ in 0..<20 { await Task.yield() }
                    fixture.order.append("stop " + entry.id)
                    throw CancellationError()
                }
                if let left = fixture.failures[entry.id], left > 0 {
                    fixture.failures[entry.id] = left - 1
                    throw Offline()
                }
            },
            describe: { _ in "offline" }
        ), changed: changed)
    }

    private func wait(_ done: () -> Bool) async {
        for _ in 0..<10_000 where !done() { await Task.yield() }
        XCTAssertTrue(done())
    }

    /// The first screen shows averages (B-BR-APP-SURVEY-04).
    func testAWeekWithoutAveragesIsNeverTheFirstOne() async {
        let fixture = Fixture()
        let survey = download(fixture)
        let onlyStations = AnpSurveyCatalogEntry(
            week: AnpSurveyWeekRef(startIso: "2026-06-14", endIso: "2026-06-20")!, summaryUrl: nil, stationUrl: ""
        )
        fixture.catalog = [onlyStations, latest, older]
        survey.start()
        let state = await survey.settled()
        XCTAssertEqual(state.phase, .ready)
        XCTAssertEqual(state.week, latest.week)
        XCTAssertEqual(state.catalog, [latest, older])

        fixture.catalog = [onlyStations]
        survey.start()
        let without = await survey.settled()
        XCTAssertEqual(without.phase, .failed)
        XCTAssertTrue(without.catalog.isEmpty)
        XCTAssertEqual(fixture.imported, [latest.id])
    }

    func testTheNewestSurveyDownloadsWithoutBeingAskedFor() async {
        let fixture = Fixture()
        var phases: [FirstSurveyPhase] = []
        let download = download(fixture) { phases.append($0.phase) }
        download.start()
        XCTAssertEqual(download.state.phase, .discovering)
        XCTAssertTrue(download.state.holdsCityChoice)

        let state = await download.settled()
        XCTAssertEqual(state.phase, .ready)
        XCTAssertEqual(state.week, latest.week)
        XCTAssertTrue(state.isLatest)
        XCTAssertEqual(state.otherWeeks, [older])
        XCTAssertFalse(state.holdsCityChoice)
        XCTAssertEqual(fixture.imported, [latest.id])
        XCTAssertEqual(phases, [.discovering, .importing, .ready])
    }

    func testWithAutomaticUpdatesOffNothingDownloadsBeforeAWeekIsChosen() async {
        let fixture = Fixture()
        fixture.automatic = false
        let download = download(fixture)
        download.start()
        let waiting = await download.settled()
        XCTAssertEqual(waiting.phase, .needsChoice)
        XCTAssertNil(waiting.week)
        XCTAssertFalse(waiting.holdsCityChoice)
        XCTAssertTrue(waiting.needsConfirmation(older))
        XCTAssertFalse(waiting.needsConfirmation(latest))
        XCTAssertEqual(fixture.imported, [])

        download.select(older)
        let ready = await download.settled()
        XCTAssertEqual(ready.phase, .ready)
        XCTAssertFalse(ready.needsConfirmation(older))
        XCTAssertEqual(fixture.imported, [older.id])
    }

    func testAChosenWeekReplacesTheOneInProgressOnlyAfterItHasStopped() async {
        let fixture = Fixture()
        fixture.endless = [latest.id]
        let download = download(fixture)
        download.start()
        await wait { fixture.imported == [self.latest.id] }

        download.select(older)
        XCTAssertEqual(download.state.phase, .importing)
        XCTAssertEqual(download.state.week, older.week)
        let state = await download.settled()
        XCTAssertEqual(state.phase, .ready)
        XCTAssertEqual(state.week, older.week)
        XCTAssertEqual(fixture.order, ["start " + latest.id, "stop " + latest.id, "start " + older.id])
    }

    func testAFailedDownloadKeepsItsWeekAndRepeatsExactlyThatOne() async {
        let fixture = Fixture()
        fixture.failures[older.id] = 1
        let download = download(fixture)
        download.start()
        _ = await download.settled()
        download.select(older)
        let failed = await download.settled()
        XCTAssertEqual(failed, FirstSurveyState(phase: .failed, catalog: [latest, older], week: older.week, error: "offline"))
        XCTAssertTrue(failed.holdsCityChoice)

        download.retry()
        download.retry()
        let ready = await download.settled()
        XCTAssertEqual(ready.phase, .ready)
        XCTAssertNil(ready.error)
        XCTAssertEqual(fixture.imported, [latest.id, older.id, older.id])
    }

    /// Android cancels the first download for any week chosen in the list. A failed one held the chosen city for ever.
    func testAWeekChosenElsewhereEndsTheWait() async {
        let fixture = Fixture()
        fixture.failures[latest.id] = 1
        let download = download(fixture)
        download.start()
        let failed = await download.settled()
        XCTAssertEqual(failed.phase, .failed)
        XCTAssertTrue(failed.holdsCityChoice)

        download.weekChosen(latest.id)
        XCTAssertEqual(download.state, FirstSurveyState())
        XCTAssertFalse(download.state.holdsCityChoice)

        download.start()
        let ready = await download.settled()
        download.weekChosen(latest.id)
        XCTAssertEqual(download.state, ready, "The week of a finished download is no other choice")
        download.weekChosen(older.id)
        XCTAssertEqual(download.state.phase, .idle)
    }

    /// The import itself makes its week the chosen one before it ends.
    func testARunningDownloadIsNotEndedByTheWeekItInstalls() async {
        let fixture = Fixture()
        fixture.endless = [latest.id]
        let download = download(fixture)
        download.start()
        download.weekChosen(latest.id)
        XCTAssertEqual(download.state.phase, .discovering)
        await wait { fixture.imported == [self.latest.id] }
        download.weekChosen(latest.id)
        XCTAssertEqual(download.state.phase, .importing)
        download.cancel()
    }

    func testAFailedOrEmptyListIsAskedForAgain() async {
        let fixture = Fixture()
        fixture.catalogFails = true
        let download = download(fixture)
        download.start()
        let failed = await download.settled()
        XCTAssertEqual(failed.phase, .failed)
        XCTAssertNil(failed.week)

        fixture.catalogFails = false
        fixture.catalog = []
        download.retry()
        let empty = await download.settled()
        XCTAssertEqual(empty.phase, .failed)

        fixture.catalog = [latest]
        download.retry()
        let ready = await download.settled()
        XCTAssertEqual(ready.phase, .ready)
    }

    func testSkippingStopsTheDownloadAndALateResultCannotBringItBack() async {
        let fixture = Fixture()
        fixture.endless = [latest.id]
        let download = download(fixture)
        download.start()
        await wait { fixture.imported == [self.latest.id] }
        download.cancel()
        await wait { fixture.order.last == "stop " + self.latest.id }
        for _ in 0..<20 { await Task.yield() }
        XCTAssertEqual(download.state, FirstSurveyState())

        download.retry()
        download.select(latest)
        XCTAssertEqual(download.state, FirstSurveyState())
        XCTAssertEqual(fixture.imported, [latest.id])
    }

    func testTheWeekInHandOrAnUnknownOneStartsNothing() async {
        let fixture = Fixture()
        let download = download(fixture)
        download.start()
        _ = await download.settled()
        download.select(latest)
        download.select(entry("2025-01-05", "2025-01-11"))
        XCTAssertEqual(download.state.phase, .ready)
        XCTAssertEqual(fixture.imported, [latest.id])
    }

    func testASurveyAlreadyOnTheDeviceNeedsNoDownload() async {
        let fixture = Fixture()
        let download = download(fixture)
        download.resume(older.week)
        let state = await download.settled()
        XCTAssertEqual(state, FirstSurveyState(phase: .ready, week: older.week))
        XCTAssertEqual(fixture.imported, [])
    }
}
