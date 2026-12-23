import XCTest
@testable import AnpFuelCore

/// Replays Android `MonthlyMissingBasisTest`.
final class LedgerMissingBasisTests: XCTestCase {
    func testEveryReasonOfTheCalculationHasItsOwnGuidance() {
        let expected: [(String, LedgerMissingBasis)] = [
            ("odometer-unit-unverified", .review), ("no-records", .records), ("full-anchors-required", .fullTank),
            ("odometer-missing", .odometer), ("distance-nonpositive", .distance), ("declared-fill-gap", .fillGap),
            ("odometer-segment-boundary", .odometerReset), ("phev-shared-distance", .mixed),
            ("unsupported-mixed-method", .mixed), ("incompatible-unit", .mixed), ("unsupported-gnv-method", .cng),
            ("energy-unmeasured", .chargeEnergy), ("partial-measurement", .chargeEnergy),
            ("soc-inconsistent", .batteryLevel), ("input-out-of-bounds", .values), ("some-new-code", .values)
        ]
        for (code, basis) in expected { XCTAssertEqual(LedgerMissingBasis.of(code), basis, code) }
    }

    func testAComparisonSaysWhichSideIsMissing() {
        XCTAssertEqual(LedgerMissingBasis.of("baseline-incomplete: no-records"), .earlier)
        XCTAssertEqual(LedgerMissingBasis.of("comparison-baseline-zero"), .earlier)
        XCTAssertEqual(LedgerMissingBasis.of("current-incomplete: full-anchors-required"), .current)
        XCTAssertEqual(LedgerMissingBasis.of("baseline-incomplete: odometer-unit-unverified"), .review)
        XCTAssertEqual(LedgerMissingBasis.of("current-incomplete: odometer-unit-unverified"), .review)
    }
}
