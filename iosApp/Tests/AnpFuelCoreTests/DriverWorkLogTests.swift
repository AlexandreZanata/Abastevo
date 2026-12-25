import XCTest
@testable import AnpFuelCore

final class DriverWorkLogTests: XCTestCase {
    private let brazil = Locale(identifier: "pt_BR")
    private let zone = TimeZone(identifier: "America/Sao_Paulo")!
    /// 2026-12-22 12:00 in São Paulo.
    private let noon = Date(timeIntervalSince1970: 1_797_951_600)

    private func refuses(_ expected: DriverWorkError, _ work: () throws -> Void, line: UInt = #line) {
        XCTAssertThrowsError(try work(), line: line) { XCTAssertEqual($0 as? DriverWorkError, expected, line: line) }
    }

    func testTypedNumbersAreExact() {
        XCTAssertEqual(DriverWorkInput.centavos("1.234,56", locale: brazil), 123_456)
        XCTAssertEqual(DriverWorkInput.centavos("1,234.56", locale: Locale(identifier: "en_US")), 123_456)
        XCTAssertNil(DriverWorkInput.centavos("1,234", locale: brazil))
        XCTAssertEqual(DriverWorkInput.centavos("12.50", locale: brazil), 1_250)
        XCTAssertNil(DriverWorkInput.centavos("-1", locale: brazil))
        XCTAssertEqual(DriverWorkInput.metres("12,345", locale: brazil), 12_345)
        XCTAssertNil(DriverWorkInput.metres("abc", locale: brazil))
    }

    func testOnePlatformHasOneEarningADay() throws {
        var log = DriverWorkLog()
        try log.addEarning(vehicleId: "car", platform: .uber, net: "250,00", tips: "10", fees: "", now: noon, timeZone: zone, locale: brazil)
        XCTAssertEqual(log.earnings[0].day, "2026-12-22")
        XCTAssertEqual(log.earnings[0].tipsCentavos, 1_000)
        XCTAssertNil(log.earnings[0].feesCentavos)
        refuses(.earningExists) {
            try log.addEarning(vehicleId: "car", platform: .uber, net: "1", tips: "", fees: "", now: noon, timeZone: zone, locale: brazil)
        }
        try log.addEarning(vehicleId: "car", platform: .ninetyNine, net: "50", tips: "", fees: "", now: noon, timeZone: zone, locale: brazil)
        try log.addEarning(vehicleId: "moto", platform: .uber, net: "7", tips: "", fees: "", now: noon, timeZone: zone, locale: brazil)
        try log.addEarning(vehicleId: "car", platform: .uber, net: "1", tips: "", fees: "",
                           now: noon.addingTimeInterval(86_400), timeZone: zone, locale: brazil)
        XCTAssertEqual(log.summary(vehicleId: "car").earnedCentavos, 30_100)
        refuses(.earning) {
            try log.addEarning(vehicleId: "car", platform: .other, net: "", tips: "", fees: "", now: noon, locale: brazil)
        }
        refuses(.tips) {
            try log.addEarning(vehicleId: "car", platform: .other, net: "1", tips: "x", fees: "", now: noon, locale: brazil)
        }
        refuses(.fees) {
            try log.addEarning(vehicleId: "car", platform: .other, net: "1", tips: "", fees: "x", now: noon, locale: brazil)
        }
    }

    func testPayoutStaysApartFromEarnings() throws {
        var log = DriverWorkLog()
        try log.addPayout(vehicleId: "car", amount: "99,90", now: noon, locale: brazil)
        try log.addPayout(vehicleId: "moto", amount: "5", now: noon, locale: brazil)
        let summary = log.summary(vehicleId: "car")
        XCTAssertEqual(summary.payoutCentavos, 9_990)
        XCTAssertEqual(summary.earnedCentavos, 0)
        XCTAssertEqual(summary.resultCentavos, 0)
        refuses(.payout) { try log.addPayout(vehicleId: "car", amount: "", now: noon, locale: brazil) }
    }

    func testCostKeepsOnlyTheWorkShare() throws {
        var log = DriverWorkLog()
        try log.setCost(vehicleId: "car", ownership: .leased, monthly: "1.000,00", personalPercent: "25", locale: brazil)
        try log.addEarning(vehicleId: "car", platform: .uber, net: "950", tips: "", fees: "", now: noon, timeZone: zone, locale: brazil)
        XCTAssertEqual(log.summary(vehicleId: "car").resultCentavos, 20_000)
        XCTAssertNil(log.summary(vehicleId: "car").dayEarnings)
        try log.reconcile(vehicleId: "car", basis: .odometer, odometer: "500", gps: "", paid: "300", personal: "50",
                          now: noon, timeZone: zone, locale: brazil)
        XCTAssertEqual(log.summary(vehicleId: "car").dayEarnings, DriverDayEarnings(day: "2026-12-22", centavosPerKm: 190))
        try log.reconcile(vehicleId: "car", basis: .odometer, odometer: "100", gps: "", paid: "80", personal: "",
                          now: noon.addingTimeInterval(86_400), timeZone: zone, locale: brazil)
        XCTAssertNil(log.summary(vehicleId: "car").dayEarnings)
        refuses(.personalShare) {
            try log.setCost(vehicleId: "car", ownership: .owned, monthly: "", personalPercent: "101", locale: brazil)
        }
        refuses(.cost) {
            try log.setCost(vehicleId: "car", ownership: .owned, monthly: "x", personalPercent: "0", locale: brazil)
        }
        XCTAssertEqual(log.costs["car"]?.ownership, .leased)
    }

    func testEmptyDistanceNeedsAPersonalValueThatFits() throws {
        var log = DriverWorkLog()
        func save(paid: String, personal: String, day: Double = 0) throws {
            try log.reconcile(vehicleId: "car", basis: .gpsEstimate, odometer: "100", gps: "98,5", paid: paid, personal: personal,
                              now: noon.addingTimeInterval(day * 86_400), timeZone: zone, locale: brazil)
        }
        try save(paid: "60", personal: "")
        XCTAssertEqual(log.reconciliations[0].isComplete, false)
        try save(paid: "60", personal: "10")
        XCTAssertEqual(log.reconciliations.count, 1)
        XCTAssertEqual(log.reconciliations[0].emptyMetres, 30_000)
        try save(paid: "60", personal: "50", day: 1)
        XCTAssertNil(log.summary(vehicleId: "car").reconciliation?.emptyMetres)
        XCTAssertEqual(log.reconciliations.count, 2)
        refuses(.paidDistance) { try save(paid: "", personal: "") }
        refuses(.personalDistance) { try save(paid: "1", personal: "x") }
    }

    func testGoalsAndServices() throws {
        var log = DriverWorkLog()
        try log.setGoal(vehicleId: "car", period: .weekly, target: "1.500", locale: brazil)
        try log.setGoal(vehicleId: "car", period: .daily, target: "200", locale: brazil)
        try log.setGoal(vehicleId: "car", period: .daily, target: "250", locale: brazil)
        XCTAssertEqual(log.goals(vehicleId: "car").map(\.targetCentavos), [25_000, 150_000])
        refuses(.goal) { try log.setGoal(vehicleId: "car", period: .daily, target: "", locale: brazil) }

        refuses(.intervalRequired) {
            try log.addMaintenance(vehicleId: "car", kind: .oil, intervalKm: "", intervalDays: "", baselineKm: "1", now: noon, locale: brazil)
        }
        refuses(.days) {
            try log.addMaintenance(vehicleId: "car", kind: .oil, intervalKm: "", intervalDays: "-1", baselineKm: "", now: noon, locale: brazil)
        }
        try log.addMaintenance(vehicleId: "car", kind: .oil, intervalKm: "10.000", intervalDays: "180", baselineKm: "42.000",
                               now: noon, timeZone: zone, locale: brazil)
        let plan = try XCTUnwrap(log.maintenance(vehicleId: "car").first)
        XCTAssertEqual(plan.nextDueMetres, 52_000_000)
        XCTAssertEqual(plan.nextDueDay, "2027-06-20")
        try log.markService(planId: plan.id, km: "", now: noon.addingTimeInterval(86_400), timeZone: zone, locale: brazil)
        XCTAssertEqual(log.maintenance[0].nextDueMetres, 52_000_000)
        XCTAssertEqual(log.maintenance[0].nextDueDay, "2027-06-21")
        try log.markService(planId: plan.id, km: "51.000", now: noon, timeZone: zone, locale: brazil)
        XCTAssertEqual(log.maintenance[0].nextDueMetres, 61_000_000)
        refuses(.odometer) { try log.markService(planId: plan.id, km: "x", now: noon, locale: brazil) }
    }

    func testEachOwnerHasTheirOwnFile() throws {
        let folder = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: folder) }
        let store = DriverWorkStore(directory: folder)
        let guest = DriverGpsScope(accountId: nil, origin: "https://one.example")
        let account = DriverGpsScope(accountId: "a", origin: "https://one.example")
        let elsewhere = DriverGpsScope(accountId: "a", origin: "https://two.example")
        XCTAssertEqual(try store.load(scope: guest), DriverWorkLog())
        var log = DriverWorkLog()
        log.setClock(DriverShiftClock(startedAt: DriverClock(elapsedMillis: 1, utcMillis: 2)), shiftId: "s")
        try log.addPayout(vehicleId: "car", amount: "1", now: noon, locale: brazil)
        for scope in [guest, account, elsewhere] { try store.save(log, scope: scope) }
        XCTAssertEqual(try store.load(scope: account), log)
        try store.purge(scope: account)
        XCTAssertEqual(try store.load(scope: account), DriverWorkLog())
        XCTAssertEqual(try store.load(scope: guest), log)
        try store.purge(origin: "https://one.example")
        XCTAssertEqual(try store.load(scope: guest), DriverWorkLog())
        XCTAssertEqual(try store.load(scope: elsewhere), log)
    }
}
