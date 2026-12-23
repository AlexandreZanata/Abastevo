import Foundation
import XCTest
@testable import AnpFuelCore

final class ContributorCreditsTests: XCTestCase {
    private func stats(_ contributors: String, total: Int = 150) throws -> GitHubContributorStats {
        try GitHubContributorStats.parse(Data("""
        {"repo":"example/project","fetched_at":"2026-12-20T10:00:00Z","stale":false,"source":"github",
        "total_commits":\(total),"contributors":[\(contributors)]}
        """.utf8))
    }

    private func profile(_ name: String, login: String?, roles: [String] = []) -> PublicContributor {
        PublicContributor(displayName: name, contributorSince: "2026-01", roles: roles, githubLogin: login, links: [])
    }

    func testStatsKeepOnlySafeAddressesAndRealCommits() throws {
        let value = try stats("""
        {"login":"Sample-Dev","display_name":"Sample-Dev","github_url":"https://github.com/Sample-Dev","commits":30,
         "percentage":20.04,"avatar_url":"https://avatars.githubusercontent.com/u/1?v=4","type":"User"},
        {"login":"other","display_name":"  ","github_url":"https://github.com.invalid.test/other","commits":2,
         "percentage":140,"avatar_url":"https://images.example.test/other.png"},
        {"login":"idle","display_name":"idle","github_url":"https://github.com/idle","commits":0,"percentage":0},
        {"login":"","display_name":"none","github_url":"https://github.com/none","commits":4,"percentage":1}
        """)
        XCTAssertEqual(value.totalCommits, 150)
        XCTAssertEqual(value.contributors.map(\.login), ["sample-dev", "other"])
        XCTAssertEqual(value.contributors[0].avatar?.absoluteString, "https://avatars.githubusercontent.com/u/1?v=4")
        XCTAssertEqual(value.contributors[0].percentage, 20.04)
        XCTAssertEqual(value.contributors[1].displayName, "other")
        XCTAssertEqual(value.contributors[1].page.absoluteString, "https://github.com/other")
        XCTAssertNil(value.contributors[1].avatar)
        XCTAssertEqual(value.contributors[1].percentage, 100)
    }

    func testStatsRefuseAnAnswerOutsideTheContract() {
        XCTAssertThrowsError(try GitHubContributorStats.parse(Data("[]".utf8)))
        XCTAssertThrowsError(try GitHubContributorStats.parse(Data("{\"repo\":\" \",\"contributors\":[]}".utf8)))
        XCTAssertThrowsError(try GitHubContributorStats.parse(Data(repeating: 32, count: 262_145)))
        let row = "{\"login\":\"a\",\"commits\":1}"
        XCTAssertThrowsError(try stats(Array(repeating: row, count: 101).joined(separator: ",")))
        XCTAssertNoThrow(try stats(row, total: -4))
        XCTAssertEqual(try stats(row, total: -4).totalCommits, 0)
    }

    func testAvatarAddressesStayOnTheGitHubImageHost() {
        XCTAssertEqual(GitHubAvatar.address(login: " sample-dev ")?.absoluteString,
                       "https://avatars.githubusercontent.com/sample-dev?size=160")
        for login in [nil, "", "-a", "a-", "a/b", "a b", "ação", String(repeating: "a", count: 40)] {
            XCTAssertNil(GitHubAvatar.address(login: login))
        }
        for address in [nil, "", "http://avatars.githubusercontent.com/u/1", "https://user@avatars.githubusercontent.com/u/1",
                        "https://avatars.githubusercontent.com.example.test/u/1", "https://avatars.githubusercontent.com:8443/u/1",
                        "https://avatars.githubusercontent.com/" + String(repeating: "a", count: 512)] {
            XCTAssertNil(GitHubAvatar.address(address))
        }
    }

    func testCreatorComesFirstAndOneProfileNeverAppearsTwice() throws {
        let credits = ContributorCredits(
            stats: try stats("""
            {"login":"sample-dev","display_name":"Sample-Dev","github_url":"https://github.com/Sample-Dev","commits":30,"percentage":20},
            {"login":"alexandrezanata","display_name":"AlexandreZanata","github_url":"https://github.com/AlexandreZanata",
             "commits":120,"percentage":80},
            {"login":"helper","display_name":"helper","github_url":"https://github.com/helper","commits":1,"percentage":0.4}
            """),
            profiles: [profile("Pessoa Exemplo", login: "Sample-Dev", roles: ["Android", "Docs"]),
                       profile("Tradutor Exemplo", login: nil), profile("Outra Pessoa", login: "outsider")]
        )
        XCTAssertEqual(credits.rows.map(\.id), ["alexandrezanata", "sample-dev", "helper"])
        XCTAssertEqual(credits.rows.map(\.name), ["AlexandreZanata", "Pessoa Exemplo", "helper"])
        XCTAssertEqual(credits.rows.map(\.role), [.creator, .named("Android"), .gitHub])
        XCTAssertEqual(credits.rows.map(\.commits), [120, 30, 1])
        XCTAssertEqual(credits.rows[2].avatar?.absoluteString, "https://avatars.githubusercontent.com/helper?size=160")
        XCTAssertEqual(credits.profiles.map(\.displayName), ["Tradutor Exemplo", "Outra Pessoa"])
        XCTAssertEqual(credits.totalCommits, 150)
    }

    func testCreatorStaysWhenTheStatisticsAreMissing() {
        let credits = ContributorCredits(stats: nil, profiles: [profile("Nome Público", login: "AlexandreZanata")])
        XCTAssertEqual(credits.rows.map(\.name), ["Nome Público"])
        XCTAssertNil(credits.rows[0].commits)
        XCTAssertNotNil(credits.rows[0].avatar)
        XCTAssertTrue(credits.profiles.isEmpty)
        XCTAssertEqual(credits.totalCommits, 0)
    }

    func testInitialsOfTheAvatarFallback() {
        XCTAssertEqual(GitHubAvatar.initials("Mantenedor Exemplo"), "ME")
        XCTAssertEqual(GitHubAvatar.initials("sample-dev_two"), "SD")
        XCTAssertEqual(GitHubAvatar.initials("AlexandreZanata"), "A")
        XCTAssertEqual(GitHubAvatar.initials(" - "), "?")
    }
}
