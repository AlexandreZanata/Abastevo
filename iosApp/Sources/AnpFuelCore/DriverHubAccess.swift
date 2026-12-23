import Foundation

/// What the driver hub says about the account (Android `DriverHubAccess`).
public enum DriverHubAccess: Equatable, Sendable {
    case signedOut, checking, verified, lapsed, offline, unavailable

    /// How the last read of the Premium status ended.
    public enum Check: Equatable, Sendable {
        case idle, running
        /// The server refused the session.
        case refused
        /// No answer came.
        case unanswered
    }

    /// `isActive` is nil while no answer of the server is known. A refused session leaves Premium lapsed, as on
    /// Android: a new try would only be refused again, while the Premium page offers the sign-in.
    public static func resolve(signedIn: Bool, isActive: Bool?, check: Check) -> DriverHubAccess {
        guard signedIn else { return .signedOut }
        if let isActive { return isActive ? .verified : .lapsed }
        switch check {
        case .idle: return .unavailable
        case .running: return .checking
        case .refused: return .lapsed
        case .unanswered: return .offline
        }
    }
}
