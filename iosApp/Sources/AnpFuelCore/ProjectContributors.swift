import Foundation

/// CTB-08. Only platform and handle travel in a profile mutation.
public struct ProjectHandle: Equatable, Sendable {
    public var platform: String
    public var handle: String

    public init(platform: String = "github", handle: String = "") {
        self.platform = platform
        self.handle = handle
    }

    public static let platforms = ["github", "gitlab", "linkedin", "x", "instagram", "youtube", "bluesky"]

    fileprivate var publicPrefix: String? {
        switch platform {
        case "github": return "https://github.com/"
        case "gitlab": return "https://gitlab.com/"
        case "linkedin": return "https://www.linkedin.com/in/"
        case "x": return "https://x.com/"
        case "instagram": return "https://www.instagram.com/"
        case "youtube": return "https://www.youtube.com/@"
        case "bluesky": return "https://bsky.app/profile/"
        default: return nil
        }
    }

    var valid: Bool {
        let length = handle.utf8.count
        guard (1...255).contains(length) else { return false }
        let digits = "0123456789"
        let lower = "abcdefghijklmnopqrstuvwxyz"
        let letters = lower + lower.uppercased() + digits
        func uses(_ chars: String) -> Bool { handle.utf8.allSatisfy { chars.utf8.contains($0) } }
        switch platform {
        case "github": return ProjectContributorWire.validLogin(handle)
        case "gitlab": return length >= 2 && uses(letters + "_.-")
        case "linkedin": return (3...100).contains(length) && uses(letters + "-")
        case "x": return length <= 15 && uses(letters + "_")
        case "instagram": return length <= 30 && uses(letters + "_.")
        case "youtube": return (3...30).contains(length) && uses(letters + "_.-")
        case "bluesky":
            return (3...253).contains(length) && handle.contains(".") && uses(lower + digits + ".-")
        default: return false
        }
    }
}

public struct ProjectContributorLink: Decodable, Equatable, Sendable {
    public let platform: String
    public let handle: String
    public let url: String

    public var safeURL: URL? {
        let value = ProjectHandle(platform: platform, handle: handle)
        guard value.valid, handle != ".", handle != "..", let prefix = value.publicPrefix,
              url == prefix + handle, let result = URL(string: url), result.scheme == "https",
              result.host == URL(string: prefix)?.host else { return nil }
        return result
    }
}

public struct ProjectContributorPage: Sendable {
    public let items: [PublicContributor]
    public let nextCursor: String?
}

public struct ProjectProfileDraft: Equatable, Sendable {
    public enum Issue: Equatable, Sendable { case name, links, consent }
    public var displayName = ""
    public var first = ProjectHandle()
    public var second = ProjectHandle()
    public var isPublic = false
    public var consent = false
    public var showRoles = false

    public init() {}

    public var normalizedName: String {
        displayName.precomposedStringWithCanonicalMapping.trimmingCharacters(in: .whitespacesAndNewlines)
    }

    var handles: [ProjectHandle] {
        [first, second].compactMap { link in
            let handle = link.handle.trimmingCharacters(in: .whitespacesAndNewlines)
            return handle.isEmpty ? nil : ProjectHandle(platform: link.platform, handle: handle)
        }
    }

    public var issue: Issue? {
        let name = normalizedName.unicodeScalars
        guard (2...40).contains(name.count), name.allSatisfy({ scalar in
            switch scalar.properties.generalCategory {
            case .uppercaseLetter, .lowercaseLetter, .titlecaseLetter, .modifierLetter, .otherLetter,
                 .nonspacingMark, .spacingMark, .enclosingMark, .decimalNumber: return true
            default: return " .'-".unicodeScalars.contains(scalar)
            }
        }) else { return .name }
        guard handles.allSatisfy(\.valid), Set(handles.map(\.platform)).count == handles.count else { return .links }
        if isPublic && !consent { return .consent }
        return nil
    }

    fileprivate func equivalent(to other: ProjectProfileDraft) -> Bool {
        normalizedName == other.normalizedName && handles == other.handles &&
            isPublic == other.isPublic && consent == other.consent && showRoles == other.showRoles
    }
}

public struct ProjectOwnerProfile: Sendable {
    public let draft: ProjectProfileDraft
    public let exists: Bool
    public let roles: [String]
}

public struct ProjectClaim: Decodable, Identifiable, Sendable {
    public let claimId: String
    public let githubLogin: String
    public let state: String
    public let proofStatus: String
    public let createdAt: String
    public let expiresAt: String
    public let gistId: String?
    public let code: String?

    public var id: String { claimId }
    public var isPending: Bool { state == "PENDING" }
    public var isProofVerified: Bool { proofStatus == "VERIFIED" }
    public var expiry: Date? { AbastevoHttpClient.readIsoDate(expiresAt) }

    fileprivate var valid: Bool {
        CommunityWire.isUuid(claimId) && ProjectContributorWire.validLogin(githubLogin) &&
            AbastevoHttpClient.readIsoDate(createdAt) != nil && expiry != nil &&
            (code == nil || (isPending && code.map(ProjectContributorWire.validCode) == true))
    }
}

public struct ProjectIssuedCode: Decodable, Sendable {
    public let claimId: String
    public let code: String
}

public enum ProjectContributorAction: Sendable {
    case claims
    case open(login: String, operationID: String)
    case proof(ProjectClaim, gist: String)
    case withdraw(ProjectClaim)
    case profile
    case save(ProjectProfileDraft)

    public var isMutation: Bool {
        switch self {
        case .profile, .claims: return false
        default: return true
        }
    }
}

public enum ProjectContributorReply: Sendable {
    case claims([ProjectClaim])
    case issued(ProjectIssuedCode)
    case changed(ProjectClaim)
    case profile(ProjectOwnerProfile)
}

public enum ProjectContributorWire {
    static let budget = 256 * 1024

    public static func validLogin(_ value: String) -> Bool {
        guard (1...39).contains(value.utf8.count), !value.hasPrefix("-"), !value.hasSuffix("-"),
              !value.contains("--") else { return false }
        return value.utf8.allSatisfy { (48...57).contains($0) || (65...90).contains($0) || (97...122).contains($0) || $0 == 45 }
    }

    /// CTB-04: 1 to 64 hexadecimal characters, as the server takes it.
    public static func validGist(_ value: String) -> Bool {
        (1...64).contains(value.utf8.count) &&
            value.utf8.allSatisfy { (48...57).contains($0) || (65...70).contains($0) || (97...102).contains($0) }
    }

    static func validCode(_ value: String) -> Bool {
        let prefix = "abastevo-contributor-"
        return value.hasPrefix(prefix) && value.utf8.count == prefix.utf8.count + 16 &&
            value.utf8.suffix(16).allSatisfy { (65...90).contains($0) || (50...55).contains($0) }
    }

    static func publicPage(_ data: Data) throws -> ProjectContributorPage {
        guard data.count <= budget, let root = try JSONSerialization.jsonObject(with: data) as? [String: Any],
              let array = root["items"] as? [Any], array.count <= 50 else { throw HttpClientError.invalidJson }
        guard root["next_cursor"] == nil || root["next_cursor"] is String || root["next_cursor"] is NSNull else {
            throw HttpClientError.invalidJson
        }
        let cursor = root["next_cursor"] as? String ?? ""
        guard cursor.utf8.count <= 4096 else { throw HttpClientError.invalidJson }
        let items: [PublicContributor] = array.compactMap { raw in
            guard let row = raw as? [String: Any], let display = row["display_name"] as? String,
                  !display.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty,
                  display.unicodeScalars.count <= 40 else { return nil }
            let month = row["contributor_since"] as? String ?? ""
            let login = row["github_login"] as? String
            let links = (row["links"] as? [[String: String]] ?? []).compactMap { fields -> ProjectContributorLink? in
                guard let platform = fields["platform"], let handle = fields["handle"], let url = fields["url"] else { return nil }
                let link = ProjectContributorLink(platform: platform, handle: handle, url: url)
                return link.safeURL == nil ? nil : link
            }
            return PublicContributor(
                displayName: display,
                contributorSince: month.range(of: #"^[0-9]{4}-(0[1-9]|1[0-2])$"#, options: .regularExpression) != nil ? month : "",
                roles: row["roles"] as? [String], githubLogin: login.flatMap { validLogin($0) ? $0 : nil },
                links: Array(links.prefix(2))
            )
        }
        return ProjectContributorPage(items: items, nextCursor: cursor.isEmpty ? nil : cursor)
    }

    static func request(
        _ action: ProjectContributorAction, session: PortableAuth.Session
    ) throws -> (path: String, body: Data) {
        guard CommunityWire.isUuid(session.familyId), (1...512).contains(session.accessToken.utf8.count) else {
            throw SignedTransportError.sessionRequired
        }
        var body: [String: Any] = ["family_id": session.familyId, "access_token": session.accessToken]
        let suffix: String
        switch action {
        case .claims: suffix = "claims/read"
        case .open(let login, let operation):
            guard validLogin(login), CommunityWire.isUuid(operation) else { throw SignedTransportError.invalidRequest }
            body["github_login"] = login
            body["operation_id"] = operation
            suffix = "claims"
        case .proof(let claim, let gist):
            guard claim.valid, claim.isPending, validGist(gist) else { throw SignedTransportError.invalidRequest }
            body["gist_id"] = gist
            suffix = "claims/\(claim.id)/proof"
        case .withdraw(let claim):
            guard claim.valid, claim.isPending else { throw SignedTransportError.invalidRequest }
            suffix = "claims/\(claim.id)/withdraw"
        case .profile: suffix = "profile/read"
        case .save(let draft):
            guard draft.issue == nil else { throw SignedTransportError.invalidRequest }
            body["display_name"] = draft.normalizedName
            body["links"] = draft.handles.map { ["platform": $0.platform, "handle": $0.handle] }
            body["visibility"] = draft.isPublic ? "PUBLIC" : "HIDDEN"
            body["public_consent"] = draft.consent
            body["show_roles_publicly"] = draft.showRoles
            suffix = "profile"
        }
        return ("/v1/contributor/" + suffix, try JSONSerialization.data(withJSONObject: body, options: [.sortedKeys]))
    }

    static func decodeClaim(_ data: Data) throws -> ProjectClaim {
        let claim = try AbastevoHttpClient.publicDecoder().decode(ProjectClaim.self, from: data)
        guard claim.valid else { throw SignedTransportError.invalidResponse }
        return claim
    }

    static func reply(_ response: SignedHttpResponse, for action: ProjectContributorAction) throws -> ProjectContributorReply {
        guard response.body.count <= budget else { throw SignedTransportError.oversizedResponse }
        let decoder = AbastevoHttpClient.publicDecoder()
        let data = response.body
        if case .open = action {
            let issued = try decoder.decode(ProjectIssuedCode.self, from: data)
            guard response.status == 201, CommunityWire.isUuid(issued.claimId), validCode(issued.code) else {
                throw SignedTransportError.invalidResponse
            }
            return .issued(issued)
        }
        guard response.status == 200 else { throw SignedTransportError.invalidResponse }
        switch action {
        case .claims:
            struct Page: Decodable { let items: [ProjectClaim] }
            let claims = try decoder.decode(Page.self, from: data).items
            guard claims.count <= 100, claims.allSatisfy(\.valid), Set(claims.map(\.id)).count == claims.count,
                  claims.filter(\.isPending).count <= 1 else {
                throw SignedTransportError.invalidResponse
            }
            return .claims(claims)
        case .proof(let expected, let gist):
            let claim = try decodeClaim(data)
            guard claim.id == expected.id, claim.githubLogin == expected.githubLogin, claim.isPending,
                  claim.gistId == gist, ["UNVERIFIED", "VERIFIED"].contains(claim.proofStatus) else {
                throw SignedTransportError.invalidResponse
            }
            return .changed(claim)
        case .withdraw(let expected):
            let claim = try decodeClaim(data)
            guard claim.id == expected.id, claim.githubLogin == expected.githubLogin, claim.state == "WITHDRAWN" else {
                throw SignedTransportError.invalidResponse
            }
            return .changed(claim)
        case .profile, .save:
            let profile = try ownerProfile(data)
            if case .save(let expected) = action {
                guard profile.exists, profile.draft.equivalent(to: expected) else { throw SignedTransportError.invalidResponse }
            }
            return .profile(profile)
        case .open: throw SignedTransportError.invalidResponse
        }
    }

    private static func ownerProfile(_ data: Data) throws -> ProjectOwnerProfile {
        struct Stored: Decodable {
            let displayName: String
            let visibility: String
            let publicConsent: Bool
            let showRolesPublicly: Bool
            let links: [ProjectContributorLink]
        }
        struct Reply: Decodable {
            let profile: Stored?
            let roles: [String]?
        }
        guard let json = try JSONSerialization.jsonObject(with: data) as? [String: Any],
              json.keys.contains("profile") else { throw SignedTransportError.invalidResponse }
        let result = try AbastevoHttpClient.publicDecoder().decode(Reply.self, from: data)
        var draft = ProjectProfileDraft()
        if let profile = result.profile {
            guard ["HIDDEN", "PUBLIC"].contains(profile.visibility), profile.links.count <= 2 else {
                throw SignedTransportError.invalidResponse
            }
            draft.displayName = profile.displayName
            draft.isPublic = profile.visibility == "PUBLIC"
            draft.consent = profile.publicConsent
            draft.showRoles = profile.showRolesPublicly
            let links = profile.links.map { ProjectHandle(platform: $0.platform, handle: $0.handle) }
            if let first = links.first { draft.first = first }
            if links.count == 2 { draft.second = links[1] }
            guard draft.issue == nil, draft.handles == links else { throw SignedTransportError.invalidResponse }
        }
        return ProjectOwnerProfile(draft: draft, exists: result.profile != nil, roles: result.roles ?? [])
    }
}

extension AbastevoHttpClient {
    public func projectContributors(cursor: String?) async throws -> ProjectContributorPage {
        guard (cursor?.utf8.count ?? 0) <= 4096 else { throw HttpClientError.invalidRequest }
        let query = cursor.map { [URLQueryItem(name: "cursor", value: $0)] } ?? []
        let data = try await publicRead(
            path: "/v1/contributors", query: query, maxBytes: ProjectContributorWire.budget, preserveHttpErrors: true
        )
        return try ProjectContributorWire.publicPage(data)
    }
}

extension CommunityWriteClient {
    /// CTB endpoints consume the validated session in a no-store POST body, with no device signature.
    public func projectContributors(
        _ action: ProjectContributorAction, owner: AccountDataExportScope
    ) async throws -> ProjectContributorReply {
        guard owner.origin == transport.origin else { throw SignedTransportError.sessionRequired }
        try Task.checkCancellation()
        let session = try await ownerSession(expectedScope: owner.ownerScope, expectedFamilyId: owner.sessionFamilyId)
        let request = try ProjectContributorWire.request(action, session: session)
        try Task.checkCancellation()
        let response = try await transport.plainPost(
            path: request.path, body: request.body, expectedOwnerScope: owner.ownerScope,
            expectedSessionFamilyId: owner.sessionFamilyId, reportsUncertainDelivery: action.isMutation
        )
        try Task.checkCancellation()
        return try ProjectContributorWire.reply(response, for: action)
    }
}
