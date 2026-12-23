import XCTest
@testable import AnpFuelCore

final class ForumTopicCheckTests: XCTestCase {
    private func issue(
        title: String = "Título", body: String = "Texto", category: String? = "prices", uf: String? = nil, municipality: String = ""
    ) -> ForumTopicIssue? {
        ForumTopicIssue.first(title: title, body: body, category: category, uf: uf, municipality: municipality)
    }

    func testAsksForOneThingAtATimeInTheOrderOfAndroid() {
        XCTAssertEqual(issue(title: "  ", body: "", category: nil), .titleEmpty)
        XCTAssertEqual(issue(title: String(repeating: "a", count: 121), body: ""), .titleTooLong)
        XCTAssertEqual(issue(body: " \n", category: nil), .bodyEmpty)
        XCTAssertEqual(issue(body: String(repeating: "a", count: 4_001), category: nil), .bodyTooLong)
        XCTAssertEqual(issue(category: nil), .categoryMissing)
        XCTAssertEqual(issue(category: ""), .categoryMissing)
    }

    func testTheCityMustBelongToTheState() {
        XCTAssertNil(issue())
        XCTAssertNil(issue(uf: "MT", municipality: "5107925"))
        XCTAssertEqual(issue(uf: "SP", municipality: "5107925"), .region)
        XCTAssertEqual(issue(municipality: "510"), .region)
    }
}
