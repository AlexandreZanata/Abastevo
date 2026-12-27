import Foundation
import XCTest
@testable import AnpFuelCore

/// Departure and spot checklists filled on this device (Android `ChecklistBook` rules).
final class EnterpriseChecklistRunTests: XCTestCase {
    private let account = "7b0e2a54-0000-4000-8000-000000009901"
    private let organization = "7b0e2a54-0000-4000-8000-000000009902"
    private let member = "7b0e2a54-0000-4000-8000-000000009903"
    private let enrollment = "7b0e2a54-0000-4000-8000-000000009904"
    private let asset = "7b0e2a54-0000-4000-8000-000000009721"
    private let otherAsset = "7b0e2a54-0000-4000-8000-000000009722"
    private let template = "7b0e2a54-0000-4000-8000-000000009731"
    private let now: Int64 = 1_800_000_000_000
    private let hour: Int64 = 3_600_000

    private func applicable(_ assetId: String? = nil, context: String = "DEPARTURE", mode: String = "WARN",
                            version: Int64 = 1, required: Bool = true, photo: Bool = false) -> EnterpriseChecklistApplicable {
        EnterpriseChecklistApplicable(
            assetId: assetId ?? asset, context: context, required: required, templateId: required ? template : nil,
            name: required ? "Synthetic departure" : nil, version: required ? version : nil,
            items: required ? [
                EnterpriseChecklistItem(position: 1, label: "Synthetic brakes", critical: true, optional: false, photoOnNotOk: photo),
                EnterpriseChecklistItem(position: 2, label: "Synthetic body", critical: false, optional: true, photoOnNotOk: false),
            ] : [],
            policyRevision: required ? 3 : nil, policyMode: required ? mode : nil, evaluatedAtMillis: now,
            validitySeconds: required ? 3_600 : nil
        )
    }

    private func partition() throws -> EnterprisePartition {
        try XCTUnwrap(EnterprisePartition(accountId: account, origin: "https://company.example.invalid", organizationId: organization))
    }

    private func envelope(at millis: Int64) throws -> EnterpriseEnvelope {
        EnterpriseEnvelope(partition: try partition(), membershipId: member, enrollmentId: enrollment,
                           operationId: EnterpriseValues.newId(), declared: .at(epochMillis: millis, zone: .gmt))
    }

    private func book() -> EnterpriseChecklistRunBook { .init(membershipId: member, enrollmentId: enrollment) }

    private func snapshot(_ book: EnterpriseChecklistRunBook) throws -> EnterprisePartitionSnapshot {
        var snapshot = EnterprisePartitionSnapshot(partition: try partition(), membershipId: member)
        snapshot.enrollment = EnterpriseEnrollment(membershipId: member, enrollmentId: enrollment, revision: 1)
        snapshot.checklistRuns = book
        return snapshot
    }

    /// Fills one whole run and returns its sealed command.
    @discardableResult
    private func finish(_ applicable: EnterpriseChecklistApplicable, brakes: EnterpriseChecklistAnswer = .ok, at millis: Int64,
                        in book: inout EnterpriseChecklistRunBook) throws -> (run: EnterpriseChecklistRun, command: EnterpriseSealedOperation) {
        let started = try book.start(applicable, nowMillis: millis)
        try book.answer(runId: started.id, position: 1, answer: brakes, note: "", nowMillis: millis)
        try book.answer(runId: started.id, position: 2, answer: .ok, note: "", nowMillis: millis)
        let command = try book.complete(runId: started.id, envelope: envelope(at: millis), acknowledged: true, nowMillis: millis)
        return (try XCTUnwrap(book.runs.first { $0.id == started.id }), command)
    }

    private func result(_ run: EnterpriseChecklistRun, outcome: EnterpriseChecklistOutcome, revision: Int64 = 1,
                        assetId: String? = nil, version: Int64 = 1) throws -> EnterpriseChecklistRunResult {
        let device = try XCTUnwrap(run.deviceOutcome)
        return EnterpriseChecklistRunResult(
            runId: run.id, assetId: assetId ?? asset, templateId: template, context: run.applicable.context, templateVersion: version,
            policyRevision: 3, serverPolicyRevision: 3, revision: revision, receivedAt: "2027-01-15T08:00:00Z",
            deviceOutcome: device, recheckOutcome: device, outcome: outcome, outcomeDiffers: outcome != device,
            templateSuperseded: false, issues: device == .completedOk ? [] : [1], criticalIssues: device == .completedOk ? [] : [1]
        )
    }

    func testAnUnfinishedRunKeepsItsAnswersAndQuestionsAcrossARestart() throws {
        var book = book()
        let run = try book.start(applicable(), nowMillis: now)
        try book.answer(runId: run.id, position: 1, answer: .notOk, note: "Worn pads", nowMillis: now + 1)

        let root = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString, isDirectory: true)
        defer { try? FileManager.default.removeItem(at: root) }
        XCTAssertTrue(EnterprisePartitionStore(directory: root).save(try snapshot(book)))
        let reopened = EnterprisePartitionStore(directory: root)
        var held = try XCTUnwrap(reopened.load(partition())?.checklistRuns)
        XCTAssertEqual(held, book)

        // The company published another version meanwhile: the started run keeps the one it began with.
        let same = try held.start(applicable(version: 2), nowMillis: now + 2)
        XCTAssertEqual(same.id, run.id)
        XCTAssertEqual(same.answers, [.notOk, nil])
        XCTAssertEqual(same.notes, ["Worn pads", ""])
        XCTAssertEqual(same.applicable.version, 1)
        XCTAssertEqual(same.answered, 1)
        XCTAssertEqual(held.runs.count, 1)

        reopened.purgeAll()
        XCTAssertNil(reopened.load(try partition()), "signing out leaves no answers behind")
    }

    func testVehiclesAndMomentsKeepTheirOwnRun() throws {
        var book = book()
        let departure = try book.start(applicable(), nowMillis: now)
        let spot = try book.start(applicable(context: "AD_HOC"), nowMillis: now)
        let other = try book.start(applicable(otherAsset), nowMillis: now)
        XCTAssertEqual(Set([departure.id, spot.id, other.id]).count, 3)
        XCTAssertEqual(book.open(assetId: asset, context: "DEPARTURE")?.id, departure.id)
        XCTAssertEqual(book.open(assetId: asset, context: "AD_HOC")?.id, spot.id)
        XCTAssertNil(book.latest(assetId: asset, context: "DEPARTURE"))
        XCTAssertThrowsError(try book.start(applicable(context: "RETURN", required: false), nowMillis: now)) {
            XCTAssertEqual($0 as? EnterpriseReturnChecklistError, .notRequired)
        }
    }

    func testAnExpiredRunRefusesAnswersAndGivesWayToANewOne() throws {
        var book = book()
        let run = try book.start(applicable(), nowMillis: now)
        try book.answer(runId: run.id, position: 1, answer: .ok, note: "", nowMillis: now + hour)
        XCTAssertFalse(run.isExpired(nowMillis: now + hour))
        XCTAssertTrue(run.isExpired(nowMillis: now + hour + 1))
        XCTAssertThrowsError(try book.answer(runId: run.id, position: 2, answer: .ok, note: "", nowMillis: now + hour + 1)) {
            XCTAssertEqual($0 as? EnterpriseReturnChecklistError, .expired)
        }
        XCTAssertThrowsError(try book.complete(runId: run.id, envelope: envelope(at: now), acknowledged: true, nowMillis: now + hour + 1))
        let next = try book.start(applicable(version: 2), nowMillis: now + hour + 1)
        XCTAssertNotEqual(next.id, run.id)
        XCTAssertEqual(next.answers, [nil, nil])
        XCTAssertEqual(next.applicable.version, 2)
        XCTAssertEqual(book.runs.map(\.id), [next.id])
    }

    func testFailedRefreshKeepsOnlyAValidOpenRunAndPhotoAdviceTracksTheAnswer() throws {
        var book = book()
        let id = try book.start(applicable(photo: true), nowMillis: now).id
        XCTAssertTrue(book.canResume(assetId: asset, context: "DEPARTURE", nowMillis: now))
        XCTAssertFalse(book.canResume(assetId: otherAsset, context: "DEPARTURE", nowMillis: now))
        XCTAssertFalse(book.canResume(assetId: asset, context: "RETURN", nowMillis: now))
        XCTAssertFalse(book.canResume(assetId: asset, context: "DEPARTURE", nowMillis: now + hour + 1))
        try book.answer(runId: id, position: 1, answer: .notOk, note: "", nowMillis: now)
        try book.answer(runId: id, position: 2, answer: .ok, note: "", nowMillis: now)
        XCTAssertEqual(book.open(assetId: asset, context: "DEPARTURE")?.needsPhoto, true)
        XCTAssertThrowsError(try book.complete(runId: id, envelope: envelope(at: now), acknowledged: true, nowMillis: now)) {
            XCTAssertEqual($0 as? EnterpriseChecklistFailure, .photoRequired)
        }
        XCTAssertEqual(book.open(assetId: asset, context: "DEPARTURE")?.answered, 2)
        try book.answer(runId: id, position: 1, answer: .ok, note: "", nowMillis: now)
        XCTAssertEqual(book.open(assetId: asset, context: "DEPARTURE")?.needsPhoto, false)
        _ = try book.complete(runId: id, envelope: envelope(at: now), acknowledged: false, nowMillis: now)
        XCTAssertFalse(book.canResume(assetId: asset, context: "DEPARTURE", nowMillis: now))
    }

    func testCompletionNeedsEveryAnswerAndTheAcknowledgement() throws {
        var book = book()
        let run = try book.start(applicable(), nowMillis: now)
        try book.answer(runId: run.id, position: 1, answer: .notOk, note: "", nowMillis: now)
        XCTAssertThrowsError(try book.complete(runId: run.id, envelope: envelope(at: now), acknowledged: true, nowMillis: now)) {
            XCTAssertEqual($0 as? EnterpriseChecklistFailure, .incomplete)
        }
        try book.answer(runId: run.id, position: 2, answer: .notApplicable, note: "", nowMillis: now)
        XCTAssertThrowsError(try book.complete(runId: run.id, envelope: envelope(at: now), acknowledged: false, nowMillis: now)) {
            XCTAssertEqual($0 as? EnterpriseReturnChecklistError, .acknowledgementRequired)
        }
        XCTAssertEqual(book.open(assetId: asset, context: "DEPARTURE")?.needsAcknowledgement, true, "a refused completion changes nothing")
        let command = try book.complete(runId: run.id, envelope: envelope(at: now + 5), acknowledged: true, nowMillis: now + 5)
        let done = try XCTUnwrap(book.latest(assetId: asset, context: "DEPARTURE"))
        XCTAssertEqual(done.operationId, command.operationId)
        XCTAssertEqual(done.completedAtMillis, now + 5)
        XCTAssertEqual(done.outcome, .completedWithIssues)
        XCTAssertNil(book.open(assetId: asset, context: "DEPARTURE"))
        XCTAssertThrowsError(try book.answer(runId: run.id, position: 1, answer: .ok, note: "", nowMillis: now + 6))
    }

    func testOnlyTheAnswerOfTheSameRunIsReadAndANewerOneStays() throws {
        var book = book()
        let run = try finish(applicable(mode: "BLOCK"), brakes: .notOk, at: now, in: &book).run
        XCTAssertTrue(run.blocksStart)
        XCTAssertFalse(run.needsAcknowledgement, "a blocking policy asks for nothing")
        XCTAssertEqual(run.blockingItems, ["Synthetic brakes"])
        XCTAssertEqual(book.awaitingResult(assetId: asset).map(\.id), [run.id])
        XCTAssertThrowsError(try book.remember(result(run, outcome: .blocking, assetId: otherAsset)))
        XCTAssertThrowsError(try book.remember(result(run, outcome: .blocking, version: 2)))
        XCTAssertNil(book.runs[0].serverRun)

        // Another member may still release a blocked run, so it is asked for again.
        try book.remember(result(run, outcome: .blocking))
        XCTAssertEqual(book.awaitingResult(assetId: asset).map(\.id), [run.id])
        try book.remember(result(run, outcome: .completedWithIssues, revision: 2))
        XCTAssertFalse(book.runs[0].blocksStart, "the company released the vehicle")
        XCTAssertTrue(book.awaitingResult(assetId: asset).isEmpty)
        try book.remember(result(run, outcome: .blocking))
        XCTAssertEqual(book.runs[0].serverRun?.revision, 2, "an older answer never replaces a newer one")
    }

    func testATripReliesOnTheLastDepartureThatWasNotRefused() throws {
        var book = book()
        let first = try finish(applicable(), at: now, in: &book)
        let second = try finish(applicable(), at: now + 10, in: &book)
        try finish(applicable(context: "AD_HOC"), at: now + 20, in: &book)
        try finish(applicable(otherAsset), at: now + 30, in: &book)
        var held = try snapshot(book)
        for command in [first.command, second.command] {
            try EnterpriseQueue.enqueue(EnterpriseQueueItem(operation: command, kind: .checklist, summary: "", createdAtMillis: now), into: &held)
        }
        XCTAssertEqual(held.latestDeparture(assetId: asset, nowMillis: now + 40)?.id, second.run.id)

        XCTAssertTrue(held.readableChecklistRuns(assetId: asset).allSatisfy { ![first.run.id, second.run.id].contains($0.id) },
                      "an undelivered run has no company result to read")
        held.queue[0].status = .accepted
        XCTAssertTrue(held.readableChecklistRuns(assetId: asset).contains { $0.id == first.run.id })
        held.queue[1].status = .rejected
        XCTAssertEqual(held.latestDeparture(assetId: asset, nowMillis: now + 40)?.id, first.run.id)
        XCTAssertNotNil(held.latestDeparture(assetId: asset, nowMillis: now + hour))
        XCTAssertNil(held.latestDeparture(assetId: asset, nowMillis: now + hour + 1), "an old check does not cover a new trip")

        held.enrollment = EnterpriseEnrollment(membershipId: member, enrollmentId: template, revision: 1)
        XCTAssertNil(held.latestDeparture(assetId: asset, nowMillis: now + 40))
        XCTAssertNil(held.currentChecklistRuns)
    }

    func testADismissedReceiptStaysWithItsRun() throws {
        var book = book()
        let done = try finish(applicable(), at: now, in: &book)
        var held = try snapshot(book)
        try EnterpriseQueue.enqueue(EnterpriseQueueItem(operation: done.command, kind: .checklist, summary: "", createdAtMillis: now), into: &held)
        held.queue[0].status = .accepted
        EnterpriseQueue.dismiss(id: done.command.operationId, in: &held)
        XCTAssertEqual(held.queue.first?.id, done.command.operationId)
        XCTAssertEqual(held.queue.first?.dismissedFromQueue, true)
    }

    func testRunsLeaveWithTheMembershipOrEnrollmentThatMadeThem() throws {
        var book = book()
        try book.start(applicable(), nowMillis: now)
        var held = try snapshot(book)
        held.dropForeignBindings(membershipId: member, enrollmentId: enrollment, employeeId: nil)
        XCTAssertEqual(held.checklistRuns, book)
        held.dropForeignBindings(membershipId: member, enrollmentId: template, employeeId: nil)
        XCTAssertNil(held.checklistRuns, "a device enrolled again starts empty")
        held.checklistRuns = book
        held.dropForeignBindings(membershipId: template, enrollmentId: enrollment, employeeId: nil)
        XCTAssertNil(held.checklistRuns)
    }

    func testTheOldestFinishedRunsLeaveAndTheLastOfEachVehicleStays() throws {
        var book = book()
        let lonely = try finish(applicable(otherAsset), at: now, in: &book).run
        var made: [String] = []
        for step in 1...Int64(EnterpriseChecklistRunBook.maxRuns) {
            made.append(try finish(applicable(), at: now + step, in: &book).run.id)
        }
        XCTAssertEqual(book.runs.count, EnterpriseChecklistRunBook.maxRuns)
        XCTAssertTrue(book.runs.contains { $0.id == lonely.id })
        XCTAssertFalse(book.runs.contains { $0.id == made.first })
        XCTAssertEqual(book.latest(assetId: asset, context: "DEPARTURE")?.id, made.last)
    }

    func testTheCompanyResultAnswersForTheMomentThatWasAsked() throws {
        let run = "7b0e2a54-0000-4000-8000-000000009712"
        let document: [String: Any] = [
            "run_id": run, "asset_id": asset, "template_id": template, "context": "DEPARTURE", "template_version": 1,
            "policy_revision": 3, "server_policy_revision": 3, "revision": 1, "started_at": "2026-11-15T11:40:00Z",
            "completed_at": "2026-11-15T12:00:00Z", "received_at": "2026-11-15T12:01:00Z",
            "device_outcome": "COMPLETED_OK", "recheck_outcome": "COMPLETED_OK", "outcome": "COMPLETED_OK",
            "outcome_differs": false, "review_required": false, "template_superseded": false, "acknowledged": false,
            "issues": [Int](), "critical_issues": [Int](), "data_mode": "SYNTHETIC",
        ]
        let read = EnterpriseCompanyWire.checklistRun(document, assetId: asset, runId: run, context: "DEPARTURE")
        XCTAssertEqual(read?.context, "DEPARTURE")
        XCTAssertNil(EnterpriseCompanyWire.checklistRun(document, assetId: asset, runId: run, context: "AD_HOC"))
    }
}
