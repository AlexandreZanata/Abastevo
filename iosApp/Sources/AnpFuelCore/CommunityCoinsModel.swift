import Foundation
import Observation

/// Where the coins screens read a position: only with a permission given before.
@MainActor
public protocol CoinsLocating: AnyObject {
    /// Any position may be read, precise or not.
    var canRead: Bool { get }
    var isPrecise: Bool { get }
    /// The question of the system was never answered; after that only the settings change the answer.
    var canAsk: Bool { get }
    /// The question of the system, when it was never answered. It returns after the answer.
    func ask() async
    /// Nil without permission or when no position came in time.
    func position(within wait: TimeInterval) async -> (latitude: Double, longitude: Double)?
}

/// What the screens of Abastevo Coins share. A new server address gets new ones.
@MainActor
public struct CoinsServices {
    /// The first position of a phone takes longer than a person looks at an empty list.
    static let positionWait: TimeInterval = 2.5
    static let latePositionWait: TimeInterval = 30

    public let account: CoinsAccount
    public let missions: CommunityMissions
    public let location: CoinsLocating
    /// The city that the person chose.
    public let city: () -> Municipality?
    let clock: () -> Date

    public init(
        account: CoinsAccount, missions: CommunityMissions, location: CoinsLocating, city: @escaping () -> Municipality?,
        clock: @escaping () -> Date = { Date() }
    ) {
        self.account = account
        self.missions = missions
        self.location = location
        self.city = city
        self.clock = clock
    }
}

/// The part of Comunidade that belongs to Abastevo Coins. While the program is off, unknown or not supported by the
/// server, `tab` is nil and nothing on the tab changes. It never asks for a permission, and it reads a position only
/// after the program is known to be on.
@MainActor
@Observable
public final class CommunityCoinsModel {
    /// Nil is the tab without the program.
    public private(set) var tab: CommunityCoinsTab?
    /// The program is off and this person has a wallet in it: one quiet row leads there.
    public private(set) var paused: CoinsHolding?
    /// No mission answer yet; false also when it failed, and then the usual invitation shows.
    public private(set) var isLoadingMissions = false
    public private(set) var today: CoinDay

    private let services: CoinsServices
    private var account: CoinsAccount { services.account }
    private var missions: CommunityMissions { services.missions }

    /// The newest read; an older one that still waits says nothing any more.
    private var turn = 0
    private var owner: String?
    private var wallet: CoinsWalletView?
    /// The last answer said that missions pay: the only sign of the program without an account.
    private var missionsPay = false
    private var shown: MissionList?
    private var standing: OwnStanding?
    private var standingCity: String?
    private var city: Municipality?

    public init(_ services: CoinsServices) {
        self.services = services
        today = CoinDay(services.clock())
        begin()
    }

    /// What the phone already knows, before any network. Joining, leaving, an exchange or another account shows at once.
    public func begin() {
        if account.owner != owner {
            standing = nil
            wallet = nil
        }
        owner = account.owner
        if let known = account.lastKnown(), !known.repeats(wallet) { wallet = known }
        if let recent = missions.recentMissions() {
            missionsPay = recent.coins != nil
            // A list without distances belongs to a city that may have changed since.
            if shown == nil, recent.hasDistances { shown = recent }
        }
        publish(isLoading: shown == nil)
    }

    /// Reads everything again. A newer call or a cancelled task ends this one without a word.
    public func read() async {
        begin()
        turn += 1
        let mine = turn
        let chosen = services.city()
        if chosen?.ibgeCode != city?.ibgeCode, shown?.hasDistances != true { shown = nil }
        city = chosen
        // After a sign-out the missions of the same city are still true.
        shown = shown ?? missions.recentMissions(of: chosen)
        if owner != nil {
            let view = await account.wallet()
            guard isCurrent(mine) else { return }
            wallet = view
            publish(isLoading: shown == nil)
        }
        var hasAsked = false
        if !program.isOn {
            // Without a wallet only the missions of the chosen city can tell; no position is read for this.
            guard owner == nil || wallet == .failed(.sessionRequired) else { return publish(isLoading: false) }
            let answer = await missions.missions(position: nil, city: chosen)
            guard isCurrent(mine) else { return }
            keep(answer)
            hasAsked = true
            publish(isLoading: false)
            guard program.isOn else { return }
        }
        async let own: Void = readStanding(chosen, mine)
        await readMissions(chosen, mine, hasAsked: hasAsked)
        await own
    }

    private func readStanding(_ chosen: Municipality?, _ mine: Int) async {
        guard owner != nil, let chosen else { return }
        if standingCity != chosen.ibgeCode { standing = nil }
        let answer = await missions.standing(chosen).value
        guard isCurrent(mine), let answer else { return }
        standing = answer
        standingCity = chosen.ibgeCode
        publish()
    }

    private func readMissions(_ chosen: Municipality?, _ mine: Int, hasAsked: Bool) async {
        let position = await services.location.position(within: CoinsServices.positionWait)
        guard isCurrent(mine) else { return }
        if position != nil || !hasAsked {
            let answer = await missions.missions(position: position, city: chosen)
            guard isCurrent(mine) else { return }
            keep(answer)
        }
        publish(isLoading: false)
        // The list of the city stands until a late position comes.
        guard position == nil, let late = await services.location.position(within: CoinsServices.latePositionWait), isCurrent(mine) else { return }
        let answer = await missions.missions(position: late, city: chosen)
        guard isCurrent(mine) else { return }
        keep(answer)
        publish()
    }

    private func isCurrent(_ mine: Int) -> Bool { mine == turn && !Task.isCancelled }

    private func keep(_ answer: CoinsResult<MissionList>?) {
        // A network failure decides nothing: what was true a moment ago stays on the screen.
        guard let answer, answer.failure?.isTransient != true else { return }
        missionsPay = answer.value?.coins != nil
        shown = answer.value
    }

    private var program: CoinsProgram { CoinsProgram(signedIn: owner != nil, view: wallet, missionsPay: missionsPay) }

    private func publish(isLoading: Bool? = nil) {
        let now = services.clock()
        let program = program
        let tab = CommunityCoinsTab(
            program: program, missions: shown, standing: standing, at: now, sent: missions.sent(), unpaid: missions.unpaid()
        )
        // Equal values stay as they are, so that the tab does not draw again for nothing.
        if self.tab != tab { self.tab = tab }
        var holding: CoinsHolding?
        if case .paused(let kept) = program { holding = kept }
        if paused != holding { paused = holding }
        if let isLoading, isLoadingMissions != isLoading { isLoadingMissions = isLoading }
        if today != CoinDay(now) { today = CoinDay(now) }
    }
}

private extension MissionList {
    var hasDistances: Bool { missions.contains { $0.distanceMeters != nil } }
}

private extension CoinsWalletView {
    /// The snapshot of the phone says nothing new about the wallet that the server just sent.
    func repeats(_ view: CoinsWalletView?) -> Bool {
        guard case .lastKnown(let snapshot, _, _) = self, case .current(let wallet)? = view else { return false }
        return wallet.membership.joined == snapshot.joined && wallet.balance == snapshot.balance && wallet.enabled == snapshot.enabled
    }
}
