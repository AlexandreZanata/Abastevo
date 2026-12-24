import Foundation

/// Where to look for missions. A position lives only for the request and never prints.
public enum MissionQuery: Equatable, Sendable, CustomStringConvertible {
    case near(latitude: Double, longitude: Double)
    case city(Municipality)

    public var description: String {
        switch self {
        case .near: return "near(private)"
        case .city(let city): return "city(\(city.ibgeCode))"
        }
    }
}

/// An active station without a community price in the last 7 days (B-BR-COIN-22).
public struct CommunityMission: Equatable, Identifiable, Sendable {
    public let stationId: String
    public let stationName: String
    public let latitude: Double?
    public let longitude: Double?
    /// Only when the request had a position.
    public let distanceMeters: Double?
    /// Nil when the station never had a community price.
    public let lastPriceOn: CoinDay?

    public var id: String { stationId }
    public var hasPin: Bool { latitude != nil && longitude != nil }

    /// The server calls a visit from here near whatever the accuracy (B-BR-COIN-03); false when the distance is not known.
    var isSurelyNear: Bool { distanceMeters.map { $0 <= CoinsPolicy.nearMeters } ?? false }

    /// Whole days since the last price, or nil when there never was one.
    public func daysWithoutPrice(on today: CoinDay) -> Int? { lastPriceOn?.days(until: today) }
}

/// `coins` is present only while the program is on.
public struct MissionList: Equatable, Sendable {
    /// After this another driver may have been at a station of the list.
    static let validity: TimeInterval = 600

    public var coins: Int?
    public var missions: [CommunityMission]
}

/// Stations of a city with a validated price in the current coin week (B-BR-COIN-21).
public struct CityGoal: Equatable, Sendable {
    public var city: Municipality
    public var activeStations: Int
    public var stationsWithPrice: Int
    public var goal: Int

    public var fraction: Double { min(1, Double(stationsWithPrice) / Double(max(1, goal))) }
    public var isHalfReached: Bool { stationsWithPrice * 2 >= goal }
    public var isReached: Bool { stationsWithPrice >= goal }
}

/// One public driver of a month. `driver` opens the existing profile, photo and report.
public struct MonthlyDriver: Equatable, Identifiable, Sendable {
    public let place: Int
    public let visits: Int
    public let driver: CommunityDriver
    public var id: String { driver.alias }
}

public struct MonthlyRanking: Equatable, Sendable {
    public var month: CoinMonth
    public var drivers: [MonthlyDriver]
}

/// Own month in one area. The place is nil without a visit or outside the public ranking.
public struct AreaStanding: Equatable, Sendable {
    public var place: Int?
    public var visits: Int
    public var visitsOfPlaceAbove: Int?
}

public struct OwnGuardianship: Equatable, Sendable {
    public let stationId: String
    public let stationName: String
    public let days: Int
}

/// Own month in one city (B-BR-COIN-25). It never names another driver.
public struct OwnStanding: Equatable, Sendable {
    public var month: CoinMonth
    public var inCity: AreaStanding
    public var inState: AreaStanding
    public var inBrazil: AreaStanding
    public var guardianOf: [OwnGuardianship] = []

    func standing(in area: CommunityDriverArea) -> AreaStanding {
        switch area {
        case .city: return inCity
        case .state: return inState
        case .brazil: return inBrazil
        }
    }
}

/// The public guardian of a station (B-BR-COIN-24).
public struct StationGuardian: Equatable, Sendable {
    public let driver: CommunityDriver
    public let days: Int
}

/// Missions in the order the app shows them: the hero, then the rows below it.
public struct MissionBoard: Equatable, Sendable {
    public static let tabRows = 3
    public static let empty = MissionBoard(nil)

    /// All of them, hero first, for the map.
    public let all: [CommunityMission]
    /// Coins of each mission while the program is on; nil too when no visit of this person earns now (B-BR-COIN-09).
    public let coins: Int?

    public var hero: CommunityMission? { all.first }
    /// The hero may be called the nearest one; otherwise it is only a station of the chosen city.
    public var heroIsNearest: Bool { hero?.distanceMeters != nil }
    public var rows: [CommunityMission] { Array(all.dropFirst().prefix(Self.tabRows)) }

    /// Nearest first when the answer has distances, else by name. A station in `sent` got a price from
    /// this phone just now and is no mission any more, although the server still needs a moment to know
    /// it. The caller also puts the stations there that the person represents. A `room` that is known and closed leaves
    /// the missions without an amount.
    public init(_ list: MissionList?, sent: Set<String> = [], room: EarningRoom? = nil) {
        switch room {
        case nil, .open: coins = list?.coins
        case .dayFull, .weekFull, .suspended: coins = nil
        }
        var seen = sent
        all = (list?.missions ?? []).filter { seen.insert($0.stationId).inserted }
            .map { (mission: $0, name: MunicipalityCatalog.normalizeSearch($0.stationName)) }
            .sorted {
                ($0.mission.distanceMeters ?? .infinity, $0.name, $0.mission.stationId)
                    < ($1.mission.distanceMeters ?? .infinity, $1.name, $1.mission.stationId)
            }
            .map(\.mission)
    }
}

/// The Comunidade tab with the program on. Without it the tab is exactly as before.
public struct CommunityCoinsTab: Equatable, Sendable {
    public let program: CoinsProgram
    /// Its hero is nil when no station needs a price: the tab shows the usual invitation.
    public let board: MissionBoard
    public let room: EarningRoom?
    public let exchange: ExchangeCard?
    public let standing: OwnStanding?

    /// The station guarded for the most days; nil hides the row.
    public var guardian: OwnGuardianship? {
        standing?.guardianOf.min { ($1.days, $0.stationName) < ($0.days, $1.stationName) }
    }

    /// Nil while the program is not on.
    public init?(
        program: CoinsProgram, missions: MissionList?, standing: OwnStanding?, at now: Date,
        sent: Set<String> = [], unpaid: Set<String> = []
    ) {
        guard program.isOn else { return nil }
        self.program = program
        self.standing = standing
        // Numbers of another day or week would promise coins that may be gone.
        room = program.currentWallet.map { EarningRoom($0, at: now, unpaid: unpaid) }
        board = MissionBoard(missions, sent: sent.union(program.ownStationIds), room: room)
        exchange = program.isJoined ? program.holding?.wallet.flatMap { ExchangeCard($0, at: now) } : nil
    }
}

/// One row of the monthly ranking.
public struct RankingRow: Equatable, Identifiable, Sendable {
    public let entry: MonthlyDriver
    public let isOwn: Bool
    public var id: String { entry.id }
}

/// The monthly ranking as the screen draws it.
public struct RankingBoard: Equatable, Sendable {
    static let podiumPlaces = 3

    public let month: CoinMonth
    /// Zero to three drivers, first place first.
    public let podium: [RankingRow]
    public let rows: [RankingRow]
    /// The person's row when the public list does not reach it; nil without a visit in the month.
    public let ownBelow: AreaStanding?

    public var isEmpty: Bool { podium.isEmpty && ownBelow == nil }

    /// `ownAlias` marks the own row. Without it the row with the place and the visits of `standing` is the own one.
    public init(_ ranking: MonthlyRanking, area: CommunityDriverArea, ownAlias: String? = nil, standing: OwnStanding?) {
        let mine = standing.flatMap { $0.month == ranking.month ? $0.standing(in: area) : nil }
        let all = ranking.drivers.map { entry in
            RankingRow(entry: entry, isOwn: ownAlias.map { entry.driver.alias == $0 }
                ?? (entry.place == mine?.place && entry.visits == mine?.visits))
        }
        month = ranking.month
        podium = all.filter { $0.entry.place <= Self.podiumPlaces }
        rows = all.filter { $0.entry.place > Self.podiumPlaces }
        // The two reads are not one instant: a place inside the list never gives a second row.
        let isListed = all.contains(where: \.isOwn) || mine?.place.map { $0 <= ranking.drivers.count } ?? false
        ownBelow = mine.flatMap { isListed || $0.place == nil && $0.visits == 0 ? nil : $0 }
    }
}
