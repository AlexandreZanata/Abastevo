import XCTest
@testable import AnpFuelCore

/// Invented points: every distance is what the test says, no station is real.
final class MapStationLayerTests: XCTestCase {
    /// About one metre of latitude, and of longitude on the equator.
    private let metre = 1.0 / 111_195.0

    private func pin(_ id: String, _ kind: MapPinMember.Kind = .station, north: Double = 0, east: Double = 0) -> MapPinMember {
        MapPinMember(id: id, kind: kind, latitude: north * metre, longitude: east * metre)
    }

    // MARK: Pages of the city

    func testCityPagesEndAtTheLastCursorARepeatedOneOrTheLimitOfAndroid() {
        var walk = MapCityPages()
        XCTAssertEqual(walk.next("a"), "a")
        XCTAssertEqual(walk.next("b"), "b")
        XCTAssertNil(walk.next("a"), "A cursor that comes back would never end.")
        XCTAssertNil(walk.next(nil))
        XCTAssertNil(walk.next(""))

        var long = MapCityPages()
        let read = (0..<40).compactMap { long.next("page-\($0)") }
        XCTAssertEqual(read.count, 24)
    }

    // MARK: Area around the middle of the map

    func testAreaFollowsTheZoomLikeAndroidAndStaysInsideTheServerLimits() throws {
        let radii = [18: 2_000, 16: 2_000, 15: 4_000, 14: 7_000, 13: 10_000, 12: 15_000, 3: 15_000]
        for (zoom, radius) in radii {
            let area = try XCTUnwrap(MapSearchArea(MapTollCamera(latitude: -1, longitude: 2, zoom: zoom)))
            XCTAssertEqual(area.radiusMeters, radius, "zoom \(zoom)")
            XCTAssertEqual(area.latitude, -1)
            XCTAssertEqual(area.longitude, 2)
        }
        XCTAssertNil(MapSearchArea(MapTollCamera(latitude: .nan, longitude: 0, zoom: 13)))
        XCTAssertNil(MapSearchArea(MapTollCamera(latitude: 0, longitude: 181, zoom: 13)))
    }

    // MARK: Groups

    func testPinsWithinSixtyMetresShareOneAndChargersJoinStations() {
        let groups = MapPinGroups.make([
            pin("c", .charger, north: 30), pin("b", north: 59), pin("a"), pin("far", north: 200), pin("lone", .charger, north: 400),
        ])
        XCTAssertEqual(groups.map(\.id), ["station-a", "station-far", "charger-lone"])
        XCTAssertEqual(groups[0].members.map(\.id), ["a", "b", "c"])
        XCTAssertTrue(groups[0].hasStation)
        XCTAssertFalse(groups[2].hasStation)
        XCTAssertEqual(MapPinGroups.make([pin("a"), pin("b", north: 61)]).count, 2)
    }

    func testAGroupKeepsItsPlaceAndNameWhateverTheOrderOfTheRows() {
        let rows = [pin("b", north: 40), pin("a"), pin("d", north: 80), pin("c", .charger, north: 20)]
        let groups = MapPinGroups.make(rows)
        XCTAssertEqual(MapPinGroups.make(rows.reversed()), groups)
        XCTAssertEqual(MapPinGroups.make(rows + rows), groups, "The same place twice is still one pin.")
        XCTAssertEqual(groups.first?.latitude, 0, "The group stands on its first member, never between two.")
        // A charger in view comes and goes with the camera, and the station under it keeps its pin.
        XCTAssertEqual(MapPinGroups.make(rows.filter { $0.kind == .station }).map(\.id), groups.map(\.id))
    }

    func testAPinJoinsTheNearestGroupAndLongitudeCountsLessAwayFromTheEquator() {
        let groups = MapPinGroups.make([pin("a"), pin("b", north: 100), pin("c", north: 58)])
        XCTAssertEqual(groups.map { $0.members.map(\.id) }, [["a"], ["b", "c"]])
        let south = -30.0
        let apart = 65 * metre
        let row = { (id: String, east: Double) in MapPinMember(id: id, kind: .station, latitude: south, longitude: east) }
        XCTAssertEqual(MapPinGroups.make([row("a", 0), row("b", apart)]).count, 1, "65 m on the equator are 56 m here.")
    }

    func testAStationAndAChargerWithTheSameNumberStayTwoPlaces() {
        let groups = MapPinGroups.make([pin("a", north: 500), pin("a", .charger)])
        XCTAssertEqual(groups.map(\.id), ["station-a", "charger-a"])
        XCTAssertTrue(MapPinGroups.make([MapPinMember(id: "x", kind: .station, latitude: .nan, longitude: 0)]).isEmpty)
    }

    func testAHugeCityDrawsTheNearestPinsAndTheChosenOne() {
        let groups = MapPinGroups.make((0..<20).map { pin(String(format: "%02d", $0), north: Double($0) * 100) })
        XCTAssertEqual(MapPinGroups.drawn(groups, around: nil, keeping: nil, limit: 20), groups)
        let middle = EvCoordinate(latitude: 1_000 * metre, longitude: 0)
        let drawn = MapPinGroups.drawn(groups, around: middle, keeping: "station-00", limit: 3)
        XCTAssertEqual(drawn.map(\.id), ["station-00", "station-09", "station-10", "station-11"])
        XCTAssertEqual(MapPinGroups.drawn(groups, around: nil, keeping: nil, limit: 3).count, 3)
    }

    // MARK: Taps

    func testATapOpensOnePlaceOrTheListOfItsGroup() {
        let groups = MapPinGroups.make([pin("a"), pin("b", north: 10), pin("c", .charger, north: 300)])
        XCTAssertEqual(MapPinTap.answer(from: nil, to: "charger-c", groups: groups, chosen: nil), .open(groups[1].members[0]))
        XCTAssertEqual(MapPinTap.answer(from: nil, to: "station-a", groups: groups, chosen: nil), .list(groups[0]))
        XCTAssertEqual(MapPinTap.answer(from: nil, to: "station-a", groups: groups, chosen: pin("b")), .keep)
        XCTAssertEqual(MapPinTap.answer(from: nil, to: "gone", groups: groups, chosen: nil), .keep)
    }

    func testOnlyATapBesideThePinClosesThePanel() {
        let before = MapPinGroups.make([pin("b"), pin("d", north: 300)])
        XCTAssertEqual(MapPinTap.answer(from: "station-b", to: nil, groups: before, chosen: pin("b")), .close)
        XCTAssertEqual(MapPinTap.answer(from: "station-b", to: nil, groups: before, chosen: nil), .close)
        // One more page of the city gave the group a new first station, so the map forgot the pin it knew.
        let after = MapPinGroups.make([pin("b"), pin("a", north: 5), pin("d", north: 300)])
        XCTAssertEqual(MapPinTap.answer(from: "station-b", to: nil, groups: after, chosen: pin("b")), .follow("station-a"))
        XCTAssertEqual(MapPinTap.answer(from: "station-b", to: nil, groups: before, chosen: pin("no-position")), .keep)
    }

    // MARK: List

    func testListSortsByNameAndPutsPlacesWithoutPositionLast() {
        let rows = [
            MapListPlace(id: "3", title: "posto B", hasPosition: true), MapListPlace(id: "9", title: "Alfa", hasPosition: false),
            MapListPlace(id: "2", title: "POSTO B", hasPosition: true), MapListPlace(id: "1", title: "Posto C", hasPosition: true),
            MapListPlace(id: "4", title: "Carregador", hasPosition: true), MapListPlace(id: "2", title: "POSTO B", hasPosition: true),
        ]
        XCTAssertEqual(MapListPlace.ordered(rows) { $0 }.map(\.id), ["4", "2", "3", "1", "9"])
    }

    // MARK: Position

    func testPositionNoticeTellsTheThreeReasonsApartAndClearsOnReturn() {
        typealias Notice = MapPositionNotice
        // The system answers "denied" while its own switch is off, so the switch is asked first.
        XCTAssertEqual(Notice.current(servicesOn: false, access: .denied, isReading: true, hasFix: false), .servicesOff)
        XCTAssertEqual(Notice.current(servicesOn: true, access: .denied, isReading: true, hasFix: false), .denied)
        XCTAssertNil(Notice.current(servicesOn: true, access: .undecided, isReading: true, hasFix: false), "The question is open.")
        XCTAssertEqual(Notice.current(servicesOn: true, access: .allowed, isReading: true, hasFix: false), .waiting)
        XCTAssertEqual(Notice.current(servicesOn: true, access: .allowed, isReading: false, hasFix: false), .unavailable)
        XCTAssertNil(Notice.current(servicesOn: true, access: .allowed, isReading: false, hasFix: true))
        XCTAssertNil(Notice.current(servicesOn: true, access: .undecided, isReading: false, hasFix: false))

        XCTAssertNil(Notice.denied.returned(servicesOn: true, access: .allowed))
        XCTAssertNil(Notice.servicesOff.returned(servicesOn: true, access: .allowed))
        XCTAssertEqual(Notice.servicesOff.returned(servicesOn: true, access: .denied), .denied)
        XCTAssertEqual(Notice.denied.returned(servicesOn: false, access: .denied), .servicesOff)
        XCTAssertEqual(Notice.waiting.returned(servicesOn: true, access: .allowed), .waiting)
        XCTAssertNil(Notice.unavailable.returned(servicesOn: true, access: .allowed))
    }
}

@MainActor
final class MapAreaSearchTests: XCTestCase {
    private func area(_ latitude: Double) throws -> MapSearchArea {
        try XCTUnwrap(MapSearchArea(MapTollCamera(latitude: latitude, longitude: 0, zoom: 13)))
    }

    private func station(_ name: String) -> StationRecord {
        StationRecord(
            id: name, cnpj: "", name: name, brand: "", address: "", neighborhood: "", municipalityCode: "",
            latitude: 1, longitude: 1, pinTier: .reviewed, officialPricesMilli: [:], officialDateLabel: "", communityObservations: []
        )
    }

    /// Answers when the test says so and counts the reads that overlap.
    private actor Server {
        private(set) var asked: [Double] = []
        private(set) var mostAtOnce = 0
        private var running = 0
        private var open = false
        private var fails = false
        private var waiting: [CheckedContinuation<Void, Never>] = []

        func answer(_ area: MapSearchArea, _ rows: [StationRecord]) async throws -> [StationRecord] {
            asked.append(area.latitude)
            running += 1
            mostAtOnce = max(mostAtOnce, running)
            if !open { await withCheckedContinuation { waiting.append($0) } }
            running -= 1
            if fails { throw HttpClientError.unavailable }
            return rows
        }

        func release() {
            open = true
            waiting.forEach { $0.resume() }
            waiting = []
        }

        func fail() { fails = true }

        func waitForQuestion() async {
            while asked.isEmpty { await Task.yield() }
        }
    }

    func testAStopReadsOnceAfterTheWaitAndShowsTheAnswer() async throws {
        let server = Server()
        await server.release()
        let search = MapAreaSearch(pause: {})
        let near = station("near")
        var shown: [[String]] = []
        search.onChange = { shown.append($0.map(\.id)) }
        search.show(try area(1)) { try await server.answer($0, [near]) }
        search.show(try area(1)) { try await server.answer($0, []) }
        await search.settle()
        XCTAssertEqual(search.stations, [near])
        XCTAssertEqual(shown, [["near"]])
        let asked = await server.asked
        XCTAssertEqual(asked, [1], "The same place is not asked twice.")
    }

    func testMovingOnDuringTheWaitAsksOnlyForTheLastPlace() async throws {
        let server = Server()
        await server.release()
        let search = MapAreaSearch(pause: { try await Task.sleep(for: .milliseconds(20)) })
        let rows = [station("last")]
        for latitude in [1.0, 2, 3] { search.show(try area(latitude)) { try await server.answer($0, rows) } }
        await search.settle()
        let asked = await server.asked
        XCTAssertEqual(asked, [3])
        XCTAssertEqual(search.stations.map(\.id), ["last"])
    }

    func testANewPlaceWaitsForTheReadInFlightAndDropsItsAnswer() async throws {
        let server = Server()
        let search = MapAreaSearch(pause: {})
        let old = [station("old")]
        let new = [station("new")]
        search.show(try area(1)) { try await server.answer($0, old) }
        await server.waitForQuestion()
        search.show(try area(2)) { try await server.answer($0, old) }
        search.show(try area(3)) { try await server.answer($0, new) }
        for _ in 0..<50 { await Task.yield() }
        let before = await server.asked
        XCTAssertEqual(before, [1], "Two reads never run together.")
        await server.release()
        await search.settle()
        let asked = await server.asked
        let most = await server.mostAtOnce
        XCTAssertEqual(asked, [1, 3])
        XCTAssertEqual(most, 1)
        XCTAssertEqual(search.stations, new)
    }

    func testAFailureKeepsThePinsAndTheNextStopAsksAgain() async throws {
        let server = Server()
        await server.release()
        let search = MapAreaSearch(pause: {})
        let rows = [station("kept")]
        search.show(try area(1)) { try await server.answer($0, rows) }
        await search.settle()
        await server.fail()
        search.show(try area(2)) { try await server.answer($0, []) }
        await search.settle()
        XCTAssertEqual(search.stations, rows)
        search.show(try area(2)) { try await server.answer($0, []) }
        await search.settle()
        let asked = await server.asked
        XCTAssertEqual(asked, [1, 2, 2])
    }

    func testLeavingKeepsThePinsAndANewCityDropsThem() async throws {
        let server = Server()
        let search = MapAreaSearch(pause: {})
        let rows = [station("late")]
        search.show(try area(1)) { try await server.answer($0, rows) }
        await server.waitForQuestion()
        search.stop()
        await server.release()
        await search.settle()
        XCTAssertTrue(search.stations.isEmpty, "Nothing arrives after the map is left.")
        search.show(try area(1)) { try await server.answer($0, rows) }
        await search.settle()
        search.stop()
        XCTAssertEqual(search.stations, rows)
        search.clear()
        XCTAssertTrue(search.stations.isEmpty)
    }
}
