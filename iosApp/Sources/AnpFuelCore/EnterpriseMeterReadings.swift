import Foundation

/// A reading taken apart from a trip or a fueling (JRN-07, B-BR-EMP-643). It is a record of its own,
/// with the time and the author of the moment it was read; it never edits a finished trip.
public struct EnterpriseMeterReadingFact: Equatable, Sendable, Identifiable, CustomStringConvertible {
    public let id: String
    public let operationId: String
    public let occurredAt: String
    public let assetId: String
    public let meterId: String
    public let segmentId: String
    public let kind: EnterpriseMeterKind
    /// Exact metres or seconds.
    public let value: Int64
    public var description: String { "EnterpriseMeterReadingFact(redacted)" }
}

/// The exact schema 1 payload pinned by `contracts/testdata/enterprise/meter/meter-reading-record-v1.psv`.
public enum EnterpriseMeterReadingOperations {
    public static let record = "meter.reading.record"
    public static let entity = "meter_reading"
    /// Typed by the member; the server refuses every other method until its own producer exists.
    private static let method = "TYPED"
    private static let keys: Set<String> = ["asset_id", "meter_id", "segment_id", "kind", "value", "method"]

    public static func build(
        envelope: EnterpriseEnvelope, readingId: String, assetId: String, meterId: String, segmentId: String,
        kind: EnterpriseMeterKind, value: Int64
    ) throws -> EnterpriseSealedOperation {
        guard [assetId, meterId, segmentId].allSatisfy(EnterpriseValues.isId), (0...kind.maximum).contains(value) else {
            throw EnterpriseOperationError.malformed
        }
        return try EnterpriseOperationBuilder.seal(
            envelope: envelope, type: record, entityType: entity, entityId: readingId, expectedRevision: nil,
            dependsOn: [], softReferences: [],
            payload: [
                "asset_id": .text(assetId), "meter_id": .text(meterId), "segment_id": .text(segmentId),
                "kind": .text(kind.rawValue), "value": .text(String(value)), "method": .text(method),
            ]
        )
    }

    /// Kilometres or hours as typed, below the point where this meter starts again.
    public static func typed(_ raw: String, meter: EnterpriseReferenceMeter) -> Int64? {
        let parsed = meter.kind == .odometer ? EnterpriseValues.parseKilometres(raw) : EnterpriseValues.parseHours(raw)
        guard let value = parsed, meter.modulus.map({ value < $0 }) ?? true else { return nil }
        return value
    }

    /// Reads only this enrollment's own sealed reading.
    public static func fact(
        _ operation: EnterpriseSealedOperation, partition: EnterprisePartition, enrollment: EnterpriseEnrollment
    ) -> EnterpriseMeterReadingFact? {
        guard operation.type == record, operation.entityType == entity,
              let fields = operation.costEnvelope(partition: partition, enrollment: enrollment),
              fields["soft_references"] == .array([]), let occurredAt = fields["occurred_at"]?.textValue,
              let payload = fields["payload"]?.objectValue, Set(payload.keys) == keys, payload["method"]?.textValue == method,
              let asset = payload["asset_id"]?.textValue, let meter = payload["meter_id"]?.textValue,
              let segment = payload["segment_id"]?.textValue, [asset, meter, segment].allSatisfy(EnterpriseValues.isId),
              let rawKind = payload["kind"]?.textValue, let kind = EnterpriseMeterKind(rawValue: rawKind),
              let rawValue = payload["value"]?.textValue, let value = Int64(rawValue), String(value) == rawValue,
              (0...kind.maximum).contains(value) else { return nil }
        return EnterpriseMeterReadingFact(
            id: operation.entityId, operationId: operation.operationId, occurredAt: occurredAt, assetId: asset,
            meterId: meter, segmentId: segment, kind: kind, value: value
        )
    }
}

/// One standalone reading with the queue item that holds its own receipt.
public struct EnterpriseMeterReadingRow: Equatable, Sendable, Identifiable {
    public let fact: EnterpriseMeterReadingFact
    public let item: EnterpriseQueueItem
    public var id: String { item.id }
}

public extension EnterprisePartitionSnapshot {
    /// Standalone readings of one vehicle, newest declared first; equal instants by reading identifier.
    func meterReadings(assetId: String) -> [EnterpriseMeterReadingRow] {
        guard let enrollment else { return [] }
        let rows = queue.filter { $0.kind == .meterReading }.compactMap { item -> EnterpriseMeterReadingRow? in
            guard let fact = EnterpriseMeterReadingOperations.fact(item.operation, partition: partition, enrollment: enrollment),
                  fact.assetId == assetId else { return nil }
            return EnterpriseMeterReadingRow(fact: fact, item: item)
        }
        return rows.sorted { left, right in
            let first = EnterpriseValues.parseInstantMillis(left.fact.occurredAt) ?? 0
            let second = EnterpriseValues.parseInstantMillis(right.fact.occurredAt) ?? 0
            return first == second ? left.fact.id < right.fact.id : first > second
        }
    }

    /// True when the typed value is lower than the last reading kept here for the same meter; a hint, never a refusal.
    func isBelowLastReading(_ raw: String, assetId: String, meter: EnterpriseReferenceMeter) -> Bool {
        guard let value = EnterpriseMeterReadingOperations.typed(raw, meter: meter),
              let last = meterReadings(assetId: assetId).first(where: {
                  $0.item.status != .rejected && $0.fact.meterId == meter.id && $0.fact.segmentId == meter.segmentId
              }) else { return false }
        return last.fact.kind == meter.kind && value < last.fact.value
    }
}
