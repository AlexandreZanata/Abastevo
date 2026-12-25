import Foundation
import XCTest
@testable import AnpFuelCore

final class PremiumPresentationTests: XCTestCase {
    private func status(_ state: String, until: String? = nil, tiers: String = "[]", capabilities: String = #"["vehicles.multiple"]"#) throws -> PremiumStatusWire {
        let end = until.map { "\"\($0)\"" } ?? "null"
        let body = """
        {"policy_version":1,"state":"\(state)","reason":"","capabilities":\(capabilities),"valid_until":\(end),
        "retained_data_access":true,"payments_configured":false,"tiers":\(tiers)}
        """
        return try PremiumStoreBilling.decoder().decode(PremiumStatusWire.self, from: Data(body.utf8))
    }

    func testThePlanTakesItsNameFromTheStorePeriod() {
        XCTAssertEqual(PremiumPlanPeriod(.week, 1), .week)
        XCTAssertEqual(PremiumPlanPeriod(.day, 7), .week)
        XCTAssertEqual(PremiumPlanPeriod(.month, 1), .month)
        XCTAssertEqual(PremiumPlanPeriod(.month, 6), .months(6))
        XCTAssertEqual(PremiumPlanPeriod(.year, 1), .year)
        XCTAssertEqual(PremiumPlanPeriod(.month, 12), .months(12))
        for other in [PremiumPlanPeriod(.day, 3), PremiumPlanPeriod(.week, 2), PremiumPlanPeriod(.year, 2), PremiumPlanPeriod(.month, 0)] {
            XCTAssertEqual(other, .other)
        }
    }

    func testOnlyAdjacentPlansWithTheSameTrialShareACard() {
        let plans = [("a", true), ("b", true), ("c", false), ("d", true)]
        let groups = PremiumPlanPeriod.offerGroups(plans) { $0.1 }
        XCTAssertEqual(groups.map { $0.map(\.0) }, [["a", "b"], ["c"], ["d"]])
        XCTAssertTrue(PremiumPlanPeriod.offerGroups([(String, Bool)]()) { $0.1 }.isEmpty)
    }

    func testTheAccessDateIsShownOnlyWhilePaidAccessLasts() throws {
        let end = "2027-01-10T12:00:00Z"
        let play = #"[{"tier":"premium","source":"play","valid_until":"\#(end)"}]"#
        for state in ["ACTIVE", "CANCELED", "GRACE"] {
            XCTAssertEqual(try status(state, until: end, tiers: play).shownAccessEnd, end, state)
        }
        for state in ["NONE", "PENDING", "HOLD", "PAUSED", "EXPIRED", "REVOKED", "NEW"] {
            XCTAssertNil(try status(state, until: end, tiers: play).shownAccessEnd, state)
        }
        XCTAssertNil(try status("ACTIVE", tiers: play).shownAccessEnd)
    }

    func testAccessEarnedWithAdsShowsOnlyItsOwnDate() throws {
        let end = "2027-01-10T12:00:00Z"
        let ads = try status("ACTIVE", until: end, tiers: #"[{"tier":"premium","source":"ads","valid_until":"\#(end)"}]"#)
        XCTAssertNil(ads.shownAccessEnd)
        XCTAssertEqual(ads.adEarnedUntil, end)
        XCTAssertNil(try status("NONE").adEarnedUntil)
        // Time of Abastevo Coins has no line of its own, so the access date tells its end (B-BR-COIN-16).
        let coins = #"{"tier":"premium","source":"coins","valid_until":"\#(end)"}"#
        XCTAssertEqual(try status("ACTIVE", until: end, tiers: "[\(coins)]").shownAccessEnd, end)
        XCTAssertNil(try status("ACTIVE", until: end, tiers: "[\(coins)]").adEarnedUntil)
        XCTAssertFalse(try status("ACTIVE", until: end, tiers: "[\(coins)]").isActiveElsewhere)
    }

    func testOnlyAccessFromAnotherStoreIsActiveElsewhere() throws {
        func active(_ sources: [String]) throws -> Bool {
            let tiers = sources.map { #"{"tier":"premium","source":"\#($0)"}"# }.joined(separator: ",")
            return try status("ACTIVE", tiers: "[\(tiers)]").isActiveElsewhere
        }
        XCTAssertTrue(try active(["play"]))
        XCTAssertTrue(try active(["web", "ads"]))
        XCTAssertFalse(try active(["app_store", "web"]))
        XCTAssertFalse(try active(["ads"]))
        XCTAssertFalse(try active([]))
        XCTAssertFalse(try status("NONE", capabilities: "[]").isActiveElsewhere)
    }

    func testKeptRecordsAreExplainedOnlyWithoutActivePremium() throws {
        XCTAssertFalse(try status("ACTIVE").explainsKeptRecords)
        XCTAssertTrue(try status("EXPIRED").explainsKeptRecords)
        XCTAssertTrue(try status("NONE").explainsKeptRecords)
    }

    func testOnlyBenefitsThisAppDeliversAreListed() throws {
        let active = try status("ACTIVE", capabilities: #"["professional.report","cloud.sync","vehicles.multiple","alerts.advanced","professional.write"]"#)
        XCTAssertEqual(active.listedBenefits, [.vehicles, .radar, .targets, .reports, .calculator])
        XCTAssertEqual(try status("ACTIVE", capabilities: #"["professional.report"]"#).listedBenefits, [.reports, .calculator])
        XCTAssertEqual(try status("ACTIVE", capabilities: #"["alerts.advanced"]"#).listedBenefits, [.radar, .targets])
        XCTAssertEqual(try status("NONE", capabilities: "[]").listedBenefits, [])
    }
}
