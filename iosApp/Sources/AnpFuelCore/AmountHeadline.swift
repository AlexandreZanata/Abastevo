import Foundation

/// A sentence around an amount of money, split where Android changes the size and color of the text.
public struct AmountHeadline: Equatable, Sendable {
    public var before = ""
    public var currency = ""
    public var digits = ""
    public var after = ""

    /// An amount that is not in the sentence leaves the whole sentence plain.
    public init(_ sentence: String, amount: String) {
        guard !amount.isEmpty, let found = sentence.range(of: amount) else {
            before = sentence
            return
        }
        before = String(sentence[..<found.lowerBound])
        after = String(sentence[found.upperBound...])
        let start = amount.firstIndex { $0.isNumber } ?? amount.startIndex
        currency = String(amount[..<start])
        digits = String(amount[start...])
    }
}
