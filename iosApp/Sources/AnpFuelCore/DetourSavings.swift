import Foundation

/// B-BR-HOME-SAVINGS-02. All results are in cents. Round each purchase and the extra fuel separately.
public struct DetourSavings: Equatable, Sendable {
    public let gross: Int64
    public let fuel: Int64
    public let net: Int64

    public static func compare(
        _ near: String, _ other: String, _ litres: String, _ kmPerLitre: String, _ extraKm: String
    ) -> Self? {
        guard let reference = thousandths(near), let candidate = thousandths(other),
              let volume = thousandths(litres), let efficiency = thousandths(kmPerLitre),
              let distance = thousandths(extraKm, allowZero: true) else { return nil }
        // Each factor is below 10^9. The product plus half the divisor fits in Int64.
        let gross = (reference * volume + 5_000) / 10_000 - (candidate * volume + 5_000) / 10_000
        let divisor = efficiency * 10
        let fuel = (candidate * distance + divisor / 2) / divisor
        return Self(gross: gross, fuel: fuel, net: gross - fuel)
    }

    static func thousandths(_ text: String, allowZero: Bool = false, wholeDigits: Int = 6) -> Int64? {
        guard !text.isEmpty, text.utf8.count <= wholeDigits + 4 else { return nil }
        var number: Int64 = 0
        var digits = 0
        var fraction = false
        for byte in text.utf8 {
            if byte == 44 || byte == 46 {
                guard !fraction, digits > 0 else { return nil }
                fraction = true
                digits = 0
            } else {
                guard (48...57).contains(byte), digits < (fraction ? 3 : wholeDigits) else { return nil }
                number = number * 10 + Int64(byte - 48)
                digits += 1
            }
        }
        guard digits > 0, allowZero || number > 0 else { return nil }
        if !fraction { return number * 1_000 }
        return number * (digits == 1 ? 100 : digits == 2 ? 10 : 1)
    }
}
