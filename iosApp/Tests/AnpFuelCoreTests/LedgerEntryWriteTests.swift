import Foundation
import XCTest
@testable import AnpFuelCore

/// A person never loses an entry without a message: a write that failed is a refusal of the form.
final class LedgerEntryWriteTests: XCTestCase {
    private let vehicleId = "10000000-0000-4000-8000-000000000001"
    private let recordId = "77777777-7777-4777-8777-777777777777"
    private let otherId = "88888888-8888-4888-8888-888888888888"
    private let zone = "America/Sao_Paulo"
    /// 2026-03-01T12:00:00Z.
    private let instant: Int64 = 1_772_366_400_000
    private var directory = FileManager.default.temporaryDirectory

    override func setUpWithError() throws {
        directory = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString, isDirectory: true)
    }

    override func tearDownWithError() throws {
        try? FileManager.default.removeItem(at: directory)
    }

    private var vehicle: VehicleRecord {
        VehicleRecord(id: vehicleId, name: "Carro", propulsion: .flex, primaryFuel: .ethanol, tankCapacityMilliLiters: 50_000)
    }

    private func form(total: String = "230") -> LedgerEntryForm {
        LedgerEntryForm(vehicleId: vehicleId, kind: .expense, occurredAtMillis: instant, totalText: total)
    }

    private func expense(_ id: String, total: Int64 = 100) -> LedgerEntryRecord {
        LedgerEntryRecord(
            id: id, vehicleId: vehicleId, kind: .expense, occurredAtMillis: instant, timezone: zone, totalCentavos: total, category: .other
        )
    }

    private func writer(_ store: IosLocalStore) -> (PersistedAppSnapshot) -> Bool {
        { snapshot in (try? store.saveChecked(snapshot)) != nil }
    }

    func testAnEntryIsSavedOnlyWhenItsWriteSucceeded() throws {
        let store = IosLocalStore(directory: directory)
        let before = PersistedAppSnapshot(vehicles: [vehicle])
        try store.saveChecked(before)
        let saved = try form().save(id: recordId, in: before, timezone: zone, write: writer(store)).get()
        XCTAssertEqual(store.load().ledgerEntries, [saved])

        // The state file cannot be replaced any more, as on a phone without space.
        let file = directory.appendingPathComponent("abastevo-state-v3.json")
        try FileManager.default.removeItem(at: file)
        try FileManager.default.createDirectory(at: file.appendingPathComponent("blocked"), withIntermediateDirectories: true)
        let refused = form(total: "99").save(id: otherId, in: before, timezone: zone, write: writer(store))
        guard case .failure(let error) = refused else { return XCTFail("a failed write is not a saved entry") }
        XCTAssertEqual(error, .notSaved)
        XCTAssertFalse(error.localizedMessage.isEmpty)
    }

    func testARefusedFormWritesNothing() {
        var writes = 0
        let result = form(total: "abc").save(id: recordId, in: PersistedAppSnapshot(vehicles: [vehicle]), timezone: zone) { _ in
            writes += 1
            return true
        }
        guard case .failure(let error) = result else { return XCTFail("the total is not a number") }
        XCTAssertEqual(error, .totalInvalid)
        XCTAssertEqual(writes, 0)
    }

    func testANewEntryComesFirstAndAnEditKeepsItsPlace() {
        var snapshot = PersistedAppSnapshot(vehicles: [vehicle])
        snapshot = snapshot.storing(expense(recordId)).storing(expense(otherId))
        XCTAssertEqual(snapshot.ledgerEntries.map(\.id), [otherId, recordId])
        snapshot = snapshot.storing(expense(recordId, total: 500))
        XCTAssertEqual(snapshot.ledgerEntries.map(\.id), [otherId, recordId])
        XCTAssertEqual(snapshot.ledgerEntries.last?.totalCentavos, 500)
        XCTAssertEqual(snapshot.removing(expense(otherId)).ledgerEntries.map(\.id), [recordId])
        XCTAssertEqual(snapshot.vehicles, [vehicle])
    }

    func testAVehicleWithAnOpenShiftStaysAndTheEntriesOfARemovedOneAreKept() {
        let other = VehicleRecord(id: otherId, name: "Outro", propulsion: .flex, primaryFuel: .ethanol, tankCapacityMilliLiters: 50_000)
        let shift = DriverShiftRecord(vehicleId: otherId, startedAtLabel: "", startOdometerKm: 10, isActive: true)
        let before = PersistedAppSnapshot(vehicles: [vehicle, other], ledgerEntries: [expense(recordId)], driverShifts: [shift])
        let (after, removed) = before.removingVehicles([vehicleId, otherId, "absent"])
        XCTAssertEqual(removed, [vehicleId])
        XCTAssertEqual(after.vehicles, [other])
        XCTAssertEqual(after.ledgerEntries, before.ledgerEntries)
    }

    func testANewExpenseIsFiledAsOther() {
        XCTAssertEqual(LedgerEntryForm(kind: .expense, occurredAtMillis: instant).category, .other)
    }

    func testAKindTheVehicleCannotTakeIsKnownBeforeTheFormIsFilled() {
        XCTAssertEqual(LedgerEntryForm.refusal(of: .refuel, for: .electric), .refuelUnavailable)
        XCTAssertEqual(LedgerEntryForm.refusal(of: .charge, for: .combustion), .chargeUnavailable)
        XCTAssertNil(LedgerEntryForm.refusal(of: .refuel, for: .plugInHybrid))
        XCTAssertNil(LedgerEntryForm.refusal(of: .charge, for: .plugInHybrid))
        XCTAssertNil(LedgerEntryForm.refusal(of: .expense, for: .electric))
    }

    func testSavedValuesOpenWithTheDecimalSignOfTheLanguage() throws {
        XCTAssertEqual(LedgerUnits.inputSeparator(Locale(identifier: "pt_BR")), ",")
        XCTAssertEqual(LedgerUnits.inputSeparator(Locale(identifier: "en_US")), ".")
        XCTAssertEqual(LedgerUnits.inputSeparator(Locale(identifier: "ar_EG")), ",", "the fields read only a comma or a point")
        let refuel = LedgerEntryRecord(
            id: recordId, vehicleId: vehicleId, kind: .refuel, occurredAtMillis: instant, timezone: zone, fuel: .ethanol,
            quantityMilli: 1_234, totalCentavos: 23_045, unitPriceMilli: 5_678, fill: .full, odometerMetres: 1_234_567
        )
        let english = LedgerEntryForm.editing(refuel, separator: ".")
        XCTAssertEqual(english.quantityText, "1.234")
        XCTAssertEqual(english.totalText, "230.45")
        XCTAssertEqual(english.unitPriceText, "5.678")
        XCTAssertEqual(english.odometerKmText, "1234.567", "no grouping sign")
        let reread = try english.build(id: recordId, vehicles: [vehicle], timezone: zone).get()
        XCTAssertEqual(reread.quantityMilli, 1_234)
        XCTAssertEqual(reread.odometerMetres, 1_234_567)
        let toll = LedgerEntryForm.tollExpense(centavos: 2_345, vehicleId: vehicleId, occurredAtMillis: instant, separator: ".")
        XCTAssertEqual(toll?.totalText, "23.45")
    }
}
