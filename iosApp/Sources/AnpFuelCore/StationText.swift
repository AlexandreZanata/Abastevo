import Foundation

/// Display-only formatting of registry station text, the same rules as Android's `StationText.kt`.
public enum StationText {
    public struct Address: Equatable, Sendable {
        public let street: String
        public let locality: String?

        public init(street: String, locality: String?) {
            self.street = street
            self.locality = locality
        }
    }

    private static let brazil = Locale(identifier: "pt_BR")
    private static let connectors: Set<String> = [
        "A", "AS", "O", "OS", "E", "DA", "DAS", "DE", "DO", "DOS", "DI", "DU",
        "EM", "NA", "NAS", "NO", "NOS", "AO", "AOS", "À", "ÀS",
    ]
    private static let acronyms: Set<String> = ["BR", "ME", "EPP", "EIRELI", "GNV", "GLP", "CNPJ", "DF"]
    private static let roman = Set<Character>("IVXL")

    /// Registry names arrive in capitals and are shown in title case. Connectors stay in lower case; acronyms, state
    /// codes, Roman numerals and letters next to digits stay as given. A person typed any text that has a lower-case
    /// letter, so it does not change.
    public static func display(_ raw: String) -> String {
        let text = Array(raw.trimmingCharacters(in: .whitespacesAndNewlines))
        guard !text.contains(where: \.isLowercase) else { return String(text) }
        var result = ""
        var index = 0
        while index < text.count {
            guard text[index].isLetter else {
                result.append(text[index])
                index += 1
                continue
            }
            var end = index
            while end < text.count, text[end].isLetter { end += 1 }
            result += word(
                String(text[index..<end]), first: index == 0,
                before: index > 0 ? text[index - 1] : nil, after: end < text.count ? text[end] : nil
            )
            index = end
        }
        return result
    }

    /// Splits "street, number – district, city/UF" into its two display lines.
    public static func address(_ raw: String) -> Address? {
        let text = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !text.isEmpty else { return nil }
        guard let dash = text.range(of: #"\s+[–—-]\s+"#, options: .regularExpression) else {
            return Address(street: display(text), locality: nil)
        }
        let locality = display(String(text[dash.upperBound...]))
        return Address(street: display(String(text[..<dash.lowerBound])), locality: locality.isEmpty ? nil : locality)
    }

    private static func word(_ word: String, first: Bool, before: Character?, after: Character?) -> String {
        if first { return capitalized(word) }
        if before?.isNumber == true || after?.isNumber == true { return word }
        if acronyms.contains(word) || (word.count >= 2 && word.allSatisfy(roman.contains)) { return word }
        if word.count <= 2, before == "/" || after == "/" { return word }
        if connectors.contains(word) { return word.lowercased(with: brazil) }
        return word.count == 1 ? word : capitalized(word)
    }

    private static func capitalized(_ word: String) -> String {
        word.prefix(1) + word.dropFirst().lowercased(with: brazil)
    }
}
