import Foundation

/// Refusal categories the account screens explain (Android `AuthUiError`).
///
/// The retired passwordless e-mail login and each budget of the account API
/// have their own categories, so a stale path or a throttled request never
/// reads as a generic failure.
public enum AccountAccessError: Equatable, Sendable {
    case invalidInput
    case invalidEmail
    case invalidKeyFormat
    case wrongCode
    case usedCode
    case wrongKey
    case expiredCode
    case lockedCode
    case sessionExpired
    case suspended
    case deleted
    case offline
    case serviceUnavailable
    case providerDenied
    case providerUnavailable
    case secureStorage
    case invalidName
    case addressLinked
    case recoveryNoAccount
    case reauthenticationRequired
    case emailLoginRetired
    case throttled
    case retryAfter(minutes: Int)
    case otherAccount
    case signUpsFull
    case deviceLimit
    case lastOwner
    case mailDelivery
    case codeCooldown
    case providerEmailInUse
    /// A paid product of this account still renews, so the account stays until the person cancels it.
    case revendasRenewal, pautaRenewal
    /// Apple's sheet did not start, answered without a token or does not exist on this device.
    case appleNotStarted, appleWithoutToken, appleUnavailable
    /// The key account on this device must sign out before Apple can sign in.
    case keyAccountActive
    case unknown

    // The auth bridge carries string verdicts. This local suffix only comes from a validated
    // Retry-After header on the matching refusal, never from a server message or another request.
    static let retryVerdictPrefix = PortableAuth.Verdict.clientRateLimited + ":"

    public init(verdict: String) {
        if verdict.hasPrefix(Self.retryVerdictPrefix),
           let seconds = Int(verdict.dropFirst(Self.retryVerdictPrefix.count)), (1...86_400).contains(seconds) {
            self = .retryAfter(minutes: (seconds + 59) / 60)
            return
        }
        switch verdict {
        case AuthFlow.otherAccount:
            self = .otherAccount
        case AuthFlow.clientInvalid, "username-invalid", "bad-body":
            self = .invalidInput
        case PortableAuth.Verdict.emailInvalid:
            self = .invalidEmail
        case AuthFlow.secureStorageUnavailable:
            self = .secureStorage
        case PortableAuth.Verdict.codeUnknown:
            self = .wrongCode
        case PortableAuth.Verdict.codeConsumed:
            self = .usedCode
        case "key-invalid":
            self = .wrongKey
        case PortableAuth.Verdict.codeExpired:
            self = .expiredCode
        case PortableAuth.Verdict.codeLocked:
            self = .lockedCode
        case PortableAuth.Verdict.sessionReuse, PortableAuth.Verdict.sessionRevoked,
             PortableAuth.Verdict.sessionInvalid, PortableAuth.Verdict.sessionExpired:
            self = .sessionExpired
        case PortableAuth.Verdict.accountSuspended:
            self = .suspended
        case PortableAuth.Verdict.accountDeleted:
            self = .deleted
        case PortableAuth.Verdict.nameInvalid:
            self = .invalidName
        case PortableAuth.Verdict.addressLinked:
            self = .addressLinked
        case PortableAuth.Verdict.recoveryNoAccount:
            self = .recoveryNoAccount
        case PortableAuth.Verdict.reauthenticationRequired:
            self = .reauthenticationRequired
        case PortableAuth.Verdict.emailLoginRetired:
            self = .emailLoginRetired
        case PortableAuth.Verdict.clientRateLimited:
            self = .throttled
        case PortableAuth.Verdict.admissionExhausted:
            self = .signUpsFull
        case PortableAuth.Verdict.sessionBudgetExhausted:
            self = .deviceLimit
        case PortableAuth.Verdict.lastOwner:
            self = .lastOwner
        case "mail-delivery-unavailable":
            self = .mailDelivery
        case "code-resend-cooldown":
            self = .codeCooldown
        case PortableAuth.Verdict.providerEmailInUse:
            self = .providerEmailInUse
        case "revendas_renewal":
            self = .revendasRenewal
        case "pauta_renewal":
            self = .pautaRenewal
        case PortableAuth.Verdict.providerUnavailable, "oidc-unavailable":
            self = .providerUnavailable
        case PortableAuth.renewalUnavailable:
            self = .serviceUnavailable
        case PortableAuth.unavailable:
            self = .offline
        case let other where other.hasPrefix("oidc-") || other.hasPrefix("link-"):
            self = .providerDenied
        default:
            self = .unknown
        }
    }
}
