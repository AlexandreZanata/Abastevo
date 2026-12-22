import Foundation
import XCTest
@testable import AnpFuelCore

final class GuidanceRecoveryTests: XCTestCase {
    private let destination = EvRoutePoint(latitude: 2, longitude: 3, label: "Station")
    private let stop = EvRoutePoint(latitude: 1, longitude: 2, label: "Stop")
    private let manual = EvRoutePoint(latitude: 1, longitude: 1, label: "Start")
    private let key = String(repeating: "a", count: 64)

    private func plan(_ stops: [EvRoutePoint], from start: EvRoutePoint? = nil) throws -> GuidanceRecovery {
        try XCTUnwrap(GuidanceRecovery(manualOrigin: start, stops: stops, destination: destination,
                                      avoidsTolls: true, avoidsMotorways: false, approximateEntrance: true,
                                      unsupportedRoads: true, company: false))
    }

    func testPersonalRequestPreservesManualOriginOrderedStopsAndWarnings() throws {
        let another = EvRoutePoint(latitude: 1, longitude: 3, label: "Second")
        let request = try plan([stop, another], from: manual)
        let data = try request.encoded(scopeKey: key)
        let restored = try GuidanceRecovery.decode(data, scopeKey: key)
        XCTAssertEqual(restored, request)
        XCTAssertEqual(restored.manualOrigin, manual)
        XCTAssertEqual(restored.stops, [stop, another])
        XCTAssertTrue(restored.approximateEntrance && restored.avoidsTolls && restored.unsupportedRoads)
        XCTAssertFalse(restored.avoidsMotorways)
    }

    func testOnlyUpcomingStopsRemainAndPassedStopsCannotReappearAfterWeakFix() throws {
        let request = try plan([stop], from: manual)
        let after = try request.remaining([], rerouted: false)
        XCTAssertNil(after.manualOrigin)
        XCTAssertEqual(after.stops, [])
        XCTAssertEqual(after.destination, destination)
        XCTAssertThrowsError(try after.remaining([stop], rerouted: false))
        XCTAssertThrowsError(try request.remaining([manual], rerouted: false))
        XCTAssertEqual(try request.remaining([stop], rerouted: false), request)
        XCTAssertNil(try request.remaining([stop], rerouted: true).manualOrigin)
    }

    func testAutomaticPositionAndGeometryAreAbsentAndWrongOwnerOrDamagedPayloadIsRefused() throws {
        let request = try plan([stop])
        let data = try request.encoded(scopeKey: key)
        let raw = try XCTUnwrap(JSONSerialization.jsonObject(with: data) as? [String: Any])
        XCTAssertEqual(Set(raw.keys), ["scopeKey", "version", "stops", "destination", "avoidsTolls",
                                      "avoidsMotorways", "approximateEntrance", "unsupportedRoads"])
        XCTAssertThrowsError(try GuidanceRecovery.decode(data, scopeKey: String(repeating: "b", count: 64)))
        XCTAssertThrowsError(try GuidanceRecovery.decode(Data(data.dropLast()), scopeKey: key))
        XCTAssertThrowsError(try GuidanceRecovery.decode(Data(repeating: 32, count: 1_000_000), scopeKey: key))
        for (field, value) in [("version", 2 as Any), ("stops", [raw["destination"]!]),
                               ("destination", ["latitude": 91, "longitude": 5, "label": "Unsafe"])] {
            var changed = raw
            changed[field] = value
            let malformed = try JSONSerialization.data(withJSONObject: changed)
            XCTAssertThrowsError(try GuidanceRecovery.decode(malformed, scopeKey: key))
        }
    }

    func testCompanyInvalidAndDuplicatePointsRefusedAndStopsAreBounded() throws {
        func make(_ target: EvRoutePoint, _ stops: [EvRoutePoint], company: Bool = false) -> GuidanceRecovery? {
            GuidanceRecovery(manualOrigin: nil, stops: stops, destination: target,
                            avoidsTolls: false, avoidsMotorways: true, approximateEntrance: false,
                            unsupportedRoads: false, company: company)
        }
        XCTAssertNil(make(destination, [], company: true))
        XCTAssertNil(make(destination, [stop, EvRoutePoint(latitude: 1, longitude: 2, label: "Other")]))
        XCTAssertNil(make(destination, [destination]))
        XCTAssertNil(make(EvRoutePoint(latitude: 0, longitude: 0, label: "Invalid"), []))
        XCTAssertNil(make(EvRoutePoint(latitude: 1, longitude: .nan, label: "Invalid"), []))
        XCTAssertNil(make(EvRoutePoint(latitude: 1, longitude: -181, label: "Invalid"), []))
        XCTAssertNil(make(EvRoutePoint(latitude: 1, longitude: 1, label: "\n"), []))
        XCTAssertNil(make(EvRoutePoint(latitude: 1, longitude: 1, label: String(repeating: "x", count: 513)), []))
        let stops = (0...100).map { EvRoutePoint(latitude: 1, longitude: Double($0)) }
        XCTAssertNil(make(destination, stops))
        XCTAssertNotNil(make(destination, Array(stops.dropLast())))
    }
}
