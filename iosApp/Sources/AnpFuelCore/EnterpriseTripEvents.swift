import Foundation

/// The four instantaneous facts a driver may add to a trip logbook (B-BR-EMP-320).
/// Costs, problems, handovers and pauses belong to their own records.
public enum EnterpriseTripEventType: String, Codable, CaseIterable, Sendable {
    case stop = "STOP"
    case arrival = "ARRIVAL"
    case departure = "DEPARTURE"
    case note = "NOTE"

    /// Only a note says something by itself.
    public var requiresText: Bool { self == .note }

    /// Tokens the protocol knows and reserves for their owning records.
    static let reserved: Set<String> = [
        "FUELING", "TOLL", "PARKING", "INCIDENT", "DAMAGE", "HANDOVER", "PAUSE", "RESUME", "CANCEL",
    ]
}

/// One logbook fact of a trip; it never changes the trip. The queue item owns its server receipt.
public struct EnterpriseTripEventFact: Codable, Equatable, Sendable, Identifiable, CustomStringConvertible {
    public let operationId: String
    public let eventId: String
    public let type: EnterpriseTripEventType
    public let text: String?
    public let declaredAtMillis: Int64

    public var id: String { operationId }
    public var description: String { "EnterpriseTripEventFact(redacted)" }

    public init(operationId: String, eventId: String, type: EnterpriseTripEventType, text: String?, declaredAtMillis: Int64) {
        self.operationId = operationId
        self.eventId = eventId
        self.type = type
        self.text = text
        self.declaredAtMillis = declaredAtMillis
    }
}

public extension EnterpriseTripRecord {
    /// Android `TripBook.MAX_EVENTS`.
    static let maxEvents = 500

    /// A running or paused trip takes events from its start on (B-BR-EMP-323).
    mutating func recordEvent(_ event: EnterpriseTripEventFact) throws {
        var facts = events ?? []
        guard isOpen, facts.count < Self.maxEvents, EnterpriseValues.isId(event.operationId), EnterpriseValues.isId(event.eventId),
              event.operationId != startOperationId, !facts.contains(where: { $0.operationId == event.operationId || $0.eventId == event.eventId }),
              event.declaredAtMillis >= startedAtMillis else {
            throw EnterpriseOperationError.malformed
        }
        facts.append(event)
        events = facts
    }
}

public extension EnterpriseOperationBuilder {
    static let tripEvent = "trip.event.record"

    /// `trip.event.record`: an unknown token is malformed, a reserved one unsupported, then the text is read.
    static func recordTripEvent(
        envelope: EnterpriseEnvelope, eventId: String, tripId: String, type: String, text: String?, startOperationId: String?
    ) throws -> EnterpriseSealedOperation {
        if EnterpriseTripEventType.reserved.contains(type) { throw EnterpriseOperationError.unsupported }
        guard let kind = EnterpriseTripEventType(rawValue: type), EnterpriseValues.isId(tripId) else {
            throw EnterpriseOperationError.malformed
        }
        if let text {
            guard EnterpriseValues.isValidText(text, maxScalars: EnterpriseValues.maxReasonScalars) else {
                throw EnterpriseOperationError.malformed
            }
        } else if kind.requiresText {
            throw EnterpriseOperationError.malformed
        }
        return try seal(
            envelope: envelope, type: tripEvent, entityType: "trip_event", entityId: eventId, expectedRevision: nil,
            dependsOn: startOperationId.map { [$0] } ?? [], softReferences: [],
            payload: ["trip_id": .text(tripId), "type": .text(kind.rawValue), "text": .optionalText(text)]
        )
    }
}
