import Foundation
import XCTest
@testable import AnpFuelCore

final class EnterpriseTripLifecycleTests: XCTestCase {
    private let start = "7b0e2a54-0000-4000-8000-000000009601"
    private let tripId = "7b0e2a54-0000-4000-8000-000000009611"
    private let asset = "7b0e2a54-0000-4000-8000-000000009621"
    private let operation = "7b0e2a54-0000-4000-8000-000000009605"

    private func hex(_ value: String) throws -> Data {
        let characters = Array(value)
        guard characters.count.isMultiple(of: 2) else { throw EnterpriseOperationError.malformed }
        return try Data(stride(from: 0, to: characters.count, by: 2).map { offset in
            try XCTUnwrap(UInt8(String(characters[offset...offset + 1]), radix: 16))
        })
    }

    private func vectors() throws -> [[String]] {
        #if SWIFT_PACKAGE
        var url = URL(fileURLWithPath: #filePath)
        for _ in 0..<4 { url.deleteLastPathComponent() }
        url = url.appendingPathComponent("contracts/testdata/enterprise/trip/trip-operations-v3.psv")
        #else
        let url = try XCTUnwrap(Bundle(for: Self.self).url(forResource: "trip-operations-v3", withExtension: "psv"))
        #endif
        let text = try String(contentsOf: url, encoding: .utf8)
        return text.split(whereSeparator: \.isNewline).dropFirst().map {
            $0.split(separator: "|", omittingEmptySubsequences: false).map(String.init)
        }
    }

    private func decodeEnvelope(_ object: [String: Any]) throws -> EnterpriseEnvelope {
        let partition = try XCTUnwrap(EnterprisePartition(
            accountId: try XCTUnwrap(object["owner_account_id"] as? String),
            origin: try XCTUnwrap(object["api_origin"] as? String),
            organizationId: try XCTUnwrap(object["org_id"] as? String)
        ))
        let declaration = EnterpriseTimeDeclaration(
            occurredAt: try XCTUnwrap(object["occurred_at"] as? String),
            entryZone: try XCTUnwrap(object["entry_zone"] as? String),
            deviceOffsetSeconds: try XCTUnwrap((object["device_offset_seconds"] as? NSNumber)?.int64Value)
        )
        return EnterpriseEnvelope(partition: partition,
            membershipId: try XCTUnwrap(object["membership_id"] as? String),
            enrollmentId: try XCTUnwrap(object["enrollment_id"] as? String),
            operationId: try XCTUnwrap(object["operation_id"] as? String), declared: declaration)
    }

    func testTripLifecycleCanonicallyReplaysTheSharedProtocol() throws {
        var exercised = 0
        for row in try vectors() {
            guard row.count == 5,
                  let action = EnterpriseTripTransitionAction(rawValue: "trip." + row[1].lowercased()) else { continue }
            let data = try hex(row[4])
            let object = try XCTUnwrap(DeviceIdentityWire.object(data))
            let envelope = try decodeEnvelope(object)
            let entity = try XCTUnwrap(object["entity"] as? [String: Any])
            let id = try XCTUnwrap(entity["id"] as? String)
            let revision = try XCTUnwrap((entity["expected_revision"] as? NSNumber)?.int64Value)
            let payload = try XCTUnwrap(object["payload"] as? [String: Any])
            let reason = payload["reason"] as? String
            let dependency = (object["depends_on"] as? [String])?.first
            if row[3] == "OK" {
                let actual = try EnterpriseOperationBuilder.transitionTrip(envelope: envelope, tripId: id, action: action,
                        expectedRevision: revision, reason: reason, startOperationId: dependency)
                XCTAssertEqual(actual.canonical, data, row[0])
            } else {
                XCTAssertThrowsError(try EnterpriseOperationBuilder.transitionTrip(envelope: envelope, tripId: id, action: action,
                                     expectedRevision: revision, reason: reason, startOperationId: dependency), row[0])
            }
            exercised += 1
        }
        XCTAssertEqual(exercised, 17)
    }

    func testReturnRunReferenceMatchesTheSharedFinishWithoutRunClock() throws {
        let row = try XCTUnwrap(vectors().first { $0.first == "finish-absent-reading-with-return-run-without-dependency" })
        let bytes = try hex(row[4])
        let doc = try XCTUnwrap(DeviceIdentityWire.object(bytes))
        let envelope = try decodeEnvelope(doc)
        let built = try EnterpriseOperationBuilder.finishTrip(
            envelope: envelope, tripId: tripId, evidence: .missing(reason: "Sem leitura final"),
            startOperationId: nil, returnRunId: "7b0e2a54-0000-4000-8000-000000009662"
        )
        XCTAssertEqual(built.canonical, bytes)
        XCTAssertThrowsError(try EnterpriseOperationBuilder.finishTrip(
            envelope: envelope, tripId: tripId, evidence: .missing(reason: "Sem leitura final"),
            startOperationId: nil, returnRunId: "7B0E2A54-0000-4000-8000-000000009662"
        ))
    }

    func testLocalLifecycleRejectsReorderedOrConflictingDeclarations() throws {
        var record = EnterpriseTripRecord(id: tripId, assetId: asset, assetLabel: "Fixture",
                                          startOperationId: start, startedAtMillis: 1_000, startMeterId: nil)
        XCTAssertEqual(record.nextLifecycleRevision, 1)
        XCTAssertThrowsError(try record.recordTransition(.resume, operationId: operation, declaredAtMillis: 2_000))
        XCTAssertThrowsError(try record.recordTransition(.pause, operationId: operation, declaredAtMillis: 999))
        try record.recordTransition(.pause, operationId: operation, declaredAtMillis: 2_000)
        XCTAssertEqual(record.localState, .paused)
        XCTAssertTrue(record.isOpen)
        XCTAssertEqual(record.nextLifecycleRevision, 2)
        XCTAssertThrowsError(try record.recordTransition(.resume, operationId: operation, declaredAtMillis: 2_000))
        let resume = "7b0e2a54-0000-4000-8000-000000009606"
        let cancel = "7b0e2a54-0000-4000-8000-000000009607"
        XCTAssertThrowsError(try record.recordTransition(.resume, operationId: resume, declaredAtMillis: 1_999))
        try record.recordTransition(.resume, operationId: resume, declaredAtMillis: 3_000)
        try record.recordTransition(.cancel, operationId: cancel, declaredAtMillis: 4_000)
        XCTAssertEqual(record.localState, .cancelled)
        XCTAssertFalse(record.isOpen)
        XCTAssertThrowsError(try record.recordTransition(.resume, operationId: "7b0e2a54-0000-4000-8000-000000009608",
                                                         declaredAtMillis: 5_000))
        let restored = try JSONDecoder().decode(EnterpriseTripRecord.self, from: JSONEncoder().encode(record))
        XCTAssertEqual(restored, record)
    }

    private func queueItem(_ id: String, _ kind: EnterpriseCommandKind, _ type: String,
                           entityType: String = "trip", entityId: String? = nil) -> EnterpriseQueueItem {
        EnterpriseQueueItem(
            operation: EnterpriseSealedOperation(operationId: id, type: type, entityType: entityType, entityId: entityId ?? tripId,
                                                 payloadDigest: "fixture-" + id, canonical: Data()),
            kind: kind, summary: "Fixture", createdAtMillis: 0
        )
    }

    private func acknowledgement(_ item: EnterpriseQueueItem, _ result: EnterpriseSyncResult, code: String? = nil) -> EnterpriseAcknowledgement {
        EnterpriseAcknowledgement(
            operationId: item.id, payloadDigest: item.operation.payloadDigest, result: result, code: code,
            entityRevision: result == .accepted ? 1 : nil, receivedAt: result == .retry ? nil : "2026-11-15T12:00:01Z",
            reviewItemId: result == .acceptedForReview ? EnterpriseValues.newId() : nil, warnings: []
        )
    }

    private let resume = "7b0e2a54-0000-4000-8000-000000009606"

    private func pausedAndResumed() throws -> EnterprisePartitionSnapshot {
        let row = try XCTUnwrap(vectors().first { $0.first == "pause-without-reason" })
        let raw = try hex(row[4])
        let env = try decodeEnvelope(try XCTUnwrap(DeviceIdentityWire.object(raw)))
        var record = EnterpriseTripRecord(id: tripId, assetId: asset, assetLabel: "Fixture",
                                          startOperationId: start, startedAtMillis: 1000, startMeterId: nil)
        try record.recordTransition(.pause, operationId: operation, declaredAtMillis: 2000)
        try record.recordTransition(.resume, operationId: resume, declaredAtMillis: 3000)
        var snapshot = EnterprisePartitionSnapshot(partition: env.partition, membershipId: env.membershipId)
        snapshot.trips = [record]
        snapshot.queue = [
            queueItem(start, .tripStart, "trip.start"),
            queueItem(operation, .tripLifecycle, "trip.pause"),
            queueItem(resume, .tripLifecycle, "trip.resume"),
            queueItem(asset, .expense, "expense.submit", entityType: "expense", entityId: asset),
        ]
        return snapshot
    }

    /// Kotlin `TripBook.withStart`: a vehicle has one unfinished trip here, and another vehicle can have its own.
    func testEveryVehicleHasItsOwnOpenTrip() throws {
        let partition = try XCTUnwrap(EnterprisePartition(accountId: EnterpriseValues.newId(), origin: "https://company.example.invalid",
                                                          organizationId: EnterpriseValues.newId()))
        let otherAsset = EnterpriseValues.newId()
        var held = EnterprisePartitionSnapshot(partition: partition, membershipId: EnterpriseValues.newId())
        held.trips = [(tripId, asset), (EnterpriseValues.newId(), otherAsset)].map { id, vehicle in
            EnterpriseTripRecord(id: id, assetId: vehicle, assetLabel: "Synthetic asset", startOperationId: EnterpriseValues.newId(),
                                 startedAtMillis: 1_800_000_000_000, startMeterId: nil)
        }
        XCTAssertEqual(held.openTrip(id: tripId)?.assetId, asset)
        XCTAssertEqual(held.openTrip(assetId: asset)?.id, tripId)
        XCTAssertEqual(held.openTrip(assetId: otherAsset)?.id, held.trips[1].id)
        XCTAssertNil(held.openTrip(assetId: operation))

        try held.trips[0].recordTransition(.pause, operationId: operation, declaredAtMillis: 1_800_000_000_001)
        XCTAssertNotNil(held.openTrip(assetId: asset), "a paused trip still holds its vehicle")
        try held.trips[0].recordTransition(.cancel, operationId: start, declaredAtMillis: 1_800_000_000_002)
        XCTAssertNil(held.openTrip(assetId: asset))
        XCTAssertEqual(held.openTrip?.id, held.trips[1].id)
    }

    func testTripChainWaitsOnlyWhileItsPredecessorIsHeldOnThisDevice() throws {
        var snapshot = try pausedAndResumed()
        snapshot.queue[1].nextAttemptAtMillis = 9000
        // A pending start holds its pause even when both would be due in the same pass.
        XCTAssertEqual(EnterpriseQueue.dueBatch(snapshot, nowMillis: 9000).map(\.id), [start, asset])
        snapshot.queue[0].status = .accepted
        snapshot.queue[3].status = .accepted
        XCTAssertEqual(EnterpriseQueue.nextWakeMillis(snapshot), 9000)
        XCTAssertEqual(EnterpriseQueue.dueBatch(snapshot, nowMillis: 9000).map(\.id), [operation])
        EnterpriseQueue.applyFailure(ids: [operation], code: "UNAVAILABLE", countsAttempt: true, to: &snapshot,
                                     nowMillis: 9000, retryAfterMillis: 60_000)
        XCTAssertEqual(EnterpriseQueue.nextWakeMillis(snapshot), 69_000)
        XCTAssertTrue(EnterpriseQueue.dueBatch(snapshot, nowMillis: 68_999).isEmpty, "the resume waits while its pause backs off")
        snapshot.queue[1].status = .exhausted
        XCTAssertTrue(EnterpriseQueue.dueBatch(snapshot, nowMillis: 70_000).isEmpty, "a paused predecessor still holds")
        XCTAssertNil(EnterpriseQueue.nextWakeMillis(snapshot))
        XCTAssertFalse(EnterpriseQueue.canDismiss(snapshot.queue[1], in: snapshot))

        // Any final receipt of the predecessor releases the dependent; the server decides it.
        for receipt in [EnterpriseQueueStatus.accepted, .inReview, .rejected] {
            snapshot.queue[1].status = receipt
            XCTAssertEqual(EnterpriseQueue.dueBatch(snapshot, nowMillis: 70_000).map(\.id), [resume], receipt.rawValue)
            XCTAssertEqual(EnterpriseQueue.nextWakeMillis(snapshot), 0)
        }
        snapshot.queue[1].status = .inReview
        XCTAssertTrue(EnterpriseQueue.canDismiss(snapshot.queue[1], in: snapshot), "a held lifecycle receipt no longer gates")
        EnterpriseQueue.dismiss(id: operation, in: &snapshot)
        XCTAssertNil(snapshot.queue.first { $0.id == operation })
        XCTAssertEqual(EnterpriseQueue.dueBatch(snapshot, nowMillis: 70_000).map(\.id), [resume], "an absent predecessor never holds")
    }

    func testHeldStartReleasesItsChainAndAReviewerApprovalCanStillReceiveIt() throws {
        var snapshot = try pausedAndResumed()
        let finish = "7b0e2a54-0000-4000-8000-000000009609"
        snapshot.trips[0].finishOperationId = finish
        snapshot.trips[0].finishedAtMillis = 4000
        snapshot.queue.append(queueItem(finish, .tripFinish, "trip.finish"))
        EnterpriseQueue.apply([acknowledgement(snapshot.queue[0], .acceptedForReview, code: "ASSET_BUSY")], to: &snapshot, nowMillis: 5000)
        XCTAssertEqual(snapshot.queue[0].status, .inReview)
        XCTAssertFalse(EnterpriseQueue.canDismiss(snapshot.queue[0], in: snapshot), "the held start stays with its trip")
        XCTAssertEqual(EnterpriseQueue.dueBatch(snapshot, nowMillis: 5000).map(\.id), [operation, asset])
        EnterpriseQueue.apply([acknowledgement(snapshot.queue[1], .retry, code: "DEPENDENCY_PENDING")], to: &snapshot, nowMillis: 5000)
        XCTAssertEqual(snapshot.queue[1].status, .pending)
        XCTAssertFalse(EnterpriseQueue.dueBatch(snapshot, nowMillis: 5000).map(\.id).contains(resume))
        let pause = snapshot.queue[1]
        EnterpriseQueue.apply([acknowledgement(pause, .accepted)], to: &snapshot, nowMillis: 40_000)
        XCTAssertEqual(EnterpriseQueue.dueBatch(snapshot, nowMillis: 40_000).map(\.id), [resume, asset])
        snapshot.queue[2].status = .accepted
        XCTAssertEqual(EnterpriseQueue.dueBatch(snapshot, nowMillis: 40_000).map(\.id), [asset, finish])
    }

    func testRejectedStartRefusesItsUnsentStepsLocallyAndLetsThemBeDismissed() throws {
        var snapshot = try pausedAndResumed()
        let finish = "7b0e2a54-0000-4000-8000-000000009609"
        snapshot.trips[0].finishOperationId = finish
        snapshot.trips[0].finishedAtMillis = 4000
        snapshot.queue.append(queueItem(finish, .tripFinish, "trip.finish"))
        snapshot.queue[2].status = .exhausted
        snapshot.queue[2].attempts = EnterpriseQueue.maxAttempts
        EnterpriseQueue.apply([acknowledgement(snapshot.queue[0], .rejected, code: "FORBIDDEN")], to: &snapshot, nowMillis: 5000)
        for id in [operation, resume, finish] {
            let item = try XCTUnwrap(snapshot.queue.first { $0.id == id })
            XCTAssertEqual(item.status, .rejected, id)
            XCTAssertEqual(item.lastCode, EnterpriseQueue.startRejectedCode, id)
            XCTAssertNil(item.receivedAt, "a local refusal is no server receipt")
            XCTAssertTrue(EnterpriseQueue.canDismiss(item, in: snapshot), id)
        }
        XCTAssertEqual(snapshot.queue[3].status, .pending, "unrelated work is untouched")
        XCTAssertEqual(EnterpriseQueue.dueBatch(snapshot, nowMillis: 5000).map(\.id), [asset])
        XCTAssertFalse(EnterpriseQueue.canDismiss(snapshot.queue[0], in: snapshot), "the refused start stays with its trip")
        XCTAssertEqual(snapshot.unsentCount, 1)

        // Removing the refused trip can no longer release an orphaned step to the server.
        snapshot.queue[1].status = .pending
        snapshot.queue[1].lastCode = nil
        EnterpriseQueue.refuseCommandsOfRejectedStarts(in: &snapshot)
        snapshot.trips.removeAll()
        XCTAssertEqual(snapshot.queue[1].status, .rejected)
        XCTAssertEqual(EnterpriseQueue.dueBatch(snapshot, nowMillis: 5000).map(\.id), [asset])
        XCTAssertTrue(EnterpriseQueue.canDismiss(snapshot.queue[0], in: snapshot))
    }

    func testCompanyRefusalOfAHeldStartAlsoRefusesItsUnsentSteps() throws {
        var snapshot = try pausedAndResumed()
        EnterpriseQueue.apply([acknowledgement(snapshot.queue[0], .acceptedForReview, code: "ASSET_BUSY")], to: &snapshot, nowMillis: 5_000)
        let held = snapshot.queue[0]
        let target = EnterpriseReviewExpectation(
            operationId: held.id, payloadDigest: held.operation.payloadDigest, reviewItemId: try XCTUnwrap(held.reviewItemId)
        )
        let refusal = EnterpriseReviewResolution(
            operationId: held.id, payloadDigest: held.operation.payloadDigest, reviewItemId: target.reviewItemId,
            resolutionId: EnterpriseValues.newId(), outcome: .refused, reason: "Synthetic decision",
            resolvedAt: "2026-11-15T12:30:00Z", entityRevision: nil
        )
        EnterpriseQueue.applyReviews([refusal], for: [target], to: &snapshot, nowMillis: 6_000)
        XCTAssertEqual(snapshot.queue[0].lastCode, "ASSET_BUSY", "the original receipt stays")
        for id in [operation, resume] {
            let item = try XCTUnwrap(snapshot.queue.first { $0.id == id })
            XCTAssertEqual(item.status, .rejected, id)
            XCTAssertEqual(item.lastCode, EnterpriseQueue.startRejectedCode, id)
        }
        XCTAssertEqual(EnterpriseQueue.dueBatch(snapshot, nowMillis: 6_000).map(\.id), [asset])
    }

    func testStartWaitsForItsDepartureChecklistAndOldSnapshotsStillDecode() throws {
        var snapshot = try pausedAndResumed()
        let run = "7b0e2a54-0000-4000-8000-000000009631"
        let checklist = "7b0e2a54-0000-4000-8000-000000009632"
        let record = snapshot.trips[0]
        var departing = EnterpriseTripRecord(id: record.id, assetId: record.assetId, assetLabel: record.assetLabel,
                                             startOperationId: record.startOperationId, startedAtMillis: record.startedAtMillis,
                                             startMeterId: nil, departureRunId: run)
        departing.lifecycle = record.lifecycle
        snapshot.trips[0] = departing
        snapshot.queue.insert(queueItem(checklist, .checklist, "check.run.complete", entityType: "checklist_run", entityId: run), at: 0)
        XCTAssertEqual(EnterpriseQueue.dueBatch(snapshot, nowMillis: 1000).map(\.id), [checklist, asset],
                       "a start never travels with a departure run the server may not hold yet")
        EnterpriseQueue.apply([acknowledgement(snapshot.queue[0], .retry, code: "UNAVAILABLE")], to: &snapshot, nowMillis: 1000)
        XCTAssertFalse(EnterpriseQueue.dueBatch(snapshot, nowMillis: 1000).map(\.id).contains(start))
        EnterpriseQueue.apply([acknowledgement(snapshot.queue[0], .accepted)], to: &snapshot, nowMillis: 2000)
        XCTAssertEqual(EnterpriseQueue.dueBatch(snapshot, nowMillis: 2000).map(\.id), [start, asset])
        // Another run of the same asset does not hold this start.
        snapshot.queue[0] = queueItem(checklist, .checklist, "check.run.complete", entityType: "checklist_run",
                                      entityId: "7b0e2a54-0000-4000-8000-000000009633")
        XCTAssertEqual(EnterpriseQueue.dueBatch(snapshot, nowMillis: 2000).map(\.id), [checklist, start, asset])

        var stored = try XCTUnwrap(JSONSerialization.jsonObject(with: JSONEncoder().encode(snapshot.trips[0])) as? [String: Any])
        XCTAssertEqual(stored["departureRunId"] as? String, run)
        for key in ["departureRunId", "missionId", "lifecycle"] { stored.removeValue(forKey: key) }
        let legacy = try JSONDecoder().decode(EnterpriseTripRecord.self, from: JSONSerialization.data(withJSONObject: stored))
        XCTAssertNil(legacy.departureRunId)
        XCTAssertNil(legacy.missionId)
        XCTAssertEqual(legacy.localState, .running)
    }
}

extension EnterpriseTripLifecycleTests {
    private func submitEnvelope() throws -> EnterpriseEnvelope {
        let row = try XCTUnwrap(vectors().first { $0.first == "submit-first-revision-after-finish" })
        return try decodeEnvelope(try XCTUnwrap(DeviceIdentityWire.object(hex(row[4]))))
    }

    private func returnedReview(sequence: Int64 = 3) throws -> EnterpriseTripAuthorReview {
        try EnterpriseTripAuthorReview.read([
            "trip_id": tripId, "review_state": "RETURNED", "revision": 1, "sequence": sequence,
            "reason": "Review the expense", "recorded_at": "2026-11-15T16:00:00Z", "data_mode": "SYNTHETIC"
        ], tripId: tripId)
    }

    func testSubmissionReplaysEverySharedSubmitVector() throws {
        let cases = try vectors().filter { $0.count == 5 && $0[1] == "SUBMIT" }
        XCTAssertEqual(cases.count, 4)
        for row in cases {
            let data = try hex(row[4])
            let object = try XCTUnwrap(DeviceIdentityWire.object(data))
            let envelope = try decodeEnvelope(object)
            let entity = try XCTUnwrap(object["entity"] as? [String: Any])
            let revision = try XCTUnwrap((entity["expected_revision"] as? NSNumber)?.int64Value)
            let finish = (object["depends_on"] as? [String])?.first
            if row[3] == "OK" {
                let sealed = try EnterpriseOperationBuilder.submitTrip(
                    envelope: envelope, tripId: tripId, revision: revision, finishOperationId: finish
                )
                XCTAssertEqual(sealed.canonical, data, row[0])
            } else {
                XCTAssertThrowsError(try EnterpriseOperationBuilder.submitTrip(
                    envelope: envelope, tripId: tripId, revision: revision, finishOperationId: finish
                ), row[0])
            }
        }
    }

    private func finishedForSubmission(_ env: EnterpriseEnvelope) throws -> EnterprisePartitionSnapshot {
        var snapshot = EnterprisePartitionSnapshot(partition: env.partition, membershipId: env.membershipId)
        snapshot.enrollment = EnterpriseEnrollment(membershipId: env.membershipId, enrollmentId: env.enrollmentId, revision: 1)
        var trip = EnterpriseTripRecord(id: tripId, assetId: asset, assetLabel: "Fixture",
            startOperationId: start, startedAtMillis: 1_000, startMeterId: nil, authorMembershipId: env.membershipId)
        let finish = "7b0e2a54-0000-4000-8000-000000009603"
        trip.finishOperationId = finish
        trip.finishedAtMillis = 2_000
        snapshot.trips = [trip]
        snapshot.queue = [queueItem(start, .tripStart, "trip.start"), queueItem(finish, .tripFinish, "trip.finish")]
        return snapshot
    }

    func testSubmissionWaitsForFinishAndNeverSendsAfterARefusedStart() throws {
        let env = try submitEnvelope()
        var snapshot = try finishedForSubmission(env)
        try snapshot.enqueueTripSubmission(envelope: env, tripId: tripId, returning: nil, summary: "Fixture", nowMillis: 3_000)
        XCTAssertThrowsError(try snapshot.enqueueTripSubmission(envelope: env, tripId: tripId, returning: nil,
                                                                 summary: "Fixture", nowMillis: 3_001))
        XCTAssertEqual(EnterpriseQueue.dueBatch(snapshot, nowMillis: 4_000).map(\.id), [start])
        let rejected = acknowledgement(snapshot.queue[0], .rejected, code: "FORBIDDEN")
        EnterpriseQueue.apply([rejected], to: &snapshot, nowMillis: 4_000)
        XCTAssertEqual(snapshot.queue.last?.status, .rejected)
        XCTAssertEqual(snapshot.queue.last?.lastCode, EnterpriseQueue.startRejectedCode)
        XCTAssertTrue(EnterpriseQueue.dueBatch(snapshot, nowMillis: 4_000).isEmpty)
    }

    func testOnlyAnAcceptedSubmissionCanBeReturnedAndHiddenReceiptsSurviveRelaunch() throws {
        let env = try submitEnvelope()
        let review = try returnedReview()
        var snapshot = try finishedForSubmission(env)
        try snapshot.enqueueTripSubmission(envelope: env, tripId: tripId, returning: nil, summary: "Fixture", nowMillis: 3_000)
        snapshot.queue[0].status = .accepted
        snapshot.queue[1].status = .accepted
        XCTAssertEqual(EnterpriseQueue.dueBatch(snapshot, nowMillis: 4_000).map(\.id), [env.operationId])
        let next = EnterpriseEnvelope(partition: env.partition, membershipId: env.membershipId, enrollmentId: env.enrollmentId,
                                      operationId: EnterpriseValues.newId(), declared: env.declared)
        XCTAssertThrowsError(try snapshot.enqueueTripSubmission(envelope: next, tripId: tripId, returning: review,
                                                                 summary: "Fixture", nowMillis: 4_000))
        let accepted = acknowledgement(snapshot.queue[2], .accepted)
        var unconfirmed = snapshot
        let mismatch = EnterpriseAcknowledgement(operationId: accepted.operationId, payloadDigest: accepted.payloadDigest,
            result: .accepted, code: nil, entityRevision: 9, receivedAt: accepted.receivedAt, reviewItemId: nil, warnings: [])
        EnterpriseQueue.apply([mismatch], to: &unconfirmed, nowMillis: 4_000)
        XCTAssertEqual(unconfirmed.queue.last?.status, .pending)
        XCTAssertNil(unconfirmed.acceptedTripRevision(tripId))
        EnterpriseQueue.apply([accepted], to: &snapshot, nowMillis: 4_000)
        EnterpriseQueue.dismiss(id: env.operationId, in: &snapshot)
        let data = try JSONEncoder().encode(snapshot)
        var restored = try JSONDecoder().decode(EnterprisePartitionSnapshot.self, from: data)
        XCTAssertEqual(restored.queue.last?.dismissedFromQueue, true)
        XCTAssertEqual(restored.acceptedTripRevision(tripId), 1)
        try restored.enqueueTripSubmission(envelope: next, tripId: tripId, returning: review, summary: "Fixture", nowMillis: 5_000)
        XCTAssertNil(restored.acceptedTripRevision(tripId))
        XCTAssertEqual(restored.trips.first?.submissionOperationIds, [env.operationId, next.operationId])
        let body = try XCTUnwrap(DeviceIdentityWire.object(try XCTUnwrap(restored.queue.last).operation.canonical))
        XCTAssertEqual(body["depends_on"] as? [String], [])
        let entity = try XCTUnwrap(body["entity"] as? [String: Any])
        XCTAssertEqual(entity["expected_revision"] as? Int, 1)
        XCTAssertFalse(String(decoding: try JSONEncoder().encode(restored), as: UTF8.self).contains(review.reason))
        restored.queue[3].status = .accepted
        restored.queue[3].entityRevision = 2
        restored.queue[3].receivedAt = "2026-11-15T16:05:00Z"
        XCTAssertEqual(restored.acceptedTripRevision(tripId), 2)
        XCTAssertThrowsError(try restored.enqueueTripSubmission(envelope: next, tripId: tripId, returning: review,
                                                                 summary: "Fixture", nowMillis: 6_000))
    }

    func testReviewRejectsOtherTripsMalformedReasonsStaleDecisionsAndChangedOwners() throws {
        var body: [String: Any] = ["trip_id": tripId, "review_state": "RETURNED", "revision": 1, "sequence": 3,
                                   "reason": "Review the expense", "recorded_at": "2026-11-15T16:00:00Z", "data_mode": "SYNTHETIC"]
        let current = try returnedReview()
        let changed = try returnedReview(sequence: 4)
        XCTAssertTrue(current.canReplace(nil, revision: 1))
        XCTAssertTrue(changed.canReplace(current, revision: 1))
        XCTAssertFalse(current.canReplace(changed, revision: 1))
        XCTAssertFalse(current.canReplace(nil, revision: 2))
        XCTAssertTrue(current.confirmsReturn(current))
        XCTAssertFalse(changed.confirmsReturn(current))
        let malformed: [(String, Any)] = [("reason", ""), ("reason", "a\nb"), ("reason", String(repeating: "x", count: 281)),
                             ("review_state", "APPROVED"), ("revision", true), ("revision", 1.0), ("sequence", 0),
                             ("trip_id", asset), ("extra", 1), ("data_mode", "LIVE"), ("recorded_at", "invalid")]
        for (key, value) in malformed {
            var invalid = body
            invalid[key] = value
            XCTAssertThrowsError(try EnterpriseTripAuthorReview.read(invalid, tripId: tripId))
        }
        body["review_state"] = "APPROVED"
        body["reason"] = ""
        let approved = try EnterpriseTripAuthorReview.read(body, tripId: tripId)
        XCTAssertFalse(approved.canReplace(current, revision: 1))
        XCTAssertFalse(approved.confirmsReturn(current))
        let env = try submitEnvelope()
        var snapshot = try finishedForSubmission(env)
        snapshot.membershipId = EnterpriseValues.newId()
        XCTAssertThrowsError(try snapshot.enqueueTripSubmission(envelope: env, tripId: tripId, returning: nil,
                                                                 summary: "Fixture", nowMillis: 4_000))
        XCTAssertEqual(snapshot.queue.count, 2)
    }
}

/// B-BR-EMP-781, 782: the Kotlin cases of `ReviewNextStepTest`, `EnterpriseTripLocalTest` and `EnterpriseTripFlowTest`.
extension EnterpriseTripLifecycleTests {
    func testEachDecisionNamesExactlyOneNextActor() {
        let shared: [(String, EnterpriseReviewNextStep)] = [
            ("SUBMITTED", .company), ("IN_REVIEW", .company), ("APPROVED", .approved), ("REJECTED", .closed), ("RETURNED", .blocked),
        ]
        for (name, step) in shared {
            XCTAssertEqual(EnterpriseTripAuthorReview.State(rawValue: name).flatMap { .of($0, canCorrect: false) }, step, name)
            XCTAssertEqual(EnterpriseExpenseAuthorReview.State(rawValue: name).flatMap { .of($0, canCorrect: false) }, step, name)
            XCTAssertEqual(EnterpriseFuelingAuthorReview.State(rawValue: name).flatMap { .of($0, canCorrect: false) }, step, name)
        }
        XCTAssertEqual(EnterpriseReviewNextStep.of(EnterpriseTripAuthorReview.State.returned, canCorrect: true), .tripAuthor)
        XCTAssertEqual(EnterpriseReviewNextStep.of(EnterpriseExpenseAuthorReview.State.returned, canCorrect: true), .author)
        XCTAssertEqual(EnterpriseReviewNextStep.of(EnterpriseFuelingAuthorReview.State.returned, canCorrect: true), .author)
        // A correction right changes nothing after an approval or a refusal.
        XCTAssertEqual(EnterpriseReviewNextStep.of(EnterpriseExpenseAuthorReview.State.approved, canCorrect: true), .approved)
        XCTAssertEqual(EnterpriseReviewNextStep.of(EnterpriseTripAuthorReview.State.rejected, canCorrect: true), .closed)
        XCTAssertNil(EnterpriseReviewNextStep.of(EnterpriseFuelingAuthorReview.State.cancelled, canCorrect: false))
    }

    /// A finished trip that this device recorded with real operations, submitted and accepted at its first revision.
    private func submittedTrip() throws -> EnterprisePartitionSnapshot {
        let env = try submitEnvelope()
        func envelope(_ id: String, _ occurredAt: String) -> EnterpriseEnvelope {
            EnterpriseEnvelope(partition: env.partition, membershipId: env.membershipId, enrollmentId: env.enrollmentId, operationId: id,
                               declared: EnterpriseTimeDeclaration(occurredAt: occurredAt, entryZone: "America/Sao_Paulo", deviceOffsetSeconds: -10_800))
        }
        let begin = "2026-11-15T12:00:00Z"
        let end = "2026-11-15T15:00:00Z"
        let finishId = EnterpriseValues.newId()
        let started = try EnterpriseOperationBuilder.startTrip(
            envelope: envelope(start, begin), tripId: tripId, assetId: asset, driverEmployeeId: EnterpriseValues.newId(),
            evidence: .missing(reason: "Panel off"), departureRunId: nil
        )
        let finished = try EnterpriseOperationBuilder.finishTrip(
            envelope: envelope(finishId, end), tripId: tripId, evidence: .missing(reason: "Panel off"), startOperationId: start, returnRunId: nil
        )
        var snapshot = EnterprisePartitionSnapshot(partition: env.partition, membershipId: env.membershipId)
        snapshot.enrollment = EnterpriseEnrollment(membershipId: env.membershipId, enrollmentId: env.enrollmentId, revision: 1)
        var trip = EnterpriseTripRecord(id: tripId, assetId: asset, assetLabel: "Fixture", startOperationId: start,
                                        startedAtMillis: try XCTUnwrap(EnterpriseValues.parseInstantMillis(begin)), startMeterId: nil,
                                        authorMembershipId: env.membershipId)
        trip.finishOperationId = finishId
        trip.finishedAtMillis = try XCTUnwrap(EnterpriseValues.parseInstantMillis(end))
        snapshot.trips = [trip]
        snapshot.queue = [
            EnterpriseQueueItem(operation: started, kind: .tripStart, summary: "Start", createdAtMillis: 1),
            EnterpriseQueueItem(operation: finished, kind: .tripFinish, summary: "Finish", createdAtMillis: 2),
        ]
        try snapshot.enqueueTripSubmission(envelope: env, tripId: tripId, returning: nil, summary: "Submit", nowMillis: 3)
        for index in snapshot.queue.indices {
            snapshot.queue[index].status = .accepted
            snapshot.queue[index].entityRevision = 1
            snapshot.queue[index].receivedAt = "2026-11-15T15:30:00Z"
        }
        return snapshot
    }

    private func write(_ text: String, _ review: EnterpriseTripAuthorReview, in snapshot: inout EnterprisePartitionSnapshot,
                       operationId: String = EnterpriseValues.newId()) throws {
        try snapshot.enqueueReturnedNote(operationId: operationId, eventId: EnterpriseValues.newId(), returning: review, text: text,
                                         summary: "Note", nowMillis: 9_000)
    }

    func testAReturnedTripTakesANoteAtItsFinishAndGoesBackOnlyAfterTheNoteWasReceived() throws {
        var snapshot = try submittedTrip()
        let review = try returnedReview()
        XCTAssertThrowsError(try write("   ", review, in: &snapshot))
        XCTAssertThrowsError(try write(String(repeating: "x", count: 281), review, in: &snapshot))
        XCTAssertThrowsError(try write("Late", review, in: &snapshot, operationId: start), "A repeated operation is another record")
        XCTAssertEqual(snapshot.queue.count, 3)
        try write(" Queue at the dock ", review, in: &snapshot)
        let note = try XCTUnwrap(snapshot.queue.last)
        XCTAssertEqual(note.kind, .tripEvent)
        XCTAssertEqual(note.status, .pending)
        let body = try EnterpriseCanonicalJson.parse(note.operation.canonical)
        let finish = try EnterpriseCanonicalJson.parse(snapshot.queue[1].operation.canonical)
        for key in ["occurred_at", "entry_zone", "device_offset_seconds"] {
            XCTAssertEqual(body[key], finish[key], "Declared at the finish, not at the time of writing")
        }
        XCTAssertEqual(body["payload"]?["type"]?.textValue, "NOTE")
        XCTAssertEqual(body["payload"]?["text"]?.textValue, "Queue at the dock")
        XCTAssertEqual(snapshot.trips.first?.events?.count, 1)
        XCTAssertEqual(snapshot.trips.first?.localState, .finished)

        let env = try submitEnvelope()
        let next = EnterpriseEnvelope(partition: env.partition, membershipId: env.membershipId, enrollmentId: env.enrollmentId,
                                      operationId: EnterpriseValues.newId(), declared: env.declared)
        for status in [EnterpriseQueueStatus.pending, .exhausted] {
            snapshot.queue[3].status = status
            XCTAssertThrowsError(try snapshot.enqueueTripSubmission(envelope: next, tripId: tripId, returning: review, summary: "Again", nowMillis: 9_500)) {
                XCTAssertEqual($0 as? EnterpriseQueueError, .entryNotReceived, "The trip does not overtake its note")
            }
        }
        XCTAssertEqual(snapshot.queue.count, 4)
        // A held entry has its final receipt.
        snapshot.queue[3].status = .inReview
        XCTAssertFalse(snapshot.hasUnconfirmedEntries(try XCTUnwrap(snapshot.trips.first)))
        try snapshot.enqueueTripSubmission(envelope: next, tripId: tripId, returning: review, summary: "Again", nowMillis: 9_500)
        XCTAssertThrowsError(try write("Too late", review, in: &snapshot), "The trip went back: the earlier return admits no more notes")
        let restored = try JSONDecoder().decode(EnterprisePartitionSnapshot.self, from: JSONEncoder().encode(snapshot))
        XCTAssertEqual(restored, snapshot)
    }

    func testOnlyTheCompanysReturnOfASubmittedTripAdmitsANote() throws {
        let review = try returnedReview()
        var snapshot = try submittedTrip()
        let opened = try EnterpriseTripAuthorReview.read([
            "trip_id": tripId, "review_state": "IN_REVIEW", "revision": 1, "sequence": 2, "reason": "",
            "recorded_at": "2026-11-15T16:00:00Z", "data_mode": "SYNTHETIC",
        ], tripId: tripId)
        XCTAssertThrowsError(try write("Under review", opened, in: &snapshot))
        var locked = snapshot
        locked.locked = true
        XCTAssertThrowsError(try write("Ended access", review, in: &locked))
        var other = snapshot
        other.membershipId = EnterpriseValues.newId()
        XCTAssertThrowsError(try write("Another member", review, in: &other))
        var unsent = snapshot
        unsent.trips[0].submissionOperationIds = nil
        XCTAssertThrowsError(try write("Not submitted", review, in: &unsent))
        let note = EnterpriseTripEventFact(operationId: EnterpriseValues.newId(), eventId: EnterpriseValues.newId(), type: .note, text: "Dock",
                                           declaredAtMillis: try XCTUnwrap(snapshot.trips[0].finishedAtMillis) + 1)
        XCTAssertThrowsError(try snapshot.trips[0].recordReturnedNote(note), "Only exactly at the finish")
        XCTAssertThrowsError(try snapshot.trips[0].recordEvent(note))
    }
}
