import Foundation
import XCTest
@testable import AnpFuelCore

final class EnterpriseExpenseReviewTests: XCTestCase {
    private let id = "7b0e2a54-0000-4000-8000-000000009721"
    private let asset = "7b0e2a54-0000-4000-8000-000000009722"
    private let member = "7b0e2a54-0000-4000-8000-000000009723"
    private let device = "7b0e2a54-0000-4000-8000-000000009724"
    private var enrollment: EnterpriseEnrollment {
        EnterpriseEnrollment(membershipId: member, enrollmentId: device, revision: 1)
    }
    private func partition() throws -> EnterprisePartition {
        try XCTUnwrap(EnterprisePartition(accountId: "7b0e2a54-0000-4000-8000-000000009725",
                                           origin: "https://api.example.invalid",
                                           organizationId: "7b0e2a54-0000-4000-8000-000000009726"))
    }

    private func owner() throws -> EnterpriseQueueItem {
        let operation = try EnterpriseOperationBuilder.submitExpense(
            envelope: EnterpriseEnvelope(
                partition: partition(), membershipId: member, enrollmentId: device, operationId: EnterpriseValues.newId(),
                declared: EnterpriseTimeDeclaration(occurredAt: "2026-11-15T12:00:00Z", entryZone: "America/Cuiaba",
                                                    deviceOffsetSeconds: -14_400)
            ), expenseId: id, assetId: asset, category: "TOLL", paidCentavos: 1250,
            companyCentavos: 900, payer: .employee, linkedTripId: EnterpriseValues.newId()
        )
        return EnterpriseQueueItem(operation: operation, kind: .expense, summary: "", createdAtMillis: 1)
    }

    private func fact() throws -> EnterpriseExpenseFact {
        try XCTUnwrap(owner().expenseFact(partition: partition(), enrollment: enrollment))
    }

    func testExactExpenseMoneyAndReceiptOwnership() throws {
        func values(_ total: String, _ share: String) -> EnterpriseExpenseValues? {
            EnterpriseExpenseValues.entry(category: "TOLL", payer: .company, paid: total, company: share)
        }
        XCTAssertEqual(values("12,50", "9.01")?.company, 901)
        XCTAssertEqual(values(".50", "0")?.paid, 50)
        XCTAssertEqual(values("10000000000,00", "0")?.paid, EnterpriseValues.maxCentavos)
        for invalid in ["", "1.000,00", "12.500", "R$12", "-1", "+1", "1,", "10000000000.01", "1e3"] {
            XCTAssertNil(values(invalid, "0"))
            XCTAssertNil(values("10", invalid))
        }
        XCTAssertNil(values("12,50", "12,51"))
        XCTAssertNil(EnterpriseExpenseValues.entry(category: "FUEL", payer: .employee, paid: "1", company: "1"))

        var item = try owner()
        let home = try partition()
        let original = try XCTUnwrap(item.expenseFact(partition: home, enrollment: enrollment))
        XCTAssertEqual(original.values.paid, 1250)
        XCTAssertEqual(original.values.company, 900)
        XCTAssertNotNil(original.linkedTripId)
        let other = EnterpriseEnrollment(membershipId: member, enrollmentId: asset, revision: 1)
        XCTAssertNil(item.expenseFact(partition: home, enrollment: other))
        for status in [EnterpriseQueueStatus.pending, .exhausted, .inReview, .rejected] {
            item.status = status
            XCTAssertFalse(item.hasAcceptedExpenseReceipt)
        }
        item.status = .accepted
        XCTAssertFalse(item.hasAcceptedExpenseReceipt)
        item.entityRevision = 1
        item.receivedAt = "2026-11-15T12:00:02Z"
        XCTAssertTrue(item.hasAcceptedExpenseReceipt)
        var held = EnterprisePartitionSnapshot(partition: home, membershipId: member)
        held.queue = [item]
        EnterpriseQueue.dismiss(id: item.id, in: &held)
        XCTAssertEqual(held.retainedCommandCount, 0)
        XCTAssertEqual(held.queue.first?.expenseFact(partition: home, enrollment: enrollment), original)
    }

    private func row(_ state: String, kind: String, sequence: Int, revision: Int = 1, reason: String = "") -> [String: Any] {
        ["kind": kind, "sequence": sequence, "revision": revision, "state": state, "reason": reason,
         "category": "TOLL", "payer": "EMPLOYEE", "paid_centavos": "1250", "company_centavos": "900",
         "recorded_at": "2026-11-15T13:00:00Z"]
    }

    private var history: [[String: Any]] {
        [row("SUBMITTED", kind: "SUBMIT", sequence: 1), row("IN_REVIEW", kind: "OPEN", sequence: 2),
         row("RETURNED", kind: "RETURN", sequence: 3, reason: "Fixture reason")]
    }

    private func read(_ rows: [[String: Any]], root: [String: Any] = [:]) throws -> EnterpriseExpenseAuthorReview {
        var body = try XCTUnwrap(rows.last)
        for key in ["kind", "reason", "recorded_at"] { body.removeValue(forKey: key) }
        body["history"] = rows
        body["attachments"] = [["document_id": device, "storage_state": "STORED"]]
        body["expense_id"] = id
        body["asset_id"] = asset
        body["reporting_day"] = "2026-11-15"
        return try EnterpriseExpenseAuthorReview.read(body.merging(root) { _, new in new }, original: fact())
    }

    func testReplayRejectsManagerFieldsAndMalformedHistory() throws {
        let original = try read(history)
        XCTAssertEqual(original.state, .returned)
        XCTAssertFalse(String(reflecting: original).contains("Fixture reason"))
        let invalid: [[String: Any]] = [
            ["expense_id": asset], ["asset_id": id], ["linked_to_trip": true], ["reporting_day": "2026-02-29"],
            ["state": "APPROVED"], ["revision": 2], ["sequence": 2], ["revision": true], ["sequence": 3.0],
            ["history": []], ["company_centavos": "800"], ["paid_centavos": "01250"], ["attachments": NSNull()],
            ["attachments": [["document_id": device, "storage_state": "TEMP"]]],
            ["attachments": [["document_id": device, "storage_state": "STORED", "url": "private"]]],
        ]
        for fields in invalid { XCTAssertThrowsError(try read(history, root: fields)) }
        let changes: [[String: Any]] = [
            ["reason": ""], ["reason": " "], ["reason": "x\n"], ["reason": String(repeating: "a", count: 281)],
            ["recorded_at": "2026-01-01"], ["kind": "REJECT"], ["category": "FINE"],
            ["revision": 2], ["company_centavos": "1251"], ["paid_centavos": 1250],
        ]
        for update in changes {
            var broken = history
            broken[2].merge(update) { _, new in new }
            XCTAssertThrowsError(try read(broken))
        }
        var forged = history
        for index in forged.indices { forged[index]["company_centavos"] = "800" }
        XCTAssertThrowsError(try read(forged))
        var changed = history
        changed[2]["reason"] = "Another reason"
        XCTAssertFalse(try read(changed).canReplace(original))
        changed[2] = row("REJECTED", kind: "REJECT", sequence: 3, reason: "Fixture")
        XCTAssertEqual(try read(changed).state, .rejected)
        changed[2] = row("APPROVED", kind: "APPROVE", sequence: 3, reason: "Fixture")
        XCTAssertEqual(try read(changed).state, .approved)
        changed.append(row("SUBMITTED", kind: "RESUBMIT", sequence: 4, revision: 2))
        XCTAssertThrowsError(try read(changed))
    }

    func testCorrectionUsesSequenceAndStableRetryWithoutChangingItsSource() throws {
        let previous = try read(history)
        let amounts = try XCTUnwrap(EnterpriseExpenseValues.entry(category: "PARKING", payer: .company, paid: "15", company: "12"))
        let first = try XCTUnwrap(EnterpriseExpenseCorrection.prepare(previous, values: amounts, retry: nil))
        let replay = try XCTUnwrap(EnterpriseExpenseCorrection.prepare(previous, values: amounts, retry: first))
        XCTAssertEqual(first.operationId, replay.operationId)
        XCTAssertNotEqual(first.operationId, EnterpriseExpenseCorrection.prepare(previous, values: previous.values, retry: first)?.operationId)
        XCTAssertEqual(first.body["revision"] as? Int64, 3)
        XCTAssertEqual(first.body["paid_centavos"] as? String, "1500")
        XCTAssertEqual(first.body["company_centavos"] as? String, "1200")
        XCTAssertEqual(Set(first.body.keys), ["operation_id", "revision", "schema_version", "category", "payer", "paid_centavos", "company_centavos"])
        let result: [String: Any] = ["state": "SUBMITTED", "revision": 2, "sequence": 4, "replayed": true]
        let submitted = try first.confirm(result)
        XCTAssertEqual(submitted.state, .submitted)
        XCTAssertEqual(submitted.values, amounts)
        XCTAssertEqual(submitted.assetId, previous.assetId)
        XCTAssertTrue(submitted.canReplace(previous))
        XCTAssertFalse(previous.canReplace(submitted))
        XCTAssertNil(EnterpriseExpenseCorrection.prepare(submitted, values: amounts, retry: first))
        var next = row("SUBMITTED", kind: "RESUBMIT", sequence: 4, revision: 2)
        next.merge(["category": "PARKING", "payer": "COMPANY", "paid_centavos": "1500", "company_centavos": "1200"]) { _, new in new }
        XCTAssertEqual(try read(history + [next]), submitted)
        let invalid: [[String: Any]] = [["revision": 1], ["sequence": 3], ["state": "APPROVED"],
                                        ["sequence": 4.0], ["replayed": 1], ["reason": "Fixture"]]
        for change in invalid {
            XCTAssertThrowsError(try first.confirm(result.merging(change) { _, new in new }))
        }
    }
}
