import XCTest
@testable import AnpFuelCore

/// A phone with the invented example of the approved pictures.
@MainActor
final class CoinsPhone: CoinsLocating {
    var now = CoinsSample.date("2026-12-22T13:00:00Z")
    lazy var server = InMemoryCoins(now: now)
    var accountId: String? = "a"
    var city: Municipality? = CoinsSample.city
    let store = CoinsMemoryStore()
    /// What the queue of the phone says about its rows.
    var outcomes: [String: ContributionOutcome] = [:]
    /// What the server answers when it is asked whether it validated a price of the queue.
    var validated: ([String]) async -> Bool = { _ in false }
    let time = CoinsTestTime()

    // MARK: Location

    var canRead = false
    var isPrecise = false
    var canAsk = true
    var place: (latitude: Double, longitude: Double)? = (-12.55, -55.72)
    /// The first read answers nothing and the next one waits for `foundLate`.
    var isSlow = false
    private(set) var positionsRead = 0
    private(set) var questions = 0
    var whileAsking: () -> Void = {}

    func allowLocation() {
        canRead = true
        isPrecise = true
    }

    func ask() async {
        questions += 1
        canAsk = false
        whileAsking()
    }

    func position(within wait: TimeInterval) async -> (latitude: Double, longitude: Double)? {
        guard canRead else { return nil }
        positionsRead += 1
        if isSlow, wait < 10 { return nil }
        while isSlow, !Task.isCancelled { await Task.yield() }
        return place
    }

    // MARK: Parts

    lazy var missions = CommunityMissions(gateway: server, session: { [unowned self] in self.accountId }, clock: { [unowned self] in self.now })

    /// A new instance is the app after a restart: only the store stays.
    func account(_ gateway: CoinsGateway? = nil) -> CoinsAccount {
        CoinsAccount(gateway: gateway ?? server, store: store, session: { [unowned self] in self.accountId }, clock: { [unowned self] in self.now })
    }

    func services(_ account: CoinsAccount? = nil, _ missions: CommunityMissions? = nil) -> CoinsServices {
        CoinsServices(account: account ?? self.account(), missions: missions ?? self.missions, location: self,
                      city: { [unowned self] in self.city }, clock: { [unowned self] in self.now })
    }

    func late(_ services: CoinsServices) -> LatePriceSent {
        LatePriceSent(services, outcome: { [unowned self] ids in
            ids.first.flatMap { self.outcomes[$0] } ?? .queued(count: ids.count, retrying: false)
        }, validated: { [unowned self] in await self.validated($0) }, sleep: time.sleep)
    }

    func withoutWallet() {
        server.membership = CoinsMembership(joined: false)
        server.balance = 0
        server.pendingCoins = 0
    }
}

/// Waits of the code under test, which end when the test lets time pass.
@MainActor
final class CoinsTestTime {
    private var now: TimeInterval = 0
    private var waiting: [UUID: (until: TimeInterval, ends: CheckedContinuation<Void, Never>)] = [:]
    var isWaiting: Bool { !waiting.isEmpty }

    nonisolated var sleep: @Sendable (TimeInterval) async -> Void {
        { [self] seconds in
            let id = UUID()
            await withTaskCancellationHandler {
                await self.wait(id, seconds)
            } onCancel: {
                Task { @MainActor in self.waiting.removeValue(forKey: id)?.ends.resume() }
            }
        }
    }

    private func wait(_ id: UUID, _ seconds: TimeInterval) async {
        await withCheckedContinuation { ends in
            if Task.isCancelled { ends.resume() } else { waiting[id] = (now + seconds, ends) }
        }
    }

    func pass(_ seconds: TimeInterval) {
        now += seconds
        for (id, wait) in waiting where wait.until <= now {
            waiting[id] = nil
            wait.ends.resume()
        }
    }
}

/// Passes on to `server`, except what a test puts in its place.
@MainActor
final class CoinsDetour: CoinsGateway, CommunityMissionsGateway {
    let server: InMemoryCoins
    var wallet: ((String) -> CoinsResult<CoinsWallet>)?
    var ledger: ((String, Int64?) -> CoinsResult<CoinsLedgerPage>)?
    var redeem: ((String, String, String) async -> CoinsResult<CoinsRedemption>)?
    var goal: (() async -> CoinsResult<CityGoal?>)?
    var standing: (() async -> CoinsResult<OwnStanding>)?
    private(set) var queries: [MissionQuery] = []

    init(_ server: InMemoryCoins) { self.server = server }

    func wallet(owner: String) async -> CoinsResult<CoinsWallet> {
        if let wallet { return wallet(owner) }
        return await server.wallet(owner: owner)
    }

    func ledger(owner: String, before: Int64?) async -> CoinsResult<CoinsLedgerPage> {
        if let ledger { return ledger(owner, before) }
        return await server.ledger(owner: owner, before: before)
    }

    func join(owner: String, installationId: String, termsVersion: String) async -> CoinsResult<CoinsMembership> {
        await server.join(owner: owner, installationId: installationId, termsVersion: termsVersion)
    }

    func leave(owner: String) async -> CoinsResult<CoinsMembership> { await server.leave(owner: owner) }
    func showGuardian(owner: String, _ show: Bool) async -> CoinsResult<CoinsMembership> { await server.showGuardian(owner: owner, show) }

    func redeem(owner: String, offer: String, operation: String) async -> CoinsResult<CoinsRedemption> {
        if let redeem { return await redeem(owner, offer, operation) }
        return await server.redeem(owner: owner, offer: offer, operation: operation)
    }

    func missions(_ query: MissionQuery) async -> CoinsResult<MissionList> {
        queries.append(query)
        return await server.missions(query)
    }

    func goal(_ city: Municipality) async -> CoinsResult<CityGoal?> {
        if let goal { return await goal() }
        return await server.goal(city)
    }

    func monthlyRanking(_ area: CommunityDriverArea, city: Municipality?) async -> CoinsResult<MonthlyRanking> {
        await server.monthlyRanking(area, city: city)
    }

    func guardian(stationId: String) async -> CoinsResult<StationGuardian?> { await server.guardian(stationId: stationId) }

    func standing(owner: String, city: Municipality) async -> CoinsResult<OwnStanding> {
        if let standing { return await standing() }
        return await server.standing(owner: owner, city: city)
    }
}

/// Lets the tasks of the main actor go on until `condition` holds.
@MainActor
func until(_ condition: () -> Bool, file: StaticString = #filePath, line: UInt = #line) async {
    let end = Date().addingTimeInterval(20)
    while !condition() {
        guard Date() < end else { return XCTFail("still waiting", file: file, line: line) }
        try? await Task.sleep(nanoseconds: 1_000_000)
    }
}

@MainActor
func settle() async { try? await Task.sleep(nanoseconds: 60_000_000) }

@MainActor
final class CommunityCoinsModelTests: XCTestCase {
    private let phone = CoinsPhone()
    private let cuiaba = Municipality(ibgeCode: "5103403", name: "Cuiabá", state: .MT)

    private func model(_ account: CoinsAccount? = nil) -> CommunityCoinsModel { CommunityCoinsModel(phone.services(account)) }

    private func read() async -> CommunityCoinsModel {
        let model = model()
        await model.read()
        return model
    }

    func testWithoutTheProgramTheTabIsTheOneOfTodayAndNoPositionIsRead() async {
        phone.allowLocation()
        let situations: [() -> Void] = [
            { self.phone.server.failure = .off },
            { self.phone.server.enabled = false; self.phone.withoutWallet() },
            { self.phone.server.failure = .offline },
            { self.phone.server.failure = .unavailable },
        ]
        for situation in situations {
            for account in ["a", nil] {
                phone.server.failure = nil
                phone.server.enabled = true
                phone.accountId = account
                situation()
                let model = model()
                XCTAssertNil(model.tab)
                await model.read()
                XCTAssertNil(model.tab)
                XCTAssertNil(model.paused)
                XCTAssertFalse(model.isLoadingMissions)
            }
        }
        XCTAssertEqual(phone.positionsRead, 0)
    }

    func testAMemberSeesBalanceNearestMissionRoomPlaceAndGuardian() async {
        phone.allowLocation()
        let model = await read()
        XCTAssertEqual(model.tab?.program.holding?.balance, 65)
        XCTAssertEqual(model.tab?.board.hero?.stationName, "POSTO AVENIDA")
        XCTAssertEqual(model.tab?.board.heroIsNearest, true)
        XCTAssertEqual(model.tab?.board.rows.count, 3)
        XCTAssertEqual(model.tab?.room, .open(stations: 2))
        XCTAssertEqual(model.tab?.standing?.inCity.place, 4)
        XCTAssertEqual(model.tab?.guardian?.stationName, "POSTO CENTRAL")
        XCTAssertFalse(model.isLoadingMissions)
    }

    func testWithoutAPermissionTheMissionsOfTheCityShowAndNothingIsAsked() async {
        let model = await read()
        XCTAssertEqual(model.tab?.board.heroIsNearest, false)
        XCTAssertNotNil(model.tab?.board.hero)
        XCTAssertEqual(phone.positionsRead, 0)
        XCTAssertEqual(phone.questions, 0)
    }

    func testSomeoneWhoDidNotJoinSeesTheMissionsAndAnInvitation() async {
        phone.withoutWallet()
        let model = await read()
        XCTAssertEqual(model.tab?.program.hasWallet, false)
        XCTAssertNotNil(model.tab?.board.hero)
        XCTAssertNil(model.tab?.room)
        phone.accountId = nil
        await model.read()
        XCTAssertEqual(model.tab?.program, .notJoined(signedIn: false, CoinsHolding()))
        XCTAssertNil(model.tab?.standing)
    }

    func testNoStationLeftBringsTheUsualInvitationBack() async {
        phone.server.missions = []
        let model = await read()
        XCTAssertNotNil(model.tab)
        XCTAssertNil(model.tab?.board.hero)
        XCTAssertFalse(model.isLoadingMissions)
    }

    func testALostConnectionKeepsTheScreenAndTheProgramGoingOffClearsIt() async {
        phone.allowLocation()
        let model = await read()
        phone.server.failure = .offline
        await model.read()
        XCTAssertEqual(model.tab?.board.hero?.stationName, "POSTO AVENIDA")
        XCTAssertEqual(model.tab?.program.holding?.balance, 65)
        XCTAssertNil(model.tab?.room, "old limits promise nothing")
        phone.server.failure = .off
        await model.read()
        XCTAssertNil(model.tab)
    }

    func testTheFirstFrameOfANewStartAlreadyHasTheBalance() async {
        _ = await read()
        let next = model()
        XCTAssertEqual(next.tab?.program.holding?.balance, 65)
        XCTAssertTrue(next.isLoadingMissions)
    }

    func testAStationSentAMomentAgoIsNoMissionAndAnotherAccountSeesNoOldPlace() async throws {
        phone.allowLocation()
        let model = await read()
        phone.missions.markSent(try XCTUnwrap(model.tab?.board.hero).stationId)
        model.begin()
        XCTAssertEqual(model.tab?.board.hero?.stationName, "POSTO DO TREVO")
        phone.accountId = "b"
        model.begin()
        XCTAssertNil(model.tab?.standing)
        XCTAssertNil(model.tab?.program.holding?.wallet)
    }

    func testAnotherCityReplacesMissionsWithoutDistance() async {
        let model = await read()
        phone.city = cuiaba
        phone.server.missions = Array(phone.server.missions.suffix(1))
        await model.read()
        XCTAssertEqual(model.tab?.board.hero?.stationName, "POSTO SÃO JORGE")
        XCTAssertEqual(model.tab?.board.rows, [])
    }

    /// B-BR-COIN-19.
    func testWhileTheProgramIsOffOnlyAWalletLeadsToTheCoins() async {
        phone.allowLocation()
        phone.server.enabled = false
        let model = await read()
        XCTAssertNil(model.tab)
        XCTAssertEqual(model.paused?.balance, 65)
        XCTAssertFalse(model.isLoadingMissions)
        XCTAssertEqual(phone.positionsRead, 0)
        phone.accountId = nil
        await model.read()
        XCTAssertNil(model.paused)
    }

    /// B-BR-COIN-07: nobody earns at a station that the account represents.
    func testTheOwnStationIsNoMission() async throws {
        phone.server.ownStations = [try XCTUnwrap(phone.server.missions.first).stationId]
        let model = await read()
        XCTAssertEqual(model.tab?.board.hero?.stationName, "POSTO DO TREVO")
    }

    func testANewStartAfterASignOutKeepsTheMissionsOfTheCity() async {
        _ = await read()
        phone.accountId = nil
        phone.server.failure = .offline
        let model = await read()
        XCTAssertEqual(model.tab?.board.hero?.stationName, "POSTO AVENIDA")
        phone.city = cuiaba
        let elsewhere = await read()
        XCTAssertNotNil(elsewhere.tab)
        XCTAssertNil(elsewhere.tab?.board.hero, "missions of another city")
    }

    func testAPositionThatComesLateStillBringsTheDistances() async {
        phone.allowLocation()
        phone.isSlow = true
        let model = model()
        let reading = Task { await model.read() }
        await until { !model.isLoadingMissions && model.tab?.board.hero != nil }
        XCTAssertNil(model.tab?.board.hero?.distanceMeters)
        phone.isSlow = false
        await reading.value
        XCTAssertEqual(model.tab?.board.hero?.distanceMeters, 350)
    }

    func testANewerReadEndsAnOlderOne() async {
        phone.allowLocation()
        phone.isSlow = true
        let model = model()
        let old = Task { await model.read() }
        await until { model.tab?.board.hero != nil && self.phone.positionsRead == 2 }
        phone.isSlow = false
        phone.server.missions = []
        await model.read()
        await old.value
        XCTAssertNil(model.tab?.board.hero)
        phone.server.balance = 5
        let cancelled = Task { await model.read() }
        cancelled.cancel()
        await cancelled.value
        XCTAssertEqual(model.tab?.program.holding?.balance, 65)
    }
}

@MainActor
final class CoinsJoinModelTests: XCTestCase {
    private let phone = CoinsPhone()

    override func setUp() async throws { phone.withoutWallet() }

    private func model() -> CoinsJoinModel { CoinsJoinModel(phone.services()) }

    func testSignInThenLocationThenJoining() async {
        phone.accountId = nil
        let model = model()
        await model.participate()
        XCTAssertEqual(model.step, .signIn)
        model.signInOpened()
        XCTAssertEqual(model.step, .reading)
        phone.accountId = "a"
        phone.whileAsking = { XCTAssertFalse(self.phone.server.membership.joined, "nothing is accepted before the last answer") }
        // The answer does not matter: a refused permission still joins.
        await model.returned()
        XCTAssertEqual(phone.questions, 1)
        XCTAssertEqual(model.step, .joined)
        XCTAssertTrue(phone.server.membership.joined)
    }

    func testComingBackWithoutSigningInJoinsNobody() async {
        phone.accountId = nil
        let model = model()
        await model.participate()
        model.signInOpened()
        await model.returned()
        XCTAssertEqual(model.step, .reading)
        phone.accountId = "a"
        await model.returned()
        XCTAssertEqual(model.step, .reading, "a later sign-in elsewhere is no consent")
        XCTAssertFalse(phone.server.membership.joined)
    }

    func testWithThePermissionNothingIsAskedAndAMemberGoesStraightToTheWallet() async {
        phone.allowLocation()
        let first = model()
        await first.participate()
        XCTAssertEqual(first.step, .joined)
        let member = model()
        await member.participate()
        XCTAssertEqual(member.step, .joined)
        XCTAssertEqual(phone.questions, 0)
    }

    func testASessionThatEndedGoesToSignInAndNeverInACircle() async {
        phone.server.failure = .sessionRequired
        let model = model()
        await model.participate()
        XCTAssertEqual(model.step, .signIn)
        model.signInOpened()
        await model.returned()
        XCTAssertEqual(model.step, .reading)
        XCTAssertEqual(model.error, .sessionRequired)
    }

    func testThePermissionIsNotAskedForAJoiningThatCannotWork() async {
        for failure in [CoinsFailure.offline, .unavailable, .off] {
            phone.server.failure = failure
            let model = model()
            await model.participate()
            XCTAssertEqual(model.step, .reading)
            XCTAssertEqual(model.error, failure)
        }
        XCTAssertEqual(phone.questions, 0)
    }

    func testRefusalsStayOnTheScreenAndCanBeTriedAgain() async {
        phone.allowLocation()
        _ = await phone.server.join(owner: "other", installationId: "installation", termsVersion: CoinsPolicy.termsVersion)
        phone.server.membership = CoinsMembership(joined: false)
        let model = model()
        await model.participate()
        XCTAssertEqual(model.error, .deviceInUse)
        XCTAssertFalse(model.isBusy)
        phone.server.failure = .offline
        await model.participate()
        XCTAssertEqual(model.error, .offline)
        phone.server.failure = nil
        phone.server.enabled = false
        await model.participate()
        XCTAssertEqual(model.error, .off)
    }
}

@MainActor
final class CoinsWalletModelTests: XCTestCase {
    private let phone = CoinsPhone()
    private lazy var detour = CoinsDetour(phone.server)
    private var premiumChanges = 0
    private var weekLater: Date { phone.now + 7 * 86_400 }

    private func model(_ gateway: CoinsGateway? = nil) -> CoinsWalletModel {
        CoinsWalletModel(phone.services(phone.account(gateway))) { self.premiumChanges += 1 }
    }

    private func loaded(_ gateway: CoinsGateway? = nil) async -> CoinsWalletModel {
        let model = model(gateway)
        await model.load()
        return model
    }

    func testTheWalletShowsBalanceLimitsExchangeAndMovements() async {
        let model = model()
        XCTAssertEqual(model.content, .loading)
        await model.load()
        XCTAssertEqual(model.wallet?.balance, 65)
        XCTAssertEqual(model.wallet?.pendingCoins, 20)
        XCTAssertEqual(model.wallet?.exchange?.missingCoins, 35)
        XCTAssertEqual(model.wallet?.canExchange, false)
        // Both ledger rows belong to visits already listed.
        XCTAssertEqual(model.wallet?.movements.count, 4)
        XCTAssertFalse(model.hasPreciseLocation)
        XCTAssertNil(model.wallet?.lastKnownAt)
    }

    /// The system asks once. The answer never leaves the app; the next tap leads to the settings and says so before.
    func testAfterTheAnswerAboutTheLocationTheNoticeLeadsToTheSettings() async {
        let model = await loaded()
        XCTAssertFalse(model.hasPreciseLocation)
        XCTAssertFalse(model.changesLocationInSettings)
        await phone.ask()
        await model.load()
        XCTAssertFalse(model.hasPreciseLocation)
        XCTAssertTrue(model.changesLocationInSettings)
    }

    func testWithoutAnAccountTheScreenOffersSignIn() async {
        phone.accountId = nil
        let model = await loaded()
        XCTAssertEqual(model.content, .signedOut)
    }

    func testSomeoneWhoNeverJoinedIsSentToTheInvitation() async {
        phone.withoutWallet()
        let model = await loaded()
        XCTAssertEqual(model.content, .invite(left: false))
    }

    func testOfflineShowsTheLastValueWithItsTimeAndSpendsNothing() async {
        phone.server.balance = 120
        let model = await loaded()
        XCTAssertEqual(model.wallet?.canExchange, true)
        phone.server.failure = .offline
        await model.load()
        XCTAssertEqual(model.wallet?.balance, 120)
        XCTAssertEqual(model.wallet?.lastKnownAt, phone.now)
        XCTAssertEqual(model.wallet?.staleBecause, .offline)
        XCTAssertEqual(model.wallet?.canExchange, false)
        await model.exchange()
        XCTAssertEqual(phone.server.balance, 120)
    }

    func testNothingKnownAndNoAnswerIsAnErrorAndOffSaysSo() async {
        for failure in [CoinsFailure.offline, .unavailable, .off] {
            phone.server.failure = failure
            let model = await loaded()
            XCTAssertEqual(model.content, .failed(failure))
        }
    }

    func testAnExchangeSpendsOnceShowsTheNewBalanceAndAsksForPremiumAgain() async {
        phone.server.balance = 220
        var isAnswering = false
        detour.redeem = { owner, offer, operation in
            while !isAnswering { await Task.yield() }
            return await self.phone.server.redeem(owner: owner, offer: offer, operation: operation)
        }
        let model = await loaded(detour)
        let first = Task { await model.exchange() }
        await until { model.isBusy }
        await model.exchange()
        isAnswering = true
        await first.value
        XCTAssertEqual(model.wallet?.balance, 120)
        XCTAssertEqual(model.message, .exchanged(premiumUntil: weekLater))
        XCTAssertFalse(model.isBusy)
        XCTAssertEqual(premiumChanges, 1)
    }

    func testAnExchangeWithoutAnAnswerRepeatsTheSameOperation() async {
        phone.server.balance = 250
        var operations: [String] = []
        detour.redeem = { owner, offer, operation in
            let answer = await self.phone.server.redeem(owner: owner, offer: offer, operation: operation)
            operations.append(operation)
            return operations.count == 1 ? .failure(.offline) : answer
        }
        let model = await loaded(detour)
        await model.exchange()
        XCTAssertEqual(model.message, .exchangeUncertain)
        XCTAssertEqual(premiumChanges, 1)
        await model.exchange()
        XCTAssertEqual(Set(operations).count, 1)
        XCTAssertEqual(phone.server.balance, 150)
    }

    func testLeavingKeepsAWalletWithCoinsAndClosesAnEmptyOne() async {
        let model = await loaded()
        await model.leave()
        XCTAssertEqual(model.wallet?.joined, false)
        XCTAssertEqual(model.wallet?.balance, 65)
        phone.server.balance = 0
        phone.server.pendingCoins = 0
        await model.load()
        XCTAssertEqual(model.content, .invite(left: true))
    }

    func testTheGuardianSwitchFollowsTheServerAndAFailureIsTold() async {
        let model = await loaded()
        await model.showGuardian(true)
        XCTAssertEqual(model.wallet?.details?.membership.showGuardian, true)
        phone.server.failure = .offline
        await model.showGuardian(false)
        XCTAssertEqual(model.message, .failed(.offline))
        XCTAssertEqual(model.wallet?.details?.membership.showGuardian, true)
    }

    private func entry(_ sequence: Int64, _ kind: CoinsLedgerKind, _ coins: Int, visit: String? = nil, until: Date? = nil, daysAgo: Double = 0) -> CoinsLedgerEntry {
        CoinsLedgerEntry(sequence: sequence, kind: kind, coins: coins, balanceAfter: 10, visitId: visit, premiumUntil: until, at: phone.now - daysAgo * 86_400)
    }

    func testTheNextAccountNeverSeesTheMovementsOfTheFirstOne() async {
        let spent = entry(9, .redeem, -100)
        detour.ledger = { owner, _ in owner == "a" ? .success(CoinsLedgerPage(entries: [spent], nextBefore: 9)) : .failure(.offline) }
        phone.server.visits = []
        let model = await loaded(detour)
        XCTAssertEqual(model.wallet?.movements.count, 1)
        // The screen offers sign-in and comes back with another account, over the same model.
        phone.accountId = nil
        await model.load()
        phone.accountId = "b"
        await model.load()
        XCTAssertEqual(model.wallet?.movements, [])
        XCTAssertFalse(model.hasMore)
        // Without a sign-out in between, too; and someone who never joined is invited, not sent back.
        phone.accountId = "a"
        await model.load()
        phone.accountId = "c"
        phone.withoutWallet()
        await model.load()
        XCTAssertEqual(model.content, .invite(left: false))
    }

    func testSomeoneWhoLeftWithCoinsSeesThemOfflineAfterARestart() async {
        phone.server.membership = CoinsMembership(joined: false)
        _ = await phone.account().wallet()
        phone.server.failure = .offline
        let model = await loaded()
        XCTAssertEqual(model.wallet?.balance, 65)
        XCTAssertEqual(model.wallet?.pendingCoins, 20)
        XCTAssertEqual(model.wallet?.joined, false)
        XCTAssertEqual(model.wallet?.lastKnownAt, phone.now)
    }

    func testAnExchangeWhoseAnswerGotLostIsNotMadeAgainAfterARestart() async {
        phone.server.balance = 250
        var isLost = true
        detour.redeem = { owner, offer, operation in
            let answer = await self.phone.server.redeem(owner: owner, offer: offer, operation: operation)
            defer { isLost = false }
            return isLost ? .failure(.offline) : answer
        }
        for _ in 0..<2 { await loaded(detour).exchange() }
        XCTAssertEqual(phone.server.balance, 150)
    }

    /// B-BR-COIN-19: the end of the program takes nothing from who took part.
    func testWhileTheProgramIsOffAWalletStaysToLookAtAndToLeave() async {
        phone.server.balance = 120
        phone.server.enabled = false
        let model = await loaded()
        XCTAssertEqual(model.wallet?.isPaused, true)
        XCTAssertEqual(model.wallet?.joined, true)
        XCTAssertEqual(model.wallet?.balance, 120)
        XCTAssertEqual(model.wallet?.canExchange, false)
        XCTAssertEqual(model.wallet?.movements.count, 4)
        await model.exchange()
        XCTAssertEqual(phone.server.balance, 120)
        await model.leave()
        XCTAssertEqual(model.wallet?.joined, false)
        XCTAssertEqual(model.wallet?.balance, 120)
        // Nobody else sees anything about coins.
        phone.server.balance = 0
        phone.server.pendingCoins = 0
        await model.load()
        XCTAssertEqual(model.content, .failed(.off))
    }

    /// B-BR-COIN-15: the ledger is the proof when the answer of the exchange got lost.
    func testAnExchangeThatTheLedgerShowsIsToldAsDone() async {
        phone.server.balance = 250
        detour.redeem = { owner, offer, operation in
            _ = await self.phone.server.redeem(owner: owner, offer: offer, operation: operation)
            self.phone.server.ledger.insert(self.entry(3, .redeem, -100, until: self.phone.server.premiumUntil), at: 0)
            return .failure(.offline)
        }
        let model = await loaded(detour)
        await model.exchange()
        XCTAssertEqual(model.message, .exchanged(premiumUntil: weekLater))
        XCTAssertEqual(model.wallet?.balance, 150)
        model.message = nil
        await model.load()
        XCTAssertNil(model.message, "told once")
    }

    /// B-BR-COIN-09: one way to count the day for the wallet, the tab and the map.
    func testAVisitThatSettlesWithoutCoinsLeavesTheDayFree() async throws {
        phone.server.visits[0].state = .open
        phone.server.visits[0].coins = 0
        let model = await loaded()
        XCTAssertEqual(model.wallet?.stationsToday, 2)
        let station = try XCTUnwrap(phone.server.visits[0].stationId)
        phone.missions.markSent(SentStation(stationId: station, coins: .none(.noLocation), mission: nil))
        await model.load()
        XCTAssertEqual(model.wallet?.stationsToday, 1)
    }

    func testSeeMoreAddsTheOlderPageAndStopsAtTheLast() async {
        let newer = entry(9, .earn, 10, visit: "old-9", daysAgo: 91)
        let older = entry(8, .earn, 10, visit: "old-8", daysAgo: 92)
        detour.ledger = { _, before in
            .success(before == nil ? CoinsLedgerPage(entries: [newer], nextBefore: 9) : CoinsLedgerPage(entries: [older], nextBefore: nil))
        }
        let model = await loaded(detour)
        XCTAssertTrue(model.hasMore)
        XCTAssertEqual(model.wallet?.movements.count, 5)
        await model.loadMore()
        XCTAssertEqual(model.wallet?.movements.count, 6)
        XCTAssertFalse(model.hasMore)
        XCTAssertFalse(model.isLoadingMore)
    }
}

@MainActor
final class MissionsMapModelTests: XCTestCase {
    private let phone = CoinsPhone()
    private var all: [CommunityMission] { phone.server.missions }

    private func loaded(_ station: String? = nil) async -> MissionsMapModel {
        let model = MissionsMapModel(phone.services(), stationId: station)
        XCTAssertTrue(model.isLoading)
        await model.load()
        return model
    }

    func testTheNearestMissionIsSelectedAndTheOthersFollow() async {
        phone.allowLocation()
        let model = await loaded()
        XCTAssertEqual(model.selected?.stationName, "POSTO AVENIDA")
        XCTAssertEqual(model.focus, model.selected)
        XCTAssertEqual(model.next.count, 3)
        XCTAssertFalse(model.isLoading)
        XCTAssertFalse(model.isClosed)
        XCTAssertEqual(model.day?.limit, 3)
    }

    func testARowOpensOnItsMissionAndAnUnknownStationChangesNothing() async {
        let model = await loaded(all[2].stationId)
        XCTAssertEqual(model.selected?.stationName, "POSTO INDUSTRIAL")
        model.select(all[1].stationId)
        XCTAssertEqual(model.selected?.stationName, "POSTO DO TREVO")
        model.select("no mission")
        XCTAssertEqual(model.selected?.stationName, "POSTO DO TREVO")
    }

    func testWithoutAPermissionTheMissionsOfTheCityComeWithoutADistance() async {
        let model = await loaded()
        XCTAssertNotNil(model.selected)
        XCTAssertNil(model.selected?.distanceMeters)
        XCTAssertEqual(phone.positionsRead, 0)
        XCTAssertEqual(phone.questions, 0)
    }

    func testAfterAPriceTheSentStationKeepsTheFocusAndTheNextMissionWaitsBelow() async {
        phone.missions.markSent(SentStation(stationId: all[0].stationId, coins: .pending(20), mission: all[0]))
        let model = await loaded(all[0].stationId)
        XCTAssertEqual(model.sent?.coins, .pending(20))
        XCTAssertEqual(model.focus?.stationName, "POSTO AVENIDA")
        XCTAssertEqual(model.selected?.stationName, "POSTO DO TREVO")
        XCTAssertFalse(model.board.all.contains { $0.stationId == all[0].stationId })
        // Choosing the next one leaves the celebration.
        model.select(all[1].stationId)
        XCTAssertNil(model.sent)
        XCTAssertEqual(model.focus?.stationName, "POSTO DO TREVO")
    }

    func testSomeoneWhoDidNotJoinSeesTheMissionsWithoutADayCard() async {
        phone.server.membership = CoinsMembership(joined: false)
        let model = await loaded()
        XCTAssertNotNil(model.selected)
        XCTAssertNil(model.day)
        XCTAssertFalse(model.isClosed)
    }

    func testTheScreenClosesWhenTheProgramIsOffAndStaysWhenTheConnectionFails() async {
        phone.server.failure = .off
        let off = await loaded()
        XCTAssertTrue(off.isClosed)
        phone.server.failure = .offline
        let offline = await loaded()
        XCTAssertFalse(offline.isClosed)
        XCTAssertEqual(offline.failure, .offline)
        XCTAssertNil(offline.selected)
        phone.server.failure = nil
        await offline.load()
        XCTAssertNil(offline.failure)
        XCTAssertEqual(offline.selected?.stationName, "POSTO AVENIDA")
        phone.server.failure = .offline
        await offline.load()
        XCTAssertEqual(offline.selected?.stationName, "POSTO AVENIDA", "the known missions stay")
    }

    func testComingBackShowsTheBalanceAndTheDayOfNow() async throws {
        let own = all[3].stationId
        phone.server.ownStations = [own]
        phone.server.visits[0].state = .open
        phone.server.visits[0].coins = 0
        let model = await loaded()
        XCTAssertEqual(model.day?.stations, 2)
        XCTAssertFalse(model.board.all.contains { $0.stationId == own }, "B-BR-COIN-07")
        phone.server.balance = 5
        // B-BR-COIN-09: a visit that was told to earn nothing takes no place of the day.
        let station = try XCTUnwrap(phone.server.visits[0].stationId)
        phone.missions.markSent(SentStation(stationId: station, coins: .none(.noLocation), mission: nil))
        await model.load()
        XCTAssertEqual(model.program.holding?.balance, 5)
        XCTAssertEqual(model.day?.stations, 1)
    }

    /// B-BR-COIN-09.
    func testAFullDayLeavesTheMissionsAndTakesTheAmount() async {
        let model = await loaded()
        XCTAssertEqual(model.board.coins, 20)
        phone.server.limits.dayVisits = 3
        await model.load()
        XCTAssertNil(model.board.coins)
        XCTAssertEqual(model.selected?.stationName, "POSTO AVENIDA")
        XCTAssertEqual(model.day, MissionsMapModel.DayUse(stations: 3, limit: 3))
    }

    /// B-BR-COIN-19.
    func testAMemberFindsNoMissionsWhileTheProgramIsOff() async {
        phone.server.enabled = false
        let model = await loaded()
        XCTAssertTrue(model.isClosed)
    }
}

@MainActor
final class PriceSentModelTests: XCTestCase {
    private let phone = CoinsPhone()
    private lazy var detour = CoinsDetour(phone.server)
    private var station = ""
    private var price = SentPrice(ids: ["c1"], stationId: "", stationName: "POSTO AVENIDA", locationSent: true)
    private let queued = ContributionOutcome.queued(count: 1, retrying: false)
    private let arrived = ContributionOutcome.sent(count: 1, pendingValidation: false)
    private let validating = ContributionOutcome.sent(count: 1, pendingValidation: true)

    override func setUp() async throws {
        let first = try XCTUnwrap(phone.server.missions.first)
        station = first.stationId
        price.stationId = station
        phone.server.visits = []
        phone.server.stationsWithPrice = 5
        // The person stands at the station that the price is for.
        near(first, 40)
    }

    private func near(_ mission: CommunityMission, _ meters: Double) {
        phone.server.missions[0] = CommunityMission(stationId: mission.stationId, stationName: mission.stationName, latitude: mission.latitude,
                                                    longitude: mission.longitude, distanceMeters: meters, lastPriceOn: mission.lastPriceOn)
    }

    private func model(_ services: CoinsServices? = nil) -> PriceSentModel {
        let services = services ?? phone.services()
        return PriceSentModel(services, late: phone.late(services))
    }

    private func prepared(_ services: CoinsServices? = nil, city: Municipality? = CoinsSample.city) async -> PriceSentModel {
        let model = model(services)
        model.prepare(stationId: station, city: city)
        await settle()
        return model
    }

    private func summary(_ model: PriceSentModel, _ price: SentPrice? = nil, _ outcome: ContributionOutcome? = nil) async -> PriceSentSummary? {
        model.follow(price ?? self.price, outcome ?? arrived)
        await until { model.sent != nil }
        return model.sent?.summary
    }

    func testAMissionSentWithItsPlaceShowsTheGoalTheCoinsAndTheVisits() async {
        phone.allowLocation()
        let model = await prepared()
        phone.server.stationsWithPrice = 6
        model.follow(price, queued)
        XCTAssertTrue(model.isWaiting)
        let summary = await summary(model)
        XCTAssertFalse(model.isWaiting)
        XCTAssertEqual(summary?.goal?.step, .halfReached)
        XCTAssertEqual(summary?.coins, .pending(20))
        XCTAssertEqual(summary?.visits?.visits, 9)
        XCTAssertEqual(summary?.next?.stationName, "POSTO DO TREVO")
        XCTAssertEqual(model.sent?.stationName, "POSTO AVENIDA")
        XCTAssertEqual(phone.missions.lastSent(station)?.coins, .pending(20))
    }

    func testWithoutTheProgramNothingWaitsAndNothingAppears() async {
        phone.allowLocation()
        let situations: [() -> Void] = [
            { self.phone.server.failure = .off },
            { self.phone.server.failure = .offline },
            { self.phone.server.failure = nil; self.phone.server.enabled = false; self.phone.withoutWallet() },
        ]
        for situation in situations {
            for account in ["a", nil] {
                situation()
                phone.accountId = account
                let model = model()
                model.prepare(stationId: station, city: phone.city)
                for outcome in [queued, arrived] {
                    model.follow(price, outcome)
                    XCTAssertFalse(model.isWaiting)
                    await settle()
                    XCTAssertFalse(model.isWaiting)
                    XCTAssertNil(model.sent)
                }
                XCTAssertNil(phone.missions.lastSent(station))
            }
        }
        // The app of today reads no position at a review, and a program that is off changes nothing.
        XCTAssertEqual(phone.positionsRead, 0)
    }

    func testWithoutAnAccountAPositionIsReadOnlyAfterTheProgramAnswered() async {
        phone.allowLocation()
        phone.accountId = nil
        let missions = CommunityMissions(gateway: detour, session: { nil }, clock: { self.phone.now })
        _ = await prepared(phone.services(nil, missions))
        XCTAssertEqual(detour.queries, [.city(CoinsSample.city), .near(latitude: -12.55, longitude: -55.72)])
    }

    /// B-BR-LOC-05: joined on another phone, or switched on again, the next photo must carry its place.
    func testAPhoneThatKnowsOfNoParticipationAsksBeforeThePhoto() async {
        XCTAssertFalse(phone.account().hasJoined)
        await model().captureOpened()
        XCTAssertTrue(phone.account().hasJoined)
        // Known already, or nobody signed in: opening the camera asks the server nothing.
        detour.wallet = { _ in
            XCTFail("not asked")
            return .failure(.offline)
        }
        for account in ["a", nil] {
            phone.accountId = account
            await model(phone.services(phone.account(detour))).captureOpened()
        }
        XCTAssertEqual(phone.positionsRead, 0)
    }

    func testNoAmountIsPromisedWhileTheServerValidatesOrFromFarAway() async throws {
        phone.allowLocation()
        let model = await prepared()
        model.follow(price, validating)
        await until { self.phone.time.isWaiting }
        XCTAssertTrue(model.isWaiting)
        phone.time.pass(5)
        await until { model.sent != nil }
        XCTAssertEqual(model.sent?.summary.coins, .checking)
        near(try XCTUnwrap(phone.server.missions.first), 5_000)
        let far = await summary(await prepared())
        XCTAssertEqual(far?.coins, .checking)
    }

    /// B-BR-COIN-08, B-BR-COIN-25: the server takes a price and validates it a moment later.
    func testTheCelebrationWaitsForTheValidationAndThenReadsGoalVisitsAndCoins() async {
        phone.allowLocation()
        var asked: [[String]] = []
        phone.validated = { ids in
            asked.append(ids)
            // Only a validated price counts for the city and the ranking.
            if asked.count == 2 { self.phone.server.stationsWithPrice = 6 }
            return asked.count == 2
        }
        price.ids = ["c1", "c2"]
        let model = await prepared()
        model.follow(price, validating)
        await until { self.phone.time.isWaiting }
        XCTAssertTrue(asked.isEmpty, "the server needs a moment")
        phone.time.pass(0.7)
        await until { asked.count == 1 }
        await settle()
        XCTAssertNil(model.sent)
        phone.time.pass(1.3)
        await until { model.sent != nil }
        XCTAssertEqual(model.sent?.summary.coins, .pending(20))
        XCTAssertEqual(model.sent?.summary.goal?.step, .halfReached)
        XCTAssertEqual(asked, [["c1", "c2"], ["c1", "c2"]])
    }

    func testAServerThatDoesNotAnswerAboutTheValidationHoldsTheCelebrationForFiveSecondsAtMost() async {
        phone.allowLocation()
        var asked = 0
        phone.validated = { _ in
            asked += 1
            try? await Task.sleep(nanoseconds: 60_000_000_000)
            return false
        }
        let model = await prepared()
        model.follow(price, validating)
        await until { self.phone.time.isWaiting }
        phone.time.pass(0.7)
        await until { asked == 1 }
        phone.time.pass(4)
        await settle()
        XCTAssertNil(model.sent)
        phone.time.pass(0.3)
        await until { model.sent != nil }
        XCTAssertEqual(model.sent?.summary.coins, .checking)
        XCTAssertEqual(asked, 1)
    }

    func testTheProgramThatIsOffAsksNothingAboutTheValidation() async {
        phone.server.failure = .off
        phone.validated = { _ in
            XCTFail("not asked")
            return true
        }
        let model = await prepared()
        model.follow(price, validating)
        await settle()
        XCTAssertFalse(model.isWaiting)
        XCTAssertNil(model.sent)
    }

    /// The queue reads the status too, and its answer may come after the celebration.
    func testALaterValidationNeverClosesTheCelebrationAndARefusalDoes() async {
        let model = await prepared()
        model.follow(price, validating)
        await until { self.phone.time.isWaiting }
        phone.time.pass(5)
        await until { model.sent != nil }
        let shown = model.sent
        model.follow(price, arrived)
        XCTAssertEqual(model.sent, shown)
        XCTAssertFalse(model.isWaiting)
        model.follow(price, .partial(sent: 0, advice: .check))
        XCTAssertNil(model.sent)
    }

    func testAReviewLeftOpenForHoursPromisesNothingAndStillKnowsTheNextMission() async {
        let model = await prepared()
        phone.now += 6 * 3_600
        phone.server.stationsWithPrice = 6
        let summary = await summary(model)
        XCTAssertEqual(summary?.coins, .checking)
        XCTAssertEqual(summary?.goal?.step, .progress)
        XCTAssertNil(summary?.mission)
        XCTAssertNotNil(summary?.next)
    }

    func testAPhoneThatIsKnownToBeOfflineSaysAtOnceThatThePriceIsSaved() async {
        _ = await phone.account().wallet()
        phone.server.failure = .offline
        let model = await prepared()
        model.follow(price, queued)
        XCTAssertFalse(model.isWaiting)
        await settle()
        XCTAssertFalse(model.isWaiting)
    }

    func testASlowOrFailedUploadGivesTheUsualFeedbackBack() async {
        let model = await prepared()
        model.follow(price, queued)
        XCTAssertTrue(model.isWaiting)
        await until { self.phone.time.isWaiting }
        phone.time.pass(8)
        await until { !model.isWaiting }
        model.follow(price, .queued(count: 1, retrying: true))
        XCTAssertFalse(model.isWaiting)
        // It still arrives later, while the screen is open.
        let late = await summary(model)
        XCTAssertNotNil(late)
        model.follow(price, .partial(sent: 0, advice: .check))
        XCTAssertNil(model.sent)
    }

    func testNoPlaceAndNoParticipationNeverPromiseCoins() async {
        var without = price
        without.locationSent = false
        let noPlace = await summary(await prepared(), without)
        XCTAssertEqual(noPlace?.coins, SentCoins.none(.noLocation))
        phone.server.membership = CoinsMembership(joined: false)
        for account in ["a", nil] {
            phone.accountId = account
            let guest = await summary(await prepared())
            XCTAssertEqual(guest?.coins, SentCoins.none(.notJoined))
        }
        XCTAssertEqual(phone.positionsRead, 0)
    }

    func testAGoalOrAStandingThatDoesNotAnswerIsLeftOut() async {
        phone.allowLocation()
        let missions = CommunityMissions(gateway: detour, session: { self.phone.accountId }, clock: { self.phone.now })
        let model = await prepared(phone.services(nil, missions))
        detour.goal = { try? await Task.sleep(nanoseconds: 60_000_000_000); return .failure(.offline) }
        detour.standing = { try? await Task.sleep(nanoseconds: 60_000_000_000); return .failure(.offline) }
        model.follow(price, arrived)
        await until { self.phone.time.isWaiting }
        await settle()
        phone.time.pass(4)
        await until { model.sent != nil }
        XCTAssertNil(model.sent?.summary.goal)
        XCTAssertNil(model.sent?.summary.visits)
        XCTAssertEqual(model.sent?.summary.coins, .pending(20))
    }

    func testAnUnknownCityLeavesTheGoalOutAndAnotherStationClosesTheCelebration() async {
        phone.allowLocation()
        let model = await prepared(city: nil)
        let summary = await summary(model)
        XCTAssertNotNil(summary)
        XCTAssertNil(summary?.goal)
        model.reset()
        XCTAssertNil(model.sent)
    }

    /// B-BR-COIN-07.
    func testARepresentativeGetsNoPromiseForTheOwnStation() async {
        phone.allowLocation()
        phone.server.ownStations = [station]
        let summary = await summary(await prepared())
        XCTAssertEqual(summary?.coins, SentCoins.none(.ownStation))
    }

    /// B-BR-COIN-19.
    func testAMemberHearsNothingOfCoinsWhileTheProgramIsOff() async {
        phone.server.enabled = false
        let model = await prepared()
        model.follow(price, arrived)
        await settle()
        XCTAssertNil(model.sent)
        XCTAssertFalse(model.isWaiting)
    }

    func testAPersonWhoLeftBeforeTheAnswerIsToldOnceInComunidade() async {
        phone.allowLocation()
        let services = phone.services()
        let late = phone.late(services)
        func leave(_ outcome: ContributionOutcome) async {
            let model = PriceSentModel(services, late: late)
            model.prepare(stationId: station, city: phone.city)
            await settle()
            model.follow(price, outcome)
            model.leave()
            await settle()
        }
        await leave(.queued(count: 1, retrying: true))
        XCTAssertNil(late.ready)
        phone.outcomes["c1"] = arrived
        phone.time.pass(2)
        await until { late.ready != nil }
        XCTAssertEqual(late.ready?.summary.coins, .pending(20))
        XCTAssertEqual(late.ready?.stationName, "POSTO AVENIDA")
        // Never for the next account, and not as old news.
        phone.accountId = "b"
        XCTAssertNil(late.ready)
        phone.accountId = "a"
        phone.now += 11 * 60
        XCTAssertNil(late.ready)
        phone.now -= 11 * 60
        late.shown()
        XCTAssertNil(late.ready)

        phone.outcomes["c1"] = .partial(sent: 0, advice: .check)
        await leave(queued)
        XCTAssertNil(late.ready, "a refused price is no reason to celebrate")
        phone.outcomes["c1"] = validating
        await leave(queued)
        await until { self.phone.time.isWaiting }
        phone.time.pass(5)
        await until { late.ready != nil }
        XCTAssertEqual(late.ready?.summary.coins, .checking)
        phone.validated = { $0 == ["c1"] }
        await leave(queued)
        XCTAssertNil(late.ready)
        phone.time.pass(0.7)
        await until { late.ready != nil }
        XCTAssertEqual(late.ready?.summary.coins, .pending(20))
    }

    func testACelebrationThatThePersonSawDoesNotComeAgain() async {
        let services = phone.services()
        let late = phone.late(services)
        let model = PriceSentModel(services, late: late)
        model.prepare(stationId: station, city: phone.city)
        await settle()
        phone.outcomes["c1"] = arrived
        let seen = await summary(model)
        XCTAssertNotNil(seen)
        model.leave()
        await settle()
        XCTAssertNil(late.ready)
    }
}
