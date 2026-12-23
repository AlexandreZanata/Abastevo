import Foundation
import XCTest
@testable import AnpFuelCore

/// The cases of Android's `FuelBoardOcrTest.kt`, `BoardDecisionTest.kt` and `FuelBoardFramingTest.kt`: both apps must read the
/// same board the same way. Hand-written tokens only; no photo-derived data.
final class FuelBoardOcrTests: XCTestCase {
    private typealias Token = FuelBoardOcr.Token
    private typealias Row = FuelBoardOcr.Row
    private typealias Reading = FuelBoardOcr.Result

    private func box(_ text: String, _ x: Int, _ y: Int, _ width: Int = 100) -> Token {
        Token(text: text, left: x, top: y, right: x + width, bottom: y + 30)
    }

    private func t(_ text: String, _ left: Int, _ top: Int, _ right: Int, _ bottom: Int, _ angle: Double = 0) -> Token {
        Token(text: text, left: left, top: top, right: right, bottom: bottom, angle: angle)
    }

    private func read(_ tokens: [Token]) -> Reading { FuelBoardOcr.associate(tokens: tokens) }

    private func row(_ product: OcrFuelProduct, _ milli: Int64) -> Row { Row(product: product, amountMilli: milli) }

    private func view(_ rows: Row...) -> Reading { Reading(rows: rows, conditional: false, unresolved: false) }

    private func prices(_ result: Reading) -> [OcrFuelProduct: Int64] {
        Dictionary(result.rows.map { ($0.product, $0.amountMilli) }, uniquingKeysWith: { first, _ in first })
    }

    // MARK: Names

    func testRealBoardTypoKeepsTheEthanolConflictWithoutStealingAdditiveGasoline() {
        let result = read([
            t("Etanol", 404, 591, 466, 621), t("omom3.99", 388, 602, 678, 658), t("Efcnnol", 388, 674, 467, 700),
            t("Adtivado", 385, 701, 506, 734), t("Gasolina", 391, 762, 493, 790), t("Aditivada", 390, 795, 500, 824),
            t("4.11", 530, 680, 667, 750), t("|7.12", 532, 765, 671, 835),
        ])
        XCTAssertEqual(result.rows, [row(.gasolinePremium, 7120)])
        XCTAssertEqual(Set(result.orphans), [3990, 4110])
        XCTAssertEqual(result.conflictingProducts, [.ethanol])
    }

    func testLowConfidenceLabelWithholdsAConflictButNeverAssignsIt() {
        let uncertain = [box("EFCNNOL", 0, 80), box("ADTIVADO", 0, 105, 130), box("4,11", 200, 80)]
        let alone = read(uncertain)
        XCTAssertTrue(alone.rows.isEmpty)
        XCTAssertEqual(alone.orphans, [4110])
        let conflict = read([box("ETANOL", 0, 0), box("3,99", 200, 0)] + uncertain)
        XCTAssertTrue(conflict.rows.isEmpty)
        XCTAssertEqual(Set(conflict.orphans), [3990, 4110])
        XCTAssertEqual(conflict.conflictingProducts, [.ethanol])
        XCTAssertEqual(read([box("GASOLINA", 0, 0), box("6,98", 200, 0)] + uncertain).rows, [row(.gasolineRegular, 6980)])
    }

    func testSeparateIconAndDottedBrandFormOneHeading() {
        XCTAssertEqual(read([box("E", 0, 0, 25), box("GRİD", 50, 0, 80), box("4,34", 180, 0)]).rows, [row(.ethanol, 4340)])
    }

    func testBrandSublabelInheritsEthanol() {
        XCTAssertEqual(read([box("ETANOL", 0, 0), box("GRID", 20, 25, 60), box("4,32", 180, 0)]).rows, [row(.ethanol, 4320)])
    }

    func testSmallCaptionCannotOverrideTheAdditiveBrand() {
        let result = read([box("GGRiD", 0, 0, 140), t("GASOLINA", 5, 35, 65, 43), box("7,19", 180, 0)])
        XCTAssertEqual(result.rows, [row(.gasolinePremium, 7190)])
    }

    func testDistributorAndSpelledOutVariants() {
        let result = read([
            box("GRID", 0, 0), box("6,59", 200, 0), box("GAS NATURAL", 0, 50, 150), box("4,99", 200, 50),
            box("GASOLINA COMUN", 0, 100, 150), box("5,99", 200, 100), box("DISEL", 0, 150), box("6,15", 200, 150),
        ])
        XCTAssertEqual(prices(result), [.gasolinePremium: 6590, .cng: 4990, .gasolineRegular: 5990, .dieselS500: 6150])
        XCTAssertTrue(result.orphans.isEmpty)
    }

    func testUnqualifiedPremiumBrandsStayManual() {
        let result = read([
            box("PREMIUM", 0, 0, 150), box("7,99", 200, 0), box("RACING", 0, 50), box("9,19", 200, 50),
            box("OCTAPRO", 0, 100), box("8,19", 200, 100),
        ])
        XCTAssertTrue(result.rows.isEmpty)
        XCTAssertEqual(result.orphans, [7990, 9190, 8190])
        XCTAssertTrue(result.unresolved)
    }

    func testPremiumGasolineHasItsOwnGrade() {
        for label in ["GASOLINA PREMIUM", "Gasolina Podium", "PODIUM", "G podium", "PETROBRAS PODIUM", "GASOLINA PREMIUM ADITIVADA",
                      "GASOLINA OCTAPRO", "GASOLINA V-POWER RACING"] {
            XCTAssertEqual(read([box(label, 0, 0, 180), box("9,19", 220, 0)]).rows, [row(.gasolinePremiumGrade, 9190)], label)
        }
        for label in ["PREMIUM", "RACING", "OCTAPRO", "GASOLINA DIESEL PODIUM", "DIESEL PODIUM", "D PODIUM"] {
            let result = read([box(label, 0, 0, 180), box("9,19", 220, 0)])
            XCTAssertTrue(result.rows.isEmpty, label)
            XCTAssertEqual(result.orphans, [9190], label)
        }
    }

    func testPremiumBrandsNeverTurnDieselIntoGasoline() {
        XCTAssertEqual(read([box("DIESEL S10 PODIUM", 0, 0, 180), box("7,19", 220, 0)]).rows, [row(.dieselS10, 7190)])
        XCTAssertTrue(read([box("DIESEL PREMIUM", 0, 0, 180), box("7,19", 220, 0)]).rows.isEmpty)
    }

    func testPremiumCaptionJoinsOnlyItsImmediateHeading() {
        let near = read([box("GASOLINA", 0, 0, 160), box("PODIUM", 0, 24, 160), box("9,19", 220, 0)])
        XCTAssertEqual(near.rows, [row(.gasolinePremiumGrade, 9190)])
        let distant = read([box("GASOLINA COMUM", 0, 0, 180), box("5,99", 220, 0), box("PODIUM", 0, 70, 160), box("9,19", 220, 70)])
        XCTAssertEqual(distant.rows, [row(.gasolineRegular, 5990), row(.gasolinePremiumGrade, 9190)])
    }

    func testMixedGasolineBoardKeepsThreeProducts() {
        let result = read([
            box("GASOLINA COMUM", 0, 0, 180), box("5,99", 220, 0), box("GASOLINA ADITIVADA", 0, 70, 180), box("6,19", 220, 70),
            box("GASOLINA PODIUM", 0, 140, 180), box("9,19", 220, 140),
        ])
        XCTAssertEqual(prices(result), [.gasolineRegular: 5990, .gasolinePremium: 6190, .gasolinePremiumGrade: 9190])
        let conflict = read([
            box("GASOLINA PREMIUM", 0, 0, 180), box("9,19", 220, 0), box("GASOLINA PODIUM", 0, 70, 180), box("9,39", 220, 70),
        ])
        XCTAssertTrue(conflict.rows.isEmpty)
        XCTAssertTrue(conflict.conflictingProducts.contains(.gasolinePremiumGrade))
    }

    func testPremiumElementsOverrideTheirEnclosingName() {
        let result = read([
            box("GASOLINA PODIUM 9,19", 0, 0, 300), box("GASOLINA", 0, 0, 100), box("PODIUM", 110, 0, 85), box("9,19", 220, 0),
        ])
        XCTAssertEqual(result.rows, [row(.gasolinePremiumGrade, 9190)])
    }

    func testPodiumLogoIsOneGasolineAndNeverADieselRow() {
        for logo in ["podium", "podi\u{00FC}m", "podiumi", "podiu\u{0159}i"] {
            let icon = read([box("G", 0, 0, 25), box(logo, 50, 0, 80), box("9,40", 180, 0)])
            XCTAssertEqual(icon.rows, [row(.gasolinePremiumGrade, 9400)], logo)
        }
        let headings = [
            [box("D", 0, 0, 25), box("podium", 50, 0, 80)], [box("DIESEL", 0, 0, 60), box("podium", 70, 0, 80)],
            [box("DIESEL podium", 0, 0, 150), box("DIESEL", 0, 0, 60), box("podium", 70, 0, 80)],
        ]
        for heading in headings {
            let diesel = read(heading + [box("7,19", 180, 0)])
            XCTAssertFalse(diesel.rows.contains { $0.product == .gasolinePremiumGrade }, "\(heading)")
        }
    }

    func testMisspelledFuelWordsAreRestoredAndOrdinaryWordsAreNot() {
        let repaired = ["Gcsoling": "GASOLINA", "Etandl": "ETANOL", "GOMUM": "COMUM", "Adltivado": "ADITIVADO", "GrRiD": "GRID",
                        "podiutiñ": "PODIUM"]
        for (seen, word) in repaired { XCTAssertEqual(FuelBoardOcr.repairLabelWords(seen), word, seen) }
        for word in ["DOURADO", "GANHA", "CLARO", "LOCAL", "GRANDE", "TOTAL", "S10", "S500", "6,59", "Shell", "Sorriso"] {
            XCTAssertEqual(FuelBoardOcr.repairLabelWords(word), word)
        }
        let board = read([box("Gcsoling", 0, 0), box("6,54", 200, 0), box("Etandl", 0, 60), box("4,29", 200, 60)])
        XCTAssertEqual(prices(board), [.gasolineRegular: 6540, .ethanol: 4290])
    }

    func testMasculineAdditiveCaptionNeverBecomesGasoline() {
        let alone = read([box("ADITIVADO", 0, 0, 130), box("4,11", 200, 0)])
        XCTAssertTrue(alone.rows.isEmpty)
        XCTAssertEqual(alone.orphans, [4110])
        let diesel = read([box("DIESEL S10", 0, 0, 130), box("ADITIVADO", 0, 32, 130), box("7,57", 200, 10)])
        XCTAssertEqual(diesel.rows, [row(.dieselS10, 7570)])
    }

    func testUnrecognizedLabelKeepsTheValueForManualChoice() {
        let result = read([box("LUBRIFICANTE XPTO", 0, 0, 150), box("6,15", 200, 0)])
        XCTAssertTrue(result.rows.isEmpty)
        XCTAssertEqual(result.orphans, [6150])
        XCTAssertTrue(result.unresolved)
    }

    // MARK: Diesel

    func testInlineDieselSpecificationNeverJoinsThePrice() {
        XCTAssertEqual(read([box("D DIESELS10 7,75", 0, 0, 350)]).rows, [row(.dieselS10, 7750)])
        XCTAssertEqual(read([box("DIESELS107,59", 0, 0, 300)]).rows, [row(.dieselS10, 7590)])
    }

    func testMultilineDieselSpecAndCaptionKeepS10() {
        let result = read([
            box("I Diesel", 0, 0, 100), t("Diesel", 50, 0, 100, 30), box("S10", 45, 32, 35), box("ADITIVADO", 45, 60, 70),
            t("6,83", 180, 0, 280, 80),
        ])
        XCTAssertEqual(result.rows, [row(.dieselS10, 6830)])
    }

    func testUnknownDieselSpecificationsNeverDefaultToS500() {
        for spec in ["S50", "S5", "S100", "S-50", "S1", "S5O", "SO1"] {
            let result = read([box("DIESEL \(spec)", 0, 0, 150), box("7,40", 200, 0)])
            XCTAssertTrue(result.rows.isEmpty, spec)
            XCTAssertEqual(result.orphans, [7400], spec)
            XCTAssertTrue(result.unresolved, spec)
        }
    }

    func testLookAlikesInsideADieselSpecification() {
        let specs: [(String, OcrFuelProduct)] = [
            ("S1O", .dieselS10), ("SIO", .dieselS10), ("S-1O", .dieselS10), ("S5OO", .dieselS500), ("S50O", .dieselS500),
        ]
        for (spec, fuel) in specs {
            XCTAssertEqual(read([box("DIESEL \(spec)", 0, 0, 150), box("7,40", 200, 0)]).rows, [row(fuel, 7400)], spec)
        }
        XCTAssertEqual(read([box("DIESELSIO", 0, 0, 150), box("7,40", 200, 0)]).rows, [row(.dieselS10, 7400)])
        XCTAssertTrue(read([box("PATIO SIO", 0, 0, 150), box("7,40", 200, 0)]).rows.isEmpty)
    }

    func testBareAndCommonDieselAreS500() {
        let bare = read([box("DIESEL S500", 0, 0), box("0.00", 150, 0), box("DIESEL", 0, 80), box("7.98", 150, 80)])
        XCTAssertEqual(prices(bare), [.dieselS500: 7980])
        let common = read([box("DIESEL COMUM", 0, 0, 150), box("6,15", 200, 0)])
        XCTAssertEqual(prices(common), [.dieselS500: 6150])
        XCTAssertTrue(common.orphans.isEmpty)
    }

    // MARK: Numbers

    func testTotalAndVolumeExcludeTheirNumericChildren() {
        let result = read([
            box("TOTAL R$ 549,60", 0, 0, 350), box("549,60", 220, 0, 100), box("VOLUME 74,270 LITROS", 0, 80, 400),
            box("74,270", 200, 80, 100),
        ])
        XCTAssertTrue(result.rows.isEmpty && result.orphans.isEmpty)
    }

    func testYearsAndAddressNumbersNeverBecomePrices() {
        let result = read([box("11 DE JULHO DE 2025", 0, 0, 200), box("20 RUA 8", 0, 50, 150)])
        XCTAssertTrue(result.rows.isEmpty && result.orphans.isEmpty)
    }

    func testASoldOutDisplayKeepsItsNameFromTheNextRow() {
        let result = read([box("DIESEL S500", 0, 0, 150), box("0,00", 200, 0), box("7,65", 200, 45)])
        XCTAssertTrue(result.rows.isEmpty)
        XCTAssertEqual(result.orphans, [7650])
    }

    func testAGluedRowIconKeepsItsDigits() {
        let result = read([box("Etanol", 120, 10, 60), t("E4,64", 0, 0, 300, 60), box("Gasolina", 120, 110, 80), t("G7.07", 0, 100, 300, 160)])
        XCTAssertEqual(prices(result), [.ethanol: 4640, .gasolineRegular: 7070])
    }

    func testStrayMarksAndASplitLastDigit() {
        XCTAssertEqual(read([box("GASOLINA", 0, 0), box("|7,0 4", 200, 0)]).rows, [row(.gasolineRegular, 7040)])
    }

    func testSeparateIntegerAndFractionRecoverEveryRow() {
        let result = read([
            box("ETANOL", 0, 0), box("4. 44", 150, 0, 130), box("GASOLINA", 0, 60), box("6.", 150, 60, 25), box("91", 195, 60, 45),
            box("DIESEL", 0, 120), box("6", 150, 120, 25), box("35", 195, 120, 45),
            box("DIESEL S10", 0, 180), box("6", 150, 180, 25), box("45", 195, 180, 45),
        ])
        XCTAssertEqual(prices(result), [.ethanol: 4440, .gasolineRegular: 6910, .dieselS500: 6350, .dieselS10: 6450])
        XCTAssertFalse(result.unresolved)
        XCTAssertTrue(result.orphans.isEmpty)
    }

    func testSplitFragmentsNeedOneNearbyLabeledPartner() {
        let name = box("GASOLINA", 0, 0)
        let cases = [
            [box("6", 150, 0, 25), box("91", 195, 0, 45)],
            [name, box("6", 150, 0, 25), box("91", 195, 60, 45)],
            [name, box("6", 150, 0, 25), box("91", 400, 0, 45)],
            [name, box("6", 150, 0, 25), box("91", 195, 0, 10), box("35", 210, 0, 20)],
            [name, box("6", 150, 0, 25), t("91", 195, 10, 210, 20)],
            [name, box("0", 150, 0, 25), box("91", 195, 0, 45)],
            [name, box("6", 150, 0, 10), box("7", 165, 0, 10), box("91", 195, 0, 45)],
        ]
        for tokens in cases {
            let result = read(tokens)
            XCTAssertTrue(result.rows.isEmpty && result.orphans.isEmpty, "\(tokens)")
        }
    }

    func testCompletePriceTakesPrecedenceOverItsParts() {
        let complete = read([box("GASOLINA", 0, 0), box("6,920", 150, 0, 120), box("6", 150, 0, 25), box("91", 195, 0, 45)])
        XCTAssertEqual(complete.rows, [row(.gasolineRegular, 6920)])
        XCTAssertFalse(complete.unresolved)
        XCTAssertEqual(read([box("ETANOL", 0, 0), box("4,", 150, 0, 25), box("321", 195, 0, 55)]).rows, [row(.ethanol, 4321)])
    }

    func testPricesWithoutTheirSeparatorAreRecovered() {
        let result = read([box("ETANOL", 0, 0), box("4 35", 200, 0), box("GASOLINA", 0, 50), box("675", 200, 50)])
        XCTAssertEqual(prices(result), [.ethanol: 4350, .gasolineRegular: 6750])
    }

    // MARK: Geometry

    func testRowsKeepTheirVariantsWithoutChoosingTheMinimum() {
        let result = read([
            box("GASOLINA", 0, 0), box("6,59", 200, 0), box("ADITIVADA", 0, 50), box("6.74", 200, 50), box("ETANOL", 0, 100),
            box("4,32", 200, 100),
        ])
        XCTAssertEqual(prices(result), [.gasolineRegular: 6590, .gasolinePremium: 6740, .ethanol: 4320])
        let competing = read([
            box("ETANOL COMUM", 0, 0, 150), box("3,99", 200, 0), box("ETANOL ADITIVADO", 0, 80, 150), box("4,11", 200, 80),
        ])
        XCTAssertTrue(competing.rows.isEmpty && competing.unresolved)
        XCTAssertEqual(competing.orphans, [3990, 4110])
    }

    func testTotalsDatesZeroAndUnknownSpecsAreRejected() {
        let result = read([
            box("Diesel S50", 0, 0), box("7.400", 200, 0), box("DIESEL", 0, 50), box("6,15", 200, 50), box("PODIUM", 0, 100),
            box("9,19", 200, 100), box("DIESEL S500", 0, 150), box("0,00", 200, 150), box("TOTAL R$ 549,60", 0, 200),
            box("07/10/2026", 0, 250),
        ])
        XCTAssertEqual(result.rows, [row(.dieselS500, 6150), row(.gasolinePremiumGrade, 9190)])
        XCTAssertEqual(result.orphans, [7400])
        XCTAssertTrue(result.unresolved)
    }

    func testConditionalAndConflictingPricesNeedReview() {
        let result = read([box("A VISTA", 0, 0), box("ETANOL", 0, 50), box("4,06", 200, 50), box("ETANOL", 0, 100), box("4,20", 200, 100)])
        XCTAssertTrue(result.conditional && result.rows.isEmpty && result.unresolved)
    }

    func testInlineAndVerticalColumns() {
        XCTAssertEqual(read([box("DIESEL S10 6,19", 0, 0, 300)]).rows, [row(.dieselS10, 6190)])
        XCTAssertEqual(read([box("ETANOL", 0, 0), box("3,18", 0, 45), box("GASOLINA", 150, 0), box("6,98", 150, 45)]).rows.count, 2)
    }

    func testOverlappingMultilineAdditiveLabels() {
        let result = read([
            t("GASOLINA", 264, 828, 393, 878), t("ADITIVADA", 266, 865, 404, 915), t("6.87", 478, 801, 619, 885),
            t("DIESEL S-10", 260, 720, 395, 765), t("ADITIVADO", 260, 756, 393, 808), t("6.20", 466, 698, 613, 784),
        ])
        XCTAssertEqual(prices(result), [.gasolinePremium: 6870, .dieselS10: 6200])
    }

    func testNamesAboveLargeDigitsOwnThePriceBelow() {
        let result = read([
            t("ETANOL", 116, 0, 206, 19), t("COMUM", 245, 4, 302, 18), t("4,45", 148, 24, 300, 96),
            t("GASOLINA", 115, 120, 222, 140), t("COMUM", 243, 122, 302, 138), t("6,49", 150, 144, 304, 216),
            t("DIESEL", 126, 240, 190, 259), t("S500", 212, 242, 243, 258), t("COMUM", 254, 242, 303, 258), t("7,59", 148, 262, 306, 334),
            t("DIESEL", 108, 360, 186, 378), t("S10", 257, 364, 284, 374), t("7,99", 150, 382, 300, 454),
        ])
        XCTAssertEqual(prices(result), [.ethanol: 4450, .gasolineRegular: 6490, .dieselS500: 7590, .dieselS10: 7990])
    }

    func testBrandRowTakesEthanolFromTheCaptionUnderItsIcon() {
        let result = read([t("ETANOL ADITIVADO", 232, 935, 348, 950), t("GRID", 409, 867, 598, 941), t("3,99", 597, 867, 799, 941)])
        XCTAssertEqual(result.rows, [row(.ethanol, 3990)])
    }

    func testAWholeBoardWithMisreadLabelsAndACameraStamp() {
        let result = read([
            t("Oiginal", 102, 376, 132, 385), t("Etonol", 103, 389, 136, 397), t("PT Gasolina", 84, 476, 148, 488),
            t("PT", 84, 476, 99, 488), t("Gasolina", 103, 476, 148, 488), t("lpnax", 102, 553, 131, 562),
            t("Gosolino", 103, 565, 147, 574), t("Aditivoda", 102, 577, 153, 587), t("S500", 103, 665, 129, 673),
            t("Originol", 99, 731, 129, 739), t("I Diesel", 68, 739, 134, 756), t("I", 68, 739, 76, 756),
            t("Diesel", 109, 739, 134, 756), t("S10", 102, 757, 120, 765),
            t("4.66", 161, 377, 258, 421), t("6,84", 164, 463, 260, 507), t("6.89", 178, 551, 261, 596),
            t("6.77", 182, 641, 272, 686), t("6.83", 166, 733, 262, 771),
            t("AUTO P OST O", 421, 553, 605, 570), t("20 de fev de 2026 08:19:05", 311, 974, 684, 1005), t("2026", 491, 974, 556, 1005),
            t("530.Avenida", 324, 1004, 494, 1037), t("Altitude.345.3nsnm", 408, 1134, 683, 1161),
            t("Velocidade:0.2kn/h", 414, 1168, 683, 1200), t("6905", 620, 1196, 684, 1230),
        ])
        XCTAssertEqual(prices(result), [.ethanol: 4660, .gasolineRegular: 6840, .gasolinePremium: 6890, .dieselS500: 6770, .dieselS10: 6830])
        XCTAssertTrue(result.orphans.isEmpty)
        XCTAssertFalse(result.unresolved)
    }
}

// MARK: - Several readings of one photo

extension FuelBoardOcrTests {
    func testTheSameAmountAcrossViewsCannotInventASecondFuel() {
        let specific = view(row(.dieselS10, 6750))
        let generic = view(row(.dieselS500, 6750))
        let ambiguous = FuelBoardOcr.reconcile([specific, generic, generic])
        XCTAssertTrue(ambiguous.rows.isEmpty)
        XCTAssertEqual(ambiguous.orphans, [6750])
        let shared = view(row(.dieselS10, 6750), row(.dieselS500, 6750))
        XCTAssertEqual(FuelBoardOcr.reconcile([shared, shared]).rows, shared.rows)
    }

    func testConsensusCorrectsALoneReadingWithoutAveraging() {
        let result = FuelBoardOcr.reconcile([view(row(.dieselS10, 17_570)), view(row(.dieselS10, 7570)), view(row(.dieselS10, 7570))])
        XCTAssertEqual(result.rows, [row(.dieselS10, 7570)])
    }

    func testAnExplicitConflictCannotBeHiddenByMissedRows() {
        let single = view(row(.ethanol, 3990))
        let conflict = Reading(rows: [], conditional: false, unresolved: true, orphans: [3990, 4110],
                               conflictingProducts: [.ethanol], competingAmounts: [.ethanol: [3990, 4110]])
        let result = FuelBoardOcr.reconcile([single, single, conflict])
        XCTAssertTrue(result.rows.isEmpty)
        XCTAssertEqual(result.orphans, [3990, 4110])
        XCTAssertEqual(result.conflictingProducts, [.ethanol])
        let board = read([box("ETANOL", 0, 0), box("3,99", 200, 0), box("ETANOL", 0, 50), box("4,11", 200, 50)])
        XCTAssertEqual(Set(board.competingAmounts.keys), [.ethanol])
        XCTAssertTrue(FuelBoardOcr.reconcile([single, single, board]).rows.isEmpty)
    }

    func testTwoAgreeingViewsOutweighOneDoubt() {
        let seen = view(row(.dieselS500, 7190))
        let doubt = Reading(rows: [], conditional: false, unresolved: true, orphans: [7190], conflictingProducts: [.dieselS500])
        XCTAssertEqual(FuelBoardOcr.reconcile([seen, doubt, seen]).rows, [row(.dieselS500, 7190)])
        let lone = FuelBoardOcr.reconcile([seen, doubt, doubt])
        XCTAssertTrue(lone.rows.isEmpty && lone.unresolved)
        XCTAssertEqual(lone.orphans, [7190])
        XCTAssertTrue(FuelBoardOcr.reconcile([seen, doubt]).rows.isEmpty)
    }

    func testARivalPriceYieldsOnlyWhenTwoViewsGiveItToAnotherFuel() {
        let clean = view(row(.gasolineRegular, 6590), row(.gasolinePremium, 6790))
        let slipped = Reading(rows: [], conditional: false, unresolved: true, orphans: [6590, 6790],
                              conflictingProducts: [.gasolineRegular], competingAmounts: [.gasolineRegular: [6590, 6790]])
        XCTAssertEqual(prices(FuelBoardOcr.reconcile([clean, clean, slipped])), [.gasolineRegular: 6590, .gasolinePremium: 6790])
        let regular = view(row(.gasolineRegular, 6590))
        XCTAssertFalse(FuelBoardOcr.reconcile([clean, regular, slipped]).rows.contains { $0.product == .gasolineRegular })
        let withheld = FuelBoardOcr.reconcile([regular, regular, regular, slipped])
        XCTAssertTrue(withheld.rows.isEmpty)
        XCTAssertEqual(withheld.competingAmounts, [.gasolineRegular: [6590, 6790]])
    }

    func testAnotherViewIsWantedUntilTheReadingsAgree() {
        let both = view(row(.ethanol, 4320), row(.gasolineRegular, 6590))
        XCTAssertTrue(FuelBoardOcr.needsAnotherView([view()]))
        XCTAssertFalse(FuelBoardOcr.needsAnotherView([both, both]))
        let noisy = Reading(rows: both.rows, conditional: false, unresolved: true, orphans: [9990])
        XCTAssertFalse(FuelBoardOcr.needsAnotherView([both, noisy]))
        XCTAssertTrue(FuelBoardOcr.needsAnotherView([both, view(row(.ethanol, 4320))]))
        XCTAssertTrue(FuelBoardOcr.needsAnotherView([both, view(row(.ethanol, 4820), row(.gasolineRegular, 6590))]))
        XCTAssertFalse(FuelBoardOcr.needsAnotherView(Array(repeating: view(), count: FuelBoardOcr.maxViews)))
    }

    func testImplausiblePricesAreNeverSuggested() {
        let merged = view(row(.dieselS10, 17_570))
        let result = FuelBoardOcr.reconcile([merged, merged])
        XCTAssertTrue(result.rows.isEmpty && result.unresolved)
        XCTAssertEqual(result.orphans, [17_570])
        let low = FuelBoardOcr.reconcile([read([box("DIESEL", 0, 0), box("1,59", 200, 0)])])
        XCTAssertTrue(low.rows.isEmpty)
        XCTAssertEqual(low.orphans, [1590])
        // Such a misread is no second offer either.
        let clear = view(row(.dieselS10, 7690))
        let rival = Reading(rows: [], conditional: false, unresolved: true, orphans: [7690, 1630],
                            conflictingProducts: [.dieselS10], competingAmounts: [.dieselS10: [7690, 1630]])
        XCTAssertEqual(FuelBoardOcr.reconcile([clear, clear, rival]).rows, clear.rows)
    }

    func testDisagreeingViewsStayManualAndKeepConditions() {
        let first = Reading(rows: [row(.ethanol, 4060)], conditional: true, unresolved: false)
        let nothing = Reading(rows: [], conditional: false, unresolved: true)
        let result = FuelBoardOcr.reconcile([first, view(row(.ethanol, 4050)), nothing])
        XCTAssertTrue(result.rows.isEmpty && result.unresolved && result.conditional)
        XCTAssertEqual(result.orphans, [4060, 4050])
        let single = Reading(rows: [row(.cng, 4321)], conditional: false, unresolved: true, orphans: [7400])
        XCTAssertEqual(FuelBoardOcr.reconcile([single]), single)
        XCTAssertEqual(FuelBoardOcr.reconcile([single, single]), single)
    }
}

// MARK: - Label and price splits (BoardDecisionTest)

extension FuelBoardOcrTests {
    private func token(_ text: String, _ x: Int, _ width: Int = 100) -> Token {
        Token(text: text, left: x, top: 0, right: x + width, bottom: 32)
    }

    func testExactFuelAndPriceSurviveSplitsWithoutLosingWarnings() {
        let whole: [(OcrFuelProduct, Int64, String, String, String?)] = [
            (.gasolineRegular, 5990, "Gasolina comum", "5,99", nil), (.gasolineRegular, 6199, "GASOLINA", "6.199", "à vista"),
            (.gasolineRegular, 5840, "Gasolina", "5,84/L", nil), (.gasolineRegular, 6190, "Gasolina", "6 , 190", nil),
            (.gasolinePremium, 6190, "Gasolina aditivada", "6.19", nil), (.gasolinePremium, 6159, "ADITIVADA", "6,159", "cartão"),
            (.gasolinePremium, 6519, "GASOLINA ADITIVADA", "6.519/L", nil), (.ethanol, 4321, "ETANOL", "4,321", nil),
            (.ethanol, 3999, "Álcool", "3.999", "clube"), (.ethanol, 4120, "Etanol", "4 ,12", nil),
            (.ethanol, 4180, "Etanol", "4,18", "dinheiro"), (.dieselS10, 6690, "DIESEL S-10", "6,69", nil),
            (.dieselS10, 6659, "DIESEL S10", "6.659", "crédito"), (.dieselS10, 6570, "DIESEL S10", "6,57/L", nil),
            (.dieselS500, 6500, "DIESEL S500", "6.50", nil), (.dieselS500, 6549, "Diesel S-500", "6,549", "PIX"),
            (.dieselS500, 6300, "DIESEL S500", "6 , 300", nil),
        ]
        for (fuel, milli, label, amount, condition) in whole {
            let tokens = [token(label, 0, 220), token(amount, 400)] + (condition.map { [token($0, 245)] } ?? [])
            let result = FuelBoardOcr.reconcile([read(tokens)])
            XCTAssertEqual(result.rows, [row(fuel, milli)], label)
            XCTAssertTrue(result.orphans.isEmpty, label)
            XCTAssertEqual(result.conditional, condition != nil, label)
        }
        let split: [(OcrFuelProduct, Int64, String, String, String)] = [
            (.gasolinePremium, 6200, "Gasolina", "Aditivada", "6,20"), (.dieselS10, 6790, "Diesel", "S10", "6,79"),
            (.dieselS500, 6380, "DIESEL", "S500", "6,38"),
        ]
        for (fuel, milli, base, qualifier, amount) in split {
            let result = FuelBoardOcr.reconcile([read([token(base, 0), token(qualifier, 110), token(amount, 400)])])
            XCTAssertEqual(result.rows, [row(fuel, milli)], qualifier)
            XCTAssertTrue(result.orphans.isEmpty, qualifier)
        }
    }
}

// MARK: - Framing

extension FuelBoardOcrTests {
    private func frame(_ tokens: [Token], _ width: Int, _ height: Int) -> FuelBoardFraming.Frame? {
        FuelBoardFraming.locate(tokens: tokens, width: width, height: height)
    }

    func testLabeledBoardHasAMarginAndLeavesFarTextOut() throws {
        let board = try XCTUnwrap(frame([
            t("ETANOL", 300, 400, 420, 430), t("4,32", 500, 395, 600, 435), t("GASOLINA", 300, 480, 450, 510),
            t("6,59", 500, 475, 600, 515), t("Velocidade:0,4km/h", 600, 1150, 900, 1180), t("12 de out de 2026", 500, 1100, 900, 1130),
        ], 960, 1280))
        XCTAssertEqual(board, .init(left: 260, top: 335, right: 640, bottom: 575, priceHeight: 40, angleDegrees: 0, labeled: true))
    }

    func testDistantBoardWithUnreadNamesIsWidenedToTheLeft() throws {
        let board = try XCTUnwrap(frame([
            t("3.97", 428, 970, 468, 986), t("6.98", 426, 998, 466, 1014), t("7.92", 425, 1083, 465, 1102),
            t("0.00", 420, 1055, 460, 1070), t("636", 1068, 1277, 1100, 1324),
        ], 1200, 1600))
        XCTAssertFalse(board.labeled)
        XCTAssertEqual(board.priceHeight, 16)
        XCTAssertTrue(board.left <= 275 && board.right >= 498 && board.top <= 940 && board.bottom >= 1132)
        XCTAssertEqual(FuelBoardFraming.zoomFor(frame: board), 4.0, accuracy: 0.01)
    }

    func testRowsReadInPiecesStillExtendTheFrame() throws {
        let board = try XCTUnwrap(frame([
            t("ETANOL", 300, 400, 420, 430), t("4,32", 500, 395, 600, 435), t("GASOLINA", 300, 480, 450, 510), t("6,59", 500, 475, 600, 515),
            t("DIESEL S10", 300, 560, 470, 590), t("6.", 500, 555, 540, 595), t("19", 548, 555, 600, 595),
            t("DIESEL S500", 300, 640, 480, 670), t("636", 500, 1100, 560, 1140),
        ], 960, 1280))
        XCTAssertTrue(board.bottom >= 694 && board.bottom < 1100)
    }

    func testLoneNumbersAndZeroDisplaysAreNoBoard() {
        XCTAssertNil(frame([t("9,99", 100, 100, 180, 130)], 1000, 1000))
        XCTAssertNil(frame([t("0,00", 100, 100, 180, 130), t("0.000", 100, 150, 180, 180)], 1000, 1000))
        XCTAssertNil(frame([], 1000, 1000))
        XCTAssertNil(frame([t("6,59", 10, 10, 90, 40), t("5,49", 10, 60, 90, 90)], 0, 0))
        XCTAssertNil(frame([t("R$ 5,99", 220, 80, 380, 140), t("5,99", 274, 82, 380, 140)], 600, 800))
        XCTAssertNil(frame([t("385", 500, 1100, 560, 1130), t("636", 500, 1150, 560, 1180)], 1000, 1300))
    }

    func testSmallNumbersAwayFromTheBoardAreIgnored() throws {
        let board = try XCTUnwrap(frame([
            t("DIESEL S10", 100, 300, 300, 340), t("6,19", 350, 290, 520, 370), t("ETANOL", 100, 420, 240, 460),
            t("4,06", 350, 410, 520, 490), t("2,50", 800, 900, 840, 915),
        ], 1000, 1000))
        XCTAssertTrue(board.right < 800 && board.bottom < 900)
        XCTAssertEqual(board.priceHeight, 80)
        XCTAssertEqual(FuelBoardFraming.zoomFor(frame: board), 1.0, accuracy: 0.01)
    }

    func testLedDigitsCountOnlyBesideAFuelName() throws {
        let board = try XCTUnwrap(frame([
            t("GASOLINA", 100, 300, 300, 340), t("659", 350, 290, 500, 360), t("ETANOL", 100, 420, 240, 460),
            t("435", 350, 410, 500, 480), t("2026", 700, 1200, 780, 1230),
        ], 1000, 1300))
        XCTAssertEqual(board.priceHeight, 70)
        XCTAssertLessThan(board.bottom, 1200)
    }

    func testTiltIsTheMedianAngleAndAbsurdAnglesAreIgnored() throws {
        let tilted = try XCTUnwrap(frame([
            t("ETANOL", 300, 400, 420, 450, 9), t("4,32", 500, 420, 600, 470, 10), t("GASOLINA", 300, 480, 450, 540, 11),
            t("6,59", 500, 500, 600, 550, 88),
        ], 960, 1280))
        XCTAssertEqual(tilted.angleDegrees, 10, accuracy: 0.01)
        let straight = try XCTUnwrap(frame([t("ETANOL", 300, 400, 420, 430, 1.5), t("4,32", 500, 395, 600, 435, -1)], 960, 1280))
        XCTAssertEqual(straight.angleDegrees, 0)
        // 100x40 text rotated 10 degrees occupies a 105x57 axis-aligned box.
        XCTAssertTrue((38...42).contains(FuelBoardFraming.textHeight(t("6,59", 0, 0, 105, 57, 10))))
        XCTAssertEqual(FuelBoardFraming.textHeight(t("6,59", 0, 0, 105, 57)), 57)
    }

    func testZoomStaysInsideThePixelBudget() {
        func side(_ width: Int, _ height: Int, _ digits: Int, _ angle: Double = 0) -> FuelBoardFraming.Frame {
            .init(left: 0, top: 0, right: width, bottom: height, priceHeight: digits, angleDegrees: angle, labeled: true)
        }
        let compact = FuelBoardFraming.compactPriceHeight
        XCTAssertEqual(FuelBoardFraming.zoomFor(frame: side(100, 100, 4)), FuelBoardFraming.maxZoom, accuracy: 0.001)
        XCTAssertEqual(FuelBoardFraming.zoomFor(frame: side(1024, 600, 16)), 2.0, accuracy: 0.001)
        XCTAssertEqual(FuelBoardFraming.zoomFor(frame: side(1000, 1000, 80)), 1.0, accuracy: 0.001)
        XCTAssertEqual(FuelBoardFraming.zoomFor(frame: side(1000, 1000, 80), digitHeight: compact), 0.5, accuracy: 0.001)
        XCTAssertEqual(FuelBoardFraming.zoomFor(frame: side(1000, 1000, 400), digitHeight: compact), FuelBoardFraming.minZoom, accuracy: 0.001)
        let wide = side(950, 480, 28, 22)
        XCTAssertLessThanOrEqual(FuelBoardFraming.zoomFor(frame: wide, maxSide: 1000) * wide.uprightWidth, 1000.001)
    }

    func testASingleLabeledLineCanGuideTheCamera() throws {
        let board = try XCTUnwrap(frame([t("Gasolina comum 5,99", 100, 120, 480, 155)], 600, 800))
        XCTAssertTrue(board.labeled)
        XCTAssertNil(frame([t("Etanol 0,00", 100, 120, 480, 155)], 600, 800))
    }
}
