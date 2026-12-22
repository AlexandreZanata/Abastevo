import XCTest
@testable import AnpFuelCore

final class DriverEngagementTests: XCTestCase {
    func testVisitDaysAndCooldownBoundaries() throws {
        var visits = DriverEngagement()
        XCTAssertFalse(visits.offerAlert)
        visits.visit("2026-01-01")
        visits.visit("2026-01-01")
        visits.visit("2025-12-31")
        XCTAssertFalse(visits.mayReview("2026-01-01"))
        XCTAssertTrue(visits.offerAlert)
        visits.visit("2026-01-02")
        XCTAssertTrue(visits.mayReview("2026-01-02"))
        visits.reviewDay = "2026-01-02"
        XCTAssertFalse(visits.mayReview("2026-05-01"))
        XCTAssertTrue(visits.mayReview("2026-05-02"))
        visits.visit("2026-01-03")
        XCTAssertTrue(visits.offerAlert)
        XCTAssertFalse(visits.mayOffer("2026-01-03"))
        visits.visit("2026-01-04")
        XCTAssertFalse(visits.offerAlert)
        XCTAssertTrue(visits.mayOffer("2026-01-04"))
        visits.shown("2026-01-04")
        visits.shown("2026-01-04")
        XCTAssertTrue(visits.mayOffer("2026-01-04"))
        visits.dismissed = "2026-01-04"
        XCTAssertFalse(visits.mayOffer("2026-01-04"))
        XCTAssertFalse(visits.mayOffer("2026-02-02"))
        XCTAssertTrue(visits.mayOffer("2026-02-03"))
        visits.shown("2026-02-03")
        XCTAssertTrue(visits.mayOffer("2026-03-05"))
        visits.shown("2026-03-05")
        XCTAssertFalse(visits.mayOffer("2026-04-04"))
        XCTAssertEqual(try JSONDecoder().decode(DriverEngagement.self, from: JSONEncoder().encode(visits)), visits)
    }

    func testPublicCatalogAcceptsOnlyUnboundAppleIdentifiers() throws {
        let apple = #"{"provider":"app_store","products":[{"product_id":"app.monthly","plan_ids":[]}]}"#
        let play = #"{"provider":"play","products":[{"product_id":"play-only","plan_ids":["base"]}]}"#
        func ids(_ list: String) throws -> [String] {
            try PublicApplePlans.identifiers(Data("{\"store_offers\":[\(list)]}".utf8))
        }
        XCTAssertEqual(try ids(apple + "," + play), ["app.monthly"])
        XCTAssertEqual(try ids(play), [])
        XCTAssertEqual(try ids(apple + "," + apple), [])
        XCTAssertEqual(try ids(apple.replacingOccurrences(of: "[]", with: "[\"base\"]")), [])
        XCTAssertEqual(try ids(apple.replacingOccurrences(of: "app.monthly", with: "../invalid")), [])
        XCTAssertEqual(try ids(apple.replacingOccurrences(of: "\"products\":", with: "\"account_binding\":\"private\",\"products\":")), [])
    }
}
