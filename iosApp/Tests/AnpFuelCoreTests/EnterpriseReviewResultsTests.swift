import XCTest
@testable import AnpFuelCore

/// The company's decision on a held record: the shared review-v1 vectors, its own pace and the effective state.
final class EnterpriseReviewResultsTests: XCTestCase {
    private let account = "7b0e2a54-0000-4000-8000-000000008510"
    private let organization = "7b0e2a54-0000-4000-8000-000000000001"
    private let enrollment = EnterpriseEnrollment(
        membershipId: "7b0e2a54-0000-4000-8000-000000008511", enrollmentId: "7b0e2a54-0000-4000-8000-000000008513", revision: 1
    )
    private let received = "2026-11-15T12:00:01Z"

    private func home() throws -> EnterprisePartition {
        try XCTUnwrap(EnterprisePartition(accountId: account, origin: "https://api.example.invalid", organizationId: organization))
    }

    private func vectors() throws -> [[String]] {
        #if SWIFT_PACKAGE
        var url = URL(fileURLWithPath: #filePath)
        for _ in 0..<4 { url.deleteLastPathComponent() }
        url = url.appendingPathComponent("contracts/testdata/enterprise/sync/review-v1.psv")
        #else
        let url = try XCTUnwrap(Bundle(for: Self.self).url(forResource: "review-v1", withExtension: "psv"))
        #endif
        let content = try Data(contentsOf: url)
        XCTAssertEqual(EnterpriseCanonicalJson.sha256Hex(content), "db1e7499590d6c5e226f77be4f5962ec43ad0411356fcb4c1cdecfb8a5683dd8")
        return try XCTUnwrap(String(data: content, encoding: .utf8)).split(whereSeparator: \.isNewline).dropFirst().map {
            $0.split(separator: "|", omittingEmptySubsequences: false).map(String.init)
        }
    }

    private func hex(_ raw: String) throws -> Data {
        let bytes = Array(raw.utf8)
        func digit(_ byte: UInt8) throws -> UInt8 {
            switch byte {
            case 0x30...0x39: return byte - 0x30
            case 0x61...0x66: return byte - 0x61 + 10
            default: throw EnterpriseProtocolFailure.invalid
            }
        }
        return try Data(stride(from: 0, to: bytes.count, by: 2).map { try digit(bytes[$0]) * 16 + digit(bytes[$0 + 1]) })
    }

    private func outcome(_ work: () throws -> Void) -> String {
        do {
            try work()
            return "OK"
        } catch let failure as EnterpriseProtocolFailure {
            switch failure {
            case .invalid: return "INVALID"
            case .limit: return "LIMIT"
            case .binding: return "BINDING"
            case .digest: return "DIGEST"
            }
        } catch {
            return "\(error)"
        }
    }

    private func expectations(_ value: EnterpriseJson?) throws -> [EnterpriseReviewExpectation] {
        try XCTUnwrap(value?.arrayValue).map { item in
            EnterpriseReviewExpectation(
                operationId: try XCTUnwrap(item["operation_id"]?.textValue), payloadDigest: try XCTUnwrap(item["payload_digest"]?.textValue),
                reviewItemId: item["review_item_id"]?.textValue ?? ""
            )
        }
    }

    func testSharedVectorsBindEveryDecisionToItsQuestion() throws {
        let rows = try vectors()
        XCTAssertEqual(rows.count, 137)
        for row in rows {
            let (name, operation, input) = (row[0], row[1], try hex(row[2]))
            switch operation {
            case "RESOLUTION":
                var parsed: EnterpriseReviewResolution?
                XCTAssertEqual(outcome { parsed = try EnterpriseReviewWire.parseResolution(input) }, row[4], name)
                if let parsed { XCTAssertEqual(try EnterpriseReviewWire.canonical(parsed), try hex(row[5]), name) }
            case "REQUEST":
                // This device only writes requests. Those the server refuses to read are its own tests.
                guard let fields = try? EnterpriseCanonicalJson.parse(input), row[4] == "OK" || name == "request-51-selectors" else { continue }
                var body: Data?
                let result = outcome {
                    body = try EnterpriseReviewWire.requestBody(
                        requestId: fields["request_id"]?.textValue ?? "", familyId: fields["family_id"]?.textValue ?? "",
                        accessToken: fields["access_token"]?.textValue ?? "",
                        enrollment: EnterpriseEnrollment(membershipId: fields["membership_id"]?.textValue ?? "",
                                                         enrollmentId: fields["enrollment_id"]?.textValue ?? "", revision: 1),
                        expected: try expectations(fields["selectors"])
                    )
                }
                XCTAssertEqual(result, row[4], name)
                if let body { XCTAssertEqual(body, try hex(row[5]), name) }
            default:
                let context = try EnterpriseCanonicalJson.parse(try hex(row[3]))
                let source = try XCTUnwrap(context["source"])
                let partition = try XCTUnwrap(EnterprisePartition(
                    accountId: source["owner_account_id"]?.textValue ?? "", origin: source["api_origin"]?.textValue ?? "",
                    organizationId: source["org_id"]?.textValue ?? ""
                ), name)
                let device = EnterpriseEnrollment(membershipId: source["membership_id"]?.textValue ?? "",
                                                  enrollmentId: source["enrollment_id"]?.textValue ?? "", revision: 1)
                let request = try XCTUnwrap(context["request"]?["request_id"]?.textValue)
                let expected = try expectations(context["expected"])
                XCTAssertEqual(outcome {
                    let answers = try EnterpriseReviewWire.parseResponse(
                        input, requestId: request, partition: partition, enrollment: device, expected: expected
                    )
                    XCTAssertEqual(answers.count, expected.count, name)
                }, row[4], name)
            }
        }
    }

    private func expense(_ snapshot: inout EnterprisePartitionSnapshot, at millis: Int64 = 1_000) throws -> String {
        let operation = try EnterpriseOperationBuilder.submitExpense(
            envelope: EnterpriseEnvelope(
                partition: snapshot.partition, membershipId: enrollment.membershipId, enrollmentId: enrollment.enrollmentId,
                operationId: EnterpriseValues.newId(),
                declared: EnterpriseTimeDeclaration(occurredAt: "2026-11-15T12:00:00Z", entryZone: "UTC", deviceOffsetSeconds: 0)
            ),
            expenseId: EnterpriseValues.newId(), assetId: "7b0e2a54-0000-4000-8000-000000009721", category: "TOLL",
            paidCentavos: 1250, companyCentavos: 1250, payer: .company
        )
        try EnterpriseQueue.enqueue(
            EnterpriseQueueItem(operation: operation, kind: .expense, summary: "Fixture", createdAtMillis: millis), into: &snapshot
        )
        return operation.operationId
    }

    private func held(_ count: Int = 1, code: String = "PERMISSION_CHANGED") throws -> EnterprisePartitionSnapshot {
        var snapshot = EnterprisePartitionSnapshot(partition: try home(), membershipId: enrollment.membershipId)
        snapshot.enrollment = enrollment
        for index in 0..<count { _ = try expense(&snapshot, at: Int64(index + 1) * 1_000) }
        EnterpriseQueue.apply(snapshot.queue.map { item in
            EnterpriseAcknowledgement(
                operationId: item.id, payloadDigest: item.operation.payloadDigest, result: .acceptedForReview, code: code,
                entityRevision: nil, receivedAt: received, reviewItemId: EnterpriseValues.newId(), warnings: ["CLOCK_SKEW"]
            )
        }, to: &snapshot, nowMillis: 5_000)
        return snapshot
    }

    private func decision(_ target: EnterpriseReviewExpectation, _ outcome: EnterpriseReviewOutcome,
                          at time: String = "2026-11-15T12:30:00Z") -> EnterpriseReviewResolution {
        EnterpriseReviewResolution(
            operationId: target.operationId, payloadDigest: target.payloadDigest, reviewItemId: target.reviewItemId,
            resolutionId: EnterpriseValues.newId(), outcome: outcome, reason: outcome == .refused ? "Synthetic decision" : "",
            resolvedAt: time, entityRevision: outcome == .accepted ? 1 : nil
        )
    }

    func testDecisionSetsTheEffectiveStateAndKeepsTheOriginalReceipt() throws {
        var snapshot = try held(3)
        let targets = EnterpriseQueue.dueReviews(snapshot, nowMillis: 5_000)
        XCTAssertEqual(targets.map(\.operationId), snapshot.queue.map(\.id))
        XCTAssertTrue(EnterpriseQueue.dueBatch(snapshot, nowMillis: 5_000).isEmpty, "a held record is never delivered again")
        XCTAssertNil(EnterpriseQueue.nextWakeMillis(snapshot))
        XCTAssertFalse(EnterpriseQueue.canDismiss(snapshot.queue[0], in: snapshot), "an undecided record cannot be hidden")

        EnterpriseQueue.applyReviews([decision(targets[0], .accepted), decision(targets[1], .refused), nil],
                                     for: targets, to: &snapshot, nowMillis: 6_000)
        XCTAssertEqual(snapshot.queue.map(\.status), [.accepted, .rejected, .inReview])
        XCTAssertEqual(snapshot.queue.map(\.entityRevision), [1, nil, nil])
        for item in snapshot.queue {
            XCTAssertEqual(item.receivedAt, received)
            XCTAssertEqual(item.lastCode, "PERMISSION_CHANGED")
            XCTAssertEqual(item.clockSkew, true)
        }
        XCTAssertEqual(snapshot.queue[1].resolution?.reason, "Synthetic decision")

        // Only the undecided record is asked about again, at its own pace or when the person asks.
        XCTAssertTrue(EnterpriseQueue.dueReviews(snapshot, nowMillis: 6_001).isEmpty)
        XCTAssertEqual(EnterpriseQueue.nextReviewMillis(snapshot), 6_000 + EnterpriseQueue.reviewPaceMillis)
        EnterpriseQueue.askReviewsNow(in: &snapshot)
        XCTAssertEqual(EnterpriseQueue.dueReviews(snapshot, nowMillis: 6_001), [targets[2]])

        // A later answer never replaces a decision.
        EnterpriseQueue.applyReviews([decision(targets[0], .refused)], for: [targets[0]], to: &snapshot, nowMillis: 7_000)
        XCTAssertEqual(snapshot.queue[0].status, .accepted)
        let restored = try JSONDecoder().decode(EnterprisePartitionSnapshot.self, from: JSONEncoder().encode(snapshot))
        XCTAssertEqual(restored, snapshot)
    }

    func testFailuresDecideNothingAndBackOffApartFromDelivery() throws {
        var snapshot = try held()
        let targets = EnterpriseQueue.dueReviews(snapshot, nowMillis: 5_000)
        EnterpriseQueue.applyReviewFailure(targets, countsAttempt: false, to: &snapshot, nowMillis: 5_000, retryAfterMillis: nil)
        XCTAssertNil(snapshot.queue[0].reviewAttempts, "no question was asked")
        XCTAssertEqual(EnterpriseQueue.nextReviewMillis(snapshot), 5_000 + EnterpriseQueue.baseBackoffMillis)

        EnterpriseQueue.applyReviewFailure(targets, countsAttempt: true, to: &snapshot, nowMillis: 10_000, retryAfterMillis: 90_000)
        XCTAssertEqual(EnterpriseQueue.nextReviewMillis(snapshot), 100_000)
        EnterpriseQueue.askReviewsNow(in: &snapshot)
        XCTAssertTrue(EnterpriseQueue.dueReviews(snapshot, nowMillis: 99_999).isEmpty, "asking does not reset a counted wait")
        XCTAssertEqual(snapshot.queue[0].attempts, 0)
        XCTAssertEqual(snapshot.queue[0].status, .inReview)

        // A decision made before the receipt it answers belongs to something else.
        EnterpriseQueue.applyReviews([decision(targets[0], .accepted, at: "2026-11-15T12:00:00Z")], for: targets, to: &snapshot, nowMillis: 100_000)
        XCTAssertEqual(snapshot.queue[0].status, .inReview)
        XCTAssertNil(snapshot.queue[0].resolution)
        XCTAssertEqual(snapshot.queue[0].reviewAttempts, 2)
        EnterpriseQueue.applyReviews([], for: targets, to: &snapshot, nowMillis: 100_000)
        XCTAssertEqual(snapshot.queue[0].reviewAttempts, 2, "an incomplete answer changes nothing")
    }

    func testOnlyTheDeviceThatSignedARecordAsksAboutIt() throws {
        var snapshot = try held()
        let other = EnterpriseEnrollment(membershipId: enrollment.membershipId, enrollmentId: EnterpriseValues.newId(), revision: 1)
        snapshot.enrollment = other
        XCTAssertTrue(EnterpriseQueue.dueReviews(snapshot, nowMillis: 5_000).isEmpty)
        XCTAssertNil(EnterpriseQueue.nextReviewMillis(snapshot))
        snapshot.enrollment = enrollment
        snapshot.locked = true
        XCTAssertTrue(EnterpriseQueue.dueReviews(snapshot, nowMillis: 5_000).isEmpty)
    }

    func testReviewedOrphanCostReleasesOrRefusesItsPhoto() throws {
        for outcome in [EnterpriseReviewOutcome.accepted, .refused] {
            var snapshot = try held(code: "ORPHAN_REFERENCE")
            let item = snapshot.queue[0]
            snapshot.attachments = [EnterpriseAttachmentItem(
                documentId: EnterpriseValues.newId(), declarationId: EnterpriseValues.newId(), linkId: EnterpriseValues.newId(),
                sha256: String(repeating: "b", count: 64), bytes: 10, targetKind: "EXPENSE", targetId: item.operation.entityId,
                ownerOperationId: item.id
            )]
            XCTAssertNil(EnterpriseQueue.dueAttachment(snapshot, nowMillis: 5_000))
            let targets = EnterpriseQueue.dueReviews(snapshot, nowMillis: 5_000)
            EnterpriseQueue.applyReviews([decision(targets[0], outcome)], for: targets, to: &snapshot, nowMillis: 6_000)
            XCTAssertEqual(snapshot.attachments[0].status, outcome == .accepted ? .pending : .refused)
        }
    }

    func testOverviewKeepsHiddenRefusalsInTheHistory() throws {
        var snapshot = try held(3)
        _ = try expense(&snapshot, at: 9_000)
        let targets = EnterpriseQueue.dueReviews(snapshot, nowMillis: 5_000)
        EnterpriseQueue.applyReviews([decision(targets[0], .accepted), decision(targets[1], .refused), nil],
                                     for: targets, to: &snapshot, nowMillis: 6_000)
        let ids = snapshot.queue.map(\.id)
        var overview = EnterpriseSyncOverview(snapshot)
        XCTAssertEqual(overview.pending.map(\.id), [ids[3], ids[2], ids[1]], "an accepted record without photos is done")
        XCTAssertEqual([overview.saved, overview.review, overview.refused(.pending), overview.accepted], [1, 1, 1, 1])
        XCTAssertEqual(overview.oldestPendingMillis, 2_000)
        XCTAssertEqual(overview.latestReceiptMillis, EnterpriseValues.parseInstantMillis(received))

        XCTAssertTrue(EnterpriseQueue.canDismiss(snapshot.queue[1], in: snapshot))
        EnterpriseQueue.dismiss(id: ids[1], in: &snapshot)
        overview = EnterpriseSyncOverview(snapshot)
        XCTAssertEqual(overview.pending.map(\.id), [ids[3], ids[2]])
        XCTAssertEqual(overview.history.map(\.id), ids.reversed())
        XCTAssertEqual([overview.refused(.pending), overview.refused(.history)], [0, 1])
        XCTAssertNotNil(snapshot.queue[1].resolution, "hiding changes visibility only")
    }
}
