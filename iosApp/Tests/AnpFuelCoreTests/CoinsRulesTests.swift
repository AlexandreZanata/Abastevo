import XCTest
@testable import AnpFuelCore

/// Synthetic program data, with the same cases as the Android rules.
enum CoinsSample {
    static let now = date("2026-12-22T15:00:00Z")
    static let today = CoinDay(now)
    static let month = CoinMonth(now)
    static let city = Municipality(ibgeCode: "5107925", name: "Sorriso", state: .MT)

    static func date(_ text: String) -> Date { Date(timeIntervalSince1970: Double(LedgerTime.parse(text) ?? 0) / 1000) }

    static func offer(_ reason: CoinsExchangeReason = .insufficientBalance, available: Bool? = nil, coins: Int = 100, id: String = "premium-7d") -> CoinsOffer {
        CoinsOffer(id: id, coins: coins, premiumDays: 7, available: available ?? (reason == .ok), reason: reason)
    }

    static func visit(
        _ state: CoinVisitState = .pending, coins: Int? = nil, reason: CoinVisitReason? = nil, inReview: Bool = false,
        at: Date = now, station: String? = "station", releaseAt: Date? = nil, id: String = "visit"
    ) -> CoinVisit {
        CoinVisit(id: id, stationId: station, stationName: "Posto", receivedAt: at, state: state,
                  coins: coins ?? (state == .pending || state == .credited ? 20 : 0), reason: reason, inReview: inReview, releaseAt: releaseAt)
    }

    static func wallet(
        enabled: Bool = true, joined: Bool = true, balance: Int = 65, pending: Int = 20, dayVisits: Int = 1, weekCoins: Int = 45,
        suspended: Bool = false, first: CoinsFirstExchange? = nil, offers: [CoinsOffer] = [offer()], visits: [CoinVisit] = [],
        ownStations: Set<String> = [], premiumUntil: Date? = nil
    ) -> CoinsWallet {
        CoinsWallet(
            enabled: enabled, currentTermsVersion: "coins-terms-1", membership: CoinsMembership(joined: joined, suspended: suspended),
            balance: balance, pendingCoins: pending,
            limits: CoinsLimits(dayVisits: dayVisits, dayLimit: 3, dayResetsAt: now + 3_600, weekCoins: weekCoins, weekLimit: 100, weekResetsAt: now + 7_200),
            firstExchange: first ?? CoinsFirstExchange(ready: true, accountReadyAt: now, visits: 5, visitsNeeded: 5, days: 3, daysNeeded: 3),
            offers: offers, premiumUntil: premiumUntil, visits: visits, ownStationIds: ownStations
        )
    }

    static func holding(_ wallet: CoinsWallet, lastKnownAt: Date? = nil) -> CoinsHolding {
        CoinsHolding(balance: wallet.balance, pendingCoins: wallet.pendingCoins, joined: wallet.membership.joined, wallet: wallet, lastKnownAt: lastKnownAt)
    }

    static func joined(_ value: CoinsWallet = wallet(), lastKnownAt: Date? = nil) -> CoinsProgram { .joined(holding(value, lastKnownAt: lastKnownAt)) }

    static func mission(_ id: String, _ distance: Double? = nil, name: String? = nil, daysAgo: Int? = nil, pin: Bool = true) -> CommunityMission {
        CommunityMission(stationId: id, stationName: name ?? id, latitude: pin ? -12.5 : nil, longitude: pin ? -55.7 : nil,
                         distanceMeters: distance, lastPriceOn: daysAgo.map { CoinDay(now - Double($0) * 86_400) })
    }

    static func goal(_ done: Int, _ target: Int = 12) -> CityGoal { CityGoal(city: city, activeStations: 48, stationsWithPrice: done, goal: target) }

    static func standing(_ visits: Int = 10, _ place: Int? = 4, _ above: Int? = 11, month: CoinMonth = month, guardianOf: [OwnGuardianship] = []) -> OwnStanding {
        OwnStanding(month: month, inCity: AreaStanding(place: place, visits: visits, visitsOfPlaceAbove: above), inState: AreaStanding(place: 30, visits: 12),
                    inBrazil: AreaStanding(place: nil, visits: 0), guardianOf: guardianOf)
    }

    static func driver(_ place: Int, _ visits: Int) throws -> MonthlyDriver {
        let alias = "aaaa-bbbb-" + String(format: "%04d", place)
        return MonthlyDriver(place: place, visits: visits, driver: try CommunityDriver(alias: alias, contributions: 0, hasPhoto: false, publicName: nil))
    }
}

final class CoinsRulesTests: XCTestCase {
    private typealias S = CoinsSample
    private let now = CoinsSample.now
    private let day: TimeInterval = 86_400

    func testCodesOfTheRulesAreKnownAndAnyOtherStaysClosed() {
        let reasons = ["price-removed", "suspended", "blocked", "own-station", "too-far", "no-location", "recent-price", "daily-limit",
                       "station-limit", "weekly-limit", "review-expired", "rejected", "fraud", "expired"]
        XCTAssertEqual(reasons, reasons.map { CoinVisitReason(wire: $0).rawValue })
        XCTAssertEqual(CoinVisitReason.allCases.count, reasons.count + 1)
        for value in ["something-new", "OK", "too far", ""] {
            XCTAssertEqual(CoinVisitReason(wire: value), .unknown)
            XCTAssertEqual(CoinVisitState(wire: value), .unknown)
            XCTAssertEqual(CoinsExchangeReason(wire: value), .unknown)
            XCTAssertEqual(CoinsLedgerKind(wire: value), .unknown)
        }
        XCTAssertNil(CoinsFailure(exchange: .ok))
        XCTAssertEqual(CoinsExchangeReason.allCases.dropFirst().map { CoinsFailure(exchange: $0) },
                       [.off, .suspended, .firstExchange, .insufficientBalance, .premiumActive, .premiumBankFull, .unavailable])
        XCTAssertEqual(CoinsFailure.allCases.filter(\.isTransient), [.offline, .unavailable])
    }

    /// B-BR-COIN-17, -19: without a clear answer of the server the app says nothing about coins.
    func testProgramStateTable() {
        let here = S.wallet(), left = S.wallet(joined: false), ended = S.wallet(enabled: false)
        let leftEnded = S.wallet(enabled: false, joined: false), empty = S.wallet(enabled: false, balance: 0, pending: 0)
        let stranger = S.wallet(enabled: false, joined: false, balance: 0, pending: 0)
        func last(_ enabled: Bool, _ joined: Bool) -> CoinsWalletView {
            .lastKnown(CoinsSnapshot(accountId: "a", enabled: enabled, joined: joined, balance: 65, pendingCoins: 20, savedAt: now), nil, .offline)
        }
        func kept(_ joined: Bool) -> CoinsHolding { CoinsHolding(balance: 65, pendingCoins: 20, joined: joined, wallet: nil, lastKnownAt: now) }
        let guest = CoinsProgram.notJoined(signedIn: false, CoinsHolding())
        let cases: [(String, Bool, CoinsWalletView?, Bool, CoinsProgram)] = [
            ("nothing read", false, nil, false, .unavailable),
            ("signed out, program on", false, nil, true, guest),
            ("signed out ignores a wallet left behind", false, .current(here), false, .unavailable),
            ("signed in, wallet not read", true, nil, true, .unavailable),
            ("joined", true, .current(here), true, .joined(S.holding(here))),
            ("turned off with a balance", true, .current(ended), false, .paused(S.holding(ended))),
            ("turned off, left with coins", true, .current(leftEnded), false, .paused(S.holding(leftEnded))),
            ("turned off, joined without coins", true, .current(empty), false, .paused(S.holding(empty))),
            ("turned off, never took part", true, .current(stranger), false, .unavailable),
            ("signed in, not joined", true, .current(left), true, .notJoined(signedIn: true, S.holding(left))),
            ("offline, joined before", true, last(true, true), false, .joined(kept(true))),
            ("offline, not joined before", true, last(true, false), false, .notJoined(signedIn: true, kept(false))),
            ("offline, off before", true, last(false, true), false, .paused(kept(true))),
            ("wallet route missing", true, .failed(.off), true, .unavailable),
            ("membership unknown", true, .failed(.offline), true, .unavailable),
            ("session ended, on", true, .failed(.sessionRequired), true, guest),
            ("session ended, off", true, .failed(.sessionRequired), false, .unavailable),
        ]
        for (name, signedIn, view, missionsPay, expected) in cases {
            XCTAssertEqual(CoinsProgram(signedIn: signedIn, view: view, missionsPay: missionsPay), expected, name)
        }
        XCTAssertTrue(CoinsProgram.paused(CoinsHolding(joined: true)).hasWallet, "B-BR-COIN-19: a member may still leave")
        XCTAssertEqual([S.joined(), guest, .paused(kept(true)), .unavailable].map(\.isOn), [true, true, false, false])
        XCTAssertEqual([S.joined(), .notJoined(signedIn: true, kept(false)), guest, .unavailable].map(\.hasWallet), [true, true, false, false])
    }

    /// B-BR-COIN-09, -15.
    func testEarningRoomFollowsSuspensionThenWeekThenDay() {
        let open = S.visit(.open)
        let cases: [(CoinsWallet, EarningRoom)] = [
            (S.wallet(), .open(stations: 2)),
            (S.wallet(dayVisits: 3), .dayFull(resetsAt: now + 3_600)),
            (S.wallet(dayVisits: 9), .dayFull(resetsAt: now + 3_600)),
            (S.wallet(dayVisits: 3, weekCoins: 100), .weekFull(resetsAt: now + 7_200)),
            (S.wallet(weekCoins: 130, suspended: true), .suspended),
            (S.wallet(offers: [S.offer(.suspended)]), .suspended),
            (S.wallet(visits: [open]), .open(stations: 1)),
            (S.wallet(dayVisits: 0, visits: ["a", "b", "c"].map { S.visit(.open, station: $0) }), .dayFull(resetsAt: now + 3_600)),
            (S.wallet(dayVisits: 0, visits: [open, open, open]), .open(stations: 2)),
            (S.wallet(dayVisits: 0, visits: [S.visit(.closed)]), .open(stations: 3)),
        ]
        for (wallet, expected) in cases { XCTAssertEqual(EarningRoom(wallet, at: now), expected) }

        let yesterday = S.visit(.open, at: now - day)
        XCTAssertEqual(S.wallet().stationsToday(at: now), 1)
        XCTAssertEqual(S.wallet(dayVisits: 0, visits: [open, yesterday, S.visit(station: "another")]).stationsToday(at: now), 1)
        XCTAssertEqual(S.wallet(dayVisits: 2, visits: [open, S.visit(.open, station: "another")]).stationsToday(at: now), 3)
        // A station pays once a day, whatever the number of photos.
        let ofOneStation: [(CoinsWallet, Int)] = [
            (S.wallet(dayVisits: 0, visits: [open, open, open]), 1),
            (S.wallet(visits: [open, S.visit(.pending)]), 1),
            (S.wallet(visits: [open, S.visit(.credited)]), 1),
            (S.wallet(dayVisits: 0, visits: [open, S.visit(.closed)]), 1),
            (S.wallet(visits: [open, S.visit(.pending, station: "another")]), 2),
        ]
        for (wallet, expected) in ofOneStation { XCTAssertEqual(wallet.stationsToday(at: now), expected) }
        let far = S.wallet(dayVisits: 0, visits: [open, S.visit(.open, station: "no-location")])
        XCTAssertEqual(far.stationsToday(at: now, unpaid: ["no-location"]), 1, "a visit that earns nothing takes no place of the day")
        XCTAssertEqual(EarningRoom(far, at: now, unpaid: ["no-location"]), .open(stations: 2))
    }

    /// B-BR-COIN-15, -16.
    func testExchangeCardListsEverythingThatIsMissing() throws {
        let readyAt = now + 3 * day + 1
        let waiting = CoinsFirstExchange(ready: false, accountReadyAt: readyAt, visits: 2, visitsNeeded: 5, days: 1, daysNeeded: 3)
        var ready = waiting
        ready.accountReadyAt = now
        ready.visits = 6
        ready.days = 2
        var young = waiting
        young.visits = 5
        young.days = 3
        func rich(_ reason: CoinsExchangeReason, _ available: Bool = false) -> CoinsWallet {
            S.wallet(balance: 100, offers: [S.offer(reason, available: available)])
        }
        let cases: [(CoinsWallet, [ExchangeStep])] = [
            (S.wallet(), [.missingCoins(35)]),
            (rich(.ok, true), []),
            (S.wallet(balance: 40, first: waiting, offers: [S.offer(.firstExchange)]),
             [.missingCoins(60), .accountAge(readyAt: readyAt, daysLeft: 4), .visits(done: 2, needed: 5, days: 1, daysNeeded: 3)]),
            (S.wallet(balance: 100, first: ready), [.visits(done: 6, needed: 5, days: 2, daysNeeded: 3)]),
            (S.wallet(balance: 100, first: young), [.accountAge(readyAt: readyAt, daysLeft: 4)]),
            (rich(.premiumActive), [.premiumActive]),
            (rich(.premiumBankFull), [.premiumBankFull]),
            (rich(.suspended), [.suspended(until: nil)]),
            (S.wallet(balance: 100, suspended: true, offers: [S.offer(.ok)]), [.suspended(until: nil)]),
            (rich(.off), [.programOff]),
            (S.wallet(enabled: false, balance: 100, offers: [S.offer(.ok)]), [.programOff]),
            (rich(.unknown), [.unknown]),
            (rich(.unknown, true), [.unknown]),
            (rich(.ok, false), [.unknown]),
            (S.wallet(balance: 90, offers: [S.offer(.ok, available: true)]), [.missingCoins(10)]),
        ]
        for (wallet, expected) in cases {
            let card = try XCTUnwrap(ExchangeCard(wallet, at: now))
            XCTAssertEqual(card.steps, expected)
            XCTAssertEqual(card.isPossible, expected.isEmpty)
        }
        XCTAssertNil(ExchangeCard(S.wallet(offers: []), at: now))
        let card = try XCTUnwrap(ExchangeCard(S.wallet(offers: [S.offer(coins: 300, id: "premium-30d"), S.offer()]), at: now))
        XCTAssertEqual(card.offer.id, "premium-7d")
        XCTAssertEqual(card.missingCoins, 35)
        XCTAssertEqual(card.fraction, 0.65, accuracy: 0.0001)
        XCTAssertEqual(ExchangeCard(S.wallet(balance: 250), at: now)?.fraction, 1)
        XCTAssertEqual(ExchangeCard(S.wallet(balance: 250), at: now)?.missingCoins, 0)
    }

    func testEachVisitTellsOneStory() {
        func earned(_ coins: Int, _ credited: Bool, _ review: Bool, _ line: EarningLine?, held: Bool = false) -> CoinVisitStory {
            .earned(coins: coins, credited: credited, inReview: review, line: line, held: held)
        }
        let cases: [(CoinVisit, CoinVisitStory)] = [
            (S.visit(.open), .checking),
            (S.visit(.pending, inReview: true), earned(20, false, true, .staleStation)),
            (S.visit(.credited, coins: 10, inReview: true), earned(10, true, false, .updatedPrice)),
            (S.visit(.credited, coins: 5), earned(5, true, false, .confirmation)),
            (S.visit(.pending, coins: 13), earned(13, false, false, nil)),
            (S.visit(.closed, reason: .tooFar), .noCoins(.tooFar)),
            (S.visit(.closed), .noCoins(.unknown)),
            (S.visit(.unknown), .unknown),
            // B-BR-COIN-12: the server releases once a minute, so nothing is late before ten minutes.
            (S.visit(releaseAt: now + 3_600), earned(20, false, false, .staleStation)),
            (S.visit(releaseAt: now - 600), earned(20, false, false, .staleStation)),
            (S.visit(releaseAt: now - 660), earned(20, false, false, .staleStation, held: true)),
            (S.visit(inReview: true, releaseAt: now - day), earned(20, false, true, .staleStation)),
            (S.visit(.credited, releaseAt: now - day), earned(20, true, false, .staleStation)),
        ]
        for (visit, expected) in cases { XCTAssertEqual(CoinVisitStory(visit, at: now), expected) }
    }

    /// B-BR-COIN-14.
    func testVisitsAndBalanceChangesFormOneListWithTheNewestFirst() {
        func entry(_ sequence: Int64, _ kind: CoinsLedgerKind, _ coins: Int, daysAgo: Double, visit: String? = nil, until: Date? = nil) -> CoinsLedgerEntry {
            CoinsLedgerEntry(sequence: sequence, kind: kind, coins: coins, balanceAfter: 0, visitId: visit, premiumUntil: until, at: now - daysAgo * day)
        }
        let pending = S.visit(id: "new"), paid = S.visit(.credited, at: now - 3 * day, id: "paid"), until = now + 5 * day
        let list = CoinsMovement.list(visits: [pending, paid], entries: [
            entry(4, .reversal, -15, daysAgo: 0, visit: "gone"), entry(3, .redeem, -100, daysAgo: 2, until: until),
            entry(2, .earn, 20, daysAgo: 1, visit: "paid"), entry(1, .earn, 10, daysAgo: 100, visit: "forgotten"),
        ])
        XCTAssertEqual(list.map(\.kind), [.visit(pending), .takenBack(coins: -15), .exchanged(coins: -100, premiumUntil: until), .visit(paid), .earlierVisit(coins: 10)])
        XCTAssertEqual(Set(list.map(\.id)).count, 5)
        let other = entry(9, .unknown, 7, daysAgo: 1)
        XCTAssertEqual(CoinsMovement.list(visits: [], entries: [other, other]).map(\.kind), [.other(coins: 7)])
    }

    /// Coin days are the days of Brasília.
    func testCoinDays() {
        XCTAssertEqual(CoinDay(S.date("2026-12-23T02:59:59Z")), S.today)
        XCTAssertEqual(CoinDay(S.date("2026-12-23T03:00:00Z")), CoinDay(iso: "2026-12-23"))
        XCTAssertEqual(CoinDay(iso: "2026-12-14")?.days(until: S.today), 8)
        XCTAssertEqual(S.today.days(until: CoinDay(S.now - 5 * day)), 0)
        for text in ["2026-02-30", "yesterday", "2026-13-01", "2026-1-1", "2026-12-14T00:00:00Z", ""] { XCTAssertNil(CoinDay(iso: text), text) }
        XCTAssertEqual(CoinMonth(iso: "2026-12"), S.month)
        XCTAssertNil(CoinMonth(iso: "2026-13"))
    }
}

final class CoinsCommunityRulesTests: XCTestCase {
    private typealias S = CoinsSample
    private let now = CoinsSample.now
    private var near: MissionList {
        MissionList(coins: 20, missions: [S.mission("c", 1_400), S.mission("a", 350), S.mission("a", 350), S.mission("d", 2_100), S.mission("b", 800), S.mission("e", 3_000)])
    }

    /// B-BR-COIN-22.
    func testNearestMissionIsTheHeroAndThreeRowsFollow() {
        let board = MissionBoard(near)
        XCTAssertEqual(board.hero?.stationId, "a")
        XCTAssertTrue(board.heroIsNearest)
        XCTAssertEqual(board.rows.map(\.stationId), ["b", "c", "d"])
        XCTAssertEqual(board.all.map(\.stationId), ["a", "b", "c", "d", "e"])
        XCTAssertEqual(board.coins, 20)
        let city = MissionBoard(MissionList(coins: 20, missions: [S.mission("1", name: "Zé"), S.mission("2", name: "Álamo"), S.mission("3", name: "beta")]))
        XCTAssertEqual(city.all.map(\.stationId), ["2", "3", "1"])
        XCTAssertFalse(city.heroIsNearest)
        XCTAssertEqual(MissionBoard(near, sent: ["a"]).hero?.stationId, "b")
        XCTAssertNil(MissionBoard(MissionList(coins: 20, missions: [S.mission("a")]), sent: ["a"]).hero)
        XCTAssertEqual(MissionBoard(nil), .empty)
        XCTAssertEqual([S.mission("a", daysAgo: 9), S.mission("a", daysAgo: 0), S.mission("a", daysAgo: -1), S.mission("a")]
            .map { $0.daysWithoutPrice(on: S.today) }, [9, 0, 0, nil])
        XCTAssertFalse(S.mission("a", pin: false).hasPin)
        XCTAssertFalse("\(MissionQuery.near(latitude: -12.5, longitude: -55.7))".contains("12.5"))
    }

    /// B-BR-COIN-19: without the program the tab is the tab of today.
    func testTheTabShowsRoomAndGuardianOnlyFromRealAnswers() throws {
        XCTAssertNil(CommunityCoinsTab(program: .unavailable, missions: near, standing: S.standing(), at: now))
        XCTAssertNil(CommunityCoinsTab(program: .paused(S.holding(S.wallet(enabled: false))), missions: near, standing: S.standing(), at: now))
        let titles = [("1", "Posto B", 4), ("2", "Posto A", 4), ("3", "Posto C", 3)].map { OwnGuardianship(stationId: $0.0, stationName: $0.1, days: $0.2) }
        let tab = try XCTUnwrap(CommunityCoinsTab(program: S.joined(), missions: near, standing: S.standing(guardianOf: titles), at: now, sent: ["a"]))
        XCTAssertEqual(tab.board.hero?.stationId, "b")
        XCTAssertEqual(tab.room, .open(stations: 2))
        XCTAssertEqual(tab.exchange?.missingCoins, 35)
        XCTAssertEqual(tab.guardian?.stationName, "Posto A")

        let guest = try XCTUnwrap(CommunityCoinsTab(program: .notJoined(signedIn: false, CoinsHolding()), missions: near, standing: nil, at: now))
        XCTAssertEqual(guest.board.hero?.stationId, "a")
        XCTAssertNil(guest.room)
        XCTAssertNil(guest.exchange)
        XCTAssertNil(guest.guardian)

        let represents = S.joined(S.wallet(visits: [S.visit(.open)], ownStations: ["b"]))
        let own = try XCTUnwrap(CommunityCoinsTab(program: represents, missions: near, standing: nil, at: now, sent: ["a"]))
        XCTAssertEqual(own.board.hero?.stationId, "c", "B-BR-COIN-07: the own station is no mission")
        XCTAssertEqual(own.room, .open(stations: 1))

        let stale = try XCTUnwrap(CommunityCoinsTab(program: S.joined(lastKnownAt: now), missions: nil, standing: S.standing(), at: now))
        XCTAssertNil(stale.room, "yesterday's limits promise nothing")
        XCTAssertEqual(stale.exchange?.missingCoins, 35)
        XCTAssertNil(stale.board.hero)
    }

    /// B-BR-COIN-09.
    func testAMissionNamesNoAmountToWhoCanEarnNoMoreNow() throws {
        func coins(_ wallet: CoinsWallet, lastKnownAt: Date? = nil, unpaid: Set<String> = []) throws -> Int? {
            let tab = try XCTUnwrap(CommunityCoinsTab(
                program: S.joined(wallet, lastKnownAt: lastKnownAt), missions: near, standing: nil, at: now, unpaid: unpaid
            ))
            XCTAssertEqual(tab.board.hero?.stationId, "a", "the station still needs its price")
            return tab.board.coins
        }
        let settling = ["s0", "s1"].map { S.visit(.open, station: $0) }
        XCTAssertEqual(try coins(S.wallet()), 20)
        for full in [S.wallet(dayVisits: 3), S.wallet(visits: settling), S.wallet(weekCoins: 100), S.wallet(suspended: true)] {
            XCTAssertNil(try coins(full))
        }
        XCTAssertEqual(try coins(S.wallet(visits: settling), unpaid: ["s0"]), 20)
        XCTAssertEqual(try coins(S.wallet(dayVisits: 3), lastKnownAt: now), 20, "the limits of an old answer are not those of now")
        XCTAssertEqual(MissionBoard(near).coins, 20)
    }

    /// B-BR-COIN-23.
    func testPodiumHoldsNoneToThreeDriversAndTheOwnRowAppearsOnce() throws {
        let five = MonthlyRanking(month: S.month, drivers: try [(1, 18), (2, 14), (3, 11), (4, 9), (5, 6)].map(S.driver))
        let board = RankingBoard(five, area: .city, ownAlias: "aaaa-bbbb-0004", standing: S.standing(9, 4))
        XCTAssertEqual(board.podium.map(\.entry.place), [1, 2, 3])
        XCTAssertEqual(board.rows.map(\.isOwn), [true, false])
        XCTAssertNil(board.ownBelow)
        XCTAssertEqual(RankingBoard(five, area: .city, standing: S.standing(9, 4)).rows.map(\.isOwn), [true, false])
        let moved = RankingBoard(five, area: .city, standing: S.standing(10, 4))
        XCTAssertTrue(moved.rows.allSatisfy { !$0.isOwn } && moved.ownBelow == nil, "a changed count is not guessed and not repeated")
        XCTAssertTrue(RankingBoard(five, area: .city, ownAlias: "aaaa-bbbb-0002", standing: nil).podium[1].isOwn)
        let nobody = "zzzz-zzzz-zzzz"
        XCTAssertEqual(RankingBoard(five, area: .state, ownAlias: nobody, standing: S.standing()).ownBelow, AreaStanding(place: 30, visits: 12))
        XCTAssertNil(RankingBoard(five, area: .brazil, ownAlias: nobody, standing: S.standing()).ownBelow)
        XCTAssertEqual(RankingBoard(five, area: .city, ownAlias: nobody, standing: S.standing(3, nil, nil)).ownBelow, AreaStanding(place: nil, visits: 3))
        XCTAssertNil(RankingBoard(five, area: .city, ownAlias: nobody, standing: S.standing(0, nil, nil)).ownBelow)
        let november = try XCTUnwrap(CoinMonth(iso: "2026-11"))
        XCTAssertNil(RankingBoard(five, area: .city, ownAlias: nobody, standing: S.standing(9, 40, month: november)).ownBelow)
        for count in 0...2 {
            let few = RankingBoard(MonthlyRanking(month: S.month, drivers: Array(five.drivers.prefix(count))), area: .city, standing: nil)
            XCTAssertEqual(few.podium.count, count)
            XCTAssertTrue(few.rows.isEmpty)
            XCTAssertEqual(few.isEmpty, count == 0)
        }
    }

    // MARK: Price sent

    private func facts(_ edit: (inout PriceSentFacts) -> Void = { _ in }) -> PriceSentFacts {
        let missions = MissionList(coins: 20, missions: [S.mission("a", 40, daysAgo: 9), S.mission("b", 800), S.mission("nopin", 900, pin: false)])
        var facts = PriceSentFacts(stationId: "a", program: S.joined(), missionsBefore: missions, locationSent: true, goalBefore: S.goal(5),
                                   goalAfter: S.goal(6), standingAfter: S.standing(), now: now, readAt: now)
        edit(&facts)
        return facts
    }

    func testAnAmountAppearsOnlyWhenNothingVisibleContradictsIt() {
        func with(_ wallet: CoinsWallet, _ edit: (inout PriceSentFacts) -> Void = { _ in }) -> PriceSentFacts {
            facts { $0.program = S.joined(wallet); edit(&$0) }
        }
        func at(_ meters: Double?) -> MissionList { MissionList(coins: 20, missions: [S.mission("a", meters)]) }
        let open = S.visit(.open), midnight = S.date("2026-12-23T03:00:00Z")
        let cases: [(String, PriceSentFacts, SentCoins?)] = [
            ("mission, joined, location", facts(), .pending(20)),
            ("not a mission", facts { $0.stationId = "z" }, .checking),
            ("missions not read", facts { $0.missionsBefore = nil }, .checking),
            ("missions without amount", facts { $0.missionsBefore?.coins = nil }, .checking),
            ("station without a pin goes to a person", facts { $0.stationId = "nopin" }, .checking),
            ("near for every accuracy", facts { $0.missionsBefore = at(150) }, .pending(20)),
            ("near only with a poor accuracy", facts { $0.missionsBefore = at(151) }, .checking),
            ("distance not known", facts { $0.missionsBefore = at(nil) }, .checking),
            ("the price is still validated", facts { $0.stillValidating = true }, .checking),
            ("ten minutes of review", facts { $0.readAt = now - 600 }, .pending(20)),
            ("a longer review", facts { $0.readAt = now - 660 }, .checking),
            ("a limit of hours ago", with(S.wallet(dayVisits: 3)) { $0.readAt = now - 21_600 }, .checking),
            ("the coin day changed", facts { $0.readAt = midnight - 60; $0.now = midnight }, .checking),
            ("last known wallet", facts { $0.program = S.joined(lastKnownAt: now) }, .checking),
            ("no location", facts { $0.locationSent = false }, .some(.none(.noLocation))),
            ("not joined", facts { $0.program = .notJoined(signedIn: true, CoinsHolding()) }, .some(.none(.notJoined))),
            ("day full", with(S.wallet(dayVisits: 3)), .some(.none(.dayFull))),
            ("week full", with(S.wallet(weekCoins: 100)), .some(.none(.weekFull))),
            ("suspended", with(S.wallet(suspended: true)), .some(.none(.suspended))),
            ("the week limit would cut it", with(S.wallet(weekCoins: 81)), .checking),
            ("exactly the rest of the week", with(S.wallet(weekCoins: 80)), .pending(20)),
            ("two stations still settling fill the day", with(S.wallet(visits: [open, S.visit(.open, station: "another")])), .checking),
            ("two photos of one station still settling are one", with(S.wallet(visits: [open, open])), .pending(20)),
            ("of those two, one earns nothing", with(S.wallet(visits: [open, S.visit(.open, station: "far")])) { $0.unpaid = ["far"] }, .pending(20)),
            ("blocked by community trust", with(S.wallet(offers: [S.offer(.suspended)])), .some(.none(.suspended))),
            ("own station", with(S.wallet(ownStations: ["a"])) { $0.locationSent = false }, .some(.none(.ownStation))),
            ("the program was turned off", facts { $0.program = .paused(S.holding(S.wallet(enabled: false))) }, nil),
            ("one settling may use the rest of the week", with(S.wallet(weekCoins: 80, visits: [open])), .checking),
            ("yesterday's open visit is not of today", with(S.wallet(dayVisits: 2, visits: [S.visit(.open, at: now - 86_400)])), .pending(20)),
        ]
        for (name, facts, expected) in cases { XCTAssertEqual(SentCoins(facts), expected, name) }
    }

    /// B-BR-COIN-21.
    func testThePersonIsCreditedWithAMarkOnlyWhenTheReadsProveIt() {
        let cases: [(CityGoal?, CityGoal, SentGoal.Step)] = [
            (S.goal(5), S.goal(6), .halfReached), (S.goal(11), S.goal(12), .completed), (S.goal(2, 5), S.goal(3, 5), .halfReached),
            (S.goal(0, 1), S.goal(1, 1), .completed), (S.goal(6), S.goal(7), .progress), (S.goal(4), S.goal(6), .progress),
            (S.goal(6), S.goal(6), .progress), (S.goal(5, 11), S.goal(6), .progress), (S.goal(13), S.goal(14), .progress), (nil, S.goal(6), .progress),
        ]
        for (before, after, step) in cases {
            let said = SentGoal(before: before, after: after)
            XCTAssertEqual(said?.step, step)
            XCTAssertEqual(said?.goal, after)
        }
        XCTAssertNil(SentGoal(before: S.goal(5), after: nil))
        var other = S.goal(5)
        other.city = Municipality(ibgeCode: "3550308", name: "São Paulo", state: .SP)
        XCTAssertEqual(SentGoal(before: other, after: S.goal(6))?.step, .progress, "a goal of another city is never compared")
        XCTAssertEqual([S.goal(0), S.goal(6), S.goal(30), S.goal(2, 5)].map(\.fraction), [0, 0.5, 1, 0.4])
    }

    /// B-BR-COIN-25.
    func testVisitsLine() {
        func line(_ place: Int?, _ next: Int?, _ missing: Int?) -> SentVisits { SentVisits(month: S.month, visits: 10, place: place, nextPlace: next, missing: missing) }
        XCTAssertEqual(SentVisits(S.standing()), line(4, 3, 1))
        XCTAssertEqual(SentVisits(S.standing(10, 4, 15)), line(4, 3, 5))
        XCTAssertEqual(SentVisits(S.standing(10, 4, 10)), line(4, 3, 1))
        XCTAssertEqual(SentVisits(S.standing(10, 1, nil)), line(1, nil, nil))
        XCTAssertEqual(SentVisits(S.standing(10, nil, nil)), line(nil, nil, nil))
        XCTAssertNil(SentVisits(S.standing(0, nil, nil)))
        XCTAssertNil(SentVisits(nil))
    }

    func testSummaryNamesTheMissionSentAndTheNextOne() throws {
        let summary = try XCTUnwrap(PriceSentSummary(facts()))
        XCTAssertEqual(summary.daysWithoutPrice, 9)
        XCTAssertEqual(summary.mission?.stationId, "a")
        XCTAssertEqual(summary.next?.stationId, "b")
        XCTAssertEqual(PriceSentSummary(facts(), sent: ["b"])?.next?.stationId, "nopin")
        XCTAssertEqual(PriceSentSummary(facts { $0.program = S.joined(S.wallet(ownStations: ["b"])) })?.next?.stationId, "nopin", "B-BR-COIN-07")
        XCTAssertNil(PriceSentSummary(facts { $0.program = .unavailable }))
        let late = try XCTUnwrap(PriceSentSummary(facts { $0.readAt = now - 21_600 }))
        XCTAssertNil(late.mission)
        XCTAssertEqual(late.goal?.step, .progress)
        XCTAssertEqual(late.next?.stationId, "b")
    }
}
