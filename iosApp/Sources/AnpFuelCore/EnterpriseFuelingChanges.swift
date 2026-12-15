import Foundation

/// The author's signed change of one fueling (UC-FUEL-03/04, B-BR-EMP-635). It never rewrites the original
/// operation. Its expected revision is the company revision the author read, so a later decision keeps both
/// versions for review.
public struct EnterpriseFuelingChange: Equatable, Sendable, CustomStringConvertible, CustomDebugStringConvertible {
    public enum Content: Equatable, Sendable {
        case correction(quantityMilli: Int64, paidCentavos: Int64, fill: EnterpriseFuelingFill)
        case cancellation(reason: String)
    }

    public let operationId: String
    public let fuelingId: String
    public let expectedRevision: Int64
    public let occurredAt: String
    public let content: Content
    public var description: String { "EnterpriseFuelingChange(redacted)" }
    public var debugDescription: String { description }

    public var isCancellation: Bool {
        if case .cancellation = content { return true }
        return false
    }
}

/// Exact `fueling.correct` and `fueling.cancel` payloads of `fueling-author-v1.psv`.
public enum EnterpriseFuelingAuthorOperations {
    public static let correct = "fueling.correct"
    public static let cancel = "fueling.cancel"
    private static let correctionKeys: Set<String> = ["quantity", "paid_total", "fill", "receipt_document_id"]

    /// Base units of the original product. A null receipt keeps the evidence already sent.
    public static func correction(
        envelope: EnterpriseEnvelope, fuelingId: String, revision: Int64, quantity: String, paidTotal: String,
        fill: String, receiptDocumentId: String? = nil
    ) throws -> EnterpriseSealedOperation {
        guard values(quantity: quantity, paid: paidTotal, fill: fill) != nil,
              receiptDocumentId.map(EnterpriseValues.isId) ?? true else { throw EnterpriseOperationError.malformed }
        return try change(envelope, type: correct, fuelingId: fuelingId, revision: revision, payload: [
            "quantity": .text(quantity), "paid_total": .text(paidTotal), "fill": .text(fill),
            "receipt_document_id": .optionalText(receiptDocumentId),
        ])
    }

    /// The reason is optional; when written it is real text.
    public static func cancellation(
        envelope: EnterpriseEnvelope, fuelingId: String, revision: Int64, reason: String
    ) throws -> EnterpriseSealedOperation {
        guard isReason(reason) else { throw EnterpriseOperationError.malformed }
        return try change(envelope, type: cancel, fuelingId: fuelingId, revision: revision, payload: ["reason": .text(reason)])
    }

    private static func change(
        _ envelope: EnterpriseEnvelope, type: String, fuelingId: String, revision: Int64, payload: [String: EnterpriseJson]
    ) throws -> EnterpriseSealedOperation {
        guard revision >= 1 else { throw EnterpriseOperationError.malformed }
        return try EnterpriseOperationBuilder.seal(
            envelope: envelope, type: type, entityType: "fueling", entityId: fuelingId, expectedRevision: revision,
            dependsOn: [], softReferences: [], payload: payload
        )
    }

    /// Strict read of this enrollment's own change, mirroring the server's author parser.
    public static func read(
        _ operation: EnterpriseSealedOperation, partition: EnterprisePartition, enrollment: EnterpriseEnrollment
    ) -> EnterpriseFuelingChange? {
        guard operation.entityType == "fueling", let top = try? EnterpriseCanonicalJson.parse(
            operation.canonical, maxBytes: EnterpriseCanonicalJson.maxOperationBytes, maxDepth: EnterpriseCanonicalJson.maxOperationDepth
        ), let lexeme = top["entity"]?["expected_revision"]?.integerLexeme, let revision = Int64(lexeme), revision >= 1,
            let fields = operation.costEnvelope(partition: partition, enrollment: enrollment, revision: revision),
            fields["soft_references"] == .array([]), let occurredAt = fields["occurred_at"]?.textValue,
            let payload = fields["payload"]?.objectValue else { return nil }
        let content: EnterpriseFuelingChange.Content
        switch operation.type {
        case cancel:
            guard Set(payload.keys) == ["reason"], let reason = payload["reason"]?.textValue, isReason(reason) else { return nil }
            content = .cancellation(reason: reason)
        case correct:
            guard Set(payload.keys) == correctionKeys, let receipt = payload["receipt_document_id"],
                  receipt.isNull || receipt.textValue.map(EnterpriseValues.isId) == true,
                  let quantity = payload["quantity"]?.textValue, let paid = payload["paid_total"]?.textValue,
                  let fill = payload["fill"]?.textValue, let exact = values(quantity: quantity, paid: paid, fill: fill) else { return nil }
            content = .correction(quantityMilli: exact.quantity, paidCentavos: exact.paid, fill: exact.fill)
        default:
            return nil
        }
        return EnterpriseFuelingChange(
            operationId: operation.operationId, fuelingId: operation.entityId, expectedRevision: revision,
            occurredAt: occurredAt, content: content
        )
    }

    private static func values(quantity: String, paid: String, fill: String) -> (quantity: Int64, paid: Int64, fill: EnterpriseFuelingFill)? {
        guard let amount = EnterpriseFuelingOperations.integer(quantity, min: 1, max: EnterpriseFuelingOperations.maxQuantityMilli),
              let total = EnterpriseFuelingOperations.integer(paid, min: 0, max: EnterpriseValues.maxCentavos),
              let level = EnterpriseFuelingFill(rawValue: fill) else { return nil }
        return (amount, total, level)
    }

    private static func isReason(_ text: String) -> Bool {
        EnterpriseValues.isValidText(text, maxScalars: EnterpriseValues.maxReasonScalars, required: false)
    }
}

/// One author change with the state proved by its own receipt.
public struct EnterpriseFuelingChangeRow: Equatable, Sendable, Identifiable {
    public let change: EnterpriseFuelingChange
    public let item: EnterpriseQueueItem

    public var id: String { item.id }
    public var isAccepted: Bool { item.status == .accepted }
    /// The company still has to answer this exact attempt.
    public var isWaiting: Bool { !item.status.isFinal }
}

/// The author's own corrections and cancellation of one fueling, latest first.
public struct EnterpriseFuelingChanges: Equatable, Sendable {
    public let fueling: EnterpriseFuelingFact
    public let rows: [EnterpriseFuelingChangeRow]

    /// An accepted cancellation closes the fueling for its author.
    public var isCancelled: Bool { rows.contains { $0.isAccepted && $0.change.isCancellation } }
    public var hasWaiting: Bool { rows.contains { $0.isWaiting } }

    /// The values the company holds for this author: the latest accepted correction, or the original entry.
    public var quantityMilli: Int64 { corrected?.quantity ?? fueling.quantityMilli }
    public var paidCentavos: Int64 { corrected?.paid ?? fueling.paidCentavos }

    private var corrected: (quantity: Int64, paid: Int64)? {
        for row in rows where row.isAccepted {
            if case .correction(let quantity, let paid, _) = row.change.content { return (quantity, paid) }
        }
        return nil
    }

    /// The decision that still describes this fueling. An accepted change of the same revision replaces an older reading.
    public func current(_ decision: EnterpriseFuelingAuthorReview?) -> EnterpriseFuelingAuthorReview? {
        guard let decision, !isCancelled, decision.fuelingId == fueling.id,
              !rows.contains(where: { $0.isAccepted && $0.change.expectedRevision >= decision.revision }) else { return nil }
        return decision
    }

    /// UC-FUEL-03: only a returned revision whose values the author has read.
    public func canCorrect(_ decision: EnterpriseFuelingAuthorReview?) -> Bool {
        guard !hasWaiting, let open = current(decision) else { return false }
        return open.state == .returned && open.values.product == fueling.product
    }

    /// UC-FUEL-04: before the analysis starts or after a return.
    public func canCancel(_ decision: EnterpriseFuelingAuthorReview?) -> Bool {
        guard !hasWaiting, let open = current(decision) else { return false }
        return open.state == .submitted || open.state == .returned
    }
}

public extension EnterprisePartitionSnapshot {
    /// A waiting attempt is the latest one; answered attempts follow in the order the company received them.
    func fuelingChanges(_ fueling: EnterpriseFuelingFact) -> EnterpriseFuelingChanges {
        guard let enrollment else { return EnterpriseFuelingChanges(fueling: fueling, rows: []) }
        let rows = queue.filter { $0.kind == .fuelingChange && $0.operation.entityId == fueling.id }.compactMap { item in
            EnterpriseFuelingAuthorOperations.read(item.operation, partition: partition, enrollment: enrollment)
                .map { EnterpriseFuelingChangeRow(change: $0, item: item) }
        }
        func millis(_ text: String?) -> Int64 { text.flatMap(EnterpriseValues.parseInstantMillis) ?? -1 }
        let ordered = rows.sorted { left, right in
            if left.isWaiting != right.isWaiting { return left.isWaiting }
            let first = millis(left.item.receivedAt)
            let second = millis(right.item.receivedAt)
            return first == second ? millis(left.change.occurredAt) > millis(right.change.occurredAt) : first > second
        }
        return EnterpriseFuelingChanges(fueling: fueling, rows: ordered)
    }
}
