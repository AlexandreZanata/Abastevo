import Foundation
import XCTest
@testable import AnpFuelCore

final class EnterpriseTrackingJournalTests: XCTestCase {
    typealias S = EnterpriseTrackingSession
    private let epoch: Int64 = 1_794_736_800_000

    private func id(_ n: Int) -> String { String(format: "9b000000-0000-4000-8000-%012d", n) }

    private func trip() -> EnterpriseTripRecord {
        EnterpriseTripRecord(id: id(1), assetId: id(2), assetLabel: "Sample", startOperationId: id(3),
                             startedAtMillis: epoch, startMeterId: nil, authorMembershipId: id(4))
    }

    private func envelope(_ number: Int, enrollment: Int = 5, offset: Int64 = 0) throws -> EnterpriseEnvelope {
        let partition = try XCTUnwrap(EnterprisePartition(accountId: id(6), origin: "https://api.example.invalid", organizationId: id(7)))
        return EnterpriseEnvelope(partition: partition, membershipId: id(4), enrollmentId: id(enrollment), operationId: id(number),
                                  declared: .at(epochMillis: epoch + offset, zone: TimeZone(identifier: "UTC") ?? .current))
    }

    private func policy() throws -> EnterpriseTrackingPolicy {
        let raw = #"{"revision":1,"policy":"EXPECTED","notice_version":"sample","notice_in_force_at":"2026-11-01T12:00:00Z","data_mode":"SYNTHETIC"}"#
        return try EnterpriseTrackingPolicy.parse(Data(raw.utf8), readAtMillis: epoch - 1, membershipId: id(4), enrollmentId: id(5))
    }

    private func command(_ env: EnterpriseEnvelope, _ kind: String, _ deps: [Int], cause: String? = nil,
                         origin: String = "TRIP_SCREEN", permission: String = "PRECISE") throws -> EnterpriseSealedOperation {
        var payload: [String: EnterpriseJson] = ["trip_id": .text(id(1))]
        if let cause { payload["cause"] = .text(cause) }
        else {
            payload["origin"] = .text(origin)
            payload["permission"] = .text(permission)
            payload["notification_visible"] = .bool(true)
        }
        return try EnterpriseTrackingOperation.seal(envelope: env, type: "gps.session." + kind, sessionId: id(8),
                                                    dependsOn: deps.map(id), payload: payload)
    }

    private func history(_ trip: EnterpriseTripRecord) throws -> S {
        let env = try envelope(10)
        return try XCTUnwrap(trip.trackingHistory(partition: env.partition, membershipId: env.membershipId, enrollmentId: env.enrollmentId))
    }

    func testProtectedTripHistoryReplaysAttemptsAndInterruptionsAfterReopen() throws {
        var record = trip()
        let env = try envelope(10)
        try record.recordTracking(command(env, "start", [3], permission: "NONE"), envelope: env, policy: policy())
        XCTAssertEqual(try history(record).state, .notStarted)
        let start = try envelope(11, offset: 10)
        try record.recordTracking(command(start, "start", [10]), envelope: start, policy: policy())
        let stop = try envelope(12, offset: 20)
        try record.recordTracking(command(stop, "interrupt", [11], cause: "PERMISSION_REVOKED"), envelope: stop, policy: nil)
        let attempt = try envelope(13, offset: 25)
        try record.recordTracking(command(attempt, "resume", [12], permission: "NONE"), envelope: attempt, policy: policy())
        let resume = try envelope(14, offset: 30)
        try record.recordTracking(command(resume, "resume", [13], permission: "APPROXIMATE"), envelope: resume, policy: policy())
        record.finishOperationId = id(20)
        record.finishedAtMillis = epoch + 40
        let finish = try envelope(15, offset: 40)
        try record.recordTracking(command(finish, "end", [20, 14], cause: "TRIP_COMPLETED"), envelope: finish, policy: nil)
        let data = try JSONEncoder().encode(record)
        let copy = try JSONDecoder().decode(EnterpriseTripRecord.self, from: data)
        XCTAssertEqual(copy, record)
        let session = try history(copy)
        XCTAssertEqual(session.state, .ended)
        XCTAssertTrue(session.coarse)
        XCTAssertEqual(session.periods.count, 2)
        XCTAssertEqual(session.interruptions.count, 1)
        XCTAssertEqual(session.interruptions.first?.cause, .permissionRevoked)
        XCTAssertEqual(session.interruptions.first?.at, stop.declared.occurredAt)
        XCTAssertEqual(session.interruptions.first?.end, resume.declared.occurredAt)
        XCTAssertNil(copy.trackingHistory(partition: env.partition, membershipId: id(7), enrollmentId: id(5)))
        XCTAssertNil(copy.trackingHistory(partition: env.partition, membershipId: id(4), enrollmentId: id(9)))
        let other = try XCTUnwrap(EnterprisePartition(accountId: id(6), origin: "https://other.example.invalid", organizationId: id(7)))
        XCTAssertNil(copy.trackingHistory(partition: other, membershipId: id(4), enrollmentId: id(5)))
        XCTAssertFalse(String(describing: try XCTUnwrap(copy.trackingJournal)).contains(id(1)))
    }

    func testBadDependencyOrPolicyNeverUpdatesHistory() throws {
        var record = trip()
        let env = try envelope(10)
        let start = try command(env, "start", [3])
        XCTAssertThrowsError(try record.recordTracking(start, envelope: env, policy: nil))
        XCTAssertThrowsError(try record.recordTracking(start, envelope: envelope(10, enrollment: 9), policy: policy()))
        XCTAssertThrowsError(try record.recordTracking(command(env, "start", [6]), envelope: env, policy: policy()))
        XCTAssertThrowsError(try record.recordTracking(command(env, "start", [3], origin: "BOOT"), envelope: env, policy: policy()))
        XCTAssertThrowsError(try record.recordTracking(command(env, "start", [3], origin: "PERSONAL"), envelope: env, policy: policy()))
        XCTAssertNil(record.trackingJournal)
        try record.recordTracking(start, envelope: env, policy: policy())
        record.lifecycle = [EnterpriseTripLifecycleFact(action: .pause, operationId: id(25), declaredAtMillis: epoch + 100)]
        let pause = try envelope(11, offset: 100)
        XCTAssertThrowsError(try record.recordTracking(command(pause, "suspend", [10], cause: "TRIP_PAUSED"), envelope: pause, policy: nil))
        try record.recordTracking(command(pause, "suspend", [25, 10], cause: "TRIP_PAUSED"), envelope: pause, policy: nil)
        XCTAssertEqual(try history(record).state, .suspended)
        record.finishOperationId = id(20)
        record.finishedAtMillis = epoch + 200
        let before = record
        let stale = try envelope(12, offset: 199)
        XCTAssertThrowsError(try record.recordTracking(command(stale, "end", [20, 11], cause: "TRIP_COMPLETED"), envelope: stale, policy: nil))
        XCTAssertEqual(record, before)
    }
}
