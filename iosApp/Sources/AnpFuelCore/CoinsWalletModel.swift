import Foundation
import Observation

/// The wallet as the screen shows it.
public struct OpenCoinsWallet: Equatable, Sendable {
    public var balance: Int
    public var pendingCoins: Int
    public var joined: Bool
    /// Nil when only the balance of an earlier day is known.
    public var details: CoinsWallet?
    public var exchange: ExchangeCard?
    /// The day as every screen counts it; nil without `details`.
    public var stationsToday: Int?
    public var movements: [CoinsMovement]
    /// Set when the numbers are not from a read that just worked.
    public var lastKnownAt: Date?
    public var staleBecause: CoinsFailure?
    /// The program is off: the balance stays, and the person may still leave (B-BR-COIN-19).
    public var isPaused: Bool

    /// Coins are spent only over numbers that the server just confirmed.
    public var canExchange: Bool { lastKnownAt == nil && exchange?.isPossible == true }
}

/// Balance, exchange, limits, movements and choices of one member.
@MainActor
@Observable
public final class CoinsWalletModel {
    public enum Content: Equatable, Sendable {
        case loading, signedOut
        /// Nothing to show, not even an earlier value.
        case failed(CoinsFailure)
        /// No wallet to open here: the person never joined, or `left` on this screen without coins.
        case invite(left: Bool)
        case wallet(OpenCoinsWallet)
    }

    public enum Message: Equatable, Sendable {
        case exchanged(premiumUntil: Date)
        /// The answer got lost; the next try repeats the same operation.
        case exchangeUncertain
        case failed(CoinsFailure)
    }

    public private(set) var content = Content.loading
    public private(set) var hasMore = false
    public private(set) var isLoadingMore = false
    public private(set) var isBusy = false
    public private(set) var hasPreciseLocation = true
    /// The system does not ask again: the button leads to its settings.
    public private(set) var changesLocationInSettings = false
    public private(set) var today: CoinDay
    /// When the content was made; a visit that waits longer than promised is told by it.
    public private(set) var readAt: Date
    public var message: Message?

    public var wallet: OpenCoinsWallet? {
        if case .wallet(let wallet) = content { return wallet }
        return nil
    }

    private let services: CoinsServices
    private let premiumChanged: () -> Void
    private var account: CoinsAccount { services.account }
    /// The account that everything below belongs to.
    private var owner: String?
    private var view: CoinsWalletView?
    private var entries: [CoinsLedgerEntry] = []
    private var moreBefore: Int64? { didSet { hasMore = moreBefore != nil } }
    private var turn = 0

    /// `premiumChanged` makes the app ask for Premium again: an exchange turned it on, or may have.
    public init(_ services: CoinsServices, premiumChanged: @escaping () -> Void) {
        self.services = services
        self.premiumChanged = premiumChanged
        today = CoinDay(services.clock())
        readAt = services.clock()
    }

    public func load() async {
        hasPreciseLocation = services.location.isPrecise
        changesLocationInSettings = !hasPreciseLocation && !services.location.canAsk
        today = CoinDay(services.clock())
        if !isBusy { await read() }
    }

    private func read() async {
        turn += 1
        let mine = turn
        if account.owner != owner {
            // The screen outlives a sign-in: nothing of one account may stay for the next.
            owner = account.owner
            entries = []
            moreBefore = nil
            content = .loading
            message = nil
        }
        let view = await account.wallet()
        guard isCurrent(mine) else { return }
        self.view = view
        publish()
        guard wallet != nil else { return }
        let page = await account.ledger().value
        guard isCurrent(mine), let page else { return }
        entries = page.entries
        moreBefore = page.nextBefore
        // An exchange whose answer was lost: the ledger tells that it happened.
        if let until = await account.confirmedExchange() {
            premiumChanged()
            if until > services.clock() { message = .exchanged(premiumUntil: until) }
        }
        if isCurrent(mine) { publish() }
    }

    private func isCurrent(_ mine: Int) -> Bool { mine == turn && !Task.isCancelled }

    public func loadMore() async {
        guard let before = moreBefore, !isLoadingMore else { return }
        isLoadingMore = true
        defer { isLoadingMore = false }
        let mine = turn
        let answer = await account.ledger(before: before)
        guard mine == turn else { return }
        switch answer {
        case .success(let page):
            entries += page.entries
            // A cursor that does not advance would repeat the page forever.
            moreBefore = page.nextBefore.flatMap { $0 < before ? $0 : nil }
            publish()
        case .failure(let failure):
            message = .failed(failure)
        }
    }

    /// Only after the person confirmed the amount.
    public func exchange() async {
        guard let wallet, wallet.canExchange, let offer = wallet.exchange?.offer else { return }
        await command {
            let answer = await self.account.redeem(offer: offer.id)
            if let done = answer.value {
                self.premiumChanged()
                return .exchanged(premiumUntil: done.premiumUntil)
            }
            guard answer.failure?.isTransient == true else { return answer.failure.map { .failed($0) } }
            // The exchange may be done, and then Premium is already on.
            self.premiumChanged()
            return .exchangeUncertain
        }
    }

    public func leave() async {
        await command { await self.account.leave().failure.map { .failed($0) } }
    }

    public func showGuardian(_ show: Bool) async {
        await command { await self.account.showGuardian(show).failure.map { .failed($0) } }
    }

    /// One command at a time, then the wallet as the server has it.
    private func command(_ run: @MainActor () async -> Message?) async {
        guard !isBusy else { return }
        isBusy = true
        defer { isBusy = false }
        turn += 1
        message = nil
        let result = await run()
        await read()
        // The ledger may have proven meanwhile what the lost answer did not say.
        if result == .exchangeUncertain, case .exchanged? = message { return }
        message = result ?? message
    }

    private func publish() {
        content = content(of: view)
        readAt = services.clock()
        today = CoinDay(readAt)
    }

    private func content(of view: CoinsWalletView?) -> Content {
        guard let view, view != .failed(.sessionRequired) else { return .signedOut }
        let program = CoinsProgram(signedIn: true, view: view, missionsPay: false)
        guard program.hasWallet, let holding = program.holding else { return contentWithoutWallet(program, view) }
        var staleBecause: CoinsFailure?
        if case .lastKnown(_, _, let failure) = view { staleBecause = failure }
        var isPaused = false
        if case .paused = program { isPaused = true }
        let now = services.clock()
        return .wallet(OpenCoinsWallet(
            balance: holding.balance, pendingCoins: holding.pendingCoins, joined: holding.joined, details: holding.wallet,
            exchange: holding.wallet.flatMap { ExchangeCard($0, at: now) },
            stationsToday: holding.wallet?.stationsToday(at: now, unpaid: services.missions.unpaid()),
            movements: CoinsMovement.list(visits: holding.wallet?.visits ?? [], entries: entries),
            lastKnownAt: holding.lastKnownAt, staleBecause: staleBecause, isPaused: isPaused
        ))
    }

    private func contentWithoutWallet(_ program: CoinsProgram, _ view: CoinsWalletView) -> Content {
        if case .notJoined = program { return .invite(left: wallet != nil || content == .invite(left: true)) }
        if case .failed(let failure) = view { return .failed(failure) }
        return .failed(.off)
    }
}
