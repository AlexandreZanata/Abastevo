import Foundation

/// Exact values shared by the initial submission and the author's correction.
public struct EnterpriseExpenseValues: Equatable, Sendable, CustomStringConvertible {
    public let category: String
    public let payer: EnterpriseExpensePayer
    public let paid: Int64
    public let company: Int64
    public var description: String { "EnterpriseExpenseValues(redacted)" }

    public static func entry(category: String, payer: EnterpriseExpensePayer, paid: String, company: String) -> Self? {
        guard let paid = EnterpriseFuelingOperations.money(paid), let company = EnterpriseFuelingOperations.money(company),
              company <= paid, EnterpriseOperationBuilder.expenseCategories.contains(category) else { return nil }
        return Self(category: category, payer: payer, paid: paid, company: company)
    }

    static func read(_ fields: [String: Any]) throws -> Self {
        func centavos(_ name: String) -> Int64? {
            guard let raw = fields[name] as? String, let value = Int64(raw), String(value) == raw,
                  (0...EnterpriseValues.maxCentavos).contains(value) else { return nil }
            return value
        }
        guard let category = fields["category"] as? String, EnterpriseOperationBuilder.expenseCategories.contains(category),
              let code = fields["payer"] as? String, let payer = EnterpriseExpensePayer(rawValue: code),
              let paid = centavos("paid_centavos"), let company = centavos("company_centavos"), company <= paid else {
            throw EnterpriseAccessError.unavailable
        }
        return Self(category: category, payer: payer, paid: paid, company: company)
    }
}

public struct EnterpriseExpenseFact: Equatable, Sendable {
    public let id: String
    public let assetId: String
    public let values: EnterpriseExpenseValues
    public let occurredAt: String
    public let linkedTripId: String?
}

public extension EnterpriseQueueItem {
    /// Rebuild the exact operation, including any explicit trip reference. Never infer ownership from a label.
    func expenseFact(partition: EnterprisePartition, enrollment: EnterpriseEnrollment) -> EnterpriseExpenseFact? {
        guard kind == .expense, operation.type == EnterpriseOperationBuilder.expenseSubmit,
              let fields = operation.costEnvelope(partition: partition, enrollment: enrollment),
              let time = fields["occurred_at"]?.textValue, let zone = fields["entry_zone"]?.textValue,
              let offsetText = fields["device_offset_seconds"]?.integerLexeme, let offset = Int64(offsetText),
              let payload = fields["payload"]?.objectValue, let asset = payload["asset_id"]?.textValue,
              let category = payload["category"]?.textValue, let rawPayer = payload["payer"]?.textValue,
              let payer = EnterpriseExpensePayer(rawValue: rawPayer),
              let paidText = payload["paid_total"]?.textValue, let paid = Int64(paidText),
              let companyText = payload["company_amount"]?.textValue, let company = Int64(companyText) else { return nil }
        let link: String?
        do { link = try operation.costTripId() } catch { return nil }
        let envelope = EnterpriseEnvelope(
            partition: partition, membershipId: enrollment.membershipId, enrollmentId: enrollment.enrollmentId, operationId: id,
            declared: EnterpriseTimeDeclaration(occurredAt: time, entryZone: zone, deviceOffsetSeconds: offset)
        )
        guard let rebuilt = try? EnterpriseOperationBuilder.submitExpense(
            envelope: envelope, expenseId: operation.entityId, assetId: asset, category: category, paidCentavos: paid,
            companyCentavos: company, payer: payer, linkedTripId: link
        ), rebuilt == operation else { return nil }
        return EnterpriseExpenseFact(id: operation.entityId, assetId: asset,
                                     values: .init(category: category, payer: payer, paid: paid, company: company),
                                     occurredAt: time, linkedTripId: link)
    }

    var hasAcceptedExpenseReceipt: Bool {
        guard kind == .expense, status == .accepted, let entityRevision, entityRevision > 0,
              let receivedAt, EnterpriseValues.isCanonicalInstant(receivedAt) else { return false }
        return true
    }

    func ownsExpenseReceipt(_ item: EnterpriseAttachmentItem) -> Bool {
        kind == .expense && item.targetKind == "EXPENSE" && item.targetId == operation.entityId && item.ownerOperationId == id
    }

    func canSendExpense(attachments: [EnterpriseAttachmentItem]) -> Bool {
        guard kind == .expense, !holdsOrphanCost, status != .rejected else { return false }
        return !status.isFinal || attachments.contains {
            ownsExpenseReceipt($0) && $0.status != .delivered && $0.status != .refused
        }
    }
}

/// Only the latest decision survives wire verification. This value never enters a Codable model.
public struct EnterpriseExpenseAuthorReview: Equatable, Sendable, CustomStringConvertible, CustomDebugStringConvertible {
    public enum State: String, Sendable {
        case submitted = "SUBMITTED"
        case inReview = "IN_REVIEW"
        case approved = "APPROVED"
        case rejected = "REJECTED"
        case returned = "RETURNED"
    }

    public let expenseId: String
    public let assetId: String
    public let reportingDay: String
    public let sequence: Int64
    public let revision: Int64
    public let state: State
    public let values: EnterpriseExpenseValues
    public let reason: String
    public var description: String { "EnterpriseExpenseAuthorReview(redacted)" }
    public var debugDescription: String { description }

    static func counter(_ raw: Any?) -> Int64? {
        guard let number = raw as? NSNumber, !["f", "d"].contains(String(cString: number.objCType)),
              let n = EnterpriseCompanyWire.integer(number), n > 0 else { return nil }
        return n
    }

    static func read(_ body: [String: Any], original: EnterpriseExpenseFact) throws -> Self {
        let shared: Set<String> = ["state", "revision", "sequence", "category", "payer", "paid_centavos", "company_centavos"]
        guard Set(body.keys) == shared.union(["expense_id", "asset_id", "reporting_day", "history", "attachments"]),
              let day = body["reporting_day"] as? String, EnterpriseValues.isCanonicalInstant(day + "T00:00:00Z"),
              let history = body["history"] as? [[String: Any]], !history.isEmpty,
              counter(body["sequence"]) == Int64(history.count), let documents = body["attachments"] as? [[String: Any]] else {
            throw EnterpriseAccessError.unavailable
        }
        guard body["expense_id"] as? String == original.id, body["asset_id"] as? String == original.assetId else {
            throw EnterpriseAccessError.accessDenied
        }
        let storage = ["UPLOADING", "RECEIVED", "STORED", "QUARANTINED", "FAILED", "REPLACED", "DELETED"]
        for document in documents {
            guard Set(document.keys) == ["document_id", "storage_state"],
                  let id = document["document_id"] as? String, EnterpriseValues.isId(id),
                  let state = document["storage_state"] as? String, storage.contains(state) else {
                throw EnterpriseAccessError.unavailable
            }
        }
        var last: Self?
        for (index, row) in history.enumerated() {
            guard Set(row.keys) == shared.union(["kind", "reason", "recorded_at"]),
                  let event = row["kind"] as? String, let time = row["recorded_at"] as? String,
                  EnterpriseValues.isCanonicalInstant(time), let reason = row["reason"] as? String,
                  let sequence = counter(row["sequence"]), sequence == Int64(index + 1),
                  let revision = counter(row["revision"]), let name = row["state"] as? String,
                  let state = State(rawValue: name) else { throw EnterpriseAccessError.unavailable }
            let values = try EnterpriseExpenseValues.read(row)
            let expected: State
            switch (last?.state, event) {
            case (nil, "SUBMIT"): expected = .submitted
            case (.submitted, "OPEN"): expected = .inReview
            case (.inReview, "APPROVE"): expected = .approved
            case (.inReview, "RETURN"): expected = .returned
            case (.inReview, "REJECT"): expected = .rejected
            case (.returned, "RESUBMIT"): expected = .submitted
            default: throw EnterpriseAccessError.unavailable
            }
            guard state == expected, revision == (last?.revision ?? 1) + (event == "RESUBMIT" ? 1 : 0),
                  event == "RESUBMIT" || values == (last?.values ?? original.values) else {
                throw EnterpriseAccessError.unavailable
            }
            switch state {
            case .returned, .rejected:
                guard EnterpriseValues.isValidText(reason, maxScalars: 280) else { throw EnterpriseAccessError.unavailable }
            case .approved:
                guard EnterpriseValues.isValidText(reason, maxScalars: 280, required: false) else {
                    throw EnterpriseAccessError.unavailable
                }
            case .inReview, .submitted:
                guard reason.isEmpty else { throw EnterpriseAccessError.unavailable }
            }
            last = Self(expenseId: original.id, assetId: original.assetId, reportingDay: day, sequence: sequence,
                        revision: revision, state: state, values: values, reason: reason)
        }
        guard let last, last.revision == counter(body["revision"]), body["state"] as? String == last.state.rawValue,
              last.values == (try EnterpriseExpenseValues.read(body)) else { throw EnterpriseAccessError.unavailable }
        return last
    }

    public func canReplace(_ previous: Self?) -> Bool {
        guard let previous else { return true }
        guard expenseId == previous.expenseId, assetId == previous.assetId, reportingDay == previous.reportingDay else { return false }
        if sequence == previous.sequence { return self == previous && reason.utf8.elementsEqual(previous.reason.utf8) }
        return sequence > previous.sequence && revision >= previous.revision
    }
}

/// A pending retry contains no decision reason, history, original receipt or organization credentials.
public struct EnterpriseExpenseCorrection: Equatable, Sendable, CustomStringConvertible, CustomDebugStringConvertible {
    public let operationId: String
    public let expenseId: String
    let assetId: String
    let reportingDay: String
    let sequence: Int64
    let revision: Int64
    public let values: EnterpriseExpenseValues
    public var description: String { "EnterpriseExpenseCorrection(redacted)" }
    public var debugDescription: String { description }

    public static func prepare(
        _ returned: EnterpriseExpenseAuthorReview, values: EnterpriseExpenseValues, retry: Self?
    ) -> Self? {
        guard returned.state == .returned, returned.sequence < Int64.max, returned.revision < Int64.max else { return nil }
        if let retry, retry.matches(returned), retry.values == values { return retry }
        return Self(operationId: EnterpriseValues.newId(), expenseId: returned.expenseId, assetId: returned.assetId,
                    reportingDay: returned.reportingDay, sequence: returned.sequence, revision: returned.revision, values: values)
    }

    public func matches(_ review: EnterpriseExpenseAuthorReview) -> Bool {
        review.state == .returned && expenseId == review.expenseId && assetId == review.assetId &&
            reportingDay == review.reportingDay && revision == review.revision && sequence == review.sequence
    }

    var body: [String: Any] {
        ["schema_version": 1, "operation_id": operationId, "revision": sequence, "category": values.category,
         "payer": values.payer.rawValue, "paid_centavos": String(values.paid), "company_centavos": String(values.company)]
    }

    func confirm(_ result: [String: Any]) throws -> EnterpriseExpenseAuthorReview {
        guard Set(result.keys) == ["sequence", "revision", "state", "replayed"],
              result["state"] as? String == "SUBMITTED", EnterpriseCompanyWire.bool(result["replayed"]) != nil,
              EnterpriseExpenseAuthorReview.counter(result["sequence"]) == sequence + 1,
              EnterpriseExpenseAuthorReview.counter(result["revision"]) == revision + 1 else {
            throw EnterpriseAccessError.unavailable
        }
        return EnterpriseExpenseAuthorReview(expenseId: expenseId, assetId: assetId, reportingDay: reportingDay,
                                             sequence: sequence + 1, revision: revision + 1, state: .submitted,
                                             values: values, reason: "")
    }
}
