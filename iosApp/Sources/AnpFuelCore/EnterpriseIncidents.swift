import Foundation

/// What the driver reports about the vehicle (EMP-CHECK-003): a damage, or one of five incident kinds.
public enum EnterpriseIncidentKind: String, CaseIterable, Sendable {
    case damage = "DAMAGE"
    case breakdown = "BREAKDOWN"
    case accident = "ACCIDENT"
    case theft = "THEFT"
    case fineNotice = "FINE_NOTICE"
    case other = "OTHER"

    var reportType: String { self == .damage ? "DAMAGE" : "INCIDENT" }
    /// A damage names no incident kind.
    var incidentKind: String? { self == .damage ? nil : rawValue }
}

/// The text of one report. It never reaches a log or a description.
public struct EnterpriseIncidentDraft: Equatable, Sendable, CustomStringConvertible, CustomDebugStringConvertible {
    public static let maxDescription = 1000
    public static let maxLocation = 140

    public let kind: EnterpriseIncidentKind
    public let details: String
    public let location: String?
    public let blocksUse: Bool
    public var description: String { "EnterpriseIncidentDraft(redacted)" }
    public var debugDescription: String { description }

    public init?(kind: EnterpriseIncidentKind, details: String, location: String?, blocksUse: Bool) {
        guard EnterpriseValues.isValidText(details, maxScalars: Self.maxDescription),
              location.map({ EnterpriseValues.isValidText($0, maxScalars: Self.maxLocation) }) ?? true else { return nil }
        self.kind = kind
        self.details = details
        self.location = location
        self.blocksUse = blocksUse
    }
}

public struct EnterpriseIncidentFact: Equatable, Sendable, Identifiable, CustomStringConvertible, CustomDebugStringConvertible {
    public let id: String
    public let operationId: String
    public let assetId: String
    public let tripId: String?
    public let occurredAt: String
    public let report: EnterpriseIncidentDraft
    public var description: String { "EnterpriseIncidentFact(redacted)" }
    public var debugDescription: String { description }
}

/// `check.incident.report` (B-BR-EMP-369..372): a separate signed fact with no copy in the logbook.
/// The intake answers DEPENDENCY_PENDING while the trip is unknown; photos have their own delivery.
public enum EnterpriseIncidentOperations {
    public static let type = "check.incident.report"
    public static let entity = "incident_report"
    /// The document target of a problem photo.
    public static let attachmentTarget = "INCIDENT"
    private static let keys: Set<String> = [
        "report_type", "incident_kind", "asset_id", "trip_id", "description", "location", "blocks_use",
    ]

    public static func build(
        envelope: EnterpriseEnvelope, reportId: String, assetId: String, tripId: String?, draft: EnterpriseIncidentDraft
    ) throws -> EnterpriseSealedOperation {
        guard EnterpriseValues.isId(assetId), tripId.map(EnterpriseValues.isId) ?? true else {
            throw EnterpriseOperationError.malformed
        }
        return try EnterpriseOperationBuilder.seal(
            envelope: envelope, type: type, entityType: entity, entityId: reportId, expectedRevision: nil,
            dependsOn: [], softReferences: [],
            payload: [
                "report_type": .text(draft.kind.reportType), "incident_kind": .optionalText(draft.kind.incidentKind),
                "asset_id": .text(assetId), "trip_id": .optionalText(tripId), "description": .text(draft.details),
                "location": .optionalText(draft.location), "blocks_use": .bool(draft.blocksUse),
            ]
        )
    }

    /// Reads only this enrollment's own sealed report.
    public static func fact(
        _ operation: EnterpriseSealedOperation, partition: EnterprisePartition, enrollment: EnterpriseEnrollment
    ) -> EnterpriseIncidentFact? {
        guard operation.type == type, operation.entityType == entity,
              let fields = operation.costEnvelope(partition: partition, enrollment: enrollment),
              fields["soft_references"] == .array([]), let occurredAt = fields["occurred_at"]?.textValue,
              let payload = fields["payload"]?.objectValue, Set(payload.keys) == keys,
              let report = payload["report_type"]?.textValue, let asset = payload["asset_id"]?.textValue, EnterpriseValues.isId(asset),
              let details = payload["description"]?.textValue, case .bool(let blocks)? = payload["blocks_use"],
              let kindValue = payload["incident_kind"], kindValue.isNull || kindValue.textValue != nil,
              let tripValue = payload["trip_id"], tripValue.isNull || tripValue.textValue.map(EnterpriseValues.isId) == true,
              let placeValue = payload["location"], placeValue.isNull || placeValue.textValue != nil else { return nil }
        let kind: EnterpriseIncidentKind
        switch (report, kindValue.textValue) {
        case ("DAMAGE", nil):
            kind = .damage
        case ("INCIDENT", let raw?):
            guard raw != "DAMAGE", let incident = EnterpriseIncidentKind(rawValue: raw) else { return nil }
            kind = incident
        default:
            return nil
        }
        guard let draft = EnterpriseIncidentDraft(
            kind: kind, details: details, location: placeValue.textValue, blocksUse: blocks
        ) else { return nil }
        return EnterpriseIncidentFact(
            id: operation.entityId, operationId: operation.operationId, assetId: asset, tripId: tripValue.textValue,
            occurredAt: occurredAt, report: draft
        )
    }
}

/// One report with the queue item that holds its own receipt.
public struct EnterpriseIncidentRow: Equatable, Sendable, Identifiable {
    public let fact: EnterpriseIncidentFact
    public let item: EnterpriseQueueItem
    public var id: String { item.id }
}

public extension EnterprisePartitionSnapshot {
    /// The open trip this driver may still report about: their own start, neither refused nor held for review.
    func incidentTrip(tripId: String, employeeId: String) -> EnterpriseTripRecord? {
        guard let trip = openTrip, trip.id == tripId else { return nil }
        return costTrips(assetId: trip.assetId, employeeId: employeeId).first { $0.id == tripId }
    }

    /// Every report of one trip, also after its receipt left the queue list.
    func incidents(tripId: String) -> [EnterpriseIncidentRow] {
        guard let enrollment, let trip = trips.first(where: { $0.id == tripId }) else { return [] }
        return queue.filter { $0.kind == .incident }.compactMap { item in
            guard let fact = EnterpriseIncidentOperations.fact(item.operation, partition: partition, enrollment: enrollment),
                  fact.tripId == tripId, fact.assetId == trip.assetId else { return nil }
            return EnterpriseIncidentRow(fact: fact, item: item)
        }
    }

    /// A problem photo belongs to a report the company did not refuse.
    func admitsIncidentPhoto(_ operationId: String) -> Bool {
        guard !locked, let enrollment, let item = queue.first(where: { $0.id == operationId && $0.kind == .incident }),
              item.status != .rejected else { return false }
        return EnterpriseIncidentOperations.fact(item.operation, partition: partition, enrollment: enrollment) != nil
    }
}
