import Foundation

/// What the phone knew just before a price left and read right after it.
public struct PriceSentFacts: Sendable {
    public var stationId: String
    /// The program just before the send.
    public var program: CoinsProgram
    /// The missions just before the send.
    public var missionsBefore: MissionList?
    /// Location evidence went with the photo receipt (B-BR-COIN-03).
    public var locationSent: Bool
    public var goalBefore: CityGoal?
    public var goalAfter: CityGoal?
    public var standingAfter: OwnStanding?
    public var now: Date
    /// When the facts of "just before the send" were read; a review may stay open for hours.
    public var readAt: Date
    /// The server has the price and did not finish its validation, without which there is no visit.
    public var stillValidating = false
    /// Stations of `CoinsWallet.stationsToday` that earn nothing.
    public var unpaid: Set<String> = []

    /// Program, missions and goal still tell what was true just before the send.
    var isFresh: Bool {
        let age = now.timeIntervalSince(readAt)
        return age >= 0 && age <= MissionList.validity && CoinDay(readAt) == CoinDay(now)
    }

    /// The mission of this station just before the send.
    var mission: CommunityMission? {
        isFresh ? missionsBefore?.missions.first { $0.stationId == stationId } : nil
    }
}

/// Why the visit will not earn, known before the server decides.
public enum NoCoinsYet: Sendable {
    case notJoined, noLocation, ownStation, dayFull, weekFull, suspended
}

/// The coins line of the "price sent" screen. The server decides about ten minutes later, so an amount
/// appears only when the rules leave no open question that this phone can see.
public enum SentCoins: Equatable, Sendable {
    case pending(Int)
    case checking
    case none(NoCoinsYet)

    /// Nil while the program is unavailable or paused.
    init?(_ facts: PriceSentFacts) {
        switch facts.program {
        case .unavailable, .paused:
            return nil
        case .notJoined:
            self = .none(.notJoined)
        case .joined:
            if facts.program.ownStationIds.contains(facts.stationId) {
                self = .none(.ownStation)
            } else if !facts.locationSent {
                self = .none(.noLocation)
            } else {
                self = Self.decide(facts)
            }
        }
    }

    private static func decide(_ facts: PriceSentFacts) -> SentCoins {
        // Limits and missions of an hour or a day ago say nothing about this visit.
        guard facts.isFresh, let wallet = facts.program.currentWallet else { return .checking }
        switch EarningRoom(wallet, at: facts.now, unpaid: facts.unpaid) {
        case .suspended: return .none(.suspended)
        // A day that only stations still settling fill may have room after all.
        case .dayFull: return wallet.limits.dayVisitsLeft == 0 ? .none(.dayFull) : .checking
        case .weekFull: return .none(.weekFull)
        case .open: break
        }
        guard let coins = facts.missionsBefore?.coins, let mission = facts.mission else { return .checking }
        // Stations that the server still settles do not count in the limits yet.
        let settling = wallet.settlingStations(at: facts.now, unpaid: facts.unpaid)
        let isCertain = mission.hasPin && mission.isSurelyNear && !facts.stillValidating
            && wallet.limits.weekCoinsLeft >= coins * (settling + 1)
        return isCertain ? .pending(coins) : .checking
    }
}

/// A station that just got a price from this phone: what the missions map still says about it.
public struct SentStation: Equatable, Sendable {
    public let stationId: String
    public let coins: SentCoins
    public let mission: CommunityMission?
}

/// The sentence about the city goal; the ring needs a goal read after the send.
public struct SentGoal: Equatable, Sendable {
    public enum Step: Sendable {
        /// This price took the city to half of the goal.
        case halfReached
        /// This price completed the goal.
        case completed
        case progress
    }

    public let step: Step
    public let goal: CityGoal

    /// Credits the person only when the two reads differ by one station and that one crossed the mark.
    init?(before: CityGoal?, after: CityGoal?) {
        guard let after else { return nil }
        goal = after
        guard let before, before.city.ibgeCode == after.city.ibgeCode, before.goal == after.goal,
              after.stationsWithPrice - before.stationsWithPrice == 1 else {
            step = .progress
            return
        }
        if after.isReached, !before.isReached {
            step = .completed
        } else {
            step = after.isHalfReached && !before.isHalfReached ? .halfReached : .progress
        }
    }
}

/// Own visits of the month in the city; `missing` visits reach the count of `nextPlace`.
public struct SentVisits: Equatable, Sendable {
    public let month: CoinMonth
    public let visits: Int
    public let place: Int?
    public var nextPlace: Int?
    public var missing: Int?

    init(month: CoinMonth, visits: Int, place: Int?, nextPlace: Int? = nil, missing: Int? = nil) {
        self.month = month
        self.visits = visits
        self.place = place
        self.nextPlace = nextPlace
        self.missing = missing
    }

    init?(_ standing: OwnStanding?) {
        guard let standing, standing.inCity.visits > 0 else { return nil }
        let own = standing.inCity
        self.init(month: standing.month, visits: own.visits, place: own.place)
        if let place, place > 1, let above = own.visitsOfPlaceAbove {
            nextPlace = place - 1
            // The public code breaks a tie, so from equal counts one more visit is what passes.
            missing = max(1, above - visits)
        }
    }
}

public struct PriceSentSummary: Equatable, Sendable {
    public let goal: SentGoal?
    public let coins: SentCoins
    public let visits: SentVisits?
    /// Set when the station was a mission; `daysWithoutPrice` nil means that it never had a price.
    public let mission: CommunityMission?
    public let daysWithoutPrice: Int?
    public let next: CommunityMission?

    /// Nil while the program is unavailable: the usual feedback stays.
    public init?(_ facts: PriceSentFacts, sent: Set<String> = []) {
        guard let coins = SentCoins(facts) else { return nil }
        self.coins = coins
        goal = SentGoal(before: facts.isFresh ? facts.goalBefore : nil, after: facts.goalAfter)
        visits = SentVisits(facts.standingAfter)
        mission = facts.mission
        daysWithoutPrice = facts.mission?.daysWithoutPrice(on: CoinDay(facts.now))
        next = MissionBoard(facts.missionsBefore, sent: sent.union([facts.stationId]).union(facts.program.ownStationIds)).hero
    }
}
