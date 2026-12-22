import Foundation
import XCTest
@testable import AnpFuelCore

final class EnterpriseTrackingSamplerTests: XCTestCase {
    private typealias S = EnterpriseTrackingSession
    private typealias Buffer = EnterpriseTrackingSampler
    private let epoch: Int64 = 1_794_736_800_000
    private let scope = "9b000000-0000-4000-8000-000000000001"
    private let tripId = "9b000000-0000-4000-8000-000000000021"
    private let owner = "9b000000-0000-4000-8000-000000000031"
    private let sessionId = "9b000000-0000-4000-8000-000000000011"

    private func facts(_ state: S.TripState = .inProgress) throws -> S.Trip {
        try S.Trip(reference: S.Reference(organization: scope, id: tripId), driver: S.Reference(organization: scope, id: owner), state: state)
    }

    private func start(_ permission: S.Permission = .precise) throws -> S {
        let trip = try facts()
        let at = EnterpriseValues.formatInstant(epochMillis: epoch)
        let initial = try S.open(scope: scope, session: S.Reference(organization: scope, id: sessionId), trip: trip,
                                 author: trip.driver, origin: .tripScreen, policy: .optional, at: at, existing: nil)
        return try initial.request(resume: false, scope: scope, trip: trip, author: trip.driver, origin: .tripScreen,
                                   permission: permission, visible: true, at: at)
    }

    private func sample(_ buffer: inout Buffer, _ session: S, at millis: Int64, age: Int64 = 0,
                        latitude: Double = -15.6, east: Double = 0, accuracy: Double? = 8, speed: Double? = 14,
                        bearing: Double? = 270, mock: Bool = false, economy: Bool = false,
                        grant: S.Permission = .precise, visible: Bool = true, state: S.TripState = .inProgress) throws -> Buffer.Outcome {
        let report = Buffer.Observation(latitude: latitude, longitude: -56.1 + east / 108_000,
                                        accuracy: accuracy, speed: speed, bearing: bearing, mock: mock,
                                        elapsedMillis: 100_000 + millis - age)
        XCTAssertEqual(String(describing: report), "Observation(redacted)")
        return try buffer.observe(session: session, scope: scope, trip: facts(state), granted: grant, visible: visible,
                                  observation: report, economy: economy, nowElapsed: 100_000 + millis, nowWall: epoch + millis)
    }

    func testFilterAndMonotonicAgeWithoutPersonalOrInactiveInput() throws {
        let session = try start()
        var buffer = try Buffer(session: session, bootId: "boot-1")
        XCTAssertEqual(try sample(&buffer, session, at: 1, grant: .denied), .ignored)
        XCTAssertEqual(try sample(&buffer, session, at: 1, visible: false), .ignored)
        XCTAssertEqual(try sample(&buffer, session, at: 1, state: .paused), .ignored)
        XCTAssertEqual(try sample(&buffer, start(.denied), at: 1), .ignored)
        XCTAssertEqual(try sample(&buffer, session, at: 1, latitude: .nan), .ignored)
        XCTAssertEqual(try sample(&buffer, session, at: 1, latitude: 91), .ignored)
        XCTAssertEqual(try sample(&buffer, session, at: 1, mock: true), .dropped)
        XCTAssertEqual(try sample(&buffer, session, at: 1, age: 2), .dropped)
        XCTAssertEqual(try sample(&buffer, session, at: 20_000, age: 15_001), .dropped)
        XCTAssertEqual(try sample(&buffer, session, at: 20_000, age: -1), .dropped)
        XCTAssertEqual(try sample(&buffer, session, at: 20_000, accuracy: nil), .dropped)
        XCTAssertEqual(try sample(&buffer, session, at: 20_000, accuracy: 50.5), .dropped)
        XCTAssertTrue(buffer.pending.isEmpty)
        XCTAssertEqual(try sample(&buffer, session, at: 30_000, age: 2_500, accuracy: 7.1, speed: 13.89, bearing: 359.7), .recorded)
        let fix = try XCTUnwrap(buffer.pending.first)
        XCTAssertEqual(fix.at, epoch + 27_500)
        XCTAssertEqual(fix.elapsed, 127_500)
        XCTAssertEqual(fix.accuracy, 8)
        XCTAssertEqual(fix.speed, 1_389)
        XCTAssertEqual(fix.bearing, 0)
        XCTAssertFalse(String(describing: buffer).contains(owner))
        XCTAssertFalse(String(describing: fix).contains(String(fix.latE7)))
        XCTAssertEqual(try sample(&buffer, session, at: 27_500), .ignored)
        XCTAssertEqual(try sample(&buffer, session, at: 37_500, east: 2_000), .dropped)
        XCTAssertEqual(buffer.dropped, EnterpriseTrackingBatch.Dropped(accuracy: 2, stale: 3, jump: 1, mock: 1))
    }

    func testTurnAcrossNorthEconomyDistanceAndCoarseLimit() throws {
        let session = try start()
        var b = try Buffer(session: session, bootId: "boot-1")
        XCTAssertEqual(try sample(&b, session, at: 0, bearing: 350), .recorded)
        XCTAssertEqual(try sample(&b, session, at: 4_999, bearing: 20), .accepted)
        XCTAssertEqual(try sample(&b, session, at: 5_000, bearing: 20), .recorded)
        XCTAssertEqual(try sample(&b, session, at: 10_000, bearing: 355), .accepted)
        XCTAssertEqual(try sample(&b, session, at: 15_000, bearing: 355), .recorded)
        XCTAssertEqual(try sample(&b, session, at: 30_000, economy: true), .accepted)
        XCTAssertEqual(try sample(&b, session, at: 45_000, economy: true), .recorded)
        XCTAssertEqual(try sample(&b, session, at: 50_000, east: 30, speed: 0), .accepted)
        XCTAssertEqual(try sample(&b, session, at: 55_000, east: 60, speed: nil), .recorded)
        XCTAssertEqual(try sample(&b, session, at: 70_000, accuracy: 1_500, grant: .approximate), .accepted)
        XCTAssertEqual(try sample(&b, session, at: 175_000, accuracy: 1_500, grant: .approximate), .recorded)
        XCTAssertTrue(try XCTUnwrap(b.pending.last).coarse)
        let coarse = try start(.approximate)
        var c = try Buffer(session: coarse, bootId: "boot-2")
        XCTAssertEqual(try sample(&c, coarse, at: 0), .recorded)
        XCTAssertEqual(try sample(&c, coarse, at: 30_000), .accepted)
        XCTAssertTrue(try XCTUnwrap(c.pending.first).coarse)
    }

    func testOldestPrefixStaysUntilItsExactEnvelopeCanBeSaved() throws {
        let session = try start()
        var b = try Buffer(session: session, bootId: "boot-1")
        for index in 0...2_000 {
            let outcome = try sample(&b, session, at: Int64(index) * 10_000)
            if index < 2_000 { XCTAssertEqual(outcome, .recorded) } else { XCTAssertEqual(outcome, .overflow) }
        }
        XCTAssertEqual(b.pending.count, 2_000)
        XCTAssertEqual(b.overflow, 1)
        XCTAssertEqual(b.nextRun.count, 200)
        let before = b
        let partition = try XCTUnwrap(EnterprisePartition(accountId: "9b000000-0000-4000-8000-000000000002",
                                                           origin: "https://api.example.invalid", organizationId: scope))
        let utc = try XCTUnwrap(TimeZone(secondsFromGMT: 0))
        let dependency = "9b000000-0000-4000-8000-000000000055"
        func envelope(_ offset: Int64 = 0, member: String? = nil) -> EnterpriseEnvelope {
            EnterpriseEnvelope(partition: partition, membershipId: member ?? owner,
                               enrollmentId: "9b000000-0000-4000-8000-000000000032",
                               operationId: "9b000000-0000-4000-8000-000000000033",
                               declared: .at(epochMillis: epoch + offset, zone: utc))
        }
        XCTAssertThrowsError(try b.preparing(envelope: envelope(1), dependency: dependency))
        XCTAssertThrowsError(try b.preparing(envelope: envelope(member: tripId), dependency: dependency))
        XCTAssertThrowsError(try b.preparing(envelope: envelope(), dependency: envelope().operationId))
        XCTAssertEqual(b, before)
        let proposed = try b.preparing(envelope: envelope(), dependency: dependency)
        let batch = try EnterpriseTrackingBatch.read(proposed.operation.canonical, envelope: envelope())
        XCTAssertEqual(batch.fixes.count, 200)
        XCTAssertEqual(batch.sequence, 1)
        XCTAssertEqual(batch.dependsOn, [dependency])
        XCTAssertEqual(proposed.updated.pending.count, 1_800)
        XCTAssertEqual(proposed.updated.nextSequence, 2)
        XCTAssertEqual(b, before, "No local change before a successful atomic save")
    }

    func testGapsAndBatchBoundariesNeverInventPoints() throws {
        let session = try start()
        var b = try Buffer(session: session, bootId: "boot-1")
        XCTAssertEqual(try sample(&b, session, at: 0), .recorded)
        XCTAssertFalse(b.due(now: epoch + 59_999, force: false))
        XCTAssertTrue(b.due(now: epoch + 60_000, force: false))
        XCTAssertEqual(try sample(&b, session, at: 20_000, mock: true), .dropped)
        b.tick(now: epoch + 180_000, enabled: true, periodStart: epoch)
        XCTAssertTrue(b.gaps.isEmpty)
        b.tick(now: epoch + 180_001, enabled: true, periodStart: epoch)
        XCTAssertEqual(b.gaps.last?.reason, .mockLocation)
        XCTAssertEqual(try sample(&b, session, at: 185_000), .recorded)
        XCTAssertEqual(b.gaps.first?.end, epoch + 185_000)
        b.tick(now: epoch + 186_000, enabled: false, periodStart: epoch)
        XCTAssertEqual(b.gaps.last?.reason, .providerDisabled)
        b.close(at: epoch + 190_000)
        XCTAssertEqual(b.gaps.last?.end, epoch + 190_000)
        XCTAssertEqual(b.pending.count, 2)
        XCTAssertEqual(b.nextRun.count, 1)
        XCTAssertEqual(b.recorded, 2)
    }
}
