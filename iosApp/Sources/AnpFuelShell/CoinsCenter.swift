import AnpFuelCore
import Foundation
import Observation

/// Abastevo Coins for the whole app: the connection to the server in use, what several screens share, and the ways
/// between them. While the server does not offer the program, nothing here changes a screen.
@MainActor
@Observable
final class CoinsCenter {
    /// Belongs to one server address.
    private struct Link {
        let services: CoinsServices
        let community: CommunityCoinsModel
        let late: LatePriceSent
        let presence: CoinsPresence
    }

    @ObservationIgnored private weak var host: AppStateViewModel?
    @ObservationIgnored private let store = CoinsFileStore()
    @ObservationIgnored let location = CoinsLocation()
    private var link: Link

    /// The mission that the missions map opens; nil is the nearest one.
    private(set) var missionId: String?
    /// The station of the price page.
    private(set) var priceStation: StationRecord?
    /// A station is being read before its page opens.
    private(set) var isOpening = false
    /// The missions map waits until the pages over the tabs are gone.
    private(set) var opensNextMission = false

    init(host: AppStateViewModel) {
        self.host = host
        link = Self.connect(host, store: store, location: location)
    }

    var services: CoinsServices { link.services }
    var community: CommunityCoinsModel { link.community }
    var late: LatePriceSent { link.late }
    var presence: CoinsPresence { link.presence }

    /// Another server address starts with nothing known.
    func reconnect() {
        guard let host else { return }
        link = Self.connect(host, store: store, location: location)
    }

    /// The account changed: the tab shows what the phone knows about the new one.
    func accountChanged() { community.begin() }

    /// Nothing of the account stays on the phone. The installation keeps its number: one account for each phone.
    func forgetAccount() {
        store.forgetAccount()
        link.services.missions.forgetAccount()
        community.begin()
    }

    private static func connect(_ host: AppStateViewModel, store: CoinsFileStore, location: CoinsLocation) -> Link {
        #if DEBUG && targetEnvironment(simulator)
        if let example = InterfaceTestData.coins() {
            // No server answers there, so every price that was sent counts as received.
            return connect(host, coins: example, community: example, store: store, location: location) { [weak host] in
                host?.currentAccountIdOrNil ?? "00000000-0000-4000-a000-000000000001"
            } outcome: { .sent(count: $0.count, pendingValidation: false) } validated: { _ in true }
        }
        #endif
        let client = CoinsClient(client: host.communityGateway) { [weak host] in
            guard let host else { return true }
            return !host.hasAcceptedTerms || host.isOfflineSimulation || host.snapshot.apiEnvironment == .preview
        }
        let gateway = CoinsClosedMemory(coins: client, community: client)
        return connect(host, coins: gateway, community: gateway, store: store, location: location) { [weak host] in
            host?.currentAccountIdOrNil
        } outcome: { [weak host] ids in
            ContributionOutcome.resolve(ids, in: host?.identity.outboxItems ?? [])
        } validated: { [weak host] ids in
            await host?.identity.isValidated(ids) ?? false
        }
    }

    private static func connect(
        _ host: AppStateViewModel, coins: CoinsGateway, community: CommunityMissionsGateway, store: CoinsFileStore,
        location: CoinsLocation, session: @escaping () -> String?, outcome: @escaping ([String]) -> ContributionOutcome,
        validated: @escaping @MainActor ([String]) async -> Bool
    ) -> Link {
        let account = CoinsAccount(gateway: coins, store: store, session: session)
        let services = CoinsServices(
            account: account, missions: CommunityMissions(gateway: community, session: session), location: location,
            city: { [weak host] in host?.selectedMunicipality }
        )
        return Link(
            services: services, community: CommunityCoinsModel(services), late: LatePriceSent(services, outcome: outcome, validated: validated),
            presence: CoinsPresence(account: account, source: location)
        )
    }

    /// The deletion of the account also ends a wallet, and says so before the person confirms.
    func hasWalletToErase() async -> Bool {
        CoinsProgram(signedIn: true, view: await services.account.wallet(), missionsPay: false).hasWallet
    }

    // MARK: Ways

    /// The wallet, or the invitation for who has none.
    func openCoins(_ program: CoinsProgram) { host?.activeSheet = program.hasWallet ? .coinsWallet : .coinsJoin }

    func openMissions(at stationId: String? = nil) {
        missionId = stationId
        host?.activeSheet = .missionsMap
    }

    /// "Report price" for the station of a mission, or with the choice of a station.
    func informPrice(at stationId: String?) {
        guard let stationId else {
            host?.activeSheet = .capturePrice
            return
        }
        find(stationId) { [weak self] station in
            self?.priceStation = station
            self?.host?.activeSheet = .missionPrice
        }
    }

    func openStation(_ stationId: String) {
        find(stationId) { [weak self] station in self?.host?.selectedStation = station }
    }

    /// After a price: Community, with the missions map at the next station over it.
    func goToNextMission(after stationId: String) {
        missionId = stationId
        opensNextMission = true
        host?.openPages.close(from: 1)
        host?.selectedStation = nil
        host?.selectTab(.community)
    }

    /// Community is on the screen without a page over it.
    func openWaitingMission() {
        guard opensNextMission else { return }
        opensNextMission = false
        host?.activeSheet = .missionsMap
    }

    /// The list of the city holds only its first pages, so another station is read by its id.
    private func find(_ stationId: String, _ use: @escaping (StationRecord) -> Void) {
        guard let host, !isOpening else { return }
        if let station = host.stations.first(where: { $0.id == stationId }) { return use(station) }
        let scope = host.officialQualityScope
        let page = host.activeSheet
        isOpening = true
        Task { [weak self] in
            let found = try? await host.socialReadClient().fetchStationDossier(.canonical(stationId)).station
            self?.isOpening = false
            // Whoever went elsewhere meanwhile stays there.
            guard scope == host.officialQualityScope, host.activeSheet == page, host.selectedStation == nil else { return }
            if let found { use(found) } else { host.bannerMessage = String(localized: "alerts.station_unavailable") }
        }
    }
}
