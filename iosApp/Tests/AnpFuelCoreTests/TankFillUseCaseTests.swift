import XCTest
@testable import AnpFuelCore

/// Swift unit tests for the shared-fixture use case the shell executes.
///
/// NOT RUN: no Swift/Xcode toolchain on this Linux host. First real run is
/// `swift test` / `xcodebuild test` on macOS (Xcode 26.4); see iosApp/README.md.
final class TankFillUseCaseTests: XCTestCase {
    private let city = Municipality(ibgeCode: "3550308", name: "São Paulo", state: .SP)
    private let scope = VehicleLocalScope(accountId: "driver", origin: "https://example.invalid")

    private func offer(_ cnpj: String? = "11222333000181") -> VehicleTankEstimate {
        let price = cnpj.map {
            AnpStationWeekPrice(
                cnpj: $0, tradeName: "Public", legalName: nil, brand: nil, address: "Example Avenue",
                municipality: city.name, state: city.state, product: .gasolineRegular, priceMilli: 5000, collectedOnIso: nil
            )
        }
        return VehicleTankEstimate(source: price == nil ? .minimum : .cheapest, station: price, unitMilli: 5000, totalCentavos: 500)
    }

    func testHomeHandoffBeforeDirectoryOrOriginRequiresSamePublicOfferAndScope() throws {
        let week = try XCTUnwrap(AnpSurveyWeekRef(startIso: "2026-06-14", endIso: "2026-06-20"))
        let next = try XCTUnwrap(AnpSurveyWeekRef(startIso: "2026-06-21", endIso: "2026-06-27"))
        let key = try XCTUnwrap(offer().homeRouteKey(scope: scope, city: city, week: week))
        XCTAssertTrue(offer().needsDirectoryLookup(in: [], city: city))
        XCTAssertEqual(key.count, 64)
        XCTAssertTrue(key.allSatisfy(\.isHexDigit))
        XCTAssertEqual(offer("11.222.333/0001-81").homeRouteKey(scope: scope, city: city, week: week), key)
        XCTAssertNotEqual(offer("12345678000195").homeRouteKey(scope: scope, city: city, week: week), key)
        XCTAssertNotEqual(offer().homeRouteKey(scope: scope, city: city, week: next), key)
        let other = Municipality(ibgeCode: "5103403", name: "Cuiabá", state: .MT)
        XCTAssertNil(offer().homeRouteKey(scope: scope, city: other, week: week))
        XCTAssertNil(offer(nil).homeRouteKey(scope: scope, city: city, week: week))
        XCTAssertNil(offer("private trip").homeRouteKey(scope: scope, city: city, week: week))
        for foreign in [
            VehicleLocalScope(accountId: nil, origin: scope.origin),
            VehicleLocalScope(accountId: "other", origin: scope.origin),
            VehicleLocalScope(accountId: scope.accountId, origin: "https://other.invalid")
        ] {
            XCTAssertNotEqual(offer().homeRouteKey(scope: foreign, city: city, week: week), key)
        }
    }

    func testHomeRestoreFindsOfferAfterReloadAndIgnoresUntrustedSceneState() throws {
        let week = try XCTUnwrap(AnpSurveyWeekRef(startIso: "2026-06-14", endIso: "2026-06-20"))
        let key = try XCTUnwrap(offer().homeRouteKey(scope: scope, city: city, week: week))
        func restore(_ saved: String, _ rows: [VehicleTankEstimate?]) -> Int? {
            VehicleTankEstimate.restoredHomeIndex(for: saved, offers: rows, scope: scope, city: city, week: week)
        }
        XCTAssertNil(restore(key, []))
        XCTAssertNil(restore(key, [offer(nil), offer("12345678000195")]))
        XCTAssertNil(restore("", [offer()]))
        XCTAssertNil(restore("private-trip", [offer()]))
        XCTAssertEqual(restore(key, [nil, offer("12345678000195"), offer()]), 2)
    }

    func testHomeRouteUsesOneDirectoryRecordAndAddressRequiresSelection() throws {
        func record(_ tier: CoordinatePinTier, address: String = "Example Avenue") -> StationRecord {
            StationRecord(
                id: "10000000-0000-4000-8000-000000000001", cnpj: "11.222.333/0001-81", name: "Public",
                brand: "", address: address, neighborhood: "", municipalityCode: city.ibgeCode,
                latitude: -23.5, longitude: -46.6, pinTier: tier, officialPricesMilli: [:],
                officialDateLabel: "", communityObservations: []
            )
        }
        let point = record(.reviewed)
        let address = record(.cityCentroid)
        XCTAssertEqual(offer().homeRoute(in: [point], city: city)?.target, .pin)
        XCTAssertEqual(offer().homeRoute(in: [address], city: city)?.target, .search("Public, Example Avenue, São Paulo - SP"))
        XCTAssertNil(offer().routeStation(in: [address], city: city))
        XCTAssertNil(offer().homeRoute(in: [point, address], city: city))
        XCTAssertNil(offer().homeRoute(in: [record(.cityCentroid, address: "")], city: city))
        XCTAssertNil(offer("12345678000195").homeRoute(in: [point], city: city))
        XCTAssertNil(offer(nil).homeRoute(in: [point], city: city))
    }

    func testFillCheapestUsesMinimumUnitPrice() throws {
        let result = try TankFillUseCase.fillCheapest(
            prices: [
                StationPrice(station: "Expensive", unitMilli: 5990),
                StationPrice(station: "Cheap", unitMilli: 5499),
            ],
            capacityMilliLiters: 50_000
        )
        XCTAssertEqual(result.station, "Cheap")
        XCTAssertEqual(result.unitMilli, 5499)
        XCTAssertEqual(result.totalMilli, 274950)
    }

    func testCheapestKeepsFirstOnTie() throws {
        let best = try TankFillUseCase.cheapest(prices: [
            StationPrice(station: "A", unitMilli: 5499),
            StationPrice(station: "B", unitMilli: 5499),
        ])
        XCTAssertEqual(best.station, "A")
    }

    func testEmptyPricesThrow() {
        XCTAssertThrowsError(try TankFillUseCase.fillCheapest(prices: [], capacityMilliLiters: 50_000))
    }
}
