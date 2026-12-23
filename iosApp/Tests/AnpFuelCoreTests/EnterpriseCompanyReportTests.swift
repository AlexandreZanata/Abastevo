import XCTest
@testable import AnpFuelCore

/// What the company pages say after a failed read or delivery (Android `EnterpriseContextState.error`).
final class EnterpriseCompanyReportTests: XCTestCase {
    func testOnlyARefusedAccessEndsTheCompanyInUse() {
        let refused: [EnterpriseAccessError] = [.accessDenied, .signInRequired, .freshAuthRequired, .managedRestricted,
                                                .entitlementRequired, .membershipSuspended, .organizationSuspended, .deviceRevoked]
        let passing: [EnterpriseAccessError] = [.offline, .unavailable, .rateLimited, .stale, .conflict, .invalidCode, .alreadyMember]
        for error in refused { XCTAssertTrue(error.endsSelection, "\(error)") }
        for error in passing { XCTAssertFalse(error.endsSelection, "\(error)") }
    }

    func testAMissingSignInIsAlwaysNamedAndAnyOtherReasonOnlyWhenAsked() {
        var report = EnterpriseCompanyReport()
        report.stopDelivery(.unavailable, asked: false)
        XCTAssertNil(report.delivery, "an automatic attempt repeats by itself")
        report.stopDelivery(.unavailable, asked: true)
        XCTAssertEqual(report.delivery, .unavailable)
        XCTAssertFalse(report.needsSignIn)
        report.askDelivery()
        XCTAssertNil(report.delivery)
        report.stopDelivery(.signInRequired, asked: false)
        XCTAssertEqual(report.delivery, .signInRequired)
        XCTAssertTrue(report.needsSignIn)
    }

    func testAnAnswerOfTheServerEndsTheFailuresAndKeepsWhatItDecided() {
        var report = EnterpriseCompanyReport()
        report.decide(.lockedRetained)
        report.fail(.freshAuthRequired)
        report.stopDelivery(.rateLimited, asked: true)
        XCTAssertTrue(report.needsSignIn)
        report.clearFailures()
        XCTAssertNil(report.failure)
        XCTAssertNil(report.delivery)
        XCTAssertEqual(report.custody, .lockedRetained)
    }
}
