#if DEBUG
import Foundation

/// Both gateways of Abastevo Coins in memory, with the invented example of the approved pictures: for tests only.
/// Everything may be changed before a read, and `failure` makes every call fail.
@MainActor
public final class InMemoryCoins: CoinsGateway, CommunityMissionsGateway {
    static let offer = "premium-7d"
    private static let price = 100

    private let now: Date
    private var month: CoinMonth { CoinMonth(now) }
    private var installations: [String: String] = [:]
    private var redemptions: [String: CoinsRedemption] = [:]

    var failure: CoinsFailure?
    public var enabled = true
    public var membership = CoinsMembership(joined: true)
    public var balance = 65
    var pendingCoins = 20
    var limits: CoinsLimits
    var firstExchange: CoinsFirstExchange
    var premiumUntil: Date?
    var ownStations: Set<String> = []
    var visits: [CoinVisit]
    var ledger: [CoinsLedgerEntry]
    var missions: [CommunityMission]
    var stationsWithPrice = 6
    var standing: OwnStanding
    var guardian: StationGuardian?

    public init(now: Date = Date()) {
        self.now = now
        limits = CoinsLimits(
            dayVisits: 1, dayLimit: 3, dayResetsAt: now + 14 * 3_600, weekCoins: 45, weekLimit: 100, weekResetsAt: now + 6 * 86_400
        )
        firstExchange = CoinsFirstExchange(ready: true, accountReadyAt: now, visits: 5, visitsNeeded: 5, days: 3, daysNeeded: 3)
        visits = [
            Self.visit(1, "POSTO AVENIDA", now, .pending, 20), Self.visit(2, "POSTO CENTRAL", now - 86_400, .credited, 10),
            Self.visit(3, "POSTO DO TREVO", now - 86_400, .credited, 5),
            Self.visit(4, "POSTO INDUSTRIAL", now - 2 * 86_400, .closed, 0, .noLocation),
        ]
        ledger = [(2, 10, 65), (1, 5, 55)].enumerated().map { index, entry in
            CoinsLedgerEntry(sequence: Int64(entry.0), kind: .earn, coins: entry.1, balanceAfter: entry.2,
                             visitId: Self.id("9000", index + 2), premiumUntil: nil, at: now - 86_400)
        }
        missions = [
            Self.mission(1, "POSTO AVENIDA", 350, now - 9 * 86_400), Self.mission(2, "POSTO DO TREVO", 800, now - 12 * 86_400),
            Self.mission(3, "POSTO INDUSTRIAL", 1_400, nil), Self.mission(4, "POSTO SÃO JORGE", 2_100, now - 8 * 86_400),
        ]
        standing = OwnStanding(
            month: CoinMonth(now), inCity: AreaStanding(place: 4, visits: 9, visitsOfPlaceAbove: 11),
            inState: AreaStanding(place: 31, visits: 9, visitsOfPlaceAbove: 10),
            inBrazil: AreaStanding(place: 412, visits: 9, visitsOfPlaceAbove: 9),
            guardianOf: [OwnGuardianship(stationId: Self.id("8000", 5), stationName: "POSTO CENTRAL", days: 4)]
        )
    }

    // MARK: Account

    public func wallet(owner: String) async -> CoinsResult<CoinsWallet> {
        let reason = refusal
        return answer(CoinsWallet(
            enabled: enabled, currentTermsVersion: CoinsPolicy.termsVersion, membership: membership, balance: balance,
            pendingCoins: pendingCoins, limits: limits, firstExchange: firstExchange,
            offers: [CoinsOffer(id: Self.offer, coins: Self.price, premiumDays: 7, available: reason == .ok, reason: reason)],
            premiumUntil: premiumUntil, visits: visits, ownStationIds: ownStations
        ))
    }

    public func ledger(owner: String, before: Int64?) async -> CoinsResult<CoinsLedgerPage> {
        answer(CoinsLedgerPage(entries: ledger.filter { entry in before.map { entry.sequence < $0 } ?? true }, nextBefore: nil))
    }

    public func join(owner: String, installationId: String, termsVersion: String) async -> CoinsResult<CoinsMembership> {
        if let failure { return .failure(failure) }
        guard enabled else { return .failure(.off) }
        guard termsVersion == CoinsPolicy.termsVersion else { return .failure(.termsOutdated) }
        guard installations[installationId, default: owner] == owner else { return .failure(.deviceInUse) }
        installations[installationId] = owner
        return change { $0.joined = true }
    }

    public func leave(owner: String) async -> CoinsResult<CoinsMembership> {
        change {
            $0.joined = false
            $0.showGuardian = false
        }
    }

    public func showGuardian(owner: String, _ show: Bool) async -> CoinsResult<CoinsMembership> {
        membership.joined ? change { $0.showGuardian = show } : .failure(.notJoined)
    }

    public func redeem(owner: String, offer: String, operation: String) async -> CoinsResult<CoinsRedemption> {
        if let failure { return .failure(failure) }
        if let done = redemptions[operation] { return .success(done) }
        if let refused = CoinsFailure(exchange: refusal) { return .failure(refused) }
        balance -= Self.price
        let done = CoinsRedemption(balance: balance, premiumUntil: (premiumUntil ?? now) + 7 * 86_400)
        premiumUntil = done.premiumUntil
        redemptions[operation] = done
        return .success(done)
    }

    // MARK: Community

    public func missions(_ query: MissionQuery) async -> CoinsResult<MissionList> {
        var list = missions
        if case .city = query {
            list = missions.map {
                CommunityMission(stationId: $0.stationId, stationName: $0.stationName, latitude: $0.latitude, longitude: $0.longitude,
                                 distanceMeters: nil, lastPriceOn: $0.lastPriceOn)
            }
        }
        return answer(MissionList(coins: enabled ? CoinsPolicy.staleStationCoins : nil, missions: list))
    }

    public func goal(_ city: Municipality) async -> CoinsResult<CityGoal?> {
        answer(CityGoal(city: city, activeStations: 48, stationsWithPrice: stationsWithPrice, goal: 12))
    }

    public func monthlyRanking(_ area: CommunityDriverArea, city: Municipality?) async -> CoinsResult<MonthlyRanking> {
        let people: [(String?, Int)] = [("Ana L.", 18), ("João P.", 14), ("Rui M.", 11), ("Caio T.", 9), (nil, 6), ("Bia S.", 5), (nil, 3)]
        return answer(MonthlyRanking(month: month, drivers: people.enumerated().compactMap { index, person in
            (try? CommunityDriver(alias: "aaaa-bbbb-" + Self.digits(index + 1, 4), contributions: Int64(person.1), hasPhoto: false, publicName: person.0))
                .map { MonthlyDriver(place: index + 1, visits: person.1, driver: $0) }
        }))
    }

    public func guardian(stationId: String) async -> CoinsResult<StationGuardian?> { answer(guardian) }

    public func standing(owner: String, city: Municipality) async -> CoinsResult<OwnStanding> { answer(standing) }

    // MARK: Example

    private var refusal: CoinsExchangeReason {
        if !enabled { return .off }
        if membership.suspended { return .suspended }
        if !firstExchange.ready { return .firstExchange }
        return balance < Self.price ? .insufficientBalance : .ok
    }

    private func answer<Value>(_ value: Value) -> CoinsResult<Value> { failure.map { .failure($0) } ?? .success(value) }

    private func change(_ edit: (inout CoinsMembership) -> Void) -> CoinsResult<CoinsMembership> {
        if let failure { return .failure(failure) }
        edit(&membership)
        return .success(membership)
    }

    static func id(_ group: String, _ number: Int) -> String { "00000000-0000-4000-\(group)-" + digits(number, 12) }

    private static func digits(_ number: Int, _ length: Int) -> String {
        let text = String(number)
        return String(repeating: "0", count: max(0, length - text.count)) + text
    }

    private static func mission(_ number: Int, _ name: String, _ meters: Double, _ last: Date?) -> CommunityMission {
        CommunityMission(stationId: id("8000", number), stationName: name, latitude: -12.55 + Double(number) * 0.004,
                         longitude: -55.72 + Double(number) * 0.003, distanceMeters: meters, lastPriceOn: last.map { CoinDay($0) })
    }

    private static func visit(
        _ number: Int, _ name: String, _ at: Date, _ state: CoinVisitState, _ coins: Int, _ reason: CoinVisitReason? = nil
    ) -> CoinVisit {
        CoinVisit(id: id("9000", number), stationId: id("8000", number), stationName: name, receivedAt: at, state: state, coins: coins,
                  reason: reason, inReview: false, releaseAt: at + 48 * 3_600)
    }
}
#endif
