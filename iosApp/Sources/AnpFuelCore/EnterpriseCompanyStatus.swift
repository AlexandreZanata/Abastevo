import Foundation

public enum EnterpriseOrganizationState: String, Codable, Sendable {
    case pendingSetup = "PENDING_SETUP"
    case active = "ACTIVE"
    case suspended = "SUSPENDED"
    case archived = "ARCHIVED"
}

public enum EnterpriseSuspensionReason: String, Codable, Sendable {
    case billing = "BILLING"
    case terms = "TERMS"
    case security = "SECURITY"
    case legal = "LEGAL"
    case ownerRequest = "OWNER_REQUEST"
}

/// The company state the server last told this account (B-BR-EMP-171). A server without the lifecycle fields sends
/// none. Every command is still decided at the intake with the actual dates, rights and grace period.
public struct EnterpriseOrganizationStatus: Codable, Equatable, Sendable {
    public let state: EnterpriseOrganizationState
    public let reason: EnterpriseSuspensionReason?

    public init?(state: EnterpriseOrganizationState, reason: EnterpriseSuspensionReason?) {
        switch state {
        case .pendingSetup, .active:
            guard reason == nil else { return nil }
        case .suspended:
            guard reason != nil else { return nil }
        case .archived:
            // A prior suspension can still apply after restoration.
            break
        }
        self.state = state
        self.reason = reason
    }

    /// Nil only when the server sent no status. Unknown or contradictory fields are refused.
    static func read(_ fields: [String: Any]) throws -> EnterpriseOrganizationStatus? {
        func text(_ key: String) throws -> String? {
            guard let raw = fields[key], !(raw is NSNull) else { return nil }
            guard let value = raw as? String else { throw EnterpriseAccessError.unavailable }
            return value.isEmpty ? nil : value
        }
        let code = try text("suspension_reason")
        guard let name = try text("state") else {
            if code != nil { throw EnterpriseAccessError.unavailable }
            return nil
        }
        let reason = code.flatMap(EnterpriseSuspensionReason.init(rawValue:))
        guard let state = EnterpriseOrganizationState(rawValue: name), (code == nil) == (reason == nil),
              let status = EnterpriseOrganizationStatus(state: state, reason: reason) else { throw EnterpriseAccessError.unavailable }
        return status
    }
}

public extension EnterpriseContextSummary {
    /// Presentation hints only: starting anything new needs an active company, finishing a trip also a suspended one.
    var offersNewWork: Bool { status == nil || status?.state == .active }
    var offersFinish: Bool { offersNewWork || status?.state == .suspended }
}

extension EnterpriseCompanyWire {
    /// B-BR-EMP-644: names of the companies that suspended this account's access. Display only.
    static func suspendedMemberships(_ value: Any?) -> [String]? {
        guard let value, !(value is NSNull) else { return [] }
        guard let rows = value as? [Any], rows.count <= 20 else { return nil }
        var names: [String] = []
        for row in rows {
            guard let name = (row as? [String: Any])?["name"] as? String,
                  EnterpriseValues.isValidText(name, maxScalars: 120) else { return nil }
            names.append(name)
        }
        return names
    }
}
