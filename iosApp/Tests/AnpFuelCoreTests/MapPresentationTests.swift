import XCTest
@testable import AnpFuelCore

/// The display rules the map shares with Android (`StationTextTest`, `StationPanel`, `MapRouteOverlay`).
final class MapPresentationTests: XCTestCase {
    func testRegistryNamesBecomeTitleCaseWithLowerCaseConnectors() {
        XCTAssertEqual(StationText.display("AUTO POSTO ALTO DA ACLIMACAO LTDA"), "Auto Posto Alto da Aclimacao Ltda")
        XCTAssertEqual(StationText.display("REDE PETROGAS COMERCIO DE COMBUSTIVEIS LTDA"), "Rede Petrogas Comercio de Combustiveis Ltda")
        XCTAssertEqual(StationText.display("POSTO E CONVENIÊNCIA SÃO JOÃO"), "Posto e Conveniência São João")
        XCTAssertEqual(StationText.display("A PÉROLA DO SUL"), "A Pérola do Sul")
    }

    func testAcronymsStatesNumeralsAndUnitLettersStayAsGiven() {
        XCTAssertEqual(StationText.display("AVENIDA ACLIMACAO, 11 – ACLIMACAO, SAO PAULO/SP"), "Avenida Aclimacao, 11 – Aclimacao, Sao Paulo/SP")
        XCTAssertEqual(StationText.display("POSTO BR KM 10A S/A"), "Posto BR Km 10A S/A")
        XCTAssertEqual(StationText.display("AUTO POSTO PEDRO II ME"), "Auto Posto Pedro II ME")
        XCTAssertEqual(StationText.display("RODOVIA BR-163, KM 742"), "Rodovia BR-163, Km 742")
        XCTAssertEqual(StationText.display("AUTO-POSTO QUADRA B"), "Auto-Posto Quadra B")
    }

    func testTextThatAlreadyHasLowerCaseIsLeftAlone() {
        XCTAssertEqual(StationText.display("Posto da Vila — ipiranga"), "Posto da Vila — ipiranga")
        XCTAssertEqual(StationText.display("   "), "")
        XCTAssertEqual(StationText.display("123"), "123")
    }

    func testAddressesSplitIntoStreetAndLocalityAtTheDash() {
        XCTAssertEqual(StationText.address("AVENIDA ACLIMACAO, 11 – ACLIMACAO, SAO PAULO/SP"),
                       StationText.Address(street: "Avenida Aclimacao, 11", locality: "Aclimacao, Sao Paulo/SP"))
        XCTAssertEqual(StationText.address("RUA TREZE DE MAIO, 260 - CENTRO, CURITIBA/PR"),
                       StationText.Address(street: "Rua Treze de Maio, 260", locality: "Centro, Curitiba/PR"))
        XCTAssertEqual(StationText.address("RODOVIA BR-163, KM 742"),
                       StationText.Address(street: "Rodovia BR-163, Km 742", locality: nil))
        XCTAssertNil(StationText.address(" "))
    }

    func testClearingBothServicesShowsBoth() {
        XCTAssertTrue(MapServiceChoice(fuel: false, charging: false).showsFuel)
        XCTAssertTrue(MapServiceChoice(fuel: false, charging: false).showsCharging)
        XCTAssertFalse(MapServiceChoice(fuel: false, charging: true).showsFuel)
        XCTAssertFalse(MapServiceChoice(fuel: true, charging: false).showsCharging)
    }

    func testPanelLeavesAPinInViewAndGrowsWhenExpanded() {
        XCTAssertEqual(MapPanelLayout.limit(height: 800, expanded: false, compact: false, routable: true), 480, accuracy: 0.01)
        XCTAssertEqual(MapPanelLayout.limit(height: 800, expanded: false, compact: true, routable: true), 544, accuracy: 0.01)
        XCTAssertEqual(MapPanelLayout.limit(height: 800, expanded: true, compact: false, routable: true), 624, accuracy: 0.01)
        // A short window keeps 96 points of map, but never cuts the panel below its own minimum.
        XCTAssertEqual(MapPanelLayout.limit(height: 380, expanded: true, compact: true, routable: true), 284, accuracy: 0.01)
        XCTAssertEqual(MapPanelLayout.limit(height: 240, expanded: true, compact: true, routable: true), 176, accuracy: 0.01)
        XCTAssertEqual(MapPanelLayout.limit(height: 380, expanded: true, compact: true, routable: false), 296.4, accuracy: 0.01)
    }

    func testOneRoutableMatchOpensItsRouteAndSeveralAskForAChoice() {
        XCTAssertEqual(MapSearchPolicy.outcome(matches: [true], places: 0), .route)
        XCTAssertEqual(MapSearchPolicy.outcome(matches: [false], places: 0), .choose)
        XCTAssertEqual(MapSearchPolicy.outcome(matches: [true, true], places: 0), .choose)
        XCTAssertEqual(MapSearchPolicy.outcome(matches: [], places: 3), .choose)
        XCTAssertEqual(MapSearchPolicy.outcome(matches: [], places: 0), .empty)
    }

    func testTurnFollowsTheAngleBetweenTwoStretches() {
        let start = EvRoutePoint(latitude: -15.60, longitude: -56.10)
        let corner = EvRoutePoint(latitude: -15.60, longitude: -56.09)
        let east = [start, corner]
        func turn(_ latitude: Double, _ longitude: Double) -> NavigationTurn? {
            NavigationTurn.between(east, [corner, EvRoutePoint(latitude: latitude, longitude: longitude)])
        }
        XCTAssertEqual(turn(-15.59, -56.09), .left)
        XCTAssertEqual(turn(-15.61, -56.09), .right)
        XCTAssertEqual(turn(-15.60, -56.08), .straight)
        XCTAssertEqual(turn(-15.60, -56.10), .uTurn)
        XCTAssertNil(NavigationTurn.between([start], [corner, start]))
        XCTAssertNil(NavigationTurn.between(east, [corner, corner]))
    }

    func testDraftPutsAPointInTheChosenPlaceAndReordersStops() {
        let a = EvRoutePoint(latitude: -10, longitude: -50, label: "A")
        let b = EvRoutePoint(latitude: -11, longitude: -51, label: "B")
        let c = EvRoutePoint(latitude: -12, longitude: -52, label: "C")
        var draft = RouteDraft()
        XCTAssertFalse(draft.canPreview)
        XCTAssertEqual(draft.slot, .destination)
        draft.put(a)
        XCTAssertTrue(draft.canPreview)
        draft.slot = .stop
        draft.put(b)
        draft.put(c)
        XCTAssertEqual(draft.stops.map(\.label), ["B", "C"])
        draft.moveStop(1, by: -1)
        XCTAssertEqual(draft.stops.map(\.label), ["C", "B"])
        draft.moveStop(1, by: 1)
        XCTAssertEqual(draft.stops.map(\.label), ["C", "B"])
        draft.removeStop(0)
        XCTAssertEqual(draft.stops.map(\.label), ["B"])
        draft.slot = .origin
        draft.put(a)
        XCTAssertFalse(draft.canPreview, "The start and the end cannot be the same point")
        draft.origin = nil
        XCTAssertTrue(draft.canPreview)
    }

    func testDraftKeepsTheStopLimit() {
        var draft = RouteDraft(maximumStops: 1)
        draft.slot = .stop
        draft.put(EvRoutePoint(latitude: -10, longitude: -50, label: "A"))
        XCTAssertFalse(draft.canAddStop)
        draft.put(EvRoutePoint(latitude: -11, longitude: -51, label: "B"))
        XCTAssertEqual(draft.stops.map(\.label), ["A"])
    }

    func testChargingPanelShowsAKnownPriceOfTheUsualConditionFirst() throws {
        func row(_ number: Int, _ connector: String, _ condition: String, _ price: Int?) -> [String: Any] {
            var row: [String: Any] = [
                "id": "00000000-0000-4000-8000-00000000000\(number)", "connector_code": connector, "condition": condition,
                "observed_day": "2026-12-01", "helpful": 0, "not_helpful": 0,
            ]
            row["price_milli_brl_per_kwh"] = price
            return row
        }
        let data = try JSONSerialization.data(withJSONObject: ["items": [
            row(1, "CCS2", "STANDARD", nil), row(2, "CCS2", "UNKNOWN", 1_100), row(3, "UNKNOWN", "STANDARD", 1_200),
            row(4, "CCS2", "OFF_PEAK", 1_890), row(5, "TYPE2", "STANDARD", 2_100), row(6, "TYPE2", "STANDARD", 2_000),
        ]])
        let reports = try ChargingReport.decode(data, owned: false)
        XCTAssertEqual(MapChargingPrice.best(reports, connector: nil)?.priceMilliBrlPerKwh, 2_100)
        XCTAssertEqual(MapChargingPrice.best(reports, connector: .ccs2)?.priceMilliBrlPerKwh, 1_890)
        XCTAssertNil(MapChargingPrice.best(reports, connector: .chademo))
    }
}
