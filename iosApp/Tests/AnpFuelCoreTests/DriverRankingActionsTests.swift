import XCTest
@testable import AnpFuelCore

final class DriverRankingActionsTests: XCTestCase {
    func testRankingNamesNeverReplaceTheAliasAsAnIdentifier() throws {
        let alias = "abcd-1234-efgh"
        func decode(_ name: String?) throws -> CommunityDriver {
            let part = name.map { ",\"public_name\":" + $0 } ?? ""
            return try JSONDecoder().decode(CommunityDriver.self, from: Data("""
            {"public_alias":"\(alias)","contributions":8,"has_photo":true\(part)}
            """.utf8))
        }
        XCTAssertEqual(try decode(nil).shownName, alias)
        XCTAssertEqual(try decode("null").shownName, alias)
        let item = try decode("\"Maria da Silva\"")
        XCTAssertEqual(item.shownName, "Maria da Silva")
        XCTAssertEqual(item.id, alias)
        for text in ["", " ", "a", "   ", String(repeating: "A", count: 41)] {
            XCTAssertThrowsError(try decode("\"\(text)\""))
        }
    }

    /// Android `MonthlyRankingViewModelTest`: a public code has no initials.
    func testInitialsComeOnlyFromAPublicName() throws {
        func initials(_ name: String?) throws -> String? {
            try CommunityDriver(alias: "abcd-1234-efgh", contributions: 1, hasPhoto: false, publicName: name).initials
        }
        XCTAssertEqual(try initials("Ana L."), "AL")
        XCTAssertEqual(try initials("Ana Maria de Lima"), "AL")
        XCTAssertEqual(try initials("maria"), "M")
        XCTAssertNil(try initials(nil))
        XCTAssertNil(try initials("..."))
    }

    func testVotingTwiceRemovesAndOppositeTapSwitchesDirectly() {
        for choice in CommunityHelpfulnessChoice.allCases {
            XCTAssertEqual(choice.tap(current: nil), .helpfulness(choice))
            XCTAssertEqual(choice.tap(current: choice), .removeHelpfulness)
            let other: CommunityHelpfulnessChoice = choice == .helpful ? .notHelpful : .helpful
            XCTAssertEqual(other.tap(current: choice), .helpfulness(other))
        }
    }
}
