import Foundation
import CryptoKit
#if canImport(Security)
import Security
#endif

/// Native provider login (`POST /v1/accounts/providers/login`) and off-main auth execution.
///
/// Sign in with Apple receives the SHA-256 lowercase hex of a random raw
/// nonce in `ASAuthorizationAppleIDRequest.nonce`; the app then sends the raw
/// nonce with the identity token and the optional authorization code. The
/// reply carries the account, one session and whether the login created the
/// account. No name or e-mail scope is requested. Zero postfix unwrap
/// operators anywhere in this file.
public enum AccountProviderLogin {
    public static let path = "/v1/accounts/providers/login"
    public static let unavailableVerdict = "provider-unavailable"
    public static let maxNonceChars = 256

    public static func body(
        provider: String,
        idToken: String,
        rawNonce: String,
        authorizationCode: String?
    ) -> [String: Any] {
        var body: [String: Any] = [
            "provider": provider,
            "id_token": idToken,
            "nonce": rawNonce,
        ]
        if let code = authorizationCode, !code.isEmpty {
            body["authorization_code"] = code
        }
        return body
    }
}

public enum AppleSignInNonce {
    /// 32 random bytes as unpadded base64url, or nil when the system generator fails.
    public static func makeRawNonce(byteCount: Int = 32) -> String? {
        guard byteCount >= 16 && byteCount <= 64 else { return nil }
        #if canImport(Security)
        var bytes = [UInt8](repeating: 0, count: byteCount)
        let status = SecRandomCopyBytes(kSecRandomDefault, byteCount, &bytes)
        guard status == errSecSuccess else { return nil }
        return PortableBase64Url.encode(Data(bytes))
        #else
        return nil
        #endif
    }

    /// Value for `ASAuthorizationAppleIDRequest.nonce`.
    public static func requestNonce(forRaw rawNonce: String) -> String {
        return IosDeviceProofSigner.sha256Hex(Data(rawNonce.utf8))
    }
}

/// Runs a blocking auth call (the synchronous `AuthFlow` bridge) on a global queue, off the main actor.
public enum AuthBlockingWork {
    public static func run<T>(_ work: @escaping @Sendable () -> T) async -> T {
        return await withCheckedContinuation { (continuation: CheckedContinuation<T, Never>) in
            DispatchQueue.global(qos: .userInitiated).async {
                continuation.resume(returning: work())
            }
        }
    }
}

/// `SignedSessionSource` backed by `AuthFlow`: local rehydration for owner scopes, refresh off the main actor.
public final class AuthFlowSessionSource: SignedSessionSource, @unchecked Sendable {
    private let flow: AuthFlow

    public init(flow: AuthFlow) {
        self.flow = flow
    }

    public func currentAccountId() -> String? {
        switch flow.rehydrate() {
        case .active(let session), .needsRefresh(let session):
            return session.accountId
        case .pendingKeyAccount, .loggedOut:
            return nil
        }
    }

    /// Fences an in-memory company detail across a new login for the same account.
    public func currentFamilyId() -> String? {
        switch flow.rehydrate() {
        case .active(let session), .needsRefresh(let session): return session.familyId
        case .pendingKeyAccount, .loggedOut: return nil
        }
    }

    public func liveSession() async -> PortableAuth.Session? {
        try? await renewedSession(rejectedAccess: nil)
    }

    public func renewedSession(rejectedAccess: String?) async throws -> PortableAuth.Session? {
        let flow = self.flow
        let result = await AuthBlockingWork.run { flow.refreshSession(rejectedAccess: rejectedAccess) }
        switch result {
        case .ok(let session):
            return session
        case .err(PortableAuth.unavailable):
            throw SignedTransportError.offline
        case .err(PortableAuth.renewalUnavailable):
            throw SignedTransportError.originUnavailable
        case .err:
            return nil
        }
    }
}

/// Public build settings only. The registered native client and server audience are distinct.
public struct GoogleClientConfiguration: Sendable {
    let ios: String
    let server: String

    public init?(ios: String, server: String) {
        guard ios != server, Self.valid(ios), Self.valid(server) else { return nil }
        self.ios = ios
        self.server = server
    }

    private static func valid(_ id: String) -> Bool {
        let suffix = ".apps.googleusercontent.com"
        guard id.hasSuffix(suffix), id.utf8.count <= 255 else { return false }
        let prefix = id.dropLast(suffix.count)
        let fields = prefix.split(separator: "-", maxSplits: 1, omittingEmptySubsequences: false)
        guard fields.count == 2, !fields[0].isEmpty, !fields[1].isEmpty,
              fields[0].utf8.allSatisfy({ (48...57).contains($0) }) else { return false }
        return fields[1].utf8.allSatisfy { (48...57).contains($0) || (97...122).contains($0) || $0 == 45 }
    }

    var scheme: String { ios.split(separator: ".").reversed().joined(separator: ".") }
    var redirect: String { scheme + ":/oauth2callback" }
}

public enum GoogleAuthorizationFailure: Error { case invalid, cancelled, unavailable }

/// One transient authorization-code grant. No auth state is encoded, logged or restored.
public struct GoogleAuthorizationAttempt: Sendable {
    private let configuration: GoogleClientConfiguration
    private let verifier: String
    private let state: String
    public let rawNonce: String
    public var callbackScheme: String { configuration.scheme }

    public init?(configuration: GoogleClientConfiguration) {
        guard let verifier = AppleSignInNonce.makeRawNonce(),
              let state = AppleSignInNonce.makeRawNonce(),
              let nonce = AppleSignInNonce.makeRawNonce() else { return nil }
        self.configuration = configuration
        self.verifier = verifier
        self.state = state
        self.rawNonce = nonce
    }

    public var authorizationURL: URL? {
        var parts = URLComponents(string: "https://accounts.google.com/o/oauth2/v2/auth")
        parts?.queryItems = [
            URLQueryItem(name: "client_id", value: configuration.ios),
            URLQueryItem(name: "audience", value: configuration.server),
            URLQueryItem(name: "redirect_uri", value: configuration.redirect),
            URLQueryItem(name: "response_type", value: "code"),
            URLQueryItem(name: "scope", value: "openid email profile"),
            URLQueryItem(name: "prompt", value: "select_account"),
            URLQueryItem(name: "state", value: state),
            URLQueryItem(name: "nonce", value: AppleSignInNonce.requestNonce(forRaw: rawNonce)),
            URLQueryItem(name: "code_challenge_method", value: "S256"),
            URLQueryItem(name: "code_challenge", value: PortableBase64Url.encode(Data(SHA256.hash(data: Data(verifier.utf8)))))
        ]
        return parts?.url
    }

    func exchangeRequest(callback: URL) throws -> URLRequest {
        guard callback.absoluteString.utf8.count <= 8192,
              let parts = URLComponents(url: callback, resolvingAgainstBaseURL: false),
              parts.scheme == configuration.scheme, parts.host == nil, parts.user == nil,
              parts.password == nil, parts.port == nil, parts.fragment == nil,
              parts.percentEncodedPath == "/oauth2callback",
              let items = parts.queryItems, items.count == Set(items.map(\.name)).count,
              items.first(where: { $0.name == "state" })?.value == state else {
            throw GoogleAuthorizationFailure.invalid
        }
        if let error = items.first(where: { $0.name == "error" }) {
            guard !items.contains(where: { $0.name == "code" }) else { throw GoogleAuthorizationFailure.invalid }
            if error.value == "access_denied" { throw GoogleAuthorizationFailure.cancelled }
            throw GoogleAuthorizationFailure.unavailable
        }
        guard let code = items.first(where: { $0.name == "code" })?.value,
              (1...4096).contains(code.utf8.count), code.utf8.allSatisfy({ (33...126).contains($0) }),
              let endpoint = URL(string: "https://oauth2.googleapis.com/token") else {
            throw GoogleAuthorizationFailure.invalid
        }
        let fields = [
            ("client_id", configuration.ios), ("audience", configuration.server),
            ("redirect_uri", configuration.redirect), ("grant_type", "authorization_code"),
            ("code", code), ("code_verifier", verifier)
        ]
        let allowed = CharacterSet.alphanumerics.union(CharacterSet(charactersIn: "-._~"))
        let body = try fields.map { pair -> String in
            guard let value = pair.1.addingPercentEncoding(withAllowedCharacters: allowed) else {
                throw GoogleAuthorizationFailure.invalid
            }
            return pair.0 + "=" + value
        }.joined(separator: "&")
        var request = URLRequest(url: endpoint, cachePolicy: .reloadIgnoringLocalCacheData, timeoutInterval: 20)
        request.httpMethod = "POST"
        request.setValue("application/x-www-form-urlencoded", forHTTPHeaderField: "Content-Type")
        request.setValue("no-store", forHTTPHeaderField: "Cache-Control")
        request.httpBody = Data(body.utf8)
        return request
    }

    /// Return only the ID token for server validation. Ignore access and refresh credentials.
    public func identityToken(callback: URL) async throws -> String {
        let request = try exchangeRequest(callback: callback)
        let config = URLSessionConfiguration.ephemeral
        config.urlCache = nil
        config.httpCookieStorage = nil
        config.httpShouldSetCookies = false
        config.urlCredentialStorage = nil
        config.timeoutIntervalForResource = 20
        let session = URLSession(configuration: config)
        defer { session.invalidateAndCancel() }
        struct Reply: Decodable { let id_token: String }
        do {
            try Task.checkCancellation()
            let (stream, response) = try await session.bytes(for: request, delegate: RedirectRefusal())
            guard (response as? HTTPURLResponse)?.statusCode == 200 else { throw GoogleAuthorizationFailure.unavailable }
            var data = Data()
            for try await byte in stream {
                guard data.count < 64 * 1024 else { throw GoogleAuthorizationFailure.invalid }
                data.append(byte)
            }
            let token = try JSONDecoder().decode(Reply.self, from: data).id_token
            guard Self.validProof(token, nonce: rawNonce) else { throw GoogleAuthorizationFailure.invalid }
            return token
        } catch {
            if Task.isCancelled { throw GoogleAuthorizationFailure.cancelled }
            throw GoogleAuthorizationFailure.unavailable
        }
    }

    static func validProof(_ token: String, nonce: String) -> Bool {
        (1...4096).contains(token.utf8.count) && token.utf8.allSatisfy { (33...126).contains($0) }
            && (16...128).contains(nonce.utf8.count) && nonce.utf8.allSatisfy { (33...126).contains($0) }
    }
}
