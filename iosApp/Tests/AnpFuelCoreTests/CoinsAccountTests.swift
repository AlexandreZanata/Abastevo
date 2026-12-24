import XCTest
@testable import AnpFuelCore

/// Answers what a test puts there and records what it was asked.
@MainActor
final class CoinsFakeServer: CoinsGateway, CommunityMissionsGateway {
    var walletAnswer: (String) -> CoinsResult<CoinsWallet> = { _ in .failure(.unavailable) }
    var ledgerAnswer: CoinsResult<CoinsLedgerPage> = .success(CoinsLedgerPage(entries: [], nextBefore: nil))
    var membership: CoinsResult<CoinsMembership> = .success(CoinsMembership(joined: true))
    var redemptions: [CoinsResult<CoinsRedemption>] = []
    var missionsAnswer: CoinsResult<MissionList> = .success(MissionList(coins: 20, missions: []))
    var goalAnswer: CoinsResult<CityGoal?> = .success(nil)
    var rankingAnswer: CoinsResult<MonthlyRanking> = .failure(.off)
    var guardianAnswer: CoinsResult<StationGuardian?> = .success(nil)
    var standingAnswer: CoinsResult<OwnStanding> = .failure(.off)
    var duringCall: () -> Void = {}

    private(set) var calls: [String] = []
    private(set) var operations: [String] = []
    private(set) var queries: [MissionQuery] = []

    func count(_ call: String) -> Int { calls.filter { $0 == call }.count }

    private func answer<Value>(_ call: String, _ value: Value) async -> Value {
        calls.append(call)
        duringCall()
        await Task.yield()
        return value
    }

    func wallet(owner: String) async -> CoinsResult<CoinsWallet> { await answer("wallet", walletAnswer(owner)) }
    func ledger(owner: String, before: Int64?) async -> CoinsResult<CoinsLedgerPage> { await answer("ledger", ledgerAnswer) }
    func join(owner: String, installationId: String, termsVersion: String) async -> CoinsResult<CoinsMembership> { await answer("join \(installationId) \(termsVersion)", membership) }
    func leave(owner: String) async -> CoinsResult<CoinsMembership> { await answer("leave", membership) }
    func showGuardian(owner: String, _ show: Bool) async -> CoinsResult<CoinsMembership> { await answer("guardian \(show)", membership) }

    func redeem(owner: String, offer: String, operation: String) async -> CoinsResult<CoinsRedemption> {
        operations.append(operation)
        let next = redemptions.count > 1 ? redemptions.removeFirst() : redemptions.first ?? .failure(.unavailable)
        return await answer("redeem", next)
    }

    func missions(_ query: MissionQuery) async -> CoinsResult<MissionList> {
        queries.append(query)
        return await answer("missions", missionsAnswer)
    }

    func goal(_ city: Municipality) async -> CoinsResult<CityGoal?> { await answer("goal", goalAnswer) }
    func monthlyRanking(_ area: CommunityDriverArea, city: Municipality?) async -> CoinsResult<MonthlyRanking> { await answer("ranking", rankingAnswer) }
    func guardian(stationId: String) async -> CoinsResult<StationGuardian?> { await answer("station", guardianAnswer) }
    func standing(owner: String, city: Municipality) async -> CoinsResult<OwnStanding> { await answer("standing", standingAnswer) }
}

@MainActor
final class CoinsMemoryStore: CoinsStoring {
    var snapshot: CoinsSnapshot?
    private(set) var exchange: CoinsExchange?
    var canWrite = true
    var installation: String? = "installation"
    private(set) var installationsAsked = 0

    func save(_ exchange: CoinsExchange?) -> Bool {
        if canWrite { self.exchange = exchange }
        return canWrite
    }

    func installationForJoining() -> String? {
        installationsAsked += 1
        return installation
    }
}

@MainActor
final class CoinsAccountTests: XCTestCase {
    private typealias S = CoinsSample
    private let now = CoinsSample.now
    private var week: Date { now + 7 * 86_400 }
    private let server = CoinsFakeServer()
    private let store = CoinsMemoryStore()
    private var session: String? = "a"
    private var ids = 0

    /// A new instance is the app after a restart: only the store stays.
    private func process() -> CoinsAccount {
        CoinsAccount(gateway: server, store: store, session: { self.session }, clock: { CoinsSample.now }, newId: { self.ids += 1; return "op-\(self.ids)" })
    }

    private func done(_ balance: Int, _ until: Date) -> CoinsResult<CoinsRedemption> { .success(CoinsRedemption(balance: balance, premiumUntil: until)) }
    private func snapshot(_ owner: String = "a", enabled: Bool = true, joined: Bool = true, balance: Int = 65, pending: Int = 20) -> CoinsSnapshot {
        CoinsSnapshot(accountId: owner, enabled: enabled, joined: joined, balance: balance, pendingCoins: pending, savedAt: now)
    }

    func testTheWalletIsKeptAndMarkedAsLastKnownWhenTheNetworkFails() async {
        let account = process()
        XCTAssertNil(account.lastKnown())
        server.walletAnswer = { _ in .success(S.wallet()) }
        let first = await account.wallet()
        XCTAssertEqual(first, .current(S.wallet()))
        XCTAssertEqual(store.snapshot, snapshot())
        for failure in [CoinsFailure.offline, .unavailable] {
            server.walletAnswer = { _ in .failure(failure) }
            let view = await account.wallet()
            XCTAssertEqual(view, .lastKnown(snapshot(), S.wallet(), failure))
        }
        let restarted = process()
        XCTAssertEqual(restarted.lastKnown(), .lastKnown(snapshot(), nil, .offline))
        let after = await restarted.wallet()
        XCTAssertEqual(after, .lastKnown(snapshot(), nil, .unavailable))
        XCTAssertEqual(store.installationsAsked, 0)
    }

    func testAnotherAccountNeverSeesTheWalletOfTheFirstOne() async {
        let account = process()
        server.walletAnswer = { _ in .success(S.wallet()) }
        _ = await account.wallet()
        session = "b"
        server.walletAnswer = { _ in .failure(.offline) }
        XCTAssertNil(account.lastKnown())
        XCTAssertFalse(account.hasJoined)
        let other = await account.wallet()
        XCTAssertEqual(other, .failed(.offline))
        session = nil
        let none = await account.wallet()
        XCTAssertNil(none)
        XCTAssertFalse(account.isSignedIn)
        let join = await account.join(termsVersion: "terms-1")
        XCTAssertEqual(join, .failure(.sessionRequired))
        XCTAssertEqual(store.installationsAsked, 0)
    }

    func testAnAnswerForAnAccountThatLeftIsDropped() async {
        let account = process()
        server.walletAnswer = { _ in .success(S.wallet()) }
        server.duringCall = { self.session = "b" }
        let view = await account.wallet()
        XCTAssertEqual(view, .failed(.sessionRequired))
        server.duringCall = { self.session = "a" }
        server.membership = .success(CoinsMembership(joined: false))
        let left = await account.leave()
        XCTAssertEqual(left, .failure(.sessionRequired))
        XCTAssertNil(store.snapshot)
    }

    /// B-BR-COIN-17, -19.
    func testAServerWithoutTheProgramEndsTheMembershipOnThePhone() async {
        store.snapshot = snapshot()
        XCTAssertTrue(process().hasJoined)
        server.walletAnswer = { _ in .failure(.off) }
        let account = process()
        let view = await account.wallet()
        XCTAssertEqual(view, .failed(.off))
        XCTAssertFalse(account.hasJoined)
        for kept in [snapshot(joined: false), snapshot(enabled: false), snapshot("b")] {
            store.snapshot = kept
            XCTAssertFalse(account.hasJoined)
        }
    }

    /// B-BR-COIN-01, -02.
    func testJoiningAndLeavingChangeTheMembershipAtOnce() async {
        let account = process()
        let joined = await account.join(termsVersion: "terms-1")
        XCTAssertEqual(joined, .success(CoinsMembership(joined: true)))
        XCTAssertEqual(server.calls, ["join installation terms-1"])
        XCTAssertTrue(account.hasJoined)
        server.walletAnswer = { _ in .success(S.wallet()) }
        _ = await account.wallet()
        server.membership = .success(CoinsMembership(joined: false))
        _ = await account.leave()
        XCTAssertFalse(account.hasJoined)
        XCTAssertEqual(store.snapshot?.balance, 65, "leaving keeps the balance")
        guard case .lastKnown(_, let wallet, _) = account.lastKnown() else { return XCTFail("no wallet") }
        XCTAssertEqual(wallet?.membership.joined, false)
    }

    func testARefusedJoinChangesNothing() async {
        server.membership = .failure(.deviceInUse)
        let account = process()
        let refused = await account.join(termsVersion: "terms-1")
        XCTAssertEqual(refused, .failure(.deviceInUse))
        XCTAssertNil(store.snapshot)
        store.installation = nil
        let unable = await account.join(termsVersion: "terms-1")
        XCTAssertEqual(unable, .failure(.unavailable))
        XCTAssertEqual(server.calls.count, 1)
    }

    // MARK: B-BR-COIN-16

    func testAnExchangeWithoutAnAnswerRepeatsItsOperation() async {
        store.snapshot = snapshot(balance: 100, pending: 0)
        server.redemptions = [.failure(.offline), .failure(.unavailable), done(0, now), .failure(.insufficientBalance), .failure(.premiumActive)]
        let account = process()
        for _ in 0..<5 { _ = await account.redeem(offer: "premium-7d") }
        XCTAssertEqual(server.operations, ["op-1", "op-1", "op-1", "op-2", "op-3"])
        XCTAssertEqual(store.snapshot?.balance, 0)
    }

    func testAProgramThatClosedSaysNothingAboutAnExchangeWithoutAnAnswer() async {
        server.redemptions = [.failure(.off), .failure(.offline), .failure(.off), done(0, now), .failure(.off)]
        let account = process()
        var told: [CoinsResult<CoinsRedemption>] = []
        for _ in 0..<5 { told.append(await account.redeem(offer: "premium-7d")) }
        XCTAssertEqual(server.operations, ["op-1", "op-2", "op-2", "op-2", "op-3"])
        XCTAssertEqual(told, [.failure(.off), .failure(.offline), .failure(.unavailable), done(0, now), .failure(.off)])
    }

    /// The screen says "try again: your coins are never spent twice", also to somebody who has coins for two exchanges.
    func testARepeatedTapConfirmsTheLostExchangeAndNeverMakesASecondOne() async {
        server.redemptions = [.failure(.offline), done(100, week)]
        server.walletAnswer = { _ in .success(S.wallet(balance: 200)) }
        let account = process()
        _ = await account.wallet()
        _ = await account.redeem(offer: "premium-7d")
        server.walletAnswer = { _ in .success(S.wallet(balance: 100, premiumUntil: self.week)) }
        _ = await account.wallet()
        let second = await account.redeem(offer: "premium-7d")
        XCTAssertEqual(second, done(100, week))
        XCTAssertEqual(server.operations, ["op-1", "op-1"])
        _ = await account.redeem(offer: "premium-7d")
        XCTAssertEqual(server.operations.last, "op-2")
    }

    func testTwoTapsAtOnceWaitForEachOther() async {
        server.redemptions = [.failure(.offline), done(0, week)]
        let account = process()
        async let one = account.redeem(offer: "premium-7d")
        async let two = account.redeem(offer: "premium-7d")
        let answers = await [one, two]
        XCTAssertEqual(server.operations, ["op-1", "op-1"])
        XCTAssertEqual(answers.filter { $0.value != nil }.count, 1)
        XCTAssertNil(store.exchange)
    }

    func testTheLedgerTellsTheResultOfALostExchangeOnceAndTheNextOneIsNew() async {
        func page(_ entries: [CoinsLedgerEntry]) -> CoinsResult<CoinsLedgerPage> { .success(CoinsLedgerPage(entries: entries, nextBefore: nil)) }
        let earned = CoinsLedgerEntry(sequence: 5, kind: .earn, coins: 20, balanceAfter: 100, visitId: "visit", premiumUntil: nil, at: now)
        func spent(_ sequence: Int64, _ until: Date) -> CoinsLedgerEntry {
            CoinsLedgerEntry(sequence: sequence, kind: .redeem, coins: -100, balanceAfter: 0, visitId: nil, premiumUntil: until, at: now)
        }
        server.redemptions = [.failure(.offline), done(0, week + 1)]
        server.ledgerAnswer = page([earned, spent(1, now)])
        let account = process()
        _ = await account.ledger()
        _ = await account.redeem(offer: "premium-7d")
        let early = await account.confirmedExchange()
        XCTAssertNil(early, "only an entry newer than the request proves it")
        server.ledgerAnswer = page([spent(6, week), earned, spent(1, now)])
        let restarted = process()
        _ = await restarted.ledger()
        session = "b"
        let other = await restarted.confirmedExchange()
        XCTAssertNil(other)
        session = "a"
        let proven = await restarted.confirmedExchange()
        XCTAssertEqual(proven, week)
        let again = await restarted.confirmedExchange()
        XCTAssertNil(again)
        _ = await restarted.redeem(offer: "premium-7d")
        XCTAssertEqual(server.operations, ["op-1", "op-2"])
    }

    func testARepetitionWhoseDaysAreOverMakesTheExchangeThatThePersonAsksForNow() async {
        _ = store.save(CoinsExchange(accountId: "a", offerId: "premium-7d", operationId: "lost", ledgerBefore: nil))
        server.redemptions = [done(0, now - 1), done(0, now - 1), done(0, week)]
        server.walletAnswer = { _ in .failure(.offline) }
        let account = process()
        let doubt = await account.redeem(offer: "premium-7d")
        XCTAssertEqual(doubt, .failure(.unavailable))
        XCTAssertEqual(store.exchange?.operationId, "lost", "nothing is decided without the server")
        server.walletAnswer = { _ in .success(S.wallet(balance: 100)) }
        let fresh = await account.redeem(offer: "premium-7d")
        XCTAssertEqual(fresh, done(0, week))
        XCTAssertEqual(server.operations, ["lost", "lost", "op-1"])
        XCTAssertNil(store.exchange)
    }

    func testAPhoneClockThatRunsAheadNeverSpendsTwice() async {
        _ = store.save(CoinsExchange(accountId: "a", offerId: "premium-7d", operationId: "lost", ledgerBefore: nil))
        server.redemptions = [done(100, now - 1)]
        server.walletAnswer = { _ in .success(S.wallet(balance: 100, premiumUntil: self.now - 1)) }
        let answer = await process().redeem(offer: "premium-7d")
        XCTAssertEqual(answer, done(100, now - 1))
        XCTAssertEqual(server.operations, ["lost"])
    }

    func testAnExchangeWithoutAnAnswerSurvivesTheProcessAndAProgramThatIsOff() async {
        server.redemptions = [.failure(.offline), .failure(.off), done(0, now), .failure(.off)]
        server.walletAnswer = { _ in .failure(.off) }
        _ = await process().redeem(offer: "premium-7d")
        XCTAssertEqual(store.exchange?.operationId, "op-1")
        _ = await process().wallet()
        let off = await process().redeem(offer: "premium-7d")
        XCTAssertEqual(off, .failure(.unavailable))
        let known = await process().redeem(offer: "premium-7d")
        XCTAssertEqual(known, done(0, now))
        XCTAssertNil(store.exchange)
        _ = await process().redeem(offer: "premium-7d")
        XCTAssertEqual(server.operations, ["op-1", "op-1", "op-1", "op-2"])
    }

    func testAnExchangeThatThePhoneCannotRememberIsNotSentAndAnOpenOneBelongsToItsAccount() async {
        store.canWrite = false
        let account = process()
        let answer = await account.redeem(offer: "premium-7d")
        XCTAssertEqual(answer, .failure(.unavailable))
        XCTAssertTrue(server.operations.isEmpty)
        store.canWrite = true
        server.redemptions = [.failure(.offline)]
        _ = await account.redeem(offer: "premium-7d")
        session = "b"
        _ = await account.redeem(offer: "premium-7d")
        XCTAssertEqual(Set(server.operations).count, 2)
    }

    // MARK: Files

    func testTheFilesKeepTheWalletTheExchangeAndTheInstallation() throws {
        let folder = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: folder) }
        let files = { CoinsFileStore(directory: folder) }
        XCTAssertNil(files().snapshot)
        XCTAssertNil(files().exchange)
        let id = try XCTUnwrap(files().installationForJoining())
        XCTAssertTrue(CommunityWire.isUuid(id))
        files().snapshot = snapshot()
        let open = CoinsExchange(accountId: "a", offerId: "premium-7d", operationId: "op", ledgerBefore: 4)
        XCTAssertTrue(files().save(open))
        XCTAssertEqual(files().snapshot, snapshot())
        XCTAssertEqual(files().exchange, open)
        files().forgetAccount()
        XCTAssertNil(files().snapshot)
        XCTAssertNil(files().exchange)
        XCTAssertEqual(files().installationForJoining(), id, "B-BR-COIN-02: the identifier outlives a sign-out")
        for name in ["coins-wallet-v1.json", "coins-exchange-v1.json", "coins-installation-v1.json"] {
            try Data("broken".utf8).write(to: folder.appendingPathComponent(name))
        }
        XCTAssertNil(files().snapshot)
        XCTAssertNil(files().exchange)
        XCTAssertNotNil(files().installationForJoining())
        let blocked = CoinsFileStore(directory: folder.appendingPathComponent("coins-wallet-v1.json"))
        XCTAssertNil(blocked.installationForJoining(), "an identifier that the phone cannot keep is no identifier")
        XCTAssertFalse(blocked.save(open))
    }

    // MARK: Off memory

    func testAnOlderServerIsAskedOnceForEachRoute() async {
        var clock = now
        let memory = CoinsClosedMemory(coins: server, community: server, clock: { clock })
        server.walletAnswer = { _ in .failure(.off) }
        server.missionsAnswer = .failure(.off)
        server.goalAnswer = .failure(.off)
        server.guardianAnswer = .failure(.off)
        for round in 0..<3 {
            _ = await memory.wallet(owner: "account-\(round)")
            _ = await memory.missions(round == 1 ? .near(latitude: -12.5, longitude: -55.7) : .city(S.city))
            _ = await memory.goal(S.city)
            _ = await memory.monthlyRanking(CommunityDriverArea.allCases[round], city: S.city)
            _ = await memory.guardian(stationId: "station-\(round)")
            let standing = await memory.standing(owner: "account-\(round)", city: S.city)
            XCTAssertEqual(standing, .failure(.off))
        }
        XCTAssertEqual(server.calls.sorted(), ["goal", "missions", "ranking", "standing", "station", "wallet"])
        clock = now + CoinsClosedMemory.closedFor + 1
        _ = await memory.wallet(owner: "a")
        clock = now - 86_400
        _ = await memory.wallet(owner: "a")
        XCTAssertEqual(server.count("wallet"), 3)
        // A command always goes to the server and asks everything again.
        _ = await memory.leave(owner: "a")
        for _ in 0..<2 { _ = await memory.wallet(owner: "a") }
        XCTAssertEqual(server.count("wallet"), 4)
    }

    func testAProgramSwitchedOffIsRememberedForTheSameAccountAndCityAndAnOpenOneNever() async {
        let memory = CoinsClosedMemory(coins: server, community: server, clock: { CoinsSample.now })
        server.walletAnswer = { _ in .success(S.wallet(enabled: false)) }
        server.missionsAnswer = .success(MissionList(coins: nil, missions: []))
        for owner in ["a", "a", "a", "b"] { _ = await memory.wallet(owner: owner) }
        XCTAssertEqual(server.count("wallet"), 2)
        for _ in 0..<3 { _ = await memory.missions(.city(S.city)) }
        XCTAssertEqual(server.count("missions"), 1)
        for _ in 0..<2 { _ = await memory.missions(.near(latitude: -12.5, longitude: -55.7)) }
        XCTAssertEqual(server.count("missions"), 3)
        server.walletAnswer = { _ in .success(S.wallet()) }
        for _ in 0..<2 { _ = await memory.wallet(owner: "c") }
        XCTAssertEqual(server.count("wallet"), 4)
        for failure in CoinsFailure.allCases where failure != .off {
            server.goalAnswer = .failure(failure)
            let answer = await memory.goal(S.city)
            XCTAssertEqual(answer, .failure(failure))
        }
        XCTAssertEqual(server.count("goal"), CoinsFailure.allCases.count - 1)
    }
}

@MainActor
final class CoinsMissionsMemoryTests: XCTestCase {
    private typealias S = CoinsSample
    private let server = CoinsFakeServer()
    private var session: String? = "a"
    private var clock = CoinsSample.now
    private lazy var missions = CommunityMissions(gateway: server, session: { self.session }, clock: { self.clock })
    private let list = MissionList(coins: 20, missions: [CoinsSample.mission("s", 350)])

    func testAPositionWinsOverTheCityAndNothingIsAskedWithoutBoth() async {
        let nothing = await missions.missions(position: nil, city: nil)
        XCTAssertNil(nothing)
        _ = await missions.missions(position: (-12.5, -55.7), city: S.city)
        _ = await missions.missions(position: nil, city: S.city)
        XCTAssertEqual(server.queries, [.near(latitude: -12.5, longitude: -55.7), .city(S.city)])
    }

    func testMissionsOfTenMinutesAgoProveNothingAndAFailureKeepsTheLastOnes() async {
        let other = Municipality(ibgeCode: "5103403", name: "Cuiabá", state: .MT)
        XCTAssertNil(missions.recentMissions())
        server.missionsAnswer = .success(list)
        _ = await missions.missions(position: nil, city: S.city)
        server.missionsAnswer = .failure(.offline)
        _ = await missions.missions(position: nil, city: S.city)
        XCTAssertEqual([S.city, other, nil].map { missions.recentMissions(of: $0) }, [list, nil, nil])
        clock = S.now + 600
        XCTAssertEqual(missions.recentMissions(), list)
        clock = S.now + 601
        XCTAssertNil(missions.recentMissions())
        clock = S.now - 1
        XCTAssertNil(missions.recentMissions(), "a clock that moved back proves nothing")
        clock = S.now
        server.missionsAnswer = .success(list)
        _ = await missions.missions(position: (-12.5, -55.7), city: S.city)
        XCTAssertEqual([S.city, other, nil].map { missions.recentMissions(of: $0) }, [list, list, list])
    }

    /// B-BR-COIN-09.
    func testAVisitThatWasToldToEarnNothingTakesNoPlaceOfTheDay() {
        let sent = SentStation(stationId: "s", coins: .pending(20), mission: list.missions.first)
        missions.markSent(SentStation(stationId: "far", coins: .none(.noLocation), mission: nil))
        missions.markSent(sent)
        missions.markSent("other")
        XCTAssertEqual(missions.unpaid(), ["far"])
        XCTAssertEqual(missions.sent(), ["far", "s", "other"])
        XCTAssertEqual(missions.lastSent("s"), sent)
        XCTAssertNil(missions.lastSent("far"))
        clock = S.now + 3_600
        XCTAssertEqual(missions.sent().count, 3)
        clock = S.now + 3_601
        XCTAssertTrue(missions.sent().isEmpty)
        XCTAssertNil(missions.lastSent("s"))
    }

    func testTheStandingNeedsTheSameAccountFromStartToEnd() async {
        server.standingAnswer = .success(S.standing())
        let own = await missions.standing(S.city)
        XCTAssertEqual(own, .success(S.standing()))
        server.duringCall = { self.session = "b" }
        let changed = await missions.standing(S.city)
        XCTAssertEqual(changed, .failure(.sessionRequired))
        session = nil
        server.duringCall = {}
        let none = await missions.standing(S.city)
        XCTAssertEqual(none, .failure(.sessionRequired))
    }
}

/// B-BR-COIN-03 and B-BR-LOC-05.
@MainActor
final class CoinsPresenceTests: XCTestCase {
    private final class Source: PresenceFixSource {
        var fix: PresenceFix?
        private(set) var reads = 0
        private(set) var isRunning = false
        private(set) var starts = 0
        var newestFix: PresenceFix? { reads += 1; return fix }
        func start() { isRunning = true; starts += 1 }
        func stop() { isRunning = false }
    }

    private let now = CoinsSample.now
    private let source = Source()
    private let store = CoinsMemoryStore()
    private var session: String? = "a"
    private var slept: TimeInterval = 0
    private var onSleep: () -> Void = {}
    private lazy var account = CoinsAccount(gateway: CoinsFakeServer(), store: store, session: { self.session })
    private lazy var presence = CoinsPresence(account: account, source: source, clock: { self.now }) { wait in
        self.slept += wait
        self.onSleep()
        await Task.yield()
    }
    private var good: PresenceFix {
        PresenceFix(latitude: -12.5, longitude: -55.7, accuracyMeters: 12, capturedAt: now - 1, sourceIsKnown: true, isSimulated: false)
    }
    private var member: CoinsSnapshot { CoinsSnapshot(accountId: "a", enabled: true, joined: true, balance: 0, pendingCoins: 0, savedAt: now) }

    func testAJoinedAccountSendsItsCurrentFixAndNobodyElseCausesALocationRead() async {
        source.fix = good
        store.snapshot = member
        let sent = await presence.fixForReceipt()
        XCTAssertEqual(sent, good)
        let reads = source.reads
        var left = member, off = member
        left.joined = false
        off.enabled = false
        for (owner, snapshot) in [(nil, member), ("b", member), ("a", nil), ("a", left), ("a", off)] as [(String?, CoinsSnapshot?)] {
            (session, store.snapshot) = (owner, snapshot)
            let fix = await presence.fixForReceipt()
            XCTAssertNil(fix)
        }
        XCTAssertEqual(source.reads, reads)
    }

    func testAnOldSimulatedCoarseOrImpossibleFixStaysOnThePhone() async {
        store.snapshot = member
        let edits: [(inout PresenceFix) -> Void] = [
            { $0.capturedAt = CoinsSample.now - 61 }, { $0.capturedAt = CoinsSample.now + 1 }, { $0.isSimulated = true }, { $0.sourceIsKnown = false },
            { $0.accuracyMeters = 100.1 }, { $0.accuracyMeters = -1 }, { $0.latitude = .nan }, { $0.longitude = 181 },
        ]
        for edit in edits {
            var fix = good
            edit(&fix)
            source.fix = fix
            slept = 0
            let sent = await presence.fixForReceipt()
            XCTAssertNil(sent)
            XCTAssertEqual(slept, 3, accuracy: 0.01, "a slow phone never holds the photo for longer")
        }
        var limit = good
        limit.capturedAt = now - 60
        limit.accuracyMeters = 100
        source.fix = limit
        let sent = await presence.fixForReceipt()
        XCTAssertEqual(sent, limit)
    }

    /// The network often answers after the GPS with hundreds of metres, which no receipt accepts.
    func testAPositionTooCoarseForAReceiptNeverHidesABetterOneOfTheLastMinute() {
        func fix(_ accuracy: Double, age: TimeInterval, simulated: Bool = false) -> PresenceFix {
            PresenceFix(latitude: -12.5, longitude: -55.7, accuracyMeters: accuracy, capturedAt: now - age, sourceIsKnown: true, isSimulated: simulated)
        }
        let good = fix(8, age: 30)
        XCTAssertEqual(fix(800, age: 1).keeping(good, at: now), good)
        XCTAssertEqual(fix(-1, age: 1).keeping(good, at: now), good, "A negative accuracy is no position")
        XCTAssertEqual(fix(90, age: 1).keeping(good, at: now), fix(90, age: 1), "The newest one that serves")
        XCTAssertEqual(fix(800, age: 1).keeping(fix(8, age: 61), at: now), fix(800, age: 1), "The better one is too old")
        XCTAssertEqual(fix(800, age: 1).keeping(nil, at: now), fix(800, age: 1), "It still sorts the missions")
        XCTAssertEqual(fix(8, age: 1, simulated: true).keeping(good, at: now), fix(8, age: 1, simulated: true), "A simulated one is never covered up")
    }

    func testAFixThatArrivesDuringTheWaitGoesUnlessTheAccountLeft() async {
        store.snapshot = member
        onSleep = { self.source.fix = self.good }
        let late = await presence.fixForReceipt()
        XCTAssertEqual(late, good)
        source.fix = nil
        onSleep = { self.source.fix = self.good; self.store.snapshot = nil }
        let left = await presence.fixForReceipt()
        XCTAssertNil(left)
    }

    func testThePositionIsLookedForWhileTheCameraIsOpenAndOnlyForWhoJoined() async {
        store.snapshot = member
        var task: Task<Void, Never>?
        onSleep = { if self.slept >= 5 { XCTAssertTrue(self.source.isRunning); task?.cancel() } }
        task = Task { await presence.whileCameraIsOpen() }
        await task?.value
        XCTAssertFalse(source.isRunning, "the camera closed")
        XCTAssertEqual(source.starts, 1)

        store.snapshot = nil
        slept = 0
        onSleep = {}
        await presence.whileCameraIsOpen()
        XCTAssertEqual(source.starts, 1)
        XCTAssertEqual(slept, 10)

        slept = 0
        onSleep = {
            if self.slept == 3 { self.store.snapshot = self.member }
            if self.slept >= 6 { task?.cancel() }
        }
        task = Task { await presence.whileCameraIsOpen() }
        await task?.value
        XCTAssertEqual(source.starts, 2, "the wallet arrived while the camera was open")
    }
}
