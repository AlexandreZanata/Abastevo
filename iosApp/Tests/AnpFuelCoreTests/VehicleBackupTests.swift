import XCTest
@testable import AnpFuelCore

final class VehicleBackupTests: XCTestCase {
    private let id = "00000000-0000-4000-8000-000000000042"
    private var payload: String {
        """
        {"id":"\(id)","display_name":"Example","propulsion":"MHEV","capacity_milli":45010,
        "fuel_product":"GASOLINE_ADDITIVED","unit":"L","price_source":"SPECIFIC_STATION",
        "specific_station_cnpj":"11222333000181","price_drop_alert_enabled":true,"sort_order":2,"archived":false}
        """
    }
    private func page(_ body: String?, duplicate: Bool = false, cursor: String = "") -> Data {
        let part = body.map { ",\"payload\":" + $0 } ?? ""
        let row = """
        {"dataset":"vehicles","revision":7,"id":"\(id)","deleted":\(body == nil)\(part)}
        """
        return Data("{\"items\":[\(row)\(duplicate ? "," + row : "")],\"next_cursor\":\"\(cursor)\"}".utf8)
    }
    private func read(_ data: Data, _ local: [VehicleBackup.Car] = [], consent: Int64 = 1,
                      family: String? = nil) throws -> [VehicleBackup.Choice] {
        let scope = try XCTUnwrap(AccountDataExportScope(origin: "https://example.invalid",
            ownerScope: "account:fixture:key", sessionFamilyId: family ?? id))
        return try VehicleBackup.compare(data: data, local: local, scope: scope, epoch: 1, consent: consent, enabled: true)
    }

    func testMissingDirectionAndExactScope() throws {
        let restored = try XCTUnwrap(read(page(payload)).first)
        XCTAssertTrue(restored.download)
        XCTAssertEqual(restored.car.vehicle.propulsion, .mildHybrid)
        XCTAssertEqual(restored.car.vehicle.primaryFuel, .gasolinePremium)
        XCTAssertEqual(restored.car.preference.stationCNPJ, "11222333000181")
        XCTAssertTrue(restored.car.preference.priceDropAlertEnabled)
        XCTAssertEqual(restored.car.vehicle.tankCapacityMilliLiters, 45010)
        XCTAssertTrue(try read(page(payload), [restored.car]).isEmpty)
        XCTAssertTrue(try read(page(nil), [restored.car]).isEmpty)
        XCTAssertTrue(try read(page(payload.replacingOccurrences(of: "\"archived\":false", with: "\"archived\":true")), [restored.car]).isEmpty)
        let empty = Data(#"{"items":[],"next_cursor":""}"#.utf8)
        let upload = try XCTUnwrap(read(empty, [restored.car]).first)
        XCTAssertFalse(upload.download)
        XCTAssertEqual(try upload.car.fields()["price_source"] as? String, "SPECIFIC_STATION")
        XCTAssertEqual(try upload.car.fields()["sort_order"] as? Int, 2)
        XCTAssertNotEqual(try read(page(payload), consent: 2).first, restored)
        XCTAssertNotEqual(try read(page(payload), family: UUID().uuidString.lowercased()).first, restored)
        XCTAssertNotEqual(try read(page(payload.replacingOccurrences(of: "Example", with: "Other"))).first, restored)
    }

    func testMalformedPageNeverSuggestsUpload() throws {
        XCTAssertThrowsError(try read(page(payload, duplicate: true)))
        XCTAssertThrowsError(try read(page(payload, cursor: "next")))
        for (pattern, replacement) in [(id, UUID().uuidString.lowercased()), ("45010", "45001"),
            ("11222333000181", "00000000000001"), ("MHEV", "BEV"), ("MHEV", "PHEV"), ("MHEV", "UNKNOWN"),
            ("\"L\"", "\"M3\""), ("SPECIFIC_STATION", "CHEAPEST_STATION"), ("\"sort_order\":2", "\"sort_order\":-1")] {
            XCTAssertThrowsError(try read(page(payload.replacingOccurrences(of: pattern, with: replacement))), "Invalid field for \(pattern)")
        }
    }

    func testElectricAndPlugInVehiclesNeverUploadConnectorsOrPhotos() throws {
        let vehicle = VehicleRecord(id: id, name: "Demo", propulsion: .electric, primaryFuel: .gasolineRegular,
                                    tankCapacityMilliLiters: 0, batteryCapacityWh: 75000, chargeConnector: .unknown)
        let car = VehicleBackup.Car(vehicle: vehicle, preference: VehiclePricePreference(), order: 0)
        let fields = try car.fields()
        XCTAssertNil(fields["charge_connector"])
        XCTAssertNil(fields["photo"])
        let json = try XCTUnwrap(String(data: JSONSerialization.data(withJSONObject: fields), encoding: .utf8))
        let restored = try XCTUnwrap(read(page(json)).first?.car.vehicle)
        XCTAssertEqual(restored.batteryCapacityWh, 75000)
        XCTAssertNil(restored.chargeConnector)
        XCTAssertThrowsError(try read(page(json.replacingOccurrences(of: "BEV", with: "PHEV"))))
    }
}
