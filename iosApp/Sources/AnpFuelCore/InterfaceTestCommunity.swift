#if DEBUG && targetEnvironment(simulator)
import Foundation

/// Invented contributors, drivers and votes for the interface tests. Nothing here leaves the simulator.
extension InterfaceTestData {
    private static let driverAliases = ["exem-plo0-0001", "exem-plo0-0002", "exem-plo0-0003"]

    /// The invented answer to the public credits reads.
    static func credits(path: String) -> [String: Any]? {
        if path.hasSuffix("/v1/contributors/stats") {
            return ["repo": "exemplo/aplicativo", "total_commits": 1_250, "contributors": [
                commits("AlexandreZanata", name: "Pessoa Criadora Exemplo", count: 1_000, share: 80),
                commits("ana-exemplo", name: "Ana Exemplo", count: 200, share: 16),
                commits("beto-exemplo", name: "Beto Exemplo", count: 50, share: 4),
            ]]
        }
        guard path.hasSuffix("/v1/contributors") else { return nil }
        return ["items": [
            ["display_name": "Caio Exemplo", "contributor_since": "2026-03", "github_login": "caio-exemplo",
             "roles": ["Tradução", "Testes"],
             "links": [["platform": "github", "handle": "caio-exemplo", "url": "https://github.com/caio-exemplo"]]],
            ["display_name": "Duda Exemplo", "contributor_since": "2026-05"],
        ]]
    }

    private static func commits(_ login: String, name: String, count: Int, share: Double) -> [String: Any] {
        ["login": login, "display_name": name, "github_url": "https://github.com/" + login, "commits": count, "percentage": share]
    }

    /// The invented ranking, or one of its drivers.
    static func drivers(_ request: DriverDirectoryRequest) throws -> Data {
        let rows: [[String: Any]] = [
            driver(driverAliases[0], name: "Ana Exemplo", contributions: 42),
            driver(driverAliases[1], name: "Beto Exemplo", contributions: 17),
            driver(driverAliases[2], name: nil, contributions: 5),
        ]
        switch request {
        case .ranking:
            return try JSONSerialization.data(withJSONObject: ["items": rows])
        case .profile(let alias):
            guard let row = rows.first(where: { $0["public_alias"] as? String == alias }) else { throw HttpClientError.unavailable }
            return try JSONSerialization.data(withJSONObject: row)
        case .photo:
            throw HttpClientError.unavailable
        }
    }

    private static func driver(_ alias: String, name: String?, contributions: Int) -> [String: Any] {
        var row: [String: Any] = ["public_alias": alias, "contributions": contributions, "has_photo": false]
        if let name { row["public_name"] = name }
        return row
    }

    /// Votes on an invented price, as an account that has not voted yet reads them.
    static func tally(for reference: CommunityContributionReference) -> CommunityHelpfulnessTally {
        CommunityHelpfulnessTally(
            reference: reference, helpful: 12, notHelpful: 1, total: 13, helpfulBasisPoints: 9_230, myChoice: nil,
            underReview: false, ownContribution: false
        )
    }
}
#endif
