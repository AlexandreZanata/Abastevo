import Foundation
import XCTest
@testable import AnpFuelCore

final class StationComparisonTests: XCTestCase {
    func testFreeHistoryCannotSellAnEmptyComparison() {
        func state(_ weeks: [String]) -> StationComparisonState {
            .preview(weeks, asOf: "2026-12-26")
        }
        XCTAssertEqual(state([]), .unsurveyed)
        XCTAssertEqual(state(["2025-01-05"]), .unsurveyed)
        XCTAssertEqual(state(["2026-12-13", "2026-12-13"]), .insufficient("2026-12-13"))
        XCTAssertEqual(state(["2026-12-13", "2026-11-01"]), .insufficient("2026-12-13"))
        XCTAssertEqual(state(["2026-12-13", "2026-12-06"]), .premium("2026-12-13"))
        XCTAssertNotEqual(StationComparisonState.loading, .unavailable)
    }

    func testRejectsForeignResponsesAndMissingFuel() throws {
        let data = Data(#"{"source":"ANP","currency":"BRL","stations":[{"station_id":"one","fuels":[]}]}"#.utf8)
        XCTAssertThrowsError(try StationComparison.decode(data, stationId: "two", fuel: .cng))
        XCTAssertNil(try StationComparison.decode(data, stationId: "one", fuel: .cng))
    }

    func testComparisonPreservesMissingPeriodsAndIndependentTrends() throws {
        let folder = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent().appendingPathComponent("contracts/testdata/parity")
        let data = try Data(contentsOf: folder.appendingPathComponent("station-comparison-v1.json"))
        let id = "11111111-1111-4111-8111-111111111111"
        let result = try XCTUnwrap(StationComparison.decode(data, stationId: id, fuel: .ethanol))
        XCTAssertEqual(result.station, 5550)
        XCTAssertEqual(result.periods.map { $0.deviation }, [-41, 53, nil])
        XCTAssertEqual(result.periods.map { $0.change }, [-100, nil, 400])
        let bad = String(decoding: data, as: UTF8.self).replacingOccurrences(of: #""observed_weeks": 3"#, with: #""observed_weeks": 1"#)
        XCTAssertThrowsError(try StationComparison.decode(Data(bad.utf8), stationId: id, fuel: .ethanol))
    }
}
