import XCTest
@testable import AnpFuelCore

final class DriverRemindersTests: XCTestCase {
    func testInvalidOptInCannotSilentlyDisableAnExistingReminder() throws {
        typealias Selection = DriverReminders.Selection
        for pair in [("", ""), ("", "10"), ("7", ""), ("7", "0"), ("7", "not a number")] {
            XCTAssertNil(Selection(monthly: true, compare: true, ethanol: pair.0, gasoline: pair.1))
        }
        let on = try XCTUnwrap(Selection(monthly: true, compare: true, ethanol: "7,5", gasoline: "10"))
        XCTAssertTrue(on.monthly)
        XCTAssertEqual(on.mileage?.ethanol, "7,5")
        XCTAssertEqual(on.mileage?.gasoline, "10")
        let off = try XCTUnwrap(Selection(monthly: false, compare: false, ethanol: "7,5", gasoline: "10"))
        XCTAssertFalse(off.monthly)
        XCTAssertNil(off.mileage)
        XCTAssertNotNil(Selection(monthly: false, compare: false, ethanol: "", gasoline: ""))
    }

    func testWeeklyThresholdUsesExactRatiosAndUniqueMunicipalSamples() throws {
        var state = DriverReminders()
        XCTAssertFalse(state.enabled)
        state.mileage = DriverReminders.Mileage("7,0", "10.000")
        func wins(_ price: Int64, _ count: Int = 5, _ days: Int = 0, duplicate: Bool = false) -> Bool {
            let row = DriverReminders.Sample(.ethanol, count, price)
            return state.shouldCompare(end: "2026-12-19", daysAgo: days,
                samples: [row, .init(.gasolineRegular, 5, 6000)] + (duplicate ? [row] : []))
        }
        XCTAssertTrue(wins(4199, 5, 6))
        XCTAssertFalse(wins(4200))
        XCTAssertFalse(wins(4201))
        XCTAssertFalse(wins(4199, 4))
        XCTAssertFalse(wins(4199, 5, -1))
        XCTAssertFalse(wins(4199, 5, 7))
        XCTAssertFalse(wins(4199, duplicate: true))
        XCTAssertFalse(wins(.max))
        state.weekSent = "2026-12-19"
        XCTAssertFalse(wins(4199))
        state.weekSent = "2026-12-26"
        XCTAssertFalse(wins(4199))
        for raw in ["0", "0010", "-8", "8.", "10.0001", " 1", "1e2"] {
            XCTAssertNil(DriverReminders.Mileage(raw, "10"))
            XCTAssertNil(DriverReminders.Mileage("7", raw))
        }
    }

    func testLocalCalendarAndMonthlyDeduplication() throws {
        let zone = try XCTUnwrap(TimeZone(secondsFromGMT: -4 * 3600))
        let boundary = try XCTUnwrap(ISO8601DateFormatter().date(from: "2027-01-01T04:00:00Z"))
        var settings = DriverReminders()
        XCTAssertNil(settings.dueMonth(at: boundary, zone: zone))
        settings.monthly = true
        XCTAssertEqual(settings.dueMonth(at: boundary.addingTimeInterval(-1), zone: zone)?.id, "2026-11")
        XCTAssertEqual(settings.dueMonth(at: boundary, zone: zone)?.id, "2026-12")
        settings.monthSent = "2026-12"
        XCTAssertNil(settings.dueMonth(at: boundary, zone: zone))
        XCTAssertNil(settings.dueMonth(at: boundary.addingTimeInterval(-1), zone: zone))
    }

    func testFreshUnconditionalProjectionAndObservationDeduplication() throws {
        typealias Watch = DriverReminders.Watch
        var watch = try XCTUnwrap(Watch(station: "s", product: .ethanol, amount: "3,999"))
        XCTAssertNil(Watch(station: "s", product: .cng, amount: "5"))
        XCTAssertNil(Watch(station: "s", product: .lpgP13, amount: "5"))
        XCTAssertNotNil(Watch(station: "s", product: .dieselS10, amount: "1000"))
        for raw in ["-1", "0", ".1", "12.2222", "1000.001", "1e2", "1,2,3"] {
            XCTAssertNil(Watch(station: "s", product: .ethanol, amount: raw))
        }
        let now = Date(timeIntervalSince1970: 10)
        let id = UUID().uuidString.lowercased()
        func matches(_ price: Int64, _ age: Double = 0, _ validity: Double = 1, _ fresh: Bool = true) -> Bool {
            watch.matches(amount: price, isFresh: fresh, received: now.addingTimeInterval(-age),
                          expiry: now.addingTimeInterval(validity), observation: id, at: now)
        }
        XCTAssertTrue(matches(3999))
        XCTAssertFalse(matches(4000))
        XCTAssertFalse(matches(0))
        XCTAssertFalse(matches(3900, -1))
        XCTAssertFalse(matches(3900, 1, 0))
        XCTAssertFalse(matches(3900, 1, 1, false))
        watch.seen = id
        XCTAssertFalse(matches(3900))
        var state = DriverReminders()
        state.watches["favorite"] = watch
        XCTAssertTrue(state.enabled)
        XCTAssertEqual(try JSONDecoder().decode(DriverReminders.self, from: JSONEncoder().encode(state)), state)
    }
}
