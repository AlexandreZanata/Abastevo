import XCTest
@testable import AnpFuelCore

final class AmountHeadlineTests: XCTestCase {
    /// Cases of Android's `HomeSavingsShareTest`.
    func testTheHeadlineSplitsAroundTheCurrencyAndTheDigits() {
        func parts(_ sentence: String, _ amount: String) -> [String] {
            let line = AmountHeadline(sentence, amount: amount)
            return [line.before, line.currency, line.digits, line.after]
        }
        XCTAssertEqual(parts("R$\u{A0}21,50 a menos", "R$\u{A0}21,50"), ["", "R$\u{A0}", "21,50", " a menos"])
        XCTAssertEqual(parts("少花 R$ 21,50", "R$ 21,50"), ["少花 ", "R$ ", "21,50", ""])
        XCTAssertEqual(parts("21,50 less", "21,50"), ["", "", "21,50", " less"])
        XCTAssertEqual(parts("Difference", "R$ 21,50"), ["Difference", "", "", ""])
    }
}
