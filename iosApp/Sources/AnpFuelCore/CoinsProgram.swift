import Foundation

/// The numbers of a person who has a wallet. `wallet` is nil when only an earlier read is known.
public struct CoinsHolding: Equatable, Sendable {
    public var balance = 0
    public var pendingCoins = 0
    public var joined = false
    public var wallet: CoinsWallet?
    /// Set when the numbers are not from a read that just worked.
    public var lastKnownAt: Date?

    var hasCoins: Bool { balance > 0 || pendingCoins > 0 }
}

/// What the program shows to this person now.
public enum CoinsProgram: Equatable, Sendable {
    /// Off, older server or not known yet: the app says nothing about coins.
    case unavailable
    /// Turned off for somebody who took part (B-BR-COIN-17, -19): the balance stays, waiting visits
    /// finish and the person may leave. The app shows only the wallet, and nothing else about coins.
    case paused(CoinsHolding)
    /// The program is on and the person did not join, or left; also without an account.
    /// Leaving keeps the balance and its exchange.
    case notJoined(signedIn: Bool, CoinsHolding)
    case joined(CoinsHolding)

    /// Only the missions read tells a person without an account that the program is on. A wallet that
    /// cannot be read never invites to join, because the person may have joined already.
    /// `missionsPay` says whether that read had coins; `view` is nil before the first read of the wallet.
    public init(signedIn: Bool, view: CoinsWalletView?, missionsPay: Bool) {
        let guest: Self = missionsPay ? .notJoined(signedIn: false, CoinsHolding()) : .unavailable
        guard signedIn else {
            self = guest
            return
        }
        switch view {
        case nil:
            self = .unavailable
        case .current(let wallet):
            self = Self(enabled: wallet.enabled, CoinsHolding(
                balance: wallet.balance, pendingCoins: wallet.pendingCoins, joined: wallet.membership.joined, wallet: wallet
            ))
        case .lastKnown(let kept, let wallet, _):
            self = Self(enabled: kept.enabled, CoinsHolding(
                balance: kept.balance, pendingCoins: kept.pendingCoins, joined: kept.joined, wallet: wallet, lastKnownAt: kept.savedAt
            ))
        case .failed(let failure):
            self = failure == .sessionRequired ? guest : .unavailable
        }
    }

    private init(enabled: Bool, _ holding: CoinsHolding) {
        if !enabled {
            self = holding.joined || holding.hasCoins ? .paused(holding) : .unavailable
        } else {
            self = holding.joined ? .joined(holding) : .notJoined(signedIn: true, holding)
        }
    }

    public var holding: CoinsHolding? {
        switch self {
        case .unavailable: return nil
        case .paused(let holding), .notJoined(_, let holding), .joined(let holding): return holding
        }
    }

    public var isJoined: Bool {
        if case .joined = self { return true }
        return false
    }

    /// The program runs, so missions, amounts and invitations may show.
    public var isOn: Bool {
        switch self {
        case .joined, .notJoined: return true
        case .paused, .unavailable: return false
        }
    }

    /// There is a wallet to open: a member, or someone who left and still has coins.
    public var hasWallet: Bool {
        switch self {
        case .joined, .paused: return true
        case .notJoined(_, let holding): return holding.hasCoins
        case .unavailable: return false
        }
    }

    /// Stations that the person represents, as far as the wallet was read (B-BR-COIN-07).
    var ownStationIds: Set<String> { isOn ? holding?.wallet?.ownStationIds ?? [] : [] }

    /// The wallet of a member as the server just gave it. Numbers of another day would promise coins that may be gone.
    public var currentWallet: CoinsWallet? {
        guard case .joined(let holding) = self, holding.lastKnownAt == nil else { return nil }
        return holding.wallet
    }
}

/// How much more this person can earn now (B-BR-COIN-09).
public enum EarningRoom: Equatable, Sendable {
    /// "You can still earn at this many stations today."
    case open(stations: Int)
    case dayFull(resetsAt: Date)
    case weekFull(resetsAt: Date)
    case suspended

    /// `unpaid` as in `CoinsWallet.stationsToday`, the count of every screen.
    public init(_ wallet: CoinsWallet, at now: Date, unpaid: Set<String> = []) {
        let left = wallet.limits.dayLimit - wallet.stationsToday(at: now, unpaid: unpaid)
        if wallet.earningSuspended {
            self = .suspended
        } else if wallet.limits.weekCoinsLeft == 0 {
            self = .weekFull(resetsAt: wallet.limits.weekResetsAt)
        } else if left <= 0 {
            self = .dayFull(resetsAt: wallet.limits.dayResetsAt)
        } else {
            self = .open(stations: left)
        }
    }
}

/// What still separates the person from an exchange; several may apply.
public enum ExchangeStep: Hashable, Sendable {
    case missingCoins(Int)
    case accountAge(readyAt: Date, daysLeft: Int)
    case visits(done: Int, needed: Int, days: Int, daysNeeded: Int)
    case premiumActive
    case premiumBankFull
    case suspended(until: Date?)
    case programOff
    /// The server refuses for a reason that this version does not know.
    case unknown
}

/// The exchange card. It is `possible` only when the server allows it and nothing here contradicts it.
public struct ExchangeCard: Equatable, Sendable {
    public let offer: CoinsOffer
    public let balance: Int
    public let steps: [ExchangeStep]

    public var isPossible: Bool { steps.isEmpty }
    public var missingCoins: Int { max(0, offer.coins - balance) }
    public var fraction: Double { min(1, max(0, Double(balance) / Double(offer.coins))) }

    /// Nil when the server offers nothing.
    public init?(_ wallet: CoinsWallet, at now: Date) {
        guard let offer = wallet.mainOffer else { return nil }
        let first = wallet.firstExchange
        var steps: [ExchangeStep] = []
        if !wallet.enabled || offer.reason == .off { steps.append(.programOff) }
        if wallet.earningSuspended { steps.append(.suspended(until: wallet.membership.suspendedUntil)) }
        if offer.reason == .premiumActive { steps.append(.premiumActive) }
        if offer.reason == .premiumBankFull { steps.append(.premiumBankFull) }
        if wallet.balance < offer.coins { steps.append(.missingCoins(offer.coins - wallet.balance)) }
        if !first.ready {
            if now < first.accountReadyAt {
                let days = Int((first.accountReadyAt.timeIntervalSince(now) / 86_400).rounded(.up))
                steps.append(.accountAge(readyAt: first.accountReadyAt, daysLeft: days))
            }
            if first.visits < first.visitsNeeded || first.days < first.daysNeeded {
                steps.append(.visits(done: first.visits, needed: first.visitsNeeded, days: first.days, daysNeeded: first.daysNeeded))
            }
        }
        if steps.isEmpty, !offer.available || offer.reason != .ok { steps.append(.unknown) }
        self.offer = offer
        self.balance = wallet.balance
        self.steps = steps
    }
}

/// The line of the amounts table (policy `coins-v1`), read from the coins paid.
public enum EarningLine: CaseIterable, Sendable {
    case staleStation, updatedPrice, confirmation

    public var coins: Int {
        switch self {
        case .staleStation: return CoinsPolicy.staleStationCoins
        case .updatedPrice: return CoinsPolicy.updatedPriceCoins
        case .confirmation: return CoinsPolicy.confirmationCoins
        }
    }

    init?(coins: Int) {
        guard let line = Self.allCases.first(where: { $0.coins == coins }) else { return nil }
        self = line
    }
}

/// What a row of the wallet says about one visit.
public enum CoinVisitStory: Equatable, Sendable {
    /// The server waits for the other prices of the board.
    case checking
    /// Coins on the way (`credited` false) or in the balance; `line` is nil when the week limit cut them.
    /// `held` when the 48 hours passed and a dispute or a suspension keeps them waiting (B-BR-COIN-12).
    case earned(coins: Int, credited: Bool, inReview: Bool, line: EarningLine?, held: Bool)
    case noCoins(CoinVisitReason)
    /// A state of a newer server.
    case unknown

    /// The server releases in passes of one minute; until this passed nothing is late.
    private static let releaseMargin: TimeInterval = 600

    public init(_ visit: CoinVisit, at now: Date) {
        switch visit.state {
        case .open: self = .checking
        case .closed: self = .noCoins(visit.reason ?? .unknown)
        case .unknown: self = .unknown
        case .pending, .credited:
            let waits = visit.state == .pending
            let late = visit.releaseAt.map { $0.addingTimeInterval(Self.releaseMargin) < now } ?? false
            self = .earned(coins: visit.coins, credited: !waits, inReview: waits && visit.inReview,
                           line: EarningLine(coins: visit.coins), held: waits && !visit.inReview && late)
        }
    }
}

/// One row of the wallet: a visit, or a change of the balance that no listed visit explains.
public struct CoinsMovement: Equatable, Identifiable, Sendable {
    public enum Kind: Equatable, Sendable {
        case visit(CoinVisit)
        /// Coins earned by a visit that the wallet no longer lists.
        case earlierVisit(coins: Int)
        case exchanged(coins: Int, premiumUntil: Date?)
        case takenBack(coins: Int)
        /// A kind of a newer server.
        case other(coins: Int)
    }

    public let id: String
    public let at: Date
    public let kind: Kind

    /// Newest first. A visit tells its own coins, so its ledger entry never gives a second row.
    public static func list(visits: [CoinVisit], entries: [CoinsLedgerEntry]) -> [CoinsMovement] {
        let listed = Set(visits.map(\.id))
        var seen: Set<Int64> = []
        let changes = entries.compactMap { entry -> CoinsMovement? in
            guard seen.insert(entry.sequence).inserted else { return nil }
            let kind: Kind
            switch entry.kind {
            case .earn:
                if let visit = entry.visitId, listed.contains(visit) { return nil }
                kind = .earlierVisit(coins: entry.coins)
            case .redeem: kind = .exchanged(coins: entry.coins, premiumUntil: entry.premiumUntil)
            case .reversal: kind = .takenBack(coins: entry.coins)
            case .unknown: kind = .other(coins: entry.coins)
            }
            return CoinsMovement(id: "ledger-\(entry.sequence)", at: entry.at, kind: kind)
        }
        let rows = visits.map { CoinsMovement(id: "visit-" + $0.id, at: $0.receivedAt, kind: .visit($0)) } + changes
        // Rows of one instant keep their order, which `sort` alone does not promise.
        return rows.enumerated().sorted { ($1.element.at, $0.offset) < ($0.element.at, $1.offset) }.map(\.element)
    }
}
