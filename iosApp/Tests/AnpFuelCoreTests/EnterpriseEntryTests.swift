import XCTest
@testable import AnpFuelCore

/// Replays Android's `CompanyModeEntryRuleTest` (B-BR-EMP-ENTRY-01).
final class EnterpriseEntryTests: XCTestCase {
    private let account = "7b0e2a54-0000-4000-8000-000000000001"
    private let other = "7b0e2a54-0000-4000-8000-000000000002"
    private let origin = "https://api.example.invalid"

    func testSignedOutKeepsTheEntryClosed() {
        XCTAssertFalse(EnterpriseEntry(signedIn: false, listedCompanies: 1, remembered: true).isOpen)
        XCTAssertFalse(EnterpriseEntry(signedIn: false, hasSelection: true).isOpen)
    }

    func testNoLinkKnownKeepsTheEntryClosed() {
        XCTAssertFalse(EnterpriseEntry(signedIn: true).isOpen)
        XCTAssertFalse(EnterpriseEntry(signedIn: true, remembered: false).isOpen)
    }

    func testARememberedLinkOpensTheEntryUntilTheServerSaysOtherwise() {
        XCTAssertTrue(EnterpriseEntry(signedIn: true, remembered: true).isOpen)
        XCTAssertFalse(EnterpriseEntry(signedIn: true, listedCompanies: 0, remembered: true).isOpen)
    }

    func testAConfirmedCompanyListOpensTheEntry() {
        XCTAssertTrue(EnterpriseEntry(signedIn: true, listedCompanies: 1, remembered: false).isOpen)
    }

    func testASelectedCompanyAlwaysKeepsTheWayBackToPersonalMode() {
        XCTAssertTrue(EnterpriseEntry(signedIn: true, hasSelection: true, listedCompanies: 0, remembered: false).isOpen)
    }

    func testOnlyAWholeIdleListIsRecorded() {
        XCTAssertNil(EnterpriseEntry(signedIn: true).linkToRecord)
        XCTAssertNil(EnterpriseEntry(signedIn: true, isBusy: true, listedCompanies: 1).linkToRecord)
        XCTAssertEqual(EnterpriseEntry(signedIn: true, listedCompanies: 1).linkToRecord, true)
        XCTAssertEqual(EnterpriseEntry(signedIn: true, listedCompanies: 0).linkToRecord, false)
    }

    func testTheLinkIsProbedOnlyWhenUnknownAndNothingIsSelected() {
        XCTAssertTrue(EnterpriseEntry(signedIn: true).shouldProbe)
        XCTAssertFalse(EnterpriseEntry(signedIn: true, remembered: false).shouldProbe)
        XCTAssertFalse(EnterpriseEntry(signedIn: false).shouldProbe)
        XCTAssertFalse(EnterpriseEntry(signedIn: true, isBusy: true).shouldProbe)
        XCTAssertFalse(EnterpriseEntry(signedIn: true, hasSelection: true).shouldProbe)
    }

    func testTheHintIsKeptPerAccountAndServerWithoutNamingThem() throws {
        let suite = "enterprise-entry-tests"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suite))
        defaults.removePersistentDomain(forName: suite)
        defer { defaults.removePersistentDomain(forName: suite) }
        let hints = EnterpriseEntryHints(defaults: defaults)
        XCTAssertNil(hints.linked(accountId: account, origin: origin))
        hints.record(true, accountId: account, origin: origin)
        hints.record(false, accountId: other, origin: origin)
        XCTAssertEqual(hints.linked(accountId: account, origin: origin), true)
        XCTAssertEqual(hints.linked(accountId: other, origin: origin), false)
        XCTAssertNil(hints.linked(accountId: account, origin: "https://other.example.invalid"))
        let held = try XCTUnwrap(defaults.dictionary(forKey: "enterprise_membership_hint") as? [String: String])
        XCTAssertFalse(held.keys.contains { $0.contains(account) || $0.contains("example") })
        hints.forget()
        XCTAssertNil(hints.linked(accountId: account, origin: origin))
    }
}
