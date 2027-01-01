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

    // MARK: BR-ROUTE-006

    private let ownPlan = "7b0e2a54-0000-4000-8000-000000000204"
    private let member = "7b0e2a54-0000-4000-8000-000000000205"
    private let account = "7b0e2a54-0000-4000-8000-000000000206"
    private let device = "7b0e2a54-0000-4000-8000-000000000207"

    private func company(mission: String? = nil) throws -> EnterprisePartitionSnapshot {
        let partition = try XCTUnwrap(EnterprisePartition(accountId: account, origin: "https://api.example.test", organizationId: device))
        var held = EnterprisePartitionSnapshot(partition: partition, membershipId: member)
        held.trips = [trip(mission: mission)]
        return held
    }

    private func revision(_ number: Int, label: String = "Filial") throws -> EnterpriseRoutePlan {
        try plan(["id": ownPlan, "revision": number, "owner_kind": "TRIP", "owner_id": tripId], stops: [base(), gate(["label": label])])
    }

    /// The signed note of the driver, and what the server answered to it.
    private func accept(_ plan: EnterpriseRoutePlan, in held: inout EnterprisePartitionSnapshot, _ status: EnterpriseQueueStatus,
                        operation: String) throws {
        let text = EnterpriseRouteHandover.acknowledgement(plan)
        let declared = EnterpriseTimeDeclaration(occurredAt: "2026-12-15T10:20:30Z", entryZone: "UTC", deviceOffsetSeconds: 0)
        let sealed = try EnterpriseOperationBuilder.recordTripEvent(
            envelope: EnterpriseEnvelope(partition: held.partition, membershipId: member, enrollmentId: device, operationId: operation,
                                         declared: declared),
            eventId: operation, tripId: tripId, type: "NOTE", text: text, startOperationId: nil
        )
        var item = EnterpriseQueueItem(operation: sealed, kind: .tripEvent, summary: "", createdAtMillis: 2)
        item.status = status
        held.queue.append(item)
        try held.trips[0].recordEvent(EnterpriseTripEventFact(operationId: operation, eventId: operation, type: .note, text: text,
                                                             declaredAtMillis: 2))
    }

    func testATripInProgressKeepsItsPlanUntilTheDriverAcceptsTheNewOne() throws {
        var held = try company()
        let first = try revision(1)
        let second = try revision(2, label: "Filial nova")
        XCTAssertNil(held.routeHandover(tripId: tripId, incoming: nil))
        XCTAssertEqual(held.routeHandover(tripId: tripId, incoming: first), EnterpriseRouteHandover(active: first, pending: nil))

        held.keepRoutePlan(first, tripId: tripId)
        XCTAssertEqual(held.routeHandover(tripId: tripId, incoming: first), EnterpriseRouteHandover(active: first, pending: nil))
        XCTAssertEqual(held.routeHandover(tripId: tripId, incoming: second), EnterpriseRouteHandover(active: first, pending: second))
        XCTAssertEqual(held.routeHandover(tripId: tripId, incoming: nil), EnterpriseRouteHandover(active: first, pending: nil))

        // A refused note and the note of another revision accept nothing.
        try accept(second, in: &held, .rejected, operation: "7b0e2a54-0000-4000-8000-000000000211")
        try accept(first, in: &held, .pending, operation: "7b0e2a54-0000-4000-8000-000000000212")
        XCTAssertEqual(held.routeHandover(tripId: tripId, incoming: second)?.active, first)
        try accept(second, in: &held, .pending, operation: "7b0e2a54-0000-4000-8000-000000000213")
        XCTAssertEqual(held.routeHandover(tripId: tripId, incoming: second), EnterpriseRouteHandover(active: second, pending: nil))

        // A late answer with the older revision does not bring it back, and a third one waits again.
        held.keepRoutePlan(second, tripId: tripId)
        XCTAssertEqual(held.routeHandover(tripId: tripId, incoming: first), EnterpriseRouteHandover(active: second, pending: nil))
        XCTAssertEqual(held.routeHandover(tripId: tripId, incoming: try revision(3))?.pending?.revision, 3)
        XCTAssertFalse("\(String(describing: held.routeHandover(tripId: tripId, incoming: first)))".contains("Filial"))
    }

    func testTheKeptPlanSurvivesARestartAndLeavesWithTheTrip() throws {
        var held = try company()
        let first = try revision(1)
        held.keepRoutePlan(first, tripId: tripId)
        let reopened = try JSONDecoder().decode(EnterprisePartitionSnapshot.self, from: JSONEncoder().encode(held))
        XCTAssertEqual(reopened, held)
        XCTAssertEqual(reopened.routeHandover(tripId: tripId, incoming: try revision(2))?.active, first)

        // A copy written before the plan was kept still opens.
        let old = try JSONEncoder().encode(company())
        XCTAssertFalse(String(decoding: old, as: UTF8.self).contains("routePlan"))
        XCTAssertNil(try JSONDecoder().decode(EnterprisePartitionSnapshot.self, from: old).trips.first?.routePlan)

        XCTAssertNil(held.routeHandover(tripId: missionId, incoming: first), "another trip never takes this plan")
        var cancelled = held
        try cancelled.trips[0].recordTransition(.pause, operationId: device, declaredAtMillis: 2)
        XCTAssertEqual(cancelled.trips[0].routePlan, first, "a pause keeps the plan")
        try cancelled.trips[0].recordTransition(.cancel, operationId: account, declaredAtMillis: 3)
        XCTAssertNil(cancelled.trips[0].routePlan, "the plan leaves with a cancelled trip")
        held.trips[0].recordFinish(operationId: device, declaredAtMillis: 2)
        XCTAssertNil(held.trips[0].routePlan, "the plan leaves with a finished trip")
        for var closed in [cancelled, held] {
            XCTAssertNil(closed.routeHandover(tripId: tripId, incoming: first))
            closed.keepRoutePlan(first, tripId: tripId)
            XCTAssertNil(closed.trips[0].routePlan)
        }
    }

    func testAPlanOfTheTripWaitsBehindTheOneOfItsOwnMission() throws {
        let mission = try plan()
        let own = try revision(1)
        var held = try company(mission: missionId)
        held.keepRoutePlan(mission, tripId: tripId)
        XCTAssertEqual(held.routeHandover(tripId: tripId, incoming: own), EnterpriseRouteHandover(active: mission, pending: own))
        held.keepRoutePlan(own, tripId: tripId)
        XCTAssertEqual(held.routeHandover(tripId: tripId, incoming: mission), EnterpriseRouteHandover(active: own, pending: nil))

        // Without the link to that mission the kept plan belongs to something else.
        var other = try company(mission: nil)
        other.keepRoutePlan(mission, tripId: tripId)
        XCTAssertEqual(other.routeHandover(tripId: tripId, incoming: own), EnterpriseRouteHandover(active: own, pending: nil))
    }

    func testOnlyTheNoteOfTheAppNamesAnAcceptedRevision() throws {
        XCTAssertEqual(EnterpriseRouteHandover.acknowledgement(try revision(7)), "ROUTE/\(ownPlan)/7/ACK")
        XCTAssertEqual(EnterpriseRouteHandover.acknowledgedRevision("ROUTE/\(ownPlan)/7/ACK"), 7)
        for text in ["ROUTE/\(ownPlan)/0/ACK", "ROUTE/\(ownPlan)/07/ACK", "ROUTE/\(ownPlan)/7/ACK/", "ROUTE/plan/7/ACK",
                     "ROUTE/\(ownPlan)/7/SKIP/2/MANUAL", "STOP/\(ownPlan)/7/ACK", "ROUTE/\(ownPlan)/-1/ACK", "Rota 7", ""] {
            XCTAssertNil(EnterpriseRouteHandover.acknowledgedRevision(text), text)
        }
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
