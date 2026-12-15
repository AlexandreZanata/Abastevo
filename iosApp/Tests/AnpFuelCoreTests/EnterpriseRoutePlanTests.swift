import Foundation
import XCTest
@testable import AnpFuelCore

/// The open trip's route plan and which destination the app's own route may open (Android `TripFieldWire` and `TripNavigation`).
final class EnterpriseRoutePlanTests: XCTestCase {
    private let tripId = "7b0e2a54-0000-4000-8000-000000000201"
    private let missionId = "7b0e2a54-0000-4000-8000-000000000202"
    private let placeId = "7b0e2a54-0000-4000-8000-000000000203"

    private func base(_ sequence: Int = 1, latitude: Any = -125_425_000) -> [String: Any] {
        ["sequence": sequence, "label": "Base", "source": "COORDINATES", "lat_e7": latitude, "lon_e7": -557_114_000]
    }

    private func gate(_ changes: [String: Any] = [:]) -> [String: Any] {
        ["sequence": 2, "label": " Portão do cliente ", "source": "TEXT_ONLY", "lat_e7": 0, "lon_e7": 0].merging(changes) { $1 }
    }

    private func plan(_ changes: [String: Any] = [:], stops: [[String: Any]]? = nil) throws -> EnterpriseRoutePlan {
        let fields: [String: Any] = [
            "id": placeId, "revision": 3, "owner_kind": "MISSION", "owner_id": missionId, "waypoints": stops ?? [base(), gate()],
            "avoid_toll": true, "avoid_motorway": false, "avoid_ferry": false, "avoid_unpaved": true, "heavy_asset_notice": true,
            "planned_distance_metres": 42_000, "planned_distance_source": "MANUAL", "updated_at": "2026-12-15T10:20:30.5+00:00",
        ]
        let data = try JSONSerialization.data(withJSONObject: fields.merging(changes) { $1 })
        let decoded = try XCTUnwrap(JSONSerialization.jsonObject(with: data) as? [String: Any])
        return try EnterpriseRoutePlan(decoded, tripId: tripId)
    }

    func testPlanKeepsStopsInOrderAndWhatToAvoid() throws {
        let read = try plan()
        XCTAssertEqual(read.revision, 3)
        XCTAssertEqual(read.stops.map { $0.label }, ["Base", "Portão do cliente"])
        XCTAssertEqual(read.stops.first?.point, EvCoordinate(latitude: -12.5425, longitude: -55.7114))
        // The server writes zeros for a text-only stop; they never become a place on the map.
        XCTAssertNil(read.stops.last?.point)
        XCTAssertEqual(read.options, EnterpriseRouteOptions(avoidToll: true, avoidMotorway: false, avoidFerry: false, avoidUnpaved: true))
        XCTAssertTrue(read.warnsHeavyVehicle)
        XCTAssertFalse("\(read) \(read.stops)".contains("Base"))

        XCTAssertEqual(try plan(["planned_distance_source": NSNull(), "planned_distance_metres": NSNull()]), read)
        XCTAssertEqual(try plan(["owner_kind": "TRIP", "owner_id": tripId]).stops.count, 2)
        XCTAssertEqual(try plan(stops: [base(), gate(["source": "ORGANIZATION_PLACE", "place_id": placeId])]).stops.last?.point,
                       EvCoordinate(latitude: 0, longitude: 0))
    }

    func testPlanRefusesAnotherTripAndInvalidStops() throws {
        let invalid: [[String: Any]] = [
            ["owner_kind": "TRIP", "owner_id": missionId],
            ["owner_kind": "COMPANY"],
            ["revision": 0],
            ["avoid_toll": 1],
            ["heavy_asset_notice": "true"],
            ["updated_at": "yesterday"],
            ["geometry": "line"],
        ]
        for (index, changes) in invalid.enumerated() {
            XCTAssertThrowsError(try plan(changes), "field \(index)")
        }
        let stops: [[[String: Any]]] = [
            [base()],
            [base(), base(2)],
            [base(), gate(["sequence": 3])],
            [base(), gate(["label": "  "])],
            [base(), gate(["label": "Base\u{202E}"])],
            [base(), gate(["label": String(repeating: "a", count: 161)])],
            [base(), gate(["source": "ORGANIZATION_PLACE"])],
            [base(), gate(["source": "STATION_CATALOG", "station_id": "station"])],
            [base(), gate(["source": "GUESS"])],
            [base(latitude: 900_000_001), gate()],
            [base(latitude: 1.5), gate()],
            (1...103).map { gate(["sequence": $0]) },
        ]
        for (index, list) in stops.enumerated() {
            XCTAssertThrowsError(try plan(stops: list), "stops \(index)")
        }
        XCTAssertEqual(try plan(stops: (1...102).map { gate(["sequence": $0]) }).stops.count, 102)
    }

    func testOnlyTheApprovedTextDestinationOfTheOwnMissionIsOffered() {
        let text = mission(destination: "Rua Um, 100")
        XCTAssertEqual(EnterpriseTripDestination.mission(missionId, in: [text]), .search("Rua Um, 100"))
        XCTAssertEqual(EnterpriseTripDestination.mission(tripId, in: [text]), .missing(.notOwn))
        XCTAssertEqual(EnterpriseTripDestination.mission(missionId, in: [mission(destination: nil)]), .missing(.companyUnit))
        XCTAssertEqual(EnterpriseTripDestination.mission(missionId, in: [mission(destination: nil, planned: false)]), .missing(.noPlan))
        XCTAssertEqual(EnterpriseTripDestination.mission(missionId, in: [row(nil)]), .missing(.missionNotInCopy))

        let linked = trip(mission: missionId)
        XCTAssertEqual(EnterpriseTripDestination.trip(tripId, trips: [linked], missions: [text]), .search("Rua Um, 100"))
        XCTAssertEqual(EnterpriseTripDestination.trip(missionId, trips: [linked], missions: [text]), .missing(.notOwn))
        XCTAssertEqual(EnterpriseTripDestination.trip(tripId, trips: [trip(mission: nil)], missions: [text]), .missing(.noMission))
        XCTAssertEqual(EnterpriseTripDestination.trip(tripId, trips: [linked], missions: []), .missing(.missionNotInCopy))
        XCTAssertEqual(EnterpriseTripDestination.trip(tripId, trips: [linked], missions: [row(nil)]), .missing(.missionNotInCopy))
        XCTAssertFalse("\(EnterpriseTripDestination.search("Rua Um, 100"))".contains("Rua"))
    }

    private func trip(mission: String?) -> EnterpriseTripRecord {
        EnterpriseTripRecord(id: tripId, assetId: placeId, assetLabel: "12", startOperationId: placeId, startedAtMillis: 1, startMeterId: nil,
                             missionId: mission)
    }

    private func mission(destination: String?, planned: Bool = true) -> EnterpriseMissionRow {
        row(EnterpriseMissionItem(
            id: missionId, unitId: placeId, assetId: nil, employeeId: placeId, title: "Entrega", startsAt: "2026-12-15T10:00:00Z",
            endsAt: "2026-12-15T12:00:00Z", state: .accepted, revision: 1, answer: nil,
            plan: planned ? EnterpriseMissionPlan(
                destinationText: destination, destinationUnitId: destination == nil ? placeId : nil, reason: "Entrega", load: .none,
                cargo: nil, passengers: nil
            ) : nil
        ))
    }

    private func row(_ item: EnterpriseMissionItem?) -> EnterpriseMissionRow {
        EnterpriseMissionRow(id: missionId, item: item, state: item?.state, response: .none, refusalCode: nil, queuedResponse: nil,
                             canAnswer: false, tripId: nil)
    }
}
