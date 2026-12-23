import Foundation

/// What the community feed shows around its price cards (Android `CommunityFeedContent`).
public struct CommunityFeedLayout: Equatable, Sendable {
    public enum Failure: Equatable, Sendable { case nothingToShow, savedPrices }
    public enum Placeholder: Equatable, Sendable { case loading, chooseCity, empty }

    /// A failed read is said also above the prices that are still on the screen.
    public let failure: Failure?
    public let placeholder: Placeholder?
    public let showsCachedHint: Bool

    public init(hasCity: Bool, itemCount: Int, loading: Bool, failed: Bool, stale: Bool) {
        let failed = failed && hasCity && !(loading && itemCount == 0)
        failure = failed ? (itemCount == 0 ? .nothingToShow : .savedPrices) : nil
        showsCachedHint = hasCity && !failed && (itemCount > CommunityFeedWindow.page || stale)
        if !hasCity {
            placeholder = .chooseCity
        } else if itemCount > 0 || failed {
            placeholder = nil
        } else {
            placeholder = loading ? .loading : .empty
        }
    }
}

public enum CommunityFeedWindow {
    public static let page = 20
    public static let limit = 200

    /// Adds an older page once per row and keeps the last rows, so a long reading never grows without end.
    public static func appending<Row, ID: Hashable>(
        _ page: [Row], to rows: [Row], id: (Row) -> ID
    ) -> (items: [Row], trimmed: Bool) {
        var seen = Set<ID>()
        let merged = (rows + page).filter { seen.insert(id($0)).inserted }
        return (Array(merged.suffix(limit)), merged.count > limit)
    }
}

public enum CommunityFeedText {
    /// "22 dez. · 14:05", with the month in the language of the app.
    public static func observedAt(epochSeconds: Int64, locale: Locale = .current, timeZone: TimeZone = .current) -> String {
        let format = DateFormatter()
        format.locale = locale
        format.timeZone = timeZone
        format.dateFormat = "d MMM · HH:mm"
        return format.string(from: Date(timeIntervalSince1970: TimeInterval(epochSeconds)))
    }

    /// Prices are Brazilian in every language: two decimals, or three when the third is not zero.
    public static func price(milli: Int64) -> String {
        let value = max(0, milli)
        var cents = String(value % 1_000)
        cents = String(repeating: "0", count: 3 - cents.count) + cents
        if cents.hasSuffix("0") { cents.removeLast() }
        var units = ""
        for (index, digit) in String(value / 1_000).reversed().enumerated() {
            if index > 0, index % 3 == 0 { units.append(".") }
            units.append(digit)
        }
        return "R$\u{A0}" + String(units.reversed()) + "," + cents
    }
}

extension CommunityFeedRefresh {
    /// Old prices stay on the screen with a hint until the next good read.
    public func isStale(at now: Date) -> Bool {
        guard let lastRead else { return false }
        return now.timeIntervalSince(lastRead) >= Self.staleAfter
    }
}
