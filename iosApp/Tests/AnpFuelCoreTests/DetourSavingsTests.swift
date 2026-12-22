import XCTest
@testable import AnpFuelCore

final class DetourSavingsTests: XCTestCase {
    func testVolumeChangesTheRecommendation() {
        XCTAssertEqual(DetourSavings.compare("6,77", "6.59", "50", "10", "8"),
                       DetourSavings(gross: 900, fuel: 527, net: 373))
        XCTAssertEqual(DetourSavings.compare("6.77", "6.590", "20", "10", "8"),
                       DetourSavings(gross: 360, fuel: 527, net: -167))
        XCTAssertEqual(DetourSavings.compare("5", "5", "20", "7", "0"),
                       DetourSavings(gross: 0, fuel: 0, net: 0))
        XCTAssertEqual(DetourSavings.compare("5", "5.005", "1", "10", "0.01"),
                       DetourSavings(gross: -1, fuel: 1, net: -2))
    }

    func testWholeTankRoundingAndLargestSupportedValues() {
        XCTAssertEqual(DetourSavings.compare("0.015", "0.014", "1", "2.8", "1")?.net, 0)
        let big = "999999.999"
        XCTAssertEqual(DetourSavings.compare(big, big, big, "0.001", big)?.fuel, 99_999_999_800_000_000)
    }

    func testRejectsInvalidAndNonPositiveInputs() {
        for bad in ["", "0", "-1", "NaN", "1e2", "2,3.4", "9999999999999999", "0.0001", "1.0.", " 1", ".5", "1\n", "1٢"] {
            XCTAssertNil(DetourSavings.compare(bad, "5", "40", "10", "4"))
            XCTAssertNil(DetourSavings.compare("5", bad, "40", "10", "4"))
            XCTAssertNil(DetourSavings.compare("5", "4", bad, "10", "4"))
            XCTAssertNil(DetourSavings.compare("5", "4", "40", bad, "4"))
            if bad != "0" { XCTAssertNil(DetourSavings.compare("5", "4", "40", "10", bad)) }
        }
    }
}
