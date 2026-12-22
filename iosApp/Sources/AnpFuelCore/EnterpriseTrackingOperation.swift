import Foundation

/// EDR-322. Match the sealed bytes to the protected record that owns them.
/// Rebuilding with the caller's envelope checks the digest, scope, schema and all envelope fields together.
enum EnterpriseTrackingWire {
    struct Fields {
        let type: String
        let sessionId: String
        let dependsOn: [String]
        let payload: [String: EnterpriseJson]
    }

    static func read(_ data: Data) throws -> Fields {
        guard let root = try? EnterpriseCanonicalJson.parse(data, maxBytes: EnterpriseCanonicalJson.maxOperationBytes,
                                                            maxDepth: EnterpriseCanonicalJson.maxOperationDepth).objectValue,
              let type = root["type"]?.textValue, let session = root["entity"]?.objectValue?["id"]?.textValue,
              let dependencies = root["depends_on"]?.arrayValue, let payload = root["payload"]?.objectValue else {
            throw EnterpriseOperationError.malformed
        }
        let ids = dependencies.compactMap(\.textValue)
        guard ids.count == dependencies.count else { throw EnterpriseOperationError.malformed }
        return Fields(type: type, sessionId: session, dependsOn: ids, payload: payload)
    }

    static func seal(_ fields: Fields, envelope: EnterpriseEnvelope) throws -> EnterpriseSealedOperation {
        // UTC has 20 bytes without a fraction and at most 27 including the dot and six fractional digits.
        guard envelope.declared.occurredAt.utf8.count <= 27 else { throw EnterpriseOperationError.malformed }
        return try EnterpriseOperationBuilder.seal(envelope: envelope, type: fields.type, entityType: "tracking_session",
                                                    entityId: fields.sessionId, expectedRevision: nil, dependsOn: fields.dependsOn,
                                                    softReferences: [], payload: fields.payload)
    }
}

/// A structurally valid command is still subject to the explicit driver action and session state rules.
public struct EnterpriseTrackingOperation: Equatable, Sendable, CustomStringConvertible {
    public typealias Session = EnterpriseTrackingSession

    public enum Command: Equatable, Sendable {
        case action(resume: Bool, origin: Session.Origin, permission: Session.Permission, visible: Bool)
        case event(Session.Event, Session.Cause)
    }

    public let operationId: String
    public let sessionId: String
    public let tripId: String
    public let type: String
    public let declared: EnterpriseTimeDeclaration
    public let dependsOn: [String]
    public let command: Command
    public var description: String { "EnterpriseTrackingOperation(redacted)" }

    private init(_ fields: EnterpriseTrackingWire.Fields, envelope: EnterpriseEnvelope) throws {
        let payload = fields.payload
        guard fields.dependsOn.count <= 2, let trip = payload["trip_id"]?.textValue, EnterpriseValues.isId(trip) else {
            throw EnterpriseOperationError.malformed
        }
        operationId = envelope.operationId
        sessionId = fields.sessionId
        tripId = trip
        type = fields.type
        declared = envelope.declared
        dependsOn = fields.dependsOn
        switch type {
        case "gps.session.start", "gps.session.resume":
            guard Set(payload.keys) == ["trip_id", "origin", "permission", "notification_visible"],
                  let origin = payload["origin"]?.textValue.flatMap(Session.Origin.init(rawValue:)),
                  let permission = payload["permission"]?.textValue.flatMap(Session.Permission.init(rawValue:)),
                  let visible = payload["notification_visible"]?.boolValue else { throw EnterpriseOperationError.malformed }
            command = .action(resume: type == "gps.session.resume", origin: origin, permission: permission, visible: visible)
        case "gps.session.suspend", "gps.session.interrupt", "gps.session.reduce", "gps.session.end":
            guard Set(payload.keys) == ["trip_id", "cause"],
                  let cause = payload["cause"]?.textValue.flatMap(Session.Cause.init(rawValue:)), cause != .notStarted,
                  let event = Session.Event(rawValue: String(type.dropFirst("gps.session.".count)).uppercased()) else {
                throw EnterpriseOperationError.malformed
            }
            command = .event(event, cause)
        default: throw EnterpriseOperationError.malformed
        }
    }

    public static func seal(envelope: EnterpriseEnvelope, type: String, sessionId: String, dependsOn: [String],
                            payload: [String: EnterpriseJson]) throws -> EnterpriseSealedOperation {
        let fields = EnterpriseTrackingWire.Fields(type: type, sessionId: sessionId, dependsOn: dependsOn, payload: payload)
        _ = try Self(fields, envelope: envelope)
        return try EnterpriseTrackingWire.seal(fields, envelope: envelope)
    }

    public static func read(_ data: Data, envelope: EnterpriseEnvelope) throws -> Self {
        let fields = try EnterpriseTrackingWire.read(data)
        let operation = try Self(fields, envelope: envelope)
        guard try EnterpriseTrackingWire.seal(fields, envelope: envelope).canonical == data else {
            throw EnterpriseOperationError.malformed
        }
        return operation
    }
}
