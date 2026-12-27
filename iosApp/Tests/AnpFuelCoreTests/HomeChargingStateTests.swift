import Foundation
import XCTest
@testable import AnpFuelCore

/// B-BR-ROAD-10 screen behavior. Mirrors Android `HomeChargingViewModelTest`.
final class HomeChargingStateTests: XCTestCase {
    private let pt = Locale(identifier: "pt_BR")
    private let copel = EnergyDistributor(
        id: "copel", name: "Copel-DIS", cnpj: nil, kwhE4: 6_750, validFrom: "2026-06-24", validTo: "2027-06-23", act: nil
    )
    private let light = EnergyDistributor(
        id: "elea", name: "Eletrobrás Acre", cnpj: nil, kwhE4: 7_100, validFrom: nil, validTo: nil, act: nil
    )
    private var table: DatedReference<HomeEnergyReference> {
        DatedReference(
            value: HomeEnergyReference(flag: EnergyFlag(name: "Amarela", month: "2026-12", surchargeE4: 189), distributors: [copel, light]),
            checkedAt: Date(timeIntervalSince1970: 1)
        )
    }

    func testNothingIsPricedUntilThePersonChooses() {
        var state = HomeChargingState(choice: HomeEnergyChoice(), locale: pt)
        XCTAssertTrue(state.loading)
        state.show(table)
        XCTAssertFalse(state.loading)
        XCTAssertNil(state.price)
        XCTAssertNil(state.distributor)

        state.pick("copel")
        XCTAssertEqual(state.choice, HomeEnergyChoice(distributorId: "copel"))
        XCTAssertEqual(state.distributor, copel)
        XCTAssertEqual(state.price, .reference(e4: 6_939, distributor: copel, flag: table.value.flag))
    }

    func testTheBillWinsSurvivesAnUnfinishedNumberAndLeavesWhenCleared() {
        var state = HomeChargingState(choice: HomeEnergyChoice(distributorId: "copel", billE4: 9_500), locale: pt)
        state.show(table)
        XCTAssertEqual(state.billInput, "0,95")
        XCTAssertEqual(state.price, .bill(e4: 9_500))

        state.type("1,")
        XCTAssertTrue(state.billInvalid)
        XCTAssertEqual(state.choice.billE4, 9_500)

        state.type("1,02")
        XCTAssertFalse(state.billInvalid)
        XCTAssertEqual(state.price, .bill(e4: 10_200))

        state.type(" ")
        XCTAssertFalse(state.billInvalid)
        XCTAssertNil(state.choice.billE4)
        XCTAssertEqual(state.price?.e4, 6_939)
    }

    func testWithoutTheTableTheBillStillWorks() {
        var state = HomeChargingState(choice: HomeEnergyChoice(distributorId: "copel"), locale: pt)
        state.show(nil)
        XCTAssertFalse(state.loading)
        XCTAssertNil(state.reference)
        XCTAssertNil(state.price)
        state.type("0,95")
        XCTAssertEqual(state.price, .bill(e4: 9_500))
    }

    /// A failed read keeps the copy already on the screen.
    func testANewerTableReplacesTheLocalOneAndNoAnswerKeepsIt() {
        var state = HomeChargingState(choice: HomeEnergyChoice(), locale: pt)
        state.show(table)
        state.show(nil)
        XCTAssertEqual(state.reference, table)
        let newer = DatedReference(value: table.value, checkedAt: Date(timeIntervalSince1970: 2))
        state.show(newer)
        XCTAssertEqual(state.reference, newer)
    }

    func testWritesTheSavedBillWithTwoToFourDecimals() {
        for (bill, text) in [(9_500, "0,95"), (10_250, "1,025"), (8_906, "0,8906"), (100_000, "10,00"), (1, "0,0001")] {
            let state = HomeChargingState(choice: HomeEnergyChoice(billE4: bill), locale: pt)
            XCTAssertEqual(state.billInput, text)
            XCTAssertEqual(HomeChargingRule.parseBill(text), bill)
        }
        XCTAssertEqual(HomeChargingState(choice: HomeEnergyChoice(billE4: 9_500), locale: Locale(identifier: "en_US")).billInput, "0.95")
    }

    func testFindsADistributorWithoutAccentsOrHyphens() {
        var state = HomeChargingState(choice: HomeEnergyChoice(), locale: pt)
        XCTAssertEqual(state.distributors(matching: ""), [])
        state.show(table)
        XCTAssertEqual(state.distributors(matching: " "), [copel, light])
        XCTAssertEqual(state.distributors(matching: "eletrobras"), [light])
        XCTAssertEqual(state.distributors(matching: "copel dis"), [copel])
        XCTAssertEqual(state.distributors(matching: "xyz"), [])
    }

    func testAnEndedTariffIsToldAfterItsLastDay() {
        XCTAssertFalse(copel.hasEnded(today: "2027-06-23"))
        XCTAssertTrue(copel.hasEnded(today: "2027-06-24"))
        XCTAssertFalse(light.hasEnded(today: "2027-06-24"))
    }

    /// B-BR-ROAD-10, with the days of Android's `HomeChargingRuleTest`.
    func testFromTheFifthDayOnTheFlagOfAnEarlierMonthIsLate() {
        let december = table.value.flag
        let late = ["2026-12-31", "2027-01-01", "2027-01-04", "2027-01-05", "2027-01-06", "2027-02-01"]
            .filter { HomeChargingRule.isLate(december, today: $0) }
        XCTAssertEqual(late, ["2027-01-05", "2027-01-06", "2027-02-01"])
        XCTAssertFalse(HomeChargingRule.isLate(december, today: "2026-11-30"))
    }

    func testWritesTheMonthOfTheFlagAsAndroid() {
        XCTAssertEqual(table.value.flag.monthLabel, "12/2026")
    }
}
