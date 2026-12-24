import Foundation

/// Abastevo Coins (docs/product/community/coins.md, B-BR-COIN-01..25).
///
/// The server owns every amount, limit and decision. The app shows its answer
/// and never credits, predicts a review or decides an exchange. A value that
/// this version does not know becomes `.unknown` and never opens anything.
public enum CoinsPolicy {
    /// The program terms that the rules inside this app version explain. Joining records it.
    public static let termsVersion = "coins-terms-v1"
    public static let staleStationCoins = 20
    public static let updatedPriceCoins = 10
    public static let confirmationCoins = 5
    public static let stationStaleDays = 7
    public static let releaseHours = 48
    public static let dayVisits = 3
    public static let weekCoins = 100
    public static let exchangeCoins = 100
    public static let exchangeDays = 7
    /// B-BR-COIN-03: near for every accuracy that the server accepts, which it adds to this.
    static let nearMeters = 150.0
}

/// A calendar day of Brasília, the clock of the program.
public struct CoinDay: Hashable, Comparable, Sendable {
    public let year: Int
    public let month: Int
    public let day: Int

    public static let zone = TimeZone(identifier: "America/Sao_Paulo") ?? TimeZone(secondsFromGMT: -10_800) ?? .current

    private static func calendar(_ zone: TimeZone) -> Calendar {
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = zone
        return calendar
    }

    public init(_ date: Date) {
        let parts = Self.calendar(Self.zone).dateComponents([.year, .month, .day], from: date)
        year = parts.year ?? 0
        month = parts.month ?? 1
        day = parts.day ?? 1
    }

    /// `yyyy-MM-dd` of a real date only.
    init?(iso text: String) {
        guard text.range(of: #"\A[0-9]{4}-[0-9]{2}-[0-9]{2}\z"#, options: .regularExpression) != nil else { return nil }
        let parts = text.split(separator: "-").compactMap { Int($0) }
        guard parts.count == 3 else { return nil }
        year = parts[0]
        month = parts[1]
        day = parts[2]
        let calendar = Self.calendar(.gmt)
        guard let date = midnight, calendar.dateComponents([.year, .month, .day], from: date) == components else { return nil }
    }

    private var components: DateComponents { DateComponents(year: year, month: month, day: day) }
    private var midnight: Date? { Self.calendar(.gmt).date(from: components) }

    public static func < (one: Self, other: Self) -> Bool {
        (one.year, one.month, one.day) < (other.year, other.month, other.day)
    }

    /// Whole days from this one to `other`, never negative.
    public func days(until other: Self) -> Int {
        guard let from = midnight, let to = other.midnight else { return 0 }
        return max(0, Self.calendar(.gmt).dateComponents([.day], from: from, to: to).day ?? 0)
    }
}

/// A month of the program, as `2026-12`.
public struct CoinMonth: Hashable, Sendable {
    public let year: Int
    public let month: Int

    public init(_ date: Date) {
        let day = CoinDay(date)
        year = day.year
        month = day.month
    }

    init?(iso text: String) {
        guard let day = CoinDay(iso: text + "-01") else { return nil }
        year = day.year
        month = day.month
    }
}

/// The life of a visit. Credited and closed are final.
public enum CoinVisitState: String, Sendable {
    case open = "OPEN", pending = "PENDING", credited = "CREDITED", closed = "CLOSED", unknown = ""

    init(wire: String) { self = Self(rawValue: wire) ?? .unknown }
}

/// Why a visit earned zero coins.
public enum CoinVisitReason: String, CaseIterable, Sendable {
    case priceRemoved = "price-removed"
    case suspended
    case blocked
    case ownStation = "own-station"
    case tooFar = "too-far"
    case noLocation = "no-location"
    case recentPrice = "recent-price"
    case dailyLimit = "daily-limit"
    case stationLimit = "station-limit"
    case weeklyLimit = "weekly-limit"
    case reviewExpired = "review-expired"
    case rejected
    case fraud
    case expired
    /// A code of a newer server: the visit earned nothing and the app cannot say why.
    case unknown = ""

    init(wire: String) { self = Self(rawValue: wire) ?? .unknown }
}

/// Why an offer may or may not be exchanged now (B-BR-COIN-15, -16).
public enum CoinsExchangeReason: String, CaseIterable, Sendable {
    case ok
    case off
    case suspended
    case firstExchange = "first-exchange"
    case insufficientBalance = "insufficient-balance"
    case premiumActive = "premium-active"
    case premiumBankFull = "premium-bank-full"
    case unknown = ""

    init(wire: String) { self = Self(rawValue: wire) ?? .unknown }
}

public enum CoinsLedgerKind: String, Sendable {
    case earn = "EARN", redeem = "REDEEM", reversal = "REVERSAL", unknown = ""

    init(wire: String) { self = Self(rawValue: wire) ?? .unknown }
}

public struct CoinsMembership: Equatable, Sendable {
    public var joined: Bool
    public var showGuardian = false
    public var suspended = false
    /// Nil with `suspended` means a suspension without an end.
    public var suspendedUntil: Date?
}

/// Use of the current coin day and week (B-BR-COIN-09). Pending and credited visits count.
public struct CoinsLimits: Equatable, Sendable {
    public var dayVisits: Int
    public var dayLimit: Int
    public var dayResetsAt: Date
    public var weekCoins: Int
    public var weekLimit: Int
    public var weekResetsAt: Date

    var dayVisitsLeft: Int { max(0, dayLimit - dayVisits) }
    var weekCoinsLeft: Int { max(0, weekLimit - weekCoins) }
}

/// Progress of B-BR-COIN-15.
public struct CoinsFirstExchange: Equatable, Sendable {
    public var ready: Bool
    public var accountReadyAt: Date
    public var visits: Int
    public var visitsNeeded: Int
    public var days: Int
    public var daysNeeded: Int
}

public struct CoinsOffer: Equatable, Sendable {
    public let id: String
    public let coins: Int
    public let premiumDays: Int
    public let available: Bool
    public let reason: CoinsExchangeReason
}

/// One visit of the owner. The station is absent after 90 days (B-BR-COIN-20).
public struct CoinVisit: Equatable, Identifiable, Sendable {
    public var id: String
    public var stationId: String?
    public var stationName: String?
    public var receivedAt: Date
    public var state: CoinVisitState
    public var coins: Int
    public var reason: CoinVisitReason?
    public var inReview: Bool
    public var releaseAt: Date?
}

public struct CoinsWallet: Equatable, Sendable {
    public var enabled: Bool
    public var currentTermsVersion: String
    public var membership: CoinsMembership
    public var balance: Int
    public var pendingCoins: Int
    public var limits: CoinsLimits
    public var firstExchange: CoinsFirstExchange
    public var offers: [CoinsOffer]
    public var premiumUntil: Date?
    /// Newest first.
    public var visits: [CoinVisit]
    /// Stations that the account represents and that pay it nothing (B-BR-COIN-07).
    public var ownStationIds: Set<String> = []

    /// The exchange that the app presents: the cheapest one of the server.
    public var mainOffer: CoinsOffer? { offers.min { $0.coins < $1.coins } }

    /// By the program, or by community trust, which only the reason of the offers tells (B-BR-COIN-15).
    public var earningSuspended: Bool { membership.suspended || offers.contains { $0.reason == .suspended } }

    /// Stations of today's visits that the server received and still settles;
    /// `limits` does not count them yet. A station pays once a day, so several
    /// photos of it are one, and none where a visit of today earned already.
    func settlingStations(at now: Date, unpaid: Set<String> = []) -> Int {
        let day = CoinDay(now)
        let today = visits.filter { CoinDay($0.receivedAt) == day }
        let paid = Set(today.filter { $0.state == .pending || $0.state == .credited }.map(\.stationId))
        return Set(today.filter { $0.state == .open }.map(\.stationId)).subtracting(paid).filter { station in
            station.map { !unpaid.contains($0) && !ownStationIds.contains($0) } ?? true
        }.count
    }

    /// Places of the day that are used, up to the limit: the stations that paid
    /// and the ones still settling, except those of `unpaid`, which this phone
    /// knows to earn nothing. Every screen counts the day with this.
    public func stationsToday(at now: Date, unpaid: Set<String> = []) -> Int {
        min(limits.dayVisits + settlingStations(at: now, unpaid: unpaid), limits.dayLimit)
    }
}

/// One immutable change of the balance (B-BR-COIN-14). `sequence` is the cursor.
public struct CoinsLedgerEntry: Equatable, Sendable {
    public let sequence: Int64
    public let kind: CoinsLedgerKind
    public let coins: Int
    public let balanceAfter: Int
    public let visitId: String?
    public let premiumUntil: Date?
    public let at: Date
}

public struct CoinsLedgerPage: Equatable, Sendable {
    public let entries: [CoinsLedgerEntry]
    public let nextBefore: Int64?
}

public struct CoinsRedemption: Equatable, Sendable {
    public let balance: Int
    public let premiumUntil: Date
}

/// What the phone remembers of the last wallet, for a start without network
/// and for the location rule of the photo (B-BR-COIN-03).
public struct CoinsSnapshot: Codable, Equatable, Sendable {
    public var accountId: String
    public var enabled: Bool
    public var joined: Bool
    public var balance: Int
    public var pendingCoins: Int
    public var savedAt: Date
}

extension CoinsSnapshot {
    init(accountId: String, wallet: CoinsWallet, at now: Date) {
        self.init(accountId: accountId, enabled: wallet.enabled, joined: wallet.membership.joined,
                  balance: wallet.balance, pendingCoins: wallet.pendingCoins, savedAt: now)
    }
}

/// Every expected failure of the program.
public enum CoinsFailure: Error, CaseIterable, Sendable {
    /// The program is off, or the server is older than it (404).
    case off
    case notJoined, deviceInUse, termsOutdated, suspended, insufficientBalance, firstExchange
    case premiumActive, premiumBankFull, sessionRequired, offline, unavailable

    /// Nothing was decided: the last known state stays valid and a retry may work.
    public var isTransient: Bool { self == .offline || self == .unavailable }

    /// The server may have done what was asked.
    var isUncertain: Bool { isTransient || self == .sessionRequired }

    /// An exchange refused with a reason; nil when the reason refuses nothing.
    public init?(exchange reason: CoinsExchangeReason) {
        switch reason {
        case .ok: return nil
        case .off: self = .off
        case .suspended: self = .suspended
        case .firstExchange: self = .firstExchange
        case .insufficientBalance: self = .insufficientBalance
        case .premiumActive: self = .premiumActive
        case .premiumBankFull: self = .premiumBankFull
        case .unknown: self = .unavailable
        }
    }
}

public typealias CoinsResult<Value> = Result<Value, CoinsFailure>

extension Result where Failure == CoinsFailure {
    public var value: Success? { try? get() }

    public var failure: CoinsFailure? {
        if case .failure(let failure) = self { return failure }
        return nil
    }
}

/// A wallet answer, or what is left of an earlier one.
public enum CoinsWalletView: Equatable, Sendable {
    case current(CoinsWallet)
    /// The read failed for now. The wallet exists when this process already read it.
    case lastKnown(CoinsSnapshot, CoinsWallet?, CoinsFailure)
    case failed(CoinsFailure)
}
