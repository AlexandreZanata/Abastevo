import Foundation

/// One GitHub contributor of the repository, from `GET /v1/contributors/stats`.
public struct GitHubContributorStat: Equatable, Sendable {
    public let login: String
    public let displayName: String
    public let avatar: URL?
    public let page: URL
    public let commits: Int
    public let percentage: Double
}

/// CTB-09/10. Anonymous repository statistics. An unsafe or incomplete field is dropped, never invented.
public struct GitHubContributorStats: Equatable, Sendable {
    public let totalCommits: Int
    public let contributors: [GitHubContributorStat]

    static func parse(_ data: Data) throws -> GitHubContributorStats {
        guard data.count <= ProjectContributorWire.budget,
              let root = try JSONSerialization.jsonObject(with: data) as? [String: Any],
              let repo = (root["repo"] as? String)?.trimmingCharacters(in: .whitespacesAndNewlines),
              (1...200).contains(repo.count) else { throw HttpClientError.invalidJson }
        let rows = root["contributors"] as? [Any] ?? []
        guard rows.count <= 100 else { throw HttpClientError.invalidJson }
        return GitHubContributorStats(
            totalCommits: max(0, root["total_commits"] as? Int ?? 0),
            contributors: rows.compactMap { ($0 as? [String: Any]).flatMap(contributor) }
        )
    }

    private static func contributor(_ row: [String: Any]) -> GitHubContributorStat? {
        let login = text(row["login"])
        guard (1...39).contains(login.count), let commits = row["commits"] as? Int, commits > 0 else { return nil }
        let name = text(row["display_name"]).isEmpty ? login : text(row["display_name"])
        guard let page = GitHubPage.address(row["github_url"] as? String) ?? GitHubPage.address(login: name)
                ?? GitHubPage.address(login: login) else { return nil }
        let share = (row["percentage"] as? NSNumber)?.doubleValue ?? 0
        return GitHubContributorStat(
            login: login.lowercased(), displayName: name, avatar: GitHubAvatar.address(row["avatar_url"] as? String),
            page: page, commits: commits, percentage: share.isFinite ? min(100, max(0, share)) : 0
        )
    }

    private static func text(_ value: Any?) -> String {
        (value as? String ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
    }
}

enum GitHubPage {
    static func address(_ raw: String?) -> URL? {
        GitHubAvatar.address(raw, host: "github.com")
    }

    static func address(login: String) -> URL? {
        GitHubAvatar.validLogin(login) ? URL(string: "https://github.com/" + login) : nil
    }
}

/// Profile pictures come only from the GitHub image host, over https and without credentials.
public enum GitHubAvatar {
    static let host = "avatars.githubusercontent.com"
    static let maxBytes = 512 * 1024

    static func validLogin(_ login: String) -> Bool {
        login.range(of: #"\A[A-Za-z0-9](?:[A-Za-z0-9-]{0,37}[A-Za-z0-9])?\z"#, options: .regularExpression) != nil
    }

    public static func address(_ raw: String?) -> URL? { address(raw, host: host) }

    static func address(_ raw: String?, host: String) -> URL? {
        guard let raw, (1...512).contains(raw.utf8.count), let parts = URLComponents(string: raw),
              parts.scheme == "https", parts.host == host, parts.user == nil, parts.password == nil, parts.port == nil
        else { return nil }
        return parts.url
    }

    /// GitHub answers with the public picture of a login, so a profile without statistics still has a photo.
    public static func address(login: String?) -> URL? {
        let clean = (login ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        return validLogin(clean) ? URL(string: "https://\(host)/\(clean)?size=160") : nil
    }

    public static func initials(_ name: String) -> String {
        let letters = name.split(whereSeparator: { " -_".contains($0) }).prefix(2).compactMap(\.first)
        return letters.isEmpty ? "?" : letters.map { String($0).uppercased() }.joined()
    }

    private static let session: URLSession = {
        let configuration = URLSessionConfiguration.ephemeral
        configuration.httpCookieStorage = nil
        configuration.httpShouldSetCookies = false
        configuration.urlCredentialStorage = nil
        configuration.urlCache = nil
        configuration.timeoutIntervalForRequest = 5
        configuration.timeoutIntervalForResource = 10
        return URLSession(configuration: configuration)
    }()

    /// The bounded bytes of one picture. Redirects are refused, so the request never leaves the image host.
    public static func load(_ address: URL) async throws -> Data {
#if DEBUG && targetEnvironment(simulator)
        // Pictures of the interface test come from the app alone, so they show initials.
        if InterfaceTestData.isActive { throw HttpClientError.unavailable }
#endif
        guard let url = Self.address(address.absoluteString) else { throw HttpClientError.invalidRequest }
        var request = URLRequest(url: url)
        request.setValue("image/*", forHTTPHeaderField: "Accept")
        let (bytes, response) = try await session.bytes(for: request, delegate: RedirectRefusal())
        defer { bytes.task.cancel() }
        guard (response as? HTTPURLResponse)?.statusCode == 200 else { throw HttpClientError.unavailable }
        guard response.expectedContentLength <= Int64(maxBytes) else { throw HttpClientError.oversizedResponse }
        var data = Data()
        for try await byte in bytes {
            guard data.count < maxBytes else { throw HttpClientError.oversizedResponse }
            data.append(byte)
        }
        return data
    }
}

/// The order of the credits page: creator, other GitHub contributors, then the public profiles not shown above.
public struct ContributorCredits: Sendable {
    public enum Role: Equatable, Sendable {
        case creator, gitHub
        case named(String)
    }

    public struct Row: Identifiable, Sendable {
        public let id: String
        public let name: String
        public let role: Role
        public let avatar: URL?
        public let page: URL
        public let commits: Int?
        public let percentage: Double
    }

    public let rows: [Row]
    public let profiles: [PublicContributor]
    public let totalCommits: Int

    private static let creator = "AlexandreZanata"
    private static let creatorAvatar = "https://avatars.githubusercontent.com/u/163176324?v=4"

    public init(stats: GitHubContributorStats?, profiles: [PublicContributor]) {
        let creatorLogin = Self.creator.lowercased()
        let known = Dictionary(profiles.compactMap { profile in
            profile.githubLogin.map { ($0.lowercased(), profile) }
        }, uniquingKeysWith: { _, last in last })
        var seen: Set<String> = [creatorLogin]
        let contributors = stats?.contributors ?? []
        let creatorStat = contributors.first { $0.login == creatorLogin }
        var rows: [Row] = []
        if let page = creatorStat?.page ?? GitHubPage.address(login: Self.creator) {
            rows.append(Row(
                id: creatorLogin, name: known[creatorLogin]?.displayName ?? creatorStat?.displayName ?? Self.creator,
                role: .creator, avatar: creatorStat?.avatar ?? GitHubAvatar.address(Self.creatorAvatar), page: page,
                commits: creatorStat?.commits, percentage: creatorStat?.percentage ?? 0
            ))
        }
        for stat in contributors where seen.insert(stat.login).inserted {
            let profile = known[stat.login]
            rows.append(Row(
                id: stat.login, name: profile?.displayName ?? stat.displayName,
                role: profile?.roles?.first.map(Role.named) ?? .gitHub,
                avatar: stat.avatar ?? GitHubAvatar.address(login: stat.displayName), page: stat.page,
                commits: stat.commits, percentage: stat.percentage
            ))
        }
        self.rows = rows
        self.profiles = profiles.filter { profile in profile.githubLogin.map { !seen.contains($0.lowercased()) } ?? true }
        totalCommits = stats?.totalCommits ?? 0
    }
}

extension AbastevoHttpClient {
    public func contributorStats() async throws -> GitHubContributorStats {
        let data = try await publicRead(
            path: "/v1/contributors/stats", maxBytes: ProjectContributorWire.budget, preserveHttpErrors: true
        )
        return try GitHubContributorStats.parse(data)
    }
}
