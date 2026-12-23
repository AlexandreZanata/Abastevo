import Foundation

/// The public name a Google account still has to confirm. Memory only.
public struct PendingPublicName: Equatable, Sendable {
    static let maxCharacters = 256

    public let accountId: String
    public let suggestion: String

    /// What was typed in the sign-up form, or the name in the ID token. The server verified that token; here it only fills
    /// a field the person still has to confirm.
    public init(accountId: String, typed: String, idToken: String) {
        self.accountId = accountId
        let typed = typed.trimmingCharacters(in: .whitespacesAndNewlines)
        suggestion = String((typed.isEmpty ? Self.name(in: idToken) : typed).prefix(Self.maxCharacters))
    }

    private static func name(in idToken: String) -> String {
        struct Claims: Decodable { let name: String }
        let parts = idToken.split(separator: ".", omittingEmptySubsequences: false)
        guard parts.count == 3, let data = PortableBase64Url.decode(String(parts[1])),
              let claims = try? JSONDecoder().decode(Claims.self, from: data) else { return "" }
        return claims.name
    }

    /// Asked right after the login, and again at each opening while the profile stays incomplete.
    public static func isNeeded(accountId: String?, profile: PortableAuth.Profile?, pending: PendingPublicName?) -> Bool {
        guard let accountId else { return false }
        if let profile, profile.accountId == accountId {
            return !profile.profileComplete && profile.providers.contains(PortableAuth.providerGoogle)
        }
        return pending?.accountId == accountId
    }
}

/// The name on the profile card (Android `ProfileScreen`): the public name, then the name of the account.
public enum ShownAccountName {
    public static func first(profile: String?, stored: String?, account: String?) -> String? {
        [profile, stored, account].compactMap { $0 }.first { !$0.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty }
    }
}
