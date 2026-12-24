import Foundation

/// One exchange that was asked for. `operationId` makes a repetition return the first result
/// (B-BR-COIN-16). A newer exchange than `ledgerBefore`, the last entry of the ledger that the
/// phone knew then, proves that it happened.
public struct CoinsExchange: Codable, Equatable, Sendable {
    public var accountId: String
    public var offerId: String
    public var operationId: String
    public var ledgerBefore: Int64?
}

/// What the program keeps on the phone.
@MainActor
public protocol CoinsStoring: AnyObject {
    /// The last wallet numbers, of whatever account.
    var snapshot: CoinsSnapshot? { get set }
    /// The exchange without a clear answer.
    var exchange: CoinsExchange? { get }
    /// True only when it is on disk. Nil forgets it.
    func save(_ exchange: CoinsExchange?) -> Bool
    /// The random identifier of B-BR-COIN-02, shared by the accounts of the phone. Only joining makes
    /// it. Nil when the phone cannot keep it: such an identifier would let every account join.
    func installationForJoining() -> String?
}

extension CoinsStoring {
    func snapshot(of owner: String) -> CoinsSnapshot? { snapshot.flatMap { $0.accountId == owner ? $0 : nil } }

    /// Whether the account joined, as far as this phone knows. Unknown counts as no.
    func hasJoined(_ owner: String?) -> Bool {
        guard let owner, let kept = snapshot(of: owner) else { return false }
        return kept.enabled && kept.joined
    }

    /// Forgets the account that leaves the phone. The installation identifier stays, as it belongs to no account.
    public func forgetAccount() {
        snapshot = nil
        _ = save(nil)
    }
}

/// Files outside every backup. Anything unreadable loads as nothing.
@MainActor
public final class CoinsFileStore: CoinsStoring {
    private let directory: URL
    private let newId: () -> String

    public init(directory: URL = IosLocalStore.defaultDirectory(), newId: @escaping () -> String = { UUID().uuidString.lowercased() }) {
        self.directory = directory
        self.newId = newId
    }

    private enum Name: String { case snapshot = "coins-wallet-v1.json", exchange = "coins-exchange-v1.json", installation = "coins-installation-v1.json" }

    private func file(_ name: Name) -> URL { directory.appendingPathComponent(name.rawValue) }

    public var snapshot: CoinsSnapshot? {
        get {
            read(.snapshot).flatMap { (kept: CoinsSnapshot) in
                kept.accountId.isEmpty || kept.balance < 0 || kept.pendingCoins < 0 ? nil : kept
            }
        }
        set { _ = write(newValue, .snapshot) }
    }

    public var exchange: CoinsExchange? { read(.exchange) }

    public func save(_ exchange: CoinsExchange?) -> Bool { write(exchange, .exchange) }

    public func installationForJoining() -> String? {
        let place = file(.installation)
        if FileManager.default.fileExists(atPath: place.path) {
            // A file that the locked phone cannot open now must not be replaced by a new identifier.
            guard let data = try? Data(contentsOf: place) else { return nil }
            if let id = (try? JSONDecoder().decode([String].self, from: data))?.first, CommunityWire.isUuid(id) { return id }
        }
        let id = newId()
        return write([id], .installation) ? id : nil
    }

    private func read<Value: Decodable>(_ name: Name) -> Value? {
        (try? Data(contentsOf: file(name))).flatMap { try? JSONDecoder().decode(Value.self, from: $0) }
    }

    private func write<Value: Encodable>(_ value: Value?, _ name: Name) -> Bool {
        var place = file(name)
        guard let value else {
            try? FileManager.default.removeItem(at: place)
            return !FileManager.default.fileExists(atPath: place.path)
        }
        do {
            try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
            #if os(iOS)
            let options: Data.WritingOptions = [.atomic, .completeFileProtectionUntilFirstUserAuthentication]
            #else
            let options: Data.WritingOptions = .atomic
            #endif
            try JSONEncoder().encode(value).write(to: place, options: options)
            var values = URLResourceValues()
            values.isExcludedFromBackup = true
            try place.setResourceValues(values)
            return true
        } catch {
            return false
        }
    }
}

/// The signed-in person's side of Abastevo Coins: wallet, joining, leaving, guardian title and exchange.
/// Keep one instance per process: it remembers the wallet for a moment without network. The operation of
/// an exchange whose answer got lost is on disk, so that a second try never spends twice, also after the
/// app closed.
@MainActor
public final class CoinsAccount {
    private let gateway: CoinsGateway
    private let store: CoinsStoring
    private let session: () -> String?
    private let clock: () -> Date
    private let newId: () -> String

    private var read: (owner: String, wallet: CoinsWallet)?
    /// The first page of the ledger, as last read.
    private var newest: (owner: String, entries: [CoinsLedgerEntry])?
    private var isExchanging = false
    private var waiting: [CheckedContinuation<Void, Never>] = []

    /// `session` is the identifier of the account that is signed in now.
    public init(
        gateway: CoinsGateway, store: CoinsStoring, session: @escaping () -> String?,
        clock: @escaping () -> Date = { Date() }, newId: @escaping () -> String = { UUID().uuidString.lowercased() }
    ) {
        self.gateway = gateway
        self.store = store
        self.session = session
        self.clock = clock
        self.newId = newId
    }

    /// The account that the next call speaks for; what a screen keeps belongs to it alone.
    public var owner: String? { session().flatMap { $0.isEmpty ? nil : $0 } }
    public var isSignedIn: Bool { owner != nil }
    public var hasJoined: Bool { store.hasJoined(owner) }

    /// What the phone already knows, for the first frame.
    public func lastKnown() -> CoinsWalletView? { owner.flatMap { lastKnown($0, .offline) } }

    private func lastKnown(_ owner: String, _ failure: CoinsFailure) -> CoinsWalletView? {
        store.snapshot(of: owner).map { .lastKnown($0, read?.owner == owner ? read?.wallet : nil, failure) }
    }

    /// Nil without an account.
    public func wallet() async -> CoinsWalletView? {
        guard let owner else { return nil }
        let answer = await gateway.wallet(owner: owner)
        guard self.owner == owner else { return .failed(.sessionRequired) }
        switch answer {
        case .success(let wallet):
            read = (owner, wallet)
            store.snapshot = CoinsSnapshot(accountId: owner, wallet: wallet, at: clock())
            return .current(wallet)
        case .failure(let failure):
            // A server without the program has no member, so no photo carries a position either.
            if failure == .off {
                read = nil
                store.snapshot = nil
            }
            return failure.isTransient ? lastKnown(owner, failure) ?? .failed(failure) : .failed(failure)
        }
    }

    public func ledger(before: Int64? = nil) async -> CoinsResult<CoinsLedgerPage> {
        await asOwner { owner in
            let answer = await self.gateway.ledger(owner: owner, before: before)
            if before == nil, let page = answer.value { self.newest = (owner, page.entries) }
            return answer
        }
    }

    /// B-BR-COIN-01, -02. `termsVersion` is the one of the rules that the person read.
    public func join(termsVersion: String) async -> CoinsResult<CoinsMembership> {
        await membership { owner in
            guard let id = self.store.installationForJoining() else { return .failure(.unavailable) }
            return await self.gateway.join(owner: owner, installationId: id, termsVersion: termsVersion)
        }
    }

    public func leave() async -> CoinsResult<CoinsMembership> { await membership { await self.gateway.leave(owner: $0) } }

    public func showGuardian(_ show: Bool) async -> CoinsResult<CoinsMembership> {
        await membership { await self.gateway.showGuardian(owner: $0, show) }
    }

    /// B-BR-COIN-16. An exchange without a clear answer repeats the same operation on the next call.
    public func redeem(offer: String) async -> CoinsResult<CoinsRedemption> {
        await exclusively {
            await self.asOwner { owner in
                let unanswered = self.store.exchange.flatMap { $0.accountId == owner && $0.offerId == offer ? $0 : nil }
                var answer = await self.send(unanswered ?? self.started(owner, offer))
                if unanswered != nil {
                    // A closed program refuses before it looks for an earlier exchange, so it says nothing about that one.
                    if answer.failure == .off { return .failure(.unavailable) }
                    if let done = answer.value, done.premiumUntil < self.clock() {
                        // The days of the earlier exchange are over, so the person asks for new ones now. The clock of the
                        // phone only raises the doubt: with a wrong one this would spend twice, so the server answers it.
                        guard let now = await self.gateway.wallet(owner: owner).value else { return .failure(.unavailable) }
                        if now.premiumUntil == nil { answer = await self.send(self.started(owner, offer)) }
                    }
                }
                if answer.failure?.isUncertain != true { _ = self.store.save(nil) }
                if let done = answer.value, self.owner == owner {
                    self.read = nil
                    if var kept = self.store.snapshot(of: owner) {
                        kept.balance = done.balance
                        kept.savedAt = self.clock()
                        self.store.snapshot = kept
                    }
                }
                return answer
            }
        }
    }

    /// The end of Premium of an exchange without an answer that the ledger read since then shows
    /// (B-BR-COIN-16), once: with this the person knows the result, and the next exchange is a new one.
    /// Nil when nothing is proven.
    public func confirmedExchange() async -> Date? {
        await exclusively {
            guard let owner = self.owner, let open = self.store.exchange, open.accountId == owner, let known = open.ledgerBefore,
                  let newest = self.newest, newest.owner == owner else { return nil }
            let until = newest.entries.filter { $0.kind == .redeem && $0.sequence > known }.compactMap(\.premiumUntil).max()
            if until != nil { _ = self.store.save(nil) }
            return until
        }
    }

    private func started(_ owner: String, _ offer: String) -> CoinsExchange {
        let known = newest.flatMap { $0.owner == owner ? $0.entries.first?.sequence ?? 0 : nil }
        return CoinsExchange(accountId: owner, offerId: offer, operationId: newId(), ledgerBefore: known)
    }

    private func send(_ exchange: CoinsExchange) async -> CoinsResult<CoinsRedemption> {
        // An operation that a closed app would forget is not sent at all.
        guard store.save(exchange) else { return .failure(.unavailable) }
        return await gateway.redeem(owner: exchange.accountId, offer: exchange.offerId, operation: exchange.operationId)
    }

    private func membership(_ call: @MainActor (String) async -> CoinsResult<CoinsMembership>) async -> CoinsResult<CoinsMembership> {
        await asOwner { owner in
            let answer = await call(owner)
            if let membership = answer.value, self.owner == owner {
                if self.read?.owner == owner { self.read?.wallet.membership = membership } else { self.read = nil }
                var kept = self.store.snapshot(of: owner)
                    ?? CoinsSnapshot(accountId: owner, enabled: true, joined: false, balance: 0, pendingCoins: 0, savedAt: self.clock())
                kept.joined = membership.joined
                self.store.snapshot = kept
            }
            return answer
        }
    }

    private func asOwner<Value>(_ call: @MainActor (String) async -> CoinsResult<Value>) async -> CoinsResult<Value> {
        guard let owner else { return .failure(.sessionRequired) }
        let answer = await call(owner)
        return self.owner == owner ? answer : .failure(.sessionRequired)
    }

    /// One exchange at a time, in the order of the taps.
    private func exclusively<Value>(_ work: @MainActor () async -> Value) async -> Value {
        if isExchanging {
            await withCheckedContinuation { waiting.append($0) }
        }
        isExchanging = true
        defer {
            if waiting.isEmpty { isExchanging = false } else { waiting.removeFirst().resume() }
        }
        return await work()
    }
}

/// Missions, city goal, monthly ranking and own standing. Keep one instance per process: the "price
/// sent" screen compares what was read before the send, and a station sent a moment ago stops being a
/// mission. A position is used for one request and never kept.
@MainActor
public final class CommunityMissions {
    static let sentValidity: TimeInterval = 3_600

    private let gateway: CommunityMissionsGateway
    private let session: () -> String?
    private let clock: () -> Date

    /// `cityCode` is nil for a list around a position.
    private var read: (at: Date, cityCode: String?, list: MissionList)?
    /// `coins` is nil when nothing was told about the visit.
    private var sentStations: [String: (at: Date, coins: SentCoins?)] = [:]
    private var last: SentStation?

    public init(gateway: CommunityMissionsGateway, session: @escaping () -> String?, clock: @escaping () -> Date = { Date() }) {
        self.gateway = gateway
        self.session = session
        self.clock = clock
    }

    /// Near `position` when there is one, else in the chosen `city`; nil when there is neither.
    public func missions(position: (latitude: Double, longitude: Double)?, city: Municipality?) async -> CoinsResult<MissionList>? {
        let query: MissionQuery
        if let position {
            query = .near(latitude: position.latitude, longitude: position.longitude)
        } else if let city {
            query = .city(city)
        } else {
            return nil
        }
        let answer = await gateway.missions(query)
        if let list = answer.value { read = (clock(), position == nil ? city?.ibgeCode : nil, list) }
        return answer
    }

    /// The last missions while they still tell the truth about a station. Read them again when a
    /// contribution opens: another driver may have been there.
    public func recentMissions() -> MissionList? { recent?.list }

    /// Same, only when the list belongs to a person who chose `city`: the one of the city itself, or one around the phone.
    public func recentMissions(of city: Municipality?) -> MissionList? {
        recent.flatMap { $0.cityCode == nil || $0.cityCode == city?.ibgeCode ? $0.list : nil }
    }

    private var recent: (at: Date, cityCode: String?, list: MissionList)? {
        read.flatMap { (0...MissionList.validity).contains(clock().timeIntervalSince($0.at)) ? $0 : nil }
    }

    /// A price of this phone was accepted for the station.
    func markSent(_ stationId: String) { sentStations[stationId] = (clock(), nil) }

    /// Same, with what the "price sent" screen told the person about the visit.
    public func markSent(_ station: SentStation) {
        last = station
        sentStations[station.stationId] = (clock(), station.coins)
    }

    /// The last station sent, while it is still one of `sent`.
    public func lastSent(_ stationId: String) -> SentStation? {
        last.flatMap { $0.stationId == stationId && sent().contains(stationId) ? $0 : nil }
    }

    /// Stations sent just now, which the server may still list.
    public func sent() -> Set<String> {
        let now = clock()
        sentStations = sentStations.filter { now.timeIntervalSince($0.value.at) <= Self.sentValidity }
        return Set(sentStations.keys)
    }

    /// Those of `sent` whose visit earns nothing, as the person was told; they take no place of the day (B-BR-COIN-09).
    public func unpaid() -> Set<String> {
        sent().filter { id in
            if case .none(_)?? = sentStations[id].map(\.coins) { return true }
            return false
        }
    }

    public func goal(_ city: Municipality) async -> CityGoal? { await gateway.goal(city).value ?? nil }

    public func monthlyRanking(_ area: CommunityDriverArea, city: Municipality?) async -> CoinsResult<MonthlyRanking> {
        await gateway.monthlyRanking(area, city: city)
    }

    public func guardian(stationId: String) async -> StationGuardian? { await gateway.guardian(stationId: stationId).value ?? nil }

    public func standing(_ city: Municipality) async -> CoinsResult<OwnStanding> {
        guard let owner = session(), !owner.isEmpty else { return .failure(.sessionRequired) }
        let answer = await gateway.standing(owner: owner, city: city)
        return session() == owner ? answer : .failure(.sessionRequired)
    }

    /// The account left the phone: what it sent belongs to it alone.
    public func forgetAccount() {
        sentStations = [:]
        last = nil
    }
}
