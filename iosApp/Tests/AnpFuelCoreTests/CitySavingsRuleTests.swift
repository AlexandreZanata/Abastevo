import XCTest
@testable import AnpFuelCore

/// B-BR-HOME-SAVINGS-01, with the cases of Android's `CitySavingsRuleTest`.
final class CitySavingsRuleTests: XCTestCase {
    func testSavingIsTheGapBetweenTheLowestAndTheAveragePriceOverFiftyLitres() {
        let saving = CitySavingsRule.saving([row(.gasolineRegular, 6_340, 5_490)])
        XCTAssertEqual(saving, CitySaving(
            product: .gasolineRegular, lowestMilli: 5_490, averageMilli: 6_340, litres: 50, amountMilli: 42_500
        ))
    }

    func testRegularGasolineLeadsAndAnotherLiquidFuelStandsIn() {
        let ethanol = row(.ethanol, 4_090, 3_490)
        let diesel = row(.dieselS10, 6_100, 5_900)
        let gasoline = row(.gasolineRegular, 6_340, 5_490)
        XCTAssertEqual(CitySavingsRule.saving([diesel, ethanol, gasoline])?.product, .gasolineRegular)
        XCTAssertEqual(CitySavingsRule.saving([diesel, ethanol])?.product, .ethanol)
        XCTAssertEqual(CitySavingsRule.saving([row(.gasolineRegular, 6_340, 5_490, stations: 4), ethanol])?.product, .ethanol)
    }

    func testAThinIncompleteFlatOrInconsistentSamplePromisesNothing() {
        let cases = [
            row(.gasolineRegular, 6_340, 5_490, stations: 4),
            row(.gasolineRegular, 6_340, 5_490, stations: nil),
            row(.gasolineRegular, 6_340, nil),
            row(.gasolineRegular, nil, 5_490),
            row(.gasolineRegular, 6_340, 6_340),
            row(.gasolineRegular, 6_340, 6_500),
            row(.gasolineRegular, 6_340, 0),
            row(.cng, 5_000, 4_000),
            row(.lpgP13, 110_000, 95_000),
        ]
        for item in cases { XCTAssertNil(CitySavingsRule.saving([item])) }
        XCTAssertNil(CitySavingsRule.saving([]))
    }

    func testEthanolParityComparesTheTwoAveragesWithTheSeventyPercentReference() {
        XCTAssertEqual(parity(4_090, 6_340), EthanolParity(ratioTenths: 645, position: .below))
        XCTAssertEqual(parity(4_200, 6_000), EthanolParity(ratioTenths: 700, position: .even))
        XCTAssertEqual(parity(4_500, 6_000), EthanolParity(ratioTenths: 750, position: .above))
    }

    func testTheWholePercentNeverCrossesTheReference() {
        XCTAssertEqual(EthanolParity(ratioTenths: 696, position: .below).wholePercent, 69)
        XCTAssertEqual(EthanolParity(ratioTenths: 645, position: .below).wholePercent, 65)
        XCTAssertEqual(EthanolParity(ratioTenths: 700, position: .even).wholePercent, 70)
        XCTAssertEqual(EthanolParity(ratioTenths: 704, position: .above).wholePercent, 71)
        XCTAssertEqual(EthanolParity(ratioTenths: 750, position: .above).wholePercent, 75)
    }

    func testParityNeedsBothAveragesWithTheMinimumSample() {
        let ethanol = row(.ethanol, 4_090, 3_490)
        let gasoline = row(.gasolineRegular, 6_340, 5_490)
        XCTAssertNil(CitySavingsRule.ethanolParity([ethanol]))
        XCTAssertNil(CitySavingsRule.ethanolParity([gasoline]))
        XCTAssertNil(CitySavingsRule.ethanolParity([ethanol, row(.gasolineRegular, 6_340, 5_490, stations: 4)]))
        XCTAssertNil(CitySavingsRule.ethanolParity([ethanol, row(.gasolineRegular, 0, 0)]))
        XCTAssertNil(CitySavingsRule.ethanolParity([row(.ethanol, nil, nil), gasoline]))
    }

    private func parity(_ ethanol: Int64, _ gasoline: Int64) -> EthanolParity? {
        CitySavingsRule.ethanolParity([row(.ethanol, ethanol, ethanol), row(.gasolineRegular, gasoline, gasoline)])
    }

    private func row(_ product: FuelProduct, _ average: Int64?, _ minimum: Int64?, stations: Int? = 210) -> AnpMunicipalityAverage {
        AnpMunicipalityAverage(
            state: .SP, municipality: "SAO PAULO", product: product, stationCount: stations, unit: nil,
            averageMilli: average, minimumMilli: minimum, maximumMilli: nil
        )
    }
}
