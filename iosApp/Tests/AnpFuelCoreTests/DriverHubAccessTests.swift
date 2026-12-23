import XCTest
@testable import AnpFuelCore

/// The access card of the driver hub, as Android's `DriverHubViewModel` reads the Premium status.
final class DriverHubAccessTests: XCTestCase {
    func testAServerAnswerDecidesBetweenActiveAndLapsed() {
        XCTAssertEqual(DriverHubAccess.resolve(signedIn: true, isActive: true, check: .idle), .verified)
        XCTAssertEqual(DriverHubAccess.resolve(signedIn: true, isActive: false, check: .idle), .lapsed)
        XCTAssertEqual(DriverHubAccess.resolve(signedIn: true, isActive: true, check: .running), .verified, "a new check keeps the answer")
        XCTAssertEqual(DriverHubAccess.resolve(signedIn: false, isActive: true, check: .idle), .signedOut)
    }

    func testARefusedSessionIsNotShownAsALostConnection() {
        XCTAssertEqual(DriverHubAccess.resolve(signedIn: true, isActive: nil, check: .refused), .lapsed)
        XCTAssertEqual(DriverHubAccess.resolve(signedIn: true, isActive: nil, check: .unanswered), .offline)
        XCTAssertEqual(DriverHubAccess.resolve(signedIn: true, isActive: nil, check: .running), .checking)
        XCTAssertEqual(DriverHubAccess.resolve(signedIn: true, isActive: nil, check: .idle), .unavailable)
    }
}
