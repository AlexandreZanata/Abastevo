import Foundation
import XCTest
@testable import AnpFuelCore

final class SavedMapStoreTests: XCTestCase {
    private let origin = "https://configured.example"
    private let accountA = "00000000-0000-4000-8000-000000000001"
    private let accountB = "00000000-0000-4000-8000-000000000002"
    private let stationId = "00000000-0000-4000-8000-000000000003"

    func testScopeSurvivesRestartButNeverCrossesOriginOwnerOrGuest() throws {
        try withDirectory { directory in
            let owner = try scope(accountA)
            let storage = SavedMapStore(directory: directory)
            let point = try SavedGeoPoint(latitudeMicro: 10, longitudeMicro: 20)
            let inventory = try storage.toggleStation(
                id: stationId, name: "Example station", point: point, source: .anp, note: nil, nowMillis: 1, in: owner
            )
            XCTAssertTrue(inventory.hasStation(stationId))
            let restarted = SavedMapStore(directory: directory)
            XCTAssertTrue(try restarted.inventory(in: owner).hasStation(stationId))
            for other in [try scope(accountB), try scope(SavedMapScope.guest),
                          try scope(accountA, origin: "https://different.example")] {
                XCTAssertTrue(try restarted.inventory(in: other).places.isEmpty)
                let id = try XCTUnwrap(inventory.places.first?.id)
                XCTAssertTrue(try restarted.delete(.place(id), in: other).places.isEmpty)
                XCTAssertThrowsError(try restarted.export(.everything, as: .gpx, unnamedPlace: "Unnamed", in: other))
            }
            XCTAssertTrue(try restarted.inventory(in: owner).hasStation(stationId))
            try restarted.erase(owner)
            XCTAssertTrue(try storage.inventory(in: owner).places.isEmpty)
        }
    }

    func testAChargerIsKeptWithTheCommunityAsItsSourceAndASecondTapRemovesIt() throws {
        try withDirectory { directory in
            let guest = try scope(SavedMapScope.guest)
            let storage = SavedMapStore(directory: directory)
            let point = try SavedGeoPoint(latitudeMicro: 10, longitudeMicro: 20)
            func toggle(_ id: String) throws -> SavedMapInventory {
                try storage.toggleStation(
                    id: id, name: "Example charger", point: point, source: .community, note: nil, nowMillis: 1, in: guest
                )
            }
            let saved = try toggle(stationId)
            XCTAssertEqual(saved.places.first?.source, .community)
            XCTAssertTrue(saved.hasStation(stationId))
            XCTAssertThrowsError(try toggle("ocm-12345"), "The catalog may hold an id that cannot be saved.")
            XCTAssertFalse(try toggle(stationId).hasStation(stationId))
        }
    }

    func testPurgingAGuestOriginKeepsOtherOwnedPartitions() throws {
        try withDirectory { directory in
            let old = try scope(SavedMapScope.guest)
            let other = try scope(SavedMapScope.guest, origin: "https://other.example")
            let account = try scope(accountA)
            let store = SavedMapStore(directory: directory)
            let content = try gpx(#"<gpx><wpt lat="1" lon="2"><name>Saved</name></wpt></gpx>"#)
            for scope in [old, other, account] {
                _ = try store.importFile(content, restoringDeleted: false, in: scope)
            }
            try store.erase(old)
            XCTAssertTrue(try store.inventory(in: old).places.isEmpty)
            XCTAssertEqual(try store.inventory(in: other).places.count, 1)
            XCTAssertEqual(try store.inventory(in: account).places.count, 1)
        }
    }

    func testRepeatImportAndTombstoneRequireConfirmationBeforeAnyWrite() throws {
        try withDirectory { directory in
            let owner = try scope(accountA)
            let other = try scope(accountB)
            let storage = SavedMapStore(directory: directory)
            let content = try gpx(#"<gpx><wpt lat="1" lon="2"><name>One</name></wpt><wpt lat="3" lon="4"><name>Two</name></wpt></gpx>"#)
            let first = try storage.importFile(content, restoringDeleted: false, in: owner)
            XCTAssertEqual(first.result.importedPlaces, 2)
            XCTAssertTrue(try storage.importFile(content, restoringDeleted: false, in: owner).result.alreadyImported)
            let id = try XCTUnwrap(first.inventory.places.first?.id)
            _ = try storage.delete(.place(id), in: owner)
            XCTAssertThrowsError(try storage.importFile(content, restoringDeleted: false, in: owner)) {
                XCTAssertEqual($0 as? SavedMapError, .restoreConfirmationRequired)
            }
            XCTAssertEqual(try storage.inventory(in: owner).places.map(\.name), ["Two"])
            XCTAssertEqual(try storage.importFile(content, restoringDeleted: false, in: other).result.importedPlaces, 2)
            XCTAssertEqual(try storage.importFile(content, restoringDeleted: true, in: owner).result.importedPlaces, 1)
            XCTAssertTrue(try storage.importFile(content, restoringDeleted: false, in: owner).result.alreadyImported)
        }
    }

    func testLegacyMigrationRunsOnceAndKeepsSummariesWithoutSyntheticTripGeometry() throws {
        try withDirectory { directory in
            let guest = try scope(SavedMapScope.guest)
            let owner = try scope(accountA)
            let storage = SavedMapStore(directory: directory)
            let place = SavedPlaceRecord(id: "older-place", title: "Legacy title", subtitle: "Legacy subtitle",
                                         latitude: -25, longitude: -48, stationId: "old-station-id")
            let trip = SavedTripRecord(id: "older-trip", title: "Summary", originLabel: "A", destinationLabel: "B", distanceKm: 3)
            let inventory = try storage.migrateLegacy([place], trips: [trip], inGuestScope: guest)
            XCTAssertEqual(inventory.legacyPlaces, [place])
            XCTAssertEqual(inventory.legacyTrips, [trip])
            XCTAssertTrue(inventory.hasStation("old-station-id"))
            XCTAssertTrue(try storage.inventory(in: owner).legacyPlaces.isEmpty)
            XCTAssertThrowsError(try storage.migrateLegacy([place], trips: [trip], inGuestScope: owner))
            let file = try storage.export(.everything, as: .gpx, unnamedPlace: "Imported place", in: guest)
            let exported = try gpx(String(decoding: file, as: UTF8.self))
            XCTAssertEqual(exported.places.first?.name, place.title)
            XCTAssertEqual(exported.places.first?.sourceId, place.stationId)
            XCTAssertTrue(exported.trips.isEmpty)
            _ = try storage.delete(.legacyPlace(place.id), in: guest)
            let retry = try storage.migrateLegacy([place], trips: [trip], inGuestScope: guest)
            XCTAssertTrue(retry.legacyPlaces.isEmpty)
            XCTAssertEqual(retry.legacyTrips, [trip])
            XCTAssertThrowsError(try storage.importFile(exported, restoringDeleted: false, in: guest)) {
                XCTAssertEqual($0 as? SavedMapError, .restoreConfirmationRequired)
            }
        }
    }

    func testQuotaFailureLeavesPreviousInventoryAndImportDigestUntouched() throws {
        try withDirectory { directory in
            let owner = try scope(accountA)
            let storage = SavedMapStore(directory: directory)
            let full = try gpx("<gpx>" + String(repeating: #"<wpt lat="1" lon="2"/>"#, count: SavedMapBounds.places) + "</gpx>")
            let extra = try gpx(#"<gpx><wpt lat="3" lon="4"><name>Extra</name></wpt></gpx>"#)
            let ready = try storage.importFile(full, restoringDeleted: false, in: owner)
            XCTAssertEqual(ready.inventory.places.count, SavedMapBounds.places)
            XCTAssertThrowsError(try storage.importFile(extra, restoringDeleted: false, in: owner)) {
                XCTAssertEqual($0 as? SavedMapError, .placeQuota)
            }
            let saved = try storage.inventory(in: owner)
            XCTAssertEqual(saved, ready.inventory)
            let first = try XCTUnwrap(saved.places.first?.id)
            _ = try storage.delete(.place(first), in: owner)
            XCTAssertEqual(try storage.importFile(extra, restoringDeleted: false, in: owner).result.importedPlaces, 1)
        }
    }

    func testRoutePlanKeepsOnlyItsPointsAndRoadsToAvoid() throws {
        try withDirectory { directory in
            let owner = try scope(accountA)
            let storage = SavedMapStore(directory: directory)
            let points = try [1.0, 2.0, 3.0].map { try SavedGeoPoint(latitude: $0, longitude: $0) }
            let saved = try storage.addRoutePlan(
                name: "  Casa → Trabalho ", points: points, avoid: ["TOLL"], nowMillis: 7, in: owner
            )
            let plan = try XCTUnwrap(saved.trips.first)
            XCTAssertEqual(plan.kind, .routePlan)
            XCTAssertEqual(plan.name, "Casa → Trabalho")
            XCTAssertEqual(plan.points.map(\.point), points)
            XCTAssertEqual(plan.avoid, ["TOLL"])
            XCTAssertEqual(plan.createdAtMillis, 7)
            for invalid in [[points[0]], [points[0], points[0]]] {
                XCTAssertThrowsError(try storage.addRoutePlan(name: "x", points: invalid, avoid: [], nowMillis: 8, in: owner))
            }
            XCTAssertThrowsError(try storage.addRoutePlan(name: "x", points: points, avoid: ["SNOW"], nowMillis: 8, in: owner))
            XCTAssertEqual(try storage.inventory(in: owner), saved)
            XCTAssertTrue(try storage.inventory(in: scope(accountB)).trips.isEmpty)
        }
    }

    func testRecordingSurvivesAClosedAppAndWaitsForADecision() throws {
        try withDirectory { directory in
            let owner = try scope(accountA)
            let storage = SavedMapStore(directory: directory)
            XCTAssertNil(try storage.recording(in: owner))
            let started = try XCTUnwrap(try storage.beginRecording(name: "Viagem", nowMillis: 5, in: owner))
            let first = try SavedMapTripPoint(point: SavedGeoPoint(latitude: 1, longitude: 2), elevationCm: -30, timeMillis: 6)
            let second = try SavedMapTripPoint(point: SavedGeoPoint(latitude: 3, longitude: 4))
            try storage.appendRecording(first, in: owner)
            try storage.appendRecording(second, in: owner)

            let reopened = SavedMapStore(directory: directory)
            XCTAssertEqual(try reopened.recording(in: owner)?.points, [first, second])
            XCTAssertNil(try reopened.recording(in: scope(accountB)))
            XCTAssertNil(try reopened.beginRecording(name: "Outra", nowMillis: 9, in: owner))
            let finished = try reopened.finishRecording(save: true, in: owner)
            XCTAssertTrue(finished.saved)
            let trip = try XCTUnwrap(finished.inventory.trips.first)
            XCTAssertEqual(trip.id, started.id)
            XCTAssertEqual(trip.kind, .recordedTrack)
            XCTAssertEqual(trip.points, [first, second])
            XCTAssertEqual(trip.createdAtMillis, 5)
            XCTAssertNil(try reopened.recording(in: owner))
            XCTAssertFalse(try reopened.finishRecording(save: true, in: owner).saved)
        }
    }

    func testDiscardedEmptyOrErasedRecordingLeavesNoTrip() throws {
        try withDirectory { directory in
            let owner = try scope(accountA)
            let storage = SavedMapStore(directory: directory)
            let point = try SavedMapTripPoint(point: SavedGeoPoint(latitude: 1, longitude: 2))
            _ = try storage.beginRecording(name: "Vazia", nowMillis: 1, in: owner)
            XCTAssertFalse(try storage.finishRecording(save: true, in: owner).saved)
            _ = try storage.beginRecording(name: "Descartada", nowMillis: 2, in: owner)
            try storage.appendRecording(point, in: owner)
            XCTAssertTrue(try storage.finishRecording(save: false, in: owner).inventory.trips.isEmpty)
            _ = try storage.beginRecording(name: "Apagada", nowMillis: 3, in: owner)
            try storage.erase(owner)
            XCTAssertNil(try storage.recording(in: owner))
            XCTAssertThrowsError(try storage.appendRecording(point, in: owner))
        }
    }

    func testRecordingFileIgnoresALineCutShort() throws {
        let point = try SavedMapTripPoint(point: SavedGeoPoint(latitude: -1.5, longitude: 2), elevationCm: 10, timeMillis: 20)
        let recording = SavedTrackRecording(id: accountA, name: "Viagem\ncom linha", startedAtMillis: 5, points: [point])
        let whole = try recording.header() + SavedTrackRecording.line(point)
        XCTAssertEqual(try SavedTrackRecording(file: whole), recording)
        XCTAssertEqual(try SavedTrackRecording(file: whole + Data("-1500000,200".utf8)), recording)
        XCTAssertThrowsError(try SavedTrackRecording(file: Data()))
    }

    func testRecordingKeepsOnlyPointsTenMetresApart() throws {
        let time = Date(timeIntervalSince1970: 1_700_000_000)
        func fix(_ latitude: Double, accuracy: Double = 10) -> NavigationGuidanceFix? {
            NavigationGuidanceFix(point: EvRoutePoint(latitude: latitude, longitude: 0), accuracyMeters: accuracy,
                                  timestamp: time, receivedAt: time, receivedUptimeNanos: 1_000)
        }
        XCTAssertNil(fix(0, accuracy: 51))
        let start = try XCTUnwrap(SavedTrackPolicy.point(from: XCTUnwrap(fix(0)), altitudeMeters: 12.345, previous: nil))
        XCTAssertEqual(start.elevationCm, 1_234)
        XCTAssertEqual(start.timeMillis, 1_700_000_000_000)
        XCTAssertNil(SavedTrackPolicy.point(from: try XCTUnwrap(fix(0.00008)), altitudeMeters: nil, previous: start))
        let next = SavedTrackPolicy.point(from: try XCTUnwrap(fix(0.0001)), altitudeMeters: Double.nan, previous: start)
        XCTAssertEqual(next?.point.latitudeMicro, 100)
        XCTAssertNil(next?.elevationCm)
    }

    func testGuidanceIsPrivateAfterRelaunchAndErasedSeparatelyFromSavedRoutes() throws {
        try withDirectory { directory in
            let owner = try scope(accountA)
            let guest = try scope(SavedMapScope.guest)
            let plan = try recoveryRequest()
            let store = SavedMapStore(directory: directory)
            try store.setGuidance(plan, in: owner)
            let reopened = SavedMapStore(directory: directory)
            XCTAssertEqual(try reopened.guidance(in: owner), plan)
            XCTAssertTrue(try reopened.inventory(in: owner).trips.isEmpty)
            XCTAssertThrowsError(try reopened.export(.everything, as: .gpx, unnamedPlace: "Empty", in: owner))
            for other in [guest, try scope(accountB), try scope(accountA, origin: "https://different.example")] {
                XCTAssertNil(try reopened.guidance(in: other))
            }
            try reopened.setGuidance(plan, in: guest)
            try reopened.setGuidance(nil, in: owner)
            XCTAssertNil(try store.guidance(in: owner))
            XCTAssertEqual(try store.guidance(in: guest), plan)
            try store.erase(guest)
            XCTAssertNil(try reopened.guidance(in: guest))
        }
    }

    func testANewPersonalTripReplacesTheOlderPlanAndACompanyTripLeavesItAlone() throws {
        try withDirectory { directory in
            let owner = try scope(accountA)
            let store = SavedMapStore(directory: directory)
            let older = try recoveryRequest("Older trip")
            let next = try recoveryRequest("Next trip")

            func starts(_ plan: GuidanceRecovery?, company: Bool = false) throws -> GuidanceRecovery? {
                let offered = try store.replaceGuidance(with: plan, companyTrip: company, in: owner)
                XCTAssertEqual(try SavedMapStore(directory: directory).guidance(in: owner), offered)
                return offered
            }
            func ends(company: Bool = false) throws -> GuidanceRecovery? { try starts(nil, company: company) }

            XCTAssertEqual(try starts(older), older)
            XCTAssertEqual(try starts(nil, company: true), older)
            XCTAssertEqual(try ends(company: true), older)
            XCTAssertEqual(try starts(next, company: true), older, "A company trip never saves its own plan.")

            XCTAssertNil(try starts(nil), "A handoff from Home is personal, replaces the older trip and is not saved.")
            XCTAssertNil(try ends())

            XCTAssertEqual(try starts(older), older)
            XCTAssertEqual(try starts(next), next)
            XCTAssertNil(try ends())
            XCTAssertNil(try ends(company: true))
        }
    }

    func testGuidanceRejectsCopiedTruncatedAndUnwritableFiles() throws {
        try withDirectory { directory in
            let store = SavedMapStore(directory: directory)
            let owner = try scope(accountA)
            let other = try scope(accountB)
            try store.setGuidance(recoveryRequest(), in: owner)
            let first = directory.appendingPathComponent(owner.fileKey + ".guidance")
            let second = directory.appendingPathComponent(other.fileKey + ".guidance")
            try FileManager.default.copyItem(at: first, to: second)
            XCTAssertThrowsError(try store.guidance(in: other))
            try Data([1, 2]).write(to: first)
            XCTAssertThrowsError(try store.guidance(in: owner))
            try store.setGuidance(nil, in: owner)
            XCTAssertNil(try store.guidance(in: owner))
        }
        try withDirectory { directory in
            try Data().write(to: directory)
            let store = SavedMapStore(directory: directory)
            XCTAssertThrowsError(try store.setGuidance(recoveryRequest(), in: scope(accountA)))
        }
    }

    func testConcurrentGuidanceReadsObserveOnlyCommittedPlans() throws {
        try withDirectory { directory in
            let store = SavedMapStore(directory: directory)
            let owner = try scope(accountA)
            let plan = try recoveryRequest()
            try store.setGuidance(plan, in: owner)
            DispatchQueue.concurrentPerform(iterations: 40) { iteration in
                do {
                    if iteration.isMultiple(of: 2) {
                        try store.setGuidance(plan, in: owner)
                    } else {
                        XCTAssertEqual(try store.guidance(in: owner), plan)
                    }
                } catch {
                    XCTFail("A parallel read or write failed")
                }
            }
            try store.setGuidance(nil, in: owner)
            XCTAssertNil(try store.guidance(in: owner))
        }
    }

    private func recoveryRequest(_ label: String = "Place") throws -> GuidanceRecovery {
        try XCTUnwrap(GuidanceRecovery(
            manualOrigin: nil, stops: [], destination: EvRoutePoint(latitude: 1, longitude: 1, label: label),
            avoidsTolls: false, avoidsMotorways: true, approximateEntrance: false, unsupportedRoads: false, company: false
        ))
    }

    private func withDirectory(_ body: (URL) throws -> Void) throws {
        let root = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString, isDirectory: true)
        defer { try? FileManager.default.removeItem(at: root) }
        try body(root)
    }

    private func scope(_ user: String, origin: String? = nil) throws -> SavedMapScope {
        try XCTUnwrap(SavedMapScope(owner: user, origin: origin ?? self.origin))
    }

    private func gpx(_ value: String) throws -> SavedMapFileContent {
        try SavedMapFile.parse(Data(value.utf8), nowMillis: 1000, unnamedPlace: "Imported place", unnamedTrip: "Imported trip")
    }
}
