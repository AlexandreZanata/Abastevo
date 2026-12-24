import Foundation
import Observation

/// B-BR-COIN-22 on the map. It reads a position only with a permission given before and never asks for one.
@MainActor
@Observable
public final class MissionsMapModel {
    /// Places of the day that are used, as `CoinsWallet.stationsToday` counts them.
    public struct DayUse: Equatable, Sendable {
        public let stations: Int
        public let limit: Int
    }

    public private(set) var board = MissionBoard.empty
    public private(set) var selected: CommunityMission?
    /// The station of the price that just left; the sheet then speaks about it and the next mission.
    public private(set) var sent: SentStation?
    public private(set) var day: DayUse?
    public private(set) var program = CoinsProgram.unavailable
    public private(set) var isLoading = true
    public private(set) var failure: CoinsFailure?
    /// The program is not on: this screen has nothing to show.
    public private(set) var isClosed = false
    public private(set) var today: CoinDay

    /// The station that the map centres.
    public var focus: CommunityMission? { sent?.mission ?? selected }
    /// The missions below the selected one in the sheet.
    public var next: [CommunityMission] { board.all.filter { $0.stationId != selected?.stationId } }

    private let services: CoinsServices
    private var chosen: String?
    private var list: MissionList?
    private var wallet: CoinsWalletView?
    private var turn = 0

    /// `stationId` is the row or the price that opened the map.
    public init(_ services: CoinsServices, stationId: String? = nil) {
        self.services = services
        chosen = stationId
        today = CoinDay(services.clock())
        list = services.missions.recentMissions()
        wallet = services.account.lastKnown()
        publish()
    }

    /// Also after the wallet, a price or another app: balance, day and missions may have changed.
    public func load() async {
        turn += 1
        let mine = turn
        isLoading = true
        let view = await services.account.wallet()
        guard isCurrent(mine) else { return }
        wallet = view
        let position = await services.location.position(within: CoinsServices.positionWait)
        guard isCurrent(mine) else { return }
        let answer = await services.missions.missions(position: position, city: services.city())
        guard isCurrent(mine) else { return }
        if let fresh = answer?.value { list = fresh }
        failure = answer == nil ? .unavailable : answer?.failure
        isLoading = false
        publish()
        // Offline keeps what the phone knows; only a clear answer closes the screen.
        isClosed = failure == .off || !program.isOn && failure?.isTransient != true
    }

    /// A marker or a row. Unknown stations change nothing.
    public func select(_ stationId: String) {
        guard board.all.contains(where: { $0.stationId == stationId }) else { return }
        chosen = stationId
        publish()
    }

    /// Another row or price opens the map that is already there.
    public func open(_ stationId: String?) {
        chosen = stationId
        publish()
    }

    private func isCurrent(_ mine: Int) -> Bool { mine == turn && !Task.isCancelled }

    private func publish() {
        let now = services.clock()
        program = CoinsProgram(signedIn: services.account.isSignedIn, view: wallet, missionsPay: list?.coins != nil)
        // Numbers of another day would close or promise something that is not so any more.
        let unpaid = services.missions.unpaid()
        board = MissionBoard(
            list, sent: services.missions.sent().union(program.ownStationIds),
            room: program.currentWallet.map { EarningRoom($0, at: now, unpaid: unpaid) }
        )
        selected = board.all.first { $0.stationId == chosen } ?? board.hero
        sent = chosen.flatMap { services.missions.lastSent($0) }
        day = program.currentWallet.flatMap { wallet in
            wallet.limits.dayLimit > 0
                ? DayUse(stations: wallet.stationsToday(at: now, unpaid: unpaid), limit: wallet.limits.dayLimit) : nil
        }
        today = CoinDay(now)
    }
}
