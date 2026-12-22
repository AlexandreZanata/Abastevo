import Foundation
import XCTest
@testable import AnpFuelCore

extension EnterpriseTrackingDeliveryTests {
    private func running() throws -> Snapshot {
        var held = try fixture()
        EnterpriseQueue.apply([ack(held.queue[0])], to: &held, nowMillis: epoch)
        try held.queueTracking(start, tripId: id(1), envelope: envelope(11), summary: "Start")
        return held
    }

    @discardableResult
    private func report(_ held: inout Snapshot, _ run: EnterpriseTrackingRun, _ offset: Int64,
                        boot: String = "boot.1", granted: EnterpriseTrackingSession.Permission = .precise,
                        visible: Bool = true, age: Int64 = 0) throws -> EnterpriseTrackingSampler.Outcome {
        let elapsed = 1_000_000 + offset
        let point = EnterpriseTrackingSampler.Observation(latitude: -15.6, longitude: -56.1, accuracy: 12, speed: 14,
                                                           bearing: 42, mock: false, elapsedMillis: elapsed - age)
        return try held.sampleTracking(run: run, bootId: boot, report: point, nowElapsed: elapsed, nowWall: epoch + offset,
                                       granted: granted, visible: visible, economy: false, summary: "Sample")
    }

    func testProtectedRestartAndBatchSaveKeepExactlyOneCopyAndWaitForOpening() throws {
        let directory = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString, isDirectory: true)
        defer { try? FileManager.default.removeItem(at: directory) }
        let store = EnterprisePartitionStore(directory: directory)
        var held = try running()
        let run = try XCTUnwrap(held.trackingRun(tripId: id(1)))
        XCTAssertFalse(String(describing: run).contains(id(1)))
        for index in 0...5 { XCTAssertEqual(try report(&held, run, Int64(index) * 10_000), .recorded) }
        XCTAssertTrue(store.save(held))
        var proposed = try XCTUnwrap(store.load(held.partition))
        XCTAssertEqual(proposed, held)
        XCTAssertEqual(proposed.trackingBufferStats(tripId: id(1))?.pending, 6)
        XCTAssertNil(try proposed.sealTracking(tripId: id(1), now: epoch + 59_999, force: false, summary: "Positions"))
        let item = try XCTUnwrap(proposed.sealTracking(tripId: id(1), now: epoch + 60_000, force: false, summary: "Positions"))
        XCTAssertEqual(item.kind, .trackingBatch)
        XCTAssertEqual(proposed.trackingBufferStats(tripId: id(1))?.pending, 0)
        XCTAssertEqual(held.trackingBufferStats(tripId: id(1))?.pending, 6)
        XCTAssertEqual(due(proposed), [id(11)])
        let expected = EnterpriseEnvelope(partition: held.partition, membershipId: id(4), enrollmentId: id(5), operationId: item.id,
                                          declared: .at(epochMillis: epoch, zone: .current))
        let decoded = try EnterpriseTrackingBatch.read(item.operation.canonical, envelope: expected)
        XCTAssertEqual(decoded.sequence, 1)
        XCTAssertEqual(decoded.dependsOn, [id(11)])
        XCTAssertEqual(decoded.fixes.map(\.offsetMillis), [0, 10_000, 20_000, 30_000, 40_000, 50_000])
        XCTAssertFalse(store.save(proposed, replacing: proposed))
        XCTAssertEqual(store.load(held.partition), held)
        XCTAssertTrue(store.save(proposed, replacing: held))
        var reopened = try XCTUnwrap(store.load(held.partition))
        XCTAssertNil(try reopened.sealTracking(tripId: id(1), now: epoch + 60_001, force: true, summary: "Repeat"))
        let first = try XCTUnwrap(held.queue.first { $0.id == id(11) })
        EnterpriseQueue.apply([ack(first)], to: &reopened, nowMillis: epoch + 61_000)
        XCTAssertEqual(due(reopened), [item.id])
        EnterpriseQueue.apply([ack(item)], to: &reopened, nowMillis: epoch + 62_000)
        XCTAssertEqual(reopened.trackingBufferStats(tripId: id(1))?.acceptedBatches, 1)
        EnterpriseQueue.dismiss(id: item.id, in: &reopened)
        XCTAssertEqual(reopened.trackingBufferStats(tripId: id(1))?.pending, 0)
        XCTAssertTrue(due(reopened).isEmpty)
    }

    func testNoBridgingAcrossFailedFlushAndResumeAndOldCallbackIsRejected() throws {
        var held = try running()
        let run = try XCTUnwrap(held.trackingRun(tripId: id(1)))
        try report(&held, run, 0)
        try report(&held, run, 10_000)
        try held.queueTracking(.event(.interrupt, .stoppedByDriver), tripId: id(1), envelope: envelope(12, offset: 11_000),
                               summary: "Stop")
        XCTAssertNil(held.trackingRun(tripId: id(1)))
        let resumePrecise = Command.action(resume: true, origin: .tripScreen, permission: .precise, visible: true)
        try held.queueTracking(resumePrecise, tripId: id(1), envelope: envelope(13, offset: 12_000), summary: "Resume")
        let next = try XCTUnwrap(held.trackingRun(tripId: id(1)))
        XCTAssertNotEqual(next, run)
        let original = held
        XCTAssertThrowsError(try report(&held, run, 15_000))
        XCTAssertEqual(held, original)
        XCTAssertEqual(try report(&held, next, 13_000), .recorded)
        let first = try XCTUnwrap(held.sealTracking(tripId: id(1), now: epoch + 20_000, force: true, summary: "First"))
        XCTAssertEqual(held.trackingBufferStats(tripId: id(1))?.pending, 1)
        let second = try XCTUnwrap(held.sealTracking(tripId: id(1), now: epoch + 20_000, force: true, summary: "Second"))
        let one = try EnterpriseTrackingWire.read(first.operation.canonical)
        let two = try EnterpriseTrackingWire.read(second.operation.canonical)
        XCTAssertEqual(one.dependsOn, [id(11)])
        XCTAssertEqual(two.dependsOn, [id(13)])
        XCTAssertEqual(two.payload["seq"], .int(2))
        EnterpriseQueue.apply(held.trackingRecords(tripId: id(1)).map { ack($0) }, to: &held, nowMillis: epoch + 21_000)
        XCTAssertEqual(due(held), [first.id])
        EnterpriseQueue.apply([ack(first)], to: &held, nowMillis: epoch + 22_000)
        XCTAssertEqual(due(held), [second.id])
    }

    func testApproximatePermissionIsRecordedBeforePointAndCannotUpgradeItself() throws {
        var held = try running()
        let run = try XCTUnwrap(held.trackingRun(tripId: id(1)))
        XCTAssertEqual(try report(&held, run, 5_000, granted: .approximate, age: 1_000), .recorded)
        XCTAssertEqual(try report(&held, run, 15_000, granted: .precise), .accepted)
        let trip = try XCTUnwrap(held.trips.first)
        let session = try XCTUnwrap(trip.trackingHistory(partition: held.partition, membershipId: id(4), enrollmentId: id(5)))
        XCTAssertEqual(session.precision, .approximate)
        XCTAssertEqual(session.history.last?.cause, .precisionReduced)
        XCTAssertEqual(session.history.last?.at, EnterpriseValues.formatInstant(epochMillis: epoch + 4_000))
        XCTAssertEqual(held.trackingRun(tripId: id(1)), run)
        let item = try XCTUnwrap(held.sealTracking(tripId: id(1), now: epoch + 15_001, force: true, summary: "Approximate"))
        let fields = try EnterpriseTrackingWire.read(item.operation.canonical)
        XCTAssertEqual(fields.dependsOn, [id(11)])
        XCTAssertEqual(fields.payload["fixes"]?.arrayValue?.first?.arrayValue?.last, .int(1))
        XCTAssertEqual(held.trackingBufferStats(tripId: id(1))?.pending, 0)
    }

    func testBootChangeRefusalOrRebindingCannotConsumePendingFix() throws {
        var held = try running()
        let run = try XCTUnwrap(held.trackingRun(tripId: id(1)))
        try report(&held, run, 0)
        let before = held
        XCTAssertThrowsError(try report(&held, run, 10_000, boot: "boot.2"))
        XCTAssertEqual(held, before)
        held.enrollment = EnterpriseEnrollment(membershipId: id(4), enrollmentId: id(9), revision: 1)
        XCTAssertThrowsError(try report(&held, run, 10_000))
        XCTAssertNil(held.trackingBufferStats(tripId: id(1)))
        held = before
        let first = try XCTUnwrap(held.queue.first { $0.id == id(11) })
        EnterpriseQueue.apply([ack(first, result: .rejected)], to: &held, nowMillis: epoch + 100)
        XCTAssertNil(held.trackingRun(tripId: id(1)))
        XCTAssertThrowsError(try report(&held, run, 20_000))
        XCTAssertThrowsError(try held.sealTracking(tripId: id(1), now: epoch + 21_000, force: true, summary: "Refused"))
        XCTAssertEqual(held.trackingBufferStats(tripId: id(1))?.pending, 1)
    }

    func testRestoredOrphanClosesAtLastProofEvenWhenReopenedMuchLater() throws {
        for (boot, granted, visible, cause) in [
            ("boot.2", EnterpriseTrackingSession.Permission.denied, false, EnterpriseTrackingSession.Cause.deviceRestarted),
            ("boot.1", .denied, false, .permissionRevoked), ("boot.1", .precise, false, .notificationBlocked),
            ("boot.1", .approximate, true, .processStopped),
        ] {
            var held = try running()
            let run = try XCTUnwrap(held.trackingRun(tripId: id(1)))
            try report(&held, run, 0)
            XCTAssertEqual(try report(&held, run, 2_000), .accepted)
            held = try JSONDecoder().decode(Snapshot.self, from: JSONEncoder().encode(held))
            let saved = held
            XCTAssertFalse(try held.recoverTracking(tripId: id(1), collecting: run, boot: boot,
                                                    granted: granted, visible: visible, summary: "Observed"))
            XCTAssertEqual(saved, held)
            XCTAssertTrue(try held.recoverTracking(tripId: id(1), collecting: nil, boot: boot,
                                                   granted: granted, visible: visible, summary: "Observed"))
            let session = try XCTUnwrap(held.trips[0].trackingHistory(partition: held.partition, membershipId: id(4), enrollmentId: id(5)))
            XCTAssertEqual(session.history.last?.cause, cause)
            XCTAssertEqual(session.history.last?.at, EnterpriseValues.formatInstant(epochMillis: epoch + 2_001))
            XCTAssertNil(held.trackingRun(tripId: id(1)))
            XCTAssertEqual(held.trackingBufferStats(tripId: id(1))?.pending, 0)
            XCTAssertEqual(held.trackingBufferStats(tripId: id(1))?.totalBatches, 1)
            XCTAssertFalse(try held.recoverTracking(tripId: id(1), collecting: nil, boot: boot,
                                                    granted: granted, visible: visible, summary: "Observed"))
            XCTAssertThrowsError(try report(&held, run, 10_000))
        }
    }

    func testSignalGapFlushesPreviousFixNeverCrossesIntoAnotherRun() throws {
        var held = try running()
        let run = try XCTUnwrap(held.trackingRun(tripId: id(1)))
        try report(&held, run, 0)
        try held.tickTracking(run: run, boot: "boot.1", now: epoch + 2_000, enabled: false, summary: "Gap")
        let observed = try XCTUnwrap(held.trackingBufferStats(tripId: id(1)))
        XCTAssertEqual(observed.gap, .providerDisabled)
        XCTAssertEqual(observed.since, epoch)
        XCTAssertEqual(observed.totalBatches, 1)
        XCTAssertEqual(observed.pending, 0)
        XCTAssertEqual(try report(&held, run, 10_000), .recorded)
        try held.tickTracking(run: run, boot: "boot.1", now: epoch + 190_000, enabled: true, summary: "Tick")
        XCTAssertNil(held.trackingBufferStats(tripId: id(1))?.gap)
        try held.tickTracking(run: run, boot: "boot.1", now: epoch + 190_001, enabled: true, summary: "Tick")
        XCTAssertEqual(held.trackingBufferStats(tripId: id(1))?.gap, .signalLost)
        XCTAssertEqual(held.trackingBufferStats(tripId: id(1))?.totalBatches, 2)
        XCTAssertEqual(try report(&held, run, 190_010, granted: .denied), .ignored)
        XCTAssertNil(held.trackingBufferStats(tripId: id(1))?.gap)
        XCTAssertEqual(held.trips.first?.trackingJournal?.buffer?.gaps.last?.end, epoch + 190_010)
        XCTAssertThrowsError(try held.tickTracking(run: run, boot: "boot.1", now: epoch + 191_000, enabled: true, summary: "Late"))
    }

    func testMalformedProtectedBufferFailsClosedAndSubstitutedBatchNeverLeaves() throws {
        var held = try running()
        let run = try XCTUnwrap(held.trackingRun(tripId: id(1)))
        try report(&held, run, 0)
        let raw = String(decoding: try JSONEncoder().encode(held), as: UTF8.self)
        for (field, bad) in [("\"recorded\":1", "\"recorded\":9223372036854775807"),
                             ("\"latE7\":-156000000", "\"latE7\":-9223372036854775808"),
                             ("\"nextSequence\":1", "\"nextSequence\":0")] {
            XCTAssertTrue(raw.contains(field))
            let bytes = Data(raw.replacingOccurrences(of: field, with: bad).utf8)
            var unsafe = try JSONDecoder().decode(Snapshot.self, from: bytes)
            XCTAssertNil(unsafe.trackingRun(tripId: id(1)))
            XCTAssertThrowsError(try report(&unsafe, run, 10_000))
            XCTAssertThrowsError(try unsafe.sealTracking(tripId: id(1), now: epoch + 12_000, force: true, summary: "Invalid"))
        }
        let batch = try XCTUnwrap(held.sealTracking(tripId: id(1), now: epoch + 10, force: true, summary: "Test"))
        EnterpriseQueue.apply([ack(held.queue[1])], to: &held, nowMillis: epoch + 1_000)
        XCTAssertEqual(due(held), [batch.id])
        let index = try XCTUnwrap(held.queue.firstIndex(where: { $0.id == batch.id }))
        held.queue.remove(at: index)
        XCTAssertThrowsError(try EnterpriseQueue.enqueue(batch, into: &held))
        held.queue.append(EnterpriseQueueItem(operation: batch.operation, kind: .trackingSession, summary: "", createdAtMillis: epoch))
        XCTAssertTrue(due(held).isEmpty)
    }

    #if DEBUG && targetEnvironment(simulator)
    func testSyntheticReplayHasItsOwnIndependentReceipt() throws {
        var held = try fixture()
        EnterpriseQueue.apply([ack(held.queue[0])], to: &held, nowMillis: epoch)
        held.trips[0].finishOperationId = id(6)
        held.trips[0].finishedAtMillis = epoch + 600_000
        let result = InterfaceTestData.withTrackingHistory(held)
        XCTAssertEqual(result.trackingBufferStats(tripId: id(1))?.acceptedBatches, 1)
        XCTAssertEqual(result.trackingBufferStats(tripId: id(1))?.pending, 0)
    }
    #endif

    func testLateEndOrTamperedPrecisionCannotPutReportOutsideItsRun() throws {
        var held = try running()
        let run = try XCTUnwrap(held.trackingRun(tripId: id(1)))
        try report(&held, run, 5_000)
        let valid = held
        XCTAssertThrowsError(try held.queueTracking(.event(.interrupt, .stoppedByDriver), tripId: id(1),
                                                     envelope: envelope(12, offset: 4_999), summary: "Too soon"))
        XCTAssertEqual(held, valid)
        let raw = String(decoding: try JSONEncoder().encode(valid), as: UTF8.self)
        XCTAssertTrue(raw.contains("\"coarse\":false"))
        let changed = Data(raw.replacingOccurrences(of: "\"coarse\":false", with: "\"coarse\":true").utf8)
        var altered = try JSONDecoder().decode(Snapshot.self, from: changed)
        XCTAssertNil(altered.trackingBufferStats(tripId: id(1)))
        XCTAssertThrowsError(try altered.sealTracking(tripId: id(1), now: epoch + 6_000, force: true, summary: "Corrupt"))
    }

    func testInterruptedSessionRetriesWhenQueueHasSpaceAgainWithoutStarting() throws {
        var held = try running()
        let run = try XCTUnwrap(held.trackingRun(tripId: id(1)))
        try report(&held, run, 2_000)
        let retained = held.queue.count
        for index in retained..<(EnterpriseQueue.maxItems - 1) {
            let operation = try EnterpriseOperationBuilder.startTrip(envelope: envelope(index + 1000), tripId: id(index + 2000),
                                                                     assetId: id(2), driverEmployeeId: id(8),
                                                                     evidence: .missing(reason: "Example"), departureRunId: nil)
            held.queue.append(EnterpriseQueueItem(operation: operation, kind: .tripStart, summary: "", createdAtMillis: epoch))
        }
        XCTAssertTrue(try held.recoverUncollectedTracking(tripId: id(1), summary: "Stopped"))
        XCTAssertEqual(held.retainedCommandCount, EnterpriseQueue.maxItems)
        XCTAssertNil(held.trackingRun(tripId: id(1)))
        XCTAssertEqual(held.trackingBufferStats(tripId: id(1))?.pending, 1)
        let removable = held.queue[retained]
        EnterpriseQueue.apply([ack(removable)], to: &held, nowMillis: epoch + 5_000)
        EnterpriseQueue.dismiss(id: removable.id, in: &held)
        XCTAssertTrue(try held.recoverUncollectedTracking(tripId: id(1), summary: "Retry"))
        XCTAssertNil(held.trackingRun(tripId: id(1)))
        XCTAssertEqual(held.trackingBufferStats(tripId: id(1))?.pending, 0)
        XCTAssertEqual(held.trackingBufferStats(tripId: id(1))?.totalBatches, 1)
    }

    func testEvenAStaleSyntheticPolicyCannotStartOrResumeAnApprovedPilot() throws {
        var initial = try fixture()
        initial.companyMode = .pilot
        let original = initial
        XCTAssertThrowsError(try initial.queueTracking(start, tripId: id(1), envelope: envelope(11), summary: "Wrong mode"))
        XCTAssertEqual(initial, original)
        var held = try running()
        let run = try XCTUnwrap(held.trackingRun(tripId: id(1)))
        held.companyMode = .pilot
        XCTAssertNil(held.trackingRun(tripId: id(1)))
        XCTAssertThrowsError(try report(&held, run, 5_000))
    }
}
