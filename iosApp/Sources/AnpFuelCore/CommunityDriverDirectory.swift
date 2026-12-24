import Foundation

/// B-BR-DRIVER-PROFILE-01. Public names are display-only. Aliases remain the only route keys.
public enum CommunityDriverArea: CaseIterable, Hashable, Sendable {
    case city, state, brazil
}

public struct CommunityDriver: Codable, Equatable, Identifiable, Sendable {
    public let alias: String
    public let contributions: Int64
    public let hasPhoto: Bool
    public let publicName: String?
    public var shownName: String { publicName ?? alias }
    public var id: String { alias }

    /// "Ana L." becomes AL. A public code has no initials.
    public var initials: String? {
        let letters = (publicName ?? "").split(whereSeparator: \.isWhitespace).compactMap { word in word.first { $0.isLetter || $0.isNumber } }
        guard let first = letters.first else { return nil }
        return ([first] + letters.dropFirst().suffix(1)).map { String($0).uppercased() }.joined()
    }

    private enum CodingKeys: String, CodingKey {
        case alias = "public_alias", contributions, hasPhoto = "has_photo", publicName = "public_name"
    }

    static func valid(_ alias: String) -> Bool {
        alias.utf8.count == 14 && alias.range(
            of: #"\A[a-z0-9]{4}-[a-z0-9]{4}-[a-z0-9]{4}\z"#, options: .regularExpression
        ) != nil
    }

    public init(from decoder: Decoder) throws {
        let values = try decoder.container(keyedBy: CodingKeys.self)
        try self.init(
            alias: values.decode(String.self, forKey: .alias), contributions: values.decode(Int64.self, forKey: .contributions),
            hasPhoto: values.decode(Bool.self, forKey: .hasPhoto), publicName: values.decodeIfPresent(String.self, forKey: .publicName)
        )
    }

    init(alias: String, contributions: Int64, hasPhoto: Bool, publicName: String?) throws {
        self.alias = alias
        self.contributions = contributions
        self.hasPhoto = hasPhoto
        self.publicName = publicName
        if let publicName {
            guard (2...40).contains(publicName.unicodeScalars.count),
                  !publicName.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else {
                throw HttpClientError.invalidJson
            }
        }
        guard Self.valid(alias), contributions >= 0 else { throw HttpClientError.invalidJson }
    }
}

enum DriverDirectoryRequest {
    case ranking(CommunityDriverArea, Municipality?)
    case profile(String)
    case photo(String)

    static let root = "/v1/community/drivers"
    static let limit = 20

    var image: Bool {
        if case .photo = self { return true }
        return false
    }

    func request(environment: ApiEnvironment) throws -> URLRequest {
        guard environment != .preview else { throw HttpClientError.unavailable }
        let suffix: String
        var query: [URLQueryItem] = []
        switch self {
        case .ranking(let area, let city):
            suffix = "/ranking"
            if area != .brazil {
                guard let city else { throw HttpClientError.invalidRequest }
                query.append(URLQueryItem(name: "state", value: city.state.rawValue))
                if area == .city {
                    guard let code = try ForumRegionRules.municipality(city.ibgeCode), String(code) == city.ibgeCode,
                          ForumRegionRules.issue(uf: city.state.rawValue, municipalityIbge: code) == nil else {
                        throw HttpClientError.invalidRequest
                    }
                    query.append(URLQueryItem(name: "municipality_code", value: city.ibgeCode))
                }
            }
            query.append(URLQueryItem(name: "limit", value: String(Self.limit)))
        case .profile(let alias), .photo(let alias):
            guard CommunityDriver.valid(alias) else { throw HttpClientError.invalidRequest }
            suffix = "/\(alias)" + (image ? "/photo" : "")
        }
        guard let base = environment.join(Self.root + suffix),
              var components = URLComponents(url: base, resolvingAgainstBaseURL: false) else {
            throw HttpClientError.invalidRequest
        }
        if !query.isEmpty { components.queryItems = query }
        guard let url = components.url else { throw HttpClientError.invalidRequest }
        var request = URLRequest(url: url, cachePolicy: .reloadIgnoringLocalCacheData, timeoutInterval: 15)
        request.httpMethod = "GET"
        request.setValue(image ? "image/jpeg" : "application/json", forHTTPHeaderField: "Accept")
        request.setValue("no-store", forHTTPHeaderField: "Cache-Control")
        return request
    }
}

public struct CommunityDriverDirectory: Sendable {
    public let environment: ApiEnvironment
    public init(environment: ApiEnvironment) { self.environment = environment }

    private static let session: URLSession = {
        let configuration = URLSessionConfiguration.ephemeral
        configuration.httpCookieStorage = nil
        configuration.httpShouldSetCookies = false
        configuration.urlCredentialStorage = nil
        configuration.urlCache = nil
        configuration.timeoutIntervalForResource = 15
        return URLSession(configuration: configuration)
    }()

    private func get(_ endpoint: DriverDirectoryRequest) async throws -> Data {
#if DEBUG && targetEnvironment(simulator)
        if InterfaceTestData.isActive { return try InterfaceTestData.drivers(endpoint) }
#endif
        let request = try endpoint.request(environment: environment)
        let budget = endpoint.image ? CommunityAvatar.maxBytes : 64 * 1024
        let (bytes, response) = try await Self.session.bytes(for: request, delegate: RedirectRefusal())
        defer { bytes.task.cancel() }
        guard let http = response as? HTTPURLResponse, http.statusCode == 200, http.url == request.url,
              !endpoint.image || http.mimeType?.lowercased() == "image/jpeg" else { throw HttpClientError.unavailable }
        guard response.expectedContentLength <= Int64(budget) else { throw HttpClientError.oversizedResponse }
        var data = Data()
        for try await byte in bytes {
            guard data.count < budget else { throw HttpClientError.oversizedResponse }
            data.append(byte)
        }
        guard !data.isEmpty else { throw HttpClientError.invalidJson }
        return data
    }

    public func ranking(area: CommunityDriverArea, city: Municipality?) async throws -> [CommunityDriver] {
        let data = try await get(.ranking(area, city))
        return try Self.decodeRanking(data)
    }

    public func profile(_ driver: CommunityDriver) async throws -> CommunityDriver {
        let data = try await get(.profile(driver.alias))
        return try Self.decodeProfile(data, expected: driver.alias)
    }

    public func photo(_ driver: CommunityDriver) async throws -> Data {
        guard driver.hasPhoto else { throw HttpClientError.invalidRequest }
        return try await get(.photo(driver.alias))
    }

    static func decodeRanking(_ data: Data) throws -> [CommunityDriver] {
        struct List: Decodable { let items: [CommunityDriver] }
        let rows = try JSONDecoder().decode(List.self, from: data).items
        guard rows.count <= DriverDirectoryRequest.limit, Set(rows.map(\.alias)).count == rows.count,
              rows.allSatisfy({ $0.contributions > 0 }) else { throw HttpClientError.invalidJson }
        for (first, second) in zip(rows, rows.dropFirst()) {
            guard first.contributions > second.contributions ||
                    (first.contributions == second.contributions && first.alias < second.alias) else {
                throw HttpClientError.invalidJson
            }
        }
        return rows
    }

    static func decodeProfile(_ data: Data, expected: String?) throws -> CommunityDriver {
        let profile = try JSONDecoder().decode(CommunityDriver.self, from: data)
        guard expected == nil || profile.alias == expected else { throw HttpClientError.invalidJson }
        return profile
    }
}

public struct OwnedCommunityDriver: Sendable {
    public let driver: CommunityDriver
    public let scope: AccountDataExportScope
}

public enum DriverPhotoChange: Sendable {
    case publish(CommunityAvatar)
    case remove
}

/// B-BR-DRIVER-PHOTO-02. Frozen reasons. A report carries no free text.
public enum DriverPhotoReportReason: String, CaseIterable, Hashable, Sendable {
    case sexual = "SEXUAL"
    case violence = "VIOLENCE"
    case hate = "HATE"
    case harassment = "HARASSMENT"
    case impersonation = "IMPERSONATION"
    case illegal = "ILLEGAL"
    case spam = "SPAM"
    case other = "OTHER"
}

/// A final answer from the server. Anything else throws.
public enum DriverPhotoReportOutcome: Equatable, Sendable {
    case received, repeated, own, gone, limit
}

/// Moderation already removed this image from the account. Another image is accepted.
public struct DriverPhotoRemoved: Error, Sendable {}

extension CommunityWriteClient {
    public func reportDriverPhoto(
        _ driver: CommunityDriver, reason: DriverPhotoReportReason, scope: AccountDataExportScope
    ) async throws -> DriverPhotoReportOutcome {
        guard driver.hasPhoto else { throw HttpClientError.invalidRequest }
        guard scope.origin == transport.origin else { throw CommunityWriteError.signInRequired }
        let session = try await ownerSession(expectedScope: scope.ownerScope, expectedFamilyId: scope.sessionFamilyId)
        let fields = ["family_id": session.familyId, "access_token": session.accessToken, "reason": reason.rawValue]
        let body = try JSONSerialization.data(withJSONObject: fields, options: [.sortedKeys, .withoutEscapingSlashes])
        do {
            let response = try await transport.signedRequest(
                method: "POST", path: DriverDirectoryRequest.root + "/\(driver.alias)/photo/report", body: body,
                idempotencyKey: UUID().uuidString.lowercased(),
                expectedOwnerScope: scope.ownerScope, expectedSessionFamilyId: scope.sessionFamilyId
            )
            guard response.status == 200 else { throw HttpClientError.unavailable }
            struct Envelope: Decodable {
                struct Receipt: Decodable { let replayed: Bool }
                let receipt: Receipt
            }
            return try JSONDecoder().decode(Envelope.self, from: response.body).receipt.replayed ? .repeated : .received
        } catch SignedTransportError.refused(let status, _, _) where status == 401 {
            throw CommunityWriteError.signInRequired
        } catch SignedTransportError.refused(_, let code, _) {
            switch code ?? "" {
            case "driver-profile.own-photo": return .own
            case "driver-profile.not-found": return .gone
            case "driver-profile.rate-limited": return .limit
            default: throw HttpClientError.unavailable
            }
        }
    }

    public func ownPublicDriver(scope: AccountDataExportScope) async throws -> OwnedCommunityDriver {
        try await ownerDriver(scope: scope, expected: nil, change: nil)
    }

    public func changeDriverPhoto(
        owner: OwnedCommunityDriver, change: DriverPhotoChange, confirmed: Bool
    ) async throws -> OwnedCommunityDriver {
        guard confirmed else { throw HttpClientError.invalidRequest }
        if case .remove = change, !owner.driver.hasPhoto { throw HttpClientError.invalidRequest }
        return try await ownerDriver(scope: owner.scope, expected: owner.driver.alias, change: change)
    }

    private func ownerDriver(
        scope: AccountDataExportScope, expected: String?, change: DriverPhotoChange?
    ) async throws -> OwnedCommunityDriver {
        guard scope.origin == transport.origin else { throw CommunityWriteError.signInRequired }
#if DEBUG && targetEnvironment(simulator)
        if InterfaceTestData.isActive { return OwnedCommunityDriver(driver: try InterfaceTestData.ownDriver(), scope: scope) }
#endif
        let session = try await ownerSession(expectedScope: scope.ownerScope, expectedFamilyId: scope.sessionFamilyId)
        var fields: [String: Any] = ["family_id": session.familyId, "access_token": session.accessToken]
        let suffix: String
        let expectedPhoto: Bool?
        switch change {
        case .publish(let preview):
            fields["jpeg_base64"] = preview.jpeg.base64EncodedString()
            fields["publish"] = true
            suffix = "/photo"
            expectedPhoto = true
        case .remove:
            suffix = "/photo/remove"
            expectedPhoto = false
        case nil:
            suffix = ""
            expectedPhoto = nil
        }
        let body = try JSONSerialization.data(withJSONObject: fields, options: [.sortedKeys, .withoutEscapingSlashes])
        guard body.count <= (expectedPhoto == true ? 720 * 1024 : 2048) else { throw HttpClientError.invalidRequest }
        do {
            let response = try await transport.signedRequest(
                method: "POST", path: DriverDirectoryRequest.root + "/me" + suffix, body: body,
                idempotencyKey: UUID().uuidString.lowercased(),
                expectedOwnerScope: scope.ownerScope, expectedSessionFamilyId: scope.sessionFamilyId
            )
            guard response.status == 200 else { throw HttpClientError.unavailable }
            let profile = try CommunityDriverDirectory.decodeProfile(response.body, expected: expected)
            guard expectedPhoto == nil || profile.hasPhoto == expectedPhoto else { throw HttpClientError.invalidJson }
            return OwnedCommunityDriver(driver: profile, scope: scope)
        } catch SignedTransportError.refused(let status, _, _) where status == 401 {
            throw CommunityWriteError.signInRequired
        } catch SignedTransportError.refused(let status, let code, _)
            where status == 409 && code == "driver-profile.photo-removed" {
            throw DriverPhotoRemoved()
        }
    }
}
