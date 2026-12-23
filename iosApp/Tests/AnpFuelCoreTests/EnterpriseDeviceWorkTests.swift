import XCTest
@testable import AnpFuelCore

/// B-BR-EMP-783..785, BUC-EMP-403: the Kotlin cases of `SignOutQuestionViewModelTest` and `EnterpriseSharedPhoneTest`.
final class EnterpriseDeviceWorkTests: XCTestCase {
    private let account = "10000000-0000-4000-8000-000000000001"
    private let origin = "https://example.invalid"
    private let member = "10000000-0000-4000-8000-000000000011"
    private let device = "10000000-0000-4000-8000-000000000012"
    private let asset = "10000000-0000-4000-8000-000000000013"
    private let driver = "10000000-0000-4000-8000-000000000014"

    private func partition(_ organization: Int, account other: String? = nil) throws -> EnterprisePartition {
        try XCTUnwrap(EnterprisePartition(accountId: other ?? account, origin: origin,
                                          organizationId: "20000000-0000-4000-8000-" + String(format: "%012d", organization)))
    }

    private func work(records: Int = 0, photos: Int = 0, trip: Bool = false, unchecked: Bool = false) throws -> EnterpriseDeviceWork {
        EnterpriseDeviceWork(companies: [EnterprisePartitionWork(
            partition: try partition(1), records: records, photos: photos, bytes: Int64(1_000 * (records + photos)), tripInProgress: trip
        )], unchecked: unchecked)
    }

    private func holding(_ partition: EnterprisePartition, tolls: Int) throws -> EnterprisePartitionSnapshot {
        var held = EnterprisePartitionSnapshot(partition: partition, membershipId: member)
        held.enrollment = EnterpriseEnrollment(membershipId: member, enrollmentId: device, revision: 1)
        for _ in 0..<tolls {
            let operation = try EnterpriseOperationBuilder.submitExpense(
                envelope: envelope(partition), expenseId: EnterpriseValues.newId(), assetId: asset, category: "TOLL",
                paidCentavos: 1_250, companyCentavos: 1_250, payer: .company
            )
            try EnterpriseQueue.enqueue(EnterpriseQueueItem(operation: operation, kind: .expense, summary: "Toll", createdAtMillis: 1_000), into: &held)
        }
        return held
    }

    private func envelope(_ partition: EnterprisePartition) -> EnterpriseEnvelope {
        EnterpriseEnvelope(partition: partition, membershipId: member, enrollmentId: device, operationId: EnterpriseValues.newId(),
                           declared: EnterpriseTimeDeclaration(occurredAt: "2026-12-20T12:00:00Z", entryZone: "UTC", deviceOffsetSeconds: 0))
    }

    private func startTrip(in held: inout EnterprisePartitionSnapshot) throws {
        let trip = EnterpriseValues.newId()
        let operation = try EnterpriseOperationBuilder.startTrip(
            envelope: envelope(held.partition), tripId: trip, assetId: asset, driverEmployeeId: driver,
            evidence: .missing(reason: "Panel off"), departureRunId: nil
        )
        try EnterpriseQueue.enqueue(EnterpriseQueueItem(operation: operation, kind: .tripStart, summary: "Trip", createdAtMillis: 1_000), into: &held)
        held.trips.append(EnterpriseTripRecord(id: trip, assetId: asset, assetLabel: "Truck", startOperationId: operation.operationId,
                                               startedAtMillis: 1_000, startMeterId: nil, authorMembershipId: member))
    }

    func testTheWorkOfEachCompanyIsCountedApart() throws {
        let folder = FileManager.default.temporaryDirectory.appendingPathComponent("device-work-" + EnterpriseValues.newId())
        defer { try? FileManager.default.removeItem(at: folder) }
        let store = EnterprisePartitionStore(directory: folder)
        XCTAssertEqual(store.deviceWork(accountId: account, origin: origin), .none, "A person without company data has nothing to answer")
        var first = try holding(try partition(1), tolls: 3)
        first.queue[0].status = .accepted
        first.queue[1].status = .exhausted
        first.attachments = [EnterpriseAttachmentItem(
            documentId: EnterpriseValues.newId(), declarationId: EnterpriseValues.newId(), linkId: EnterpriseValues.newId(),
            sha256: String(repeating: "a", count: 64), bytes: 5_000, targetKind: "EXPENSE", targetId: first.queue[0].operation.entityId,
            ownerOperationId: first.queue[0].id
        )]
        var second = try holding(try partition(2), tolls: 0)
        try startTrip(in: &second)
        let foreign = try holding(try partition(3, account: "10000000-0000-4000-8000-000000000009"), tolls: 4)
        for snapshot in [first, second, foreign] { XCTAssertTrue(store.save(snapshot)) }

        let found = store.deviceWork(accountId: account, origin: origin)
        XCTAssertEqual(found.companies.count, 2, "Another account's work is not this person's")
        XCTAssertEqual(found.waiting(first.partition), 3)
        XCTAssertEqual(found.waiting(second.partition), 1)
        XCTAssertEqual(found.waiting(foreign.partition), 0)
        XCTAssertEqual(found.records, 3)
        XCTAssertEqual(found.photos, 1)
        XCTAssertEqual(found.bytes, 5_000 + Int64((first.queue[1...] + second.queue).reduce(0) { $0 + $1.operation.canonical.count }))
        XCTAssertTrue(found.tripInProgress)
        XCTAssertFalse(found.unchecked)
        XCTAssertFalse("\(found) \(found.companies)".contains(account))
        XCTAssertEqual(store.load(first.partition), first, "Counting changes nothing")

        second.locked = true
        XCTAssertTrue(store.save(second))
        XCTAssertFalse(store.deviceWork(accountId: account, origin: origin).tripInProgress, "An ended access opens no trip again")
        try Data("{".utf8).write(to: folder.appendingPathComponent("broken.json"))
        let partial = store.deviceWork(accountId: account, origin: origin)
        XCTAssertTrue(partial.unchecked)
        XCTAssertEqual(partial.records, 3, "What cannot be read is announced and never counted as zero")
    }

    func testWithoutCompanyWorkTheAccountLeavesAtOnce() throws {
        var flow = EnterpriseSignOutFlow()
        XCTAssertTrue(flow.ask(.none, isOnline: true))
        XCTAssertNil(flow.question)
    }

    func testUnsentWorkShowsItsCountAndSizeAndNothingLeavesBeforeAnAnswer() throws {
        var flow = EnterpriseSignOutFlow()
        XCTAssertFalse(flow.ask(try work(records: 2, photos: 1), isOnline: true))
        let question = try XCTUnwrap(flow.question)
        XCTAssertEqual(question.stage, .work)
        XCTAssertEqual([question.records, question.photos, Int(question.bytes)], [2, 1, 3_000])
        XCTAssertTrue(question.canSend)
        XCTAssertFalse(flow.ask(.none, isOnline: true), "A second tap keeps the question")
        XCTAssertEqual(flow.question, question)
        flow.cancel()
        XCTAssertNil(flow.question)
        XCTAssertFalse(flow.leave())
    }

    func testSendNowLeavesOnlyWhenNothingIsLeft() throws {
        var flow = EnterpriseSignOutFlow()
        _ = flow.ask(try work(records: 3), isOnline: true)
        let first = try XCTUnwrap(flow.send())
        XCTAssertNil(flow.send())
        XCTAssertFalse(flow.leave(), "Nobody leaves in the middle of a delivery")
        XCTAssertFalse(flow.sent(first, left: try work(records: 1), isOnline: true))
        XCTAssertEqual(flow.question?.records, 1)
        XCTAssertEqual(flow.question?.isIncomplete, true)
        XCTAssertEqual(flow.question?.isSending, false)
        let second = try XCTUnwrap(flow.send())
        XCTAssertFalse(flow.sent(first, left: .none, isOnline: true), "An earlier delivery answers nothing")
        XCTAssertTrue(flow.sent(second, left: .none, isOnline: true))
        XCTAssertNil(flow.question)
    }

    func testOfflineCannotSendAndLeavingWithoutSendingStaysPossible() throws {
        var flow = EnterpriseSignOutFlow()
        _ = flow.ask(try work(records: 1), isOnline: true)
        flow.connection(isOnline: false)
        XCTAssertEqual(flow.question?.canSend, false)
        XCTAssertNil(flow.send())
        XCTAssertTrue(flow.leave())
        XCTAssertFalse(flow.leave(), "A double tap leaves once")
    }

    func testCancellingDuringASendKeepsThePersonInTheAccountWhenItEnds() throws {
        var flow = EnterpriseSignOutFlow()
        _ = flow.ask(try work(records: 1), isOnline: true)
        let turn = try XCTUnwrap(flow.send())
        flow.cancel()
        XCTAssertFalse(flow.sent(turn, left: .none, isOnline: true))
        XCTAssertNil(flow.question)
    }

    func testWhatCouldNotBeCheckedIsAnnouncedAndNeverReadAsNothing() throws {
        for unread in [EnterpriseDeviceWork.unknown, try work(unchecked: true)] {
            var flow = EnterpriseSignOutFlow()
            XCTAssertFalse(flow.ask(unread, isOnline: true))
            let question = try XCTUnwrap(flow.question)
            XCTAssertTrue(question.unchecked)
            XCTAssertFalse(question.isUnsent)
            XCTAssertFalse(question.canSend)
        }
    }

    func testAnOpenTripComesFirstAndTheDriverCanStillLeave() throws {
        var flow = EnterpriseSignOutFlow()
        _ = flow.ask(try work(records: 1, trip: true), isOnline: true)
        XCTAssertEqual(flow.question?.stage, .trip)
        XCTAssertEqual(flow.question?.canSend, false)
        XCTAssertFalse(flow.leave())
        XCTAssertEqual(flow.question?.stage, .work)
        // The trip was already answered: a send does not ask about it again.
        let turn = try XCTUnwrap(flow.send())
        XCTAssertTrue(flow.sent(turn, left: try work(trip: true), isOnline: true))

        var tripOnly = EnterpriseSignOutFlow()
        _ = tripOnly.ask(try work(trip: true), isOnline: true)
        XCTAssertTrue(tripOnly.leave(), "A trip without unsent records leaves after its own warning")
    }
}
