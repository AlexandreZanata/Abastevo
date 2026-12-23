import Foundation

public extension EnterpriseAccessError {
    /// Whether this answer ends the company in use (Android `failureLocked`, which reads every refused access as one denial).
    /// A lost connection, a busy server or an outdated answer only leaves the company unconfirmed.
    var endsSelection: Bool {
        switch self {
        case .accessDenied, .signInRequired, .freshAuthRequired, .managedRestricted, .entitlementRequired,
             .membershipSuspended, .organizationSuspended, .deviceRevoked:
            return true
        case .invalidCode, .unavailable, .conflict, .alreadyMember, .rateLimited, .stale, .offline:
            return false
        }
    }

    var needsSignIn: Bool { self == .signInRequired || self == .freshAuthRequired }
}

/// What the company pages report about the last contact with the server. A failure describes one moment and leaves with
/// the next answer of the server. What the server decided about this device stays until a company is entered again.
public struct EnterpriseCompanyReport: Equatable, Sendable {
    public enum Custody: Equatable, Sendable {
        case erased
        case lockedForDelivery
        case lockedRetained
    }

    public private(set) var custody: Custody?
    /// The last read or local save that failed.
    public private(set) var failure: EnterpriseAccessError?
    /// Why the last delivery stopped, for every page that offers to send.
    public private(set) var delivery: EnterpriseAccessError?

    public init() {}

    public var needsSignIn: Bool { failure?.needsSignIn == true || delivery?.needsSignIn == true }

    public mutating func decide(_ custody: Custody) {
        self.custody = custody
    }

    public mutating func fail(_ error: EnterpriseAccessError) {
        failure = error
    }

    /// Only the person can end a missing sign-in, so it is always named. Any other reason answers "Send now"; an
    /// automatic attempt that fails repeats by itself and its records already say so.
    public mutating func stopDelivery(_ error: EnterpriseAccessError, asked: Bool) {
        if asked || error.needsSignIn { delivery = error }
    }

    /// "Send now" starts a new attempt, so the earlier one no longer speaks.
    public mutating func askDelivery() {
        delivery = nil
    }

    /// The server answered this device, or the company was left: earlier messages about the connection or session are over.
    public mutating func clearFailures() {
        failure = nil
        delivery = nil
    }
}
