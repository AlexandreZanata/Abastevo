import Foundation

/// Presentation and data-handling constraints. Neither field authorizes a company operation.
public enum EnterpriseDataMode: String, Codable, Sendable {
    case synthetic = "SYNTHETIC"
    case pilot = "PILOT"

    static func read(_ value: Any?) -> Self? {
        guard let name = value as? String else { return nil }
        return Self(rawValue: name)
    }
}

public enum EnterprisePanelGuide: Equatable, Sendable {
    case team, fleet, review

    static func read(_ permissions: Any?) -> Self? {
        guard let strings = permissions as? [String] else { return nil }
        let hints = Set(strings)
        if !hints.isDisjoint(with: ["idn.invitation.manage", "idn.employee.manage"]) { return .team }
        if !hints.isDisjoint(with: ["fleet.asset.manage", "fleet.asset.assign", "trip.mission.manage"]) { return .fleet }
        // The trail alone (an auditor) still opens the panel, the only place that shows it.
        if !hints.isDisjoint(with: ["trip.trip.review", "fuel.fueling.review", "exp.expense.review", "kpi.dashboard.read", "audit.event.read"]) {
            return .review
        }
        return nil
    }
}

extension EnterprisePartitionSnapshot {
    /// Only a newly created partition may enter pilot mode. Pre-pilot partitions contain demonstration data.
    public mutating func bindDataMode(_ mode: EnterpriseDataMode) throws {
        if let companyMode {
            guard companyMode == mode else { throw EnterpriseAccessError.accessDenied }
        } else {
            guard mode == .synthetic || (enrollment == nil && queue.isEmpty && trips.isEmpty && attachments.isEmpty &&
                  reference == nil && trackingPolicy == nil && missionInbox == nil && returnChecklists == nil &&
                  checklistRuns == nil) else {
                throw EnterpriseAccessError.accessDenied
            }
            companyMode = mode
        }
    }
}

public extension EnterpriseInvitationAcknowledgement {
    func matches(preview: EnterpriseInvitationPreview, accepting: Bool) -> Bool {
        guard dataMode == preview.dataMode else { return false }
        if !accepting { return isDeclined }
        return (isActive || awaitsConfirmation) && awaitsConfirmation == preview.confirmationRequired
    }
}

/// The browser always authenticates independently. No token, context or deep-link parameter may be forwarded.
public enum EnterprisePanelLink: Equatable, Sendable {
    case application
    case management(EnterprisePanelGuide)

    public func destination(generation: UUID, current: UUID, guide: EnterprisePanelGuide?, connected: Bool,
                            signedIn: Bool, busy: Bool, confirmed: Bool, emptyInvitation: Bool) -> URL? {
        guard generation == current, signedIn, connected, !busy else { return nil }
        switch self {
        case .application: guard emptyInvitation else { return nil }
        case .management(let expected): guard confirmed, guide == expected else { return nil }
        }
        return URL(string: "https://abastevo.com.br/empresas/")
    }
}
