import Foundation
import XCTest
@testable import AnpFuelCore

final class EnterpriseTrackingDeliveryTests: XCTestCase {
    typealias Snapshot = EnterprisePartitionSnapshot
    typealias Command = EnterpriseTrackingOperation.Command
    let epoch: Int64 = 1_794_736_800_000
    let start = Command.action(resume: false, origin: .tripScreen, permission: .precise, visible: true)
    let resume = Command.action(resume: true, origin: .tripScreen, permission: .approximate, visible: true)
    func id(_ n: Int) -> String { String(format: "9b000000-0000-4000-8000-%012d", n) }

    func envelope(_ n: Int, offset: Int64 = 0, enrollment: Int = 5, member: Int = 4, organization: Int = 7) throws -> EnterpriseEnvelope {
        let partition = try XCTUnwrap(EnterprisePartition(accountId: id(6), origin: "https://api.example.invalid",
                                                           organizationId: id(organization)))
        return EnterpriseEnvelope(partition: partition, membershipId: id(member), enrollmentId: id(enrollment), operationId: id(n),
                                  declared: .at(epochMillis: epoch + offset, zone: TimeZone(identifier: "UTC") ?? .current))
    }

    func fixture() throws -> Snapshot {
        let begin = try envelope(3)
        var held = Snapshot(partition: begin.partition, membershipId: begin.membershipId)
        held.enrollment = EnterpriseEnrollment(membershipId: id(4), enrollmentId: id(5), revision: 1)
        let raw = #"{"revision":1,"policy":"OPTIONAL","notice_version":"sample","notice_in_force_at":"2026-11-01T12:00:00Z","data_mode":"SYNTHETIC"}"#
        held.trackingPolicy = try EnterpriseTrackingPolicy.parse(Data(raw.utf8), readAtMillis: epoch - 1, membershipId: id(4), enrollmentId: id(5))
        let operation = try EnterpriseOperationBuilder.startTrip(envelope: begin, tripId: id(1), assetId: id(2), driverEmployeeId: id(8),
                                                                 evidence: .missing(reason: "Sample"), departureRunId: nil)
        try EnterpriseQueue.enqueue(EnterpriseQueueItem(operation: operation, kind: .tripStart, summary: "", createdAtMillis: epoch), into: &held)
        held.trips.append(EnterpriseTripRecord(id: id(1), assetId: id(2), assetLabel: "Sample", startOperationId: id(3),
                                              startedAtMillis: epoch, startMeterId: nil, authorMembershipId: id(4)))
        return held
    }

    func ack(_ item: EnterpriseQueueItem, result: EnterpriseSyncResult = .accepted, digest: String? = nil) -> EnterpriseAcknowledgement {
        EnterpriseAcknowledgement(operationId: item.id, payloadDigest: digest ?? item.operation.payloadDigest, result: result,
                                  code: result == .rejected ? "FORBIDDEN" : nil, entityRevision: result == .accepted ? 1 : nil,
                                  receivedAt: EnterpriseValues.formatInstant(epochMillis: epoch + 1_000), reviewItemId: nil, warnings: [])
    }

    func due(_ held: Snapshot) -> [String] {
        EnterpriseQueue.dueBatch(held, nowMillis: epoch + 100_000).map(\.id)
    }

    func testFinishNeedsBothReceiptsInEitherOrderAndUnrelatedWorkCanStillTravel() throws {
        var held = try fixture()
        let begin = try held.queueTracking(start, tripId: id(1), envelope: envelope(11), summary: "Start")
        XCTAssertEqual(due(held), [id(3)])
        EnterpriseQueue.apply([ack(held.queue[0])], to: &held, nowMillis: epoch)
        let finish = try EnterpriseOperationBuilder.finishTrip(envelope: envelope(12, offset: 50), tripId: id(1),
                                                              evidence: .missing(reason: "Sample"), startOperationId: nil, returnRunId: nil)
        let item = EnterpriseQueueItem(operation: finish, kind: .tripFinish, summary: "", createdAtMillis: epoch + 50)
        try EnterpriseQueue.enqueue(item, into: &held)
        held.trips[0].finishOperationId = item.id
        held.trips[0].finishedAtMillis = epoch + 50
        let end = try XCTUnwrap(held.followTracking(tripId: id(1), envelope: envelope(13, offset: 50), summary: "End"))
        XCTAssertEqual(Set(due(held)), Set([begin.id, item.id]))
        XCTAssertEqual(end.operation.type, "gps.session.end")
        let decoded = try EnterpriseTrackingOperation.read(end.operation.canonical, envelope: envelope(13, offset: 50))
        XCTAssertEqual(decoded.dependsOn, [begin.id, item.id])
        XCTAssertEqual(decoded.command, .event(.end, .tripCompleted))
        for order in [[begin, item], [item, begin]] {
            var copy = held
            EnterpriseQueue.apply([ack(order[0])], to: &copy, nowMillis: epoch + 60)
            XCTAssertEqual(due(copy), [order[1].id])
            EnterpriseQueue.apply([ack(order[1], digest: "wrong")], to: &copy, nowMillis: epoch + 65)
            XCTAssertEqual(due(copy), [order[1].id])
            EnterpriseQueue.apply([ack(order[1])], to: &copy, nowMillis: epoch + 70)
            XCTAssertEqual(due(copy), [end.id])
            EnterpriseQueue.apply([ack(end)], to: &copy, nowMillis: epoch + 80)
            XCTAssertEqual(due(copy), [])
            XCTAssertNil(try copy.followTracking(tripId: id(1), envelope: envelope(14, offset: 80), summary: "Repeat"))
        }
    }

    func testPersonalAutomaticWrongBindingAndFullQueueLeaveNoJournal() throws {
        var held = try fixture()
        let before = held
        for env in try [envelope(20, enrollment: 9), envelope(20, member: 9), envelope(20, organization: 9), envelope(3)] {
            XCTAssertThrowsError(try held.queueTracking(start, tripId: id(1), envelope: env, summary: "Start"))
            XCTAssertEqual(held, before)
        }
        for origin in [EnterpriseTrackingSession.Origin.boot, .worker, .personal, .notification, .push] {
            let implicit = Command.action(resume: false, origin: origin, permission: .precise, visible: true)
            XCTAssertThrowsError(try held.queueTracking(implicit, tripId: id(1), envelope: envelope(20), summary: "Start"))
            XCTAssertEqual(held, before)
        }
        XCTAssertThrowsError(try held.queueTracking(start, tripId: id(21), envelope: envelope(20), summary: "Start"))
        XCTAssertThrowsError(try held.queueTracking(resume, tripId: id(1), envelope: envelope(20), summary: "Resume"))
        XCTAssertEqual(held, before)
        held.locked = true
        XCTAssertThrowsError(try held.queueTracking(start, tripId: id(1), envelope: envelope(20), summary: "Start"))
        held.locked = false
        held.trackingPolicy = nil
        XCTAssertThrowsError(try held.queueTracking(start, tripId: id(1), envelope: envelope(20), summary: "Start"))
        held = before
        held.queue = Array(repeating: held.queue[0], count: EnterpriseQueue.maxItems)
        XCTAssertThrowsError(try held.queueTracking(start, tripId: id(1), envelope: envelope(20), summary: "Start")) {
            XCTAssertEqual($0 as? EnterpriseQueueError, .full)
        }
        XCTAssertNil(held.trips[0].trackingJournal)
    }

    func testRefusalSurvivesDismissalAndLaterAcknowledgements() throws {
        var held = try fixture()
        EnterpriseQueue.apply([ack(held.queue[0])], to: &held, nowMillis: epoch)
        let first = try held.queueTracking(start, tripId: id(1), envelope: envelope(11), summary: "Start")
        var copy = held
        copy.enrollment = EnterpriseEnrollment(membershipId: id(4), enrollmentId: id(9), revision: 1)
        XCTAssertTrue(due(copy).isEmpty)
        XCTAssertThrowsError(try EnterpriseQueue.enqueue(first, into: &copy))
        XCTAssertEqual(due(held), [first.id])
        EnterpriseQueue.apply([ack(first, result: .rejected)], to: &held, nowMillis: epoch)
        EnterpriseQueue.dismiss(id: first.id, in: &held)
        EnterpriseQueue.apply([ack(first)], to: &held, nowMillis: epoch)
        XCTAssertEqual(held.trackingRefusal(tripId: id(1))?.lastCode, "FORBIDDEN")
        XCTAssertThrowsError(try held.queueTracking(.event(.interrupt, .stoppedByDriver), tripId: id(1),
                                                    envelope: envelope(12, offset: 1), summary: "Stop"))
        XCTAssertTrue(due(held).isEmpty)
    }

    func testDirectInjectionAndCorruptedQueueAreBlocked() throws {
        var held = try fixture()
        let old = held
        let first = try held.queueTracking(start, tripId: id(1), envelope: envelope(11), summary: "Start")
        var other = old
        XCTAssertThrowsError(try EnterpriseQueue.enqueue(first, into: &other))
        let fake = EnterpriseQueueItem(operation: first.operation, kind: .tripStart, summary: "", createdAtMillis: epoch)
        XCTAssertThrowsError(try EnterpriseQueue.enqueue(fake, into: &other))
        XCTAssertEqual(other, old)
        EnterpriseQueue.apply([ack(held.queue[0])], to: &held, nowMillis: epoch)
        held.trips[0].trackingJournal = nil
        XCTAssertTrue(due(held).isEmpty)
    }

    func testTwoWritersCannotOverwriteSessionOrReviveDeletedPartition() async throws {
        let directory = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString, isDirectory: true)
        defer { try? FileManager.default.removeItem(at: directory) }
        let store = EnterprisePartitionStore(directory: directory)
        let original = try fixture()
        XCTAssertTrue(store.save(original))
        let proposals = try (11...22).map { number -> Snapshot in
            var proposed = original
            try proposed.queueTracking(start, tripId: id(1), envelope: envelope(number), summary: "Start")
            return proposed
        }
        let commits = await withTaskGroup(of: Bool.self, returning: Int.self) { group in
            for proposed in proposals {
                group.addTask {
                    let writer = EnterprisePartitionStore(directory: directory)
                    return writer.save(proposed, replacing: original)
                }
            }
            var count = 0
            for await success in group where success { count += 1 }
            return count
        }
        XCTAssertEqual(commits, 1)
        let saved = try XCTUnwrap(store.load(original.partition))
        XCTAssertTrue(proposals.contains(saved))
        XCTAssertEqual(saved.queue.count, 2)
        XCTAssertEqual(saved.trips.first?.trackingJournal?.operations, [saved.queue[1].operation])
        XCTAssertFalse(store.save(original, replacing: original))
        XCTAssertEqual(store.load(original.partition), saved)
        store.erase(original.partition)
        XCTAssertFalse(store.save(saved, replacing: original))
        XCTAssertNil(store.load(original.partition))
    }

    func testPauseAndCancellationDependOnTripCommandsAndNeverRestart() throws {
        var held = try fixture()
        EnterpriseQueue.apply([ack(held.queue[0])], to: &held, nowMillis: epoch)
        let begin = try held.queueTracking(start, tripId: id(1), envelope: envelope(11), summary: "Start")
        EnterpriseQueue.apply([ack(begin)], to: &held, nowMillis: epoch)
        func transition(_ action: EnterpriseTripTransitionAction, _ n: Int) throws -> EnterpriseQueueItem {
            let env = try envelope(n, offset: Int64(n))
            let change = try EnterpriseOperationBuilder.transitionTrip(
                envelope: env, tripId: id(1), action: action, expectedRevision: held.trips[0].nextLifecycleRevision,
                reason: action == .cancel ? "Changed plans" : nil, startOperationId: nil
            )
            let item = EnterpriseQueueItem(operation: change, kind: .tripLifecycle, summary: "", createdAtMillis: epoch + Int64(n))
            try EnterpriseQueue.enqueue(item, into: &held)
            try held.trips[0].recordTransition(action, operationId: item.id, declaredAtMillis: item.createdAtMillis)
            return item
        }
        let pause = try transition(.pause, 12)
        let suspension = try XCTUnwrap(held.followTracking(tripId: id(1), envelope: envelope(13, offset: 12), summary: "Pause"))
        XCTAssertEqual(due(held), [pause.id])
        EnterpriseQueue.apply([ack(pause)], to: &held, nowMillis: epoch + 13)
        EnterpriseQueue.dismiss(id: pause.id, in: &held)
        XCTAssertEqual(due(held), [suspension.id])
        EnterpriseQueue.apply([ack(suspension)], to: &held, nowMillis: epoch + 14)
        let motion = try transition(.resume, 15)
        XCTAssertNil(try held.followTracking(tripId: id(1), envelope: envelope(16, offset: 15), summary: "Resume"))
        XCTAssertEqual(held.trips.first?.trackingHistory(partition: held.partition, membershipId: id(4),
                                                          enrollmentId: id(5))?.state, .suspended)
        EnterpriseQueue.apply([ack(motion)], to: &held, nowMillis: epoch + 16)
        let cancel = try transition(.cancel, 17)
        let end = try XCTUnwrap(held.followTracking(tripId: id(1), envelope: envelope(18, offset: 17), summary: "Cancelled"))
        XCTAssertEqual(due(held), [cancel.id])
        EnterpriseQueue.apply([ack(cancel)], to: &held, nowMillis: epoch + 18)
        XCTAssertEqual(due(held), [end.id])
        let decoded = try EnterpriseTrackingOperation.read(end.operation.canonical, envelope: envelope(18, offset: 17))
        XCTAssertEqual(decoded.dependsOn, [suspension.id, cancel.id])
        XCTAssertEqual(decoded.command, .event(.end, .tripCancelled))
    }

    func testRejectedStartBlocksPendingSessionAndDoesNotReleaseMissingPredecessor() throws {
        var held = try fixture()
        let first = try held.queueTracking(start, tripId: id(1), envelope: envelope(11), summary: "Start")
        var missing = held
        missing.queue.removeFirst()
        XCTAssertTrue(due(missing).isEmpty)
        EnterpriseQueue.apply([ack(held.queue[0], result: .rejected)], to: &held, nowMillis: epoch)
        XCTAssertEqual(held.trackingRefusal(tripId: id(1))?.id, first.id)
        XCTAssertEqual(held.queue.last?.lastCode, EnterpriseQueue.startRejectedCode)
        XCTAssertTrue(due(held).isEmpty)
        XCTAssertThrowsError(try held.queueTracking(.event(.interrupt, .stoppedByDriver), tripId: id(1),
                                                    envelope: envelope(12, offset: 1), summary: "Stop"))
    }

    #if DEBUG && targetEnvironment(simulator)
    func testSyntheticCompanyHasIndependentReceiptsAndSavedEndOnly() throws {
        var original = try fixture()
        EnterpriseQueue.apply([ack(original.queue[0])], to: &original, nowMillis: epoch)
        let finish = try EnterpriseOperationBuilder.finishTrip(envelope: envelope(12, offset: 100), tripId: id(1),
                                                               evidence: .missing(reason: "Sample"), startOperationId: nil)
        let item = EnterpriseQueueItem(operation: finish, kind: .tripFinish, summary: "", createdAtMillis: epoch + 100)
        try EnterpriseQueue.enqueue(item, into: &original)
        original.trips[0].finishOperationId = finish.operationId
        original.trips[0].finishedAtMillis = item.createdAtMillis
        EnterpriseQueue.apply([ack(item)], to: &original, nowMillis: epoch + 120)
        let held = InterfaceTestData.withTrackingHistory(original)
        let shown = held.trackingRecords(tripId: id(1))
        XCTAssertEqual(shown.map(\.status), [.accepted, .accepted, .pending])
        XCTAssertEqual(shown.map(\.operation.type), ["gps.session.start", "gps.session.interrupt", "gps.session.end"])
        XCTAssertEqual(due(held), [try XCTUnwrap(shown.last?.id)])
        XCTAssertEqual(held.trips[0].trackingHistory(partition: held.partition, membershipId: id(4), enrollmentId: id(5))?.state, .ended)
    }
    #endif
}
