import Foundation

/// Private routes of the program. `owner` is the signed-in account that asked; an adapter answers
/// `.sessionRequired` when another account is active. Every expected failure comes back as a value.
@MainActor
public protocol CoinsGateway: AnyObject {
    func wallet(owner: String) async -> CoinsResult<CoinsWallet>
    /// Newest first, older than `before`; nil starts with the newest.
    func ledger(owner: String, before: Int64?) async -> CoinsResult<CoinsLedgerPage>
    func join(owner: String, installationId: String, termsVersion: String) async -> CoinsResult<CoinsMembership>
    func leave(owner: String) async -> CoinsResult<CoinsMembership>
    func showGuardian(owner: String, _ show: Bool) async -> CoinsResult<CoinsMembership>
    /// A repeated `operation` returns the first result.
    func redeem(owner: String, offer: String, operation: String) async -> CoinsResult<CoinsRedemption>
}

/// Community reads that also work without joining. An older server answers `.off`.
@MainActor
public protocol CommunityMissionsGateway: AnyObject {
    func missions(_ query: MissionQuery) async -> CoinsResult<MissionList>
    /// Nil for a city without an active station, which has nothing to reach.
    func goal(_ city: Municipality) async -> CoinsResult<CityGoal?>
    /// The current month of `area`.
    func monthlyRanking(_ area: CommunityDriverArea, city: Municipality?) async -> CoinsResult<MonthlyRanking>
    /// Nil when the station shows no guardian; the reason is never told.
    func guardian(stationId: String) async -> CoinsResult<StationGuardian?>
    func standing(owner: String, city: Municipality) async -> CoinsResult<OwnStanding>
}

extension CoinsFailure {
    /// Stable codes of docs/product/community/coins.md, "HTTP API".
    private static let byCode: [String: CoinsFailure] = [
        "coins.off": .off, "coins.auth-required": .sessionRequired, "coins.device-in-use": .deviceInUse,
        "coins.terms-outdated": .termsOutdated, "coins.not-joined": .notJoined, "coins.first-exchange": .firstExchange,
        "coins.insufficient": .insufficientBalance, "coins.premium-active": .premiumActive,
        "coins.premium-bank-full": .premiumBankFull, "coins.suspended": .suspended,
    ]

    /// A server older than the program has no such route: 404, or 405 where it knows the path for another
    /// method. Every other answer without a name, such as `coins.quota`, decides nothing.
    init(status: Int, code: String?) {
        if let named = code.flatMap({ Self.byCode[$0] }) {
            self = named
        } else if status == 401 {
            self = .sessionRequired
        } else {
            self = status == 404 || status == 405 ? .off : .unavailable
        }
    }

    init(_ error: Error) {
        switch error {
        case let failure as CoinsFailure: self = failure
        case let SignedTransportError.refused(status, code, _): self = Self(status: status, code: code)
        case SignedTransportError.sessionRequired, CommunityWriteError.signInRequired: self = .sessionRequired
        case SignedTransportError.offline, is URLError, is CancellationError, is SignedDeliveryUncertain: self = .offline
        default: self = .unavailable
        }
    }

    static func result<Value>(_ call: () async throws -> Value) async -> CoinsResult<Value> {
        do { return .success(try await call()) } catch { return .failure(CoinsFailure(error)) }
    }
}

/// Routes of Abastevo Coins (docs/product/community/coins.md). The own reads carry the session proof;
/// joining, leaving, the guardian title and the exchange also carry the signature of the device. A
/// command is never repeated here: a lost answer comes back as a failure and the caller decides.
///
/// The community reads are anonymous. The contract takes the position of the missions only in the
/// query, like the nearby read of stations. It is sent only for `MissionQuery.near`, rounded to about
/// ten metres, and kept nowhere.
@MainActor
public final class CoinsClient: CoinsGateway, CommunityMissionsGateway {
    private static let root = "/v1/coins/"
    /// The widest search of the contract: the nearest station comes first anyway.
    private static let radiusMeters = "15000"

    private let client: CommunityWriteClient
    private let exchange: SignedHttpExchange
    private let isOffline: () -> Bool
    private let newId: () -> String

    /// While `isOffline` nothing leaves the phone and every answer is `.offline`.
    public init(
        client: CommunityWriteClient, exchange: SignedHttpExchange = UrlSessionSignedExchange(),
        isOffline: @escaping () -> Bool = { false }, newId: @escaping () -> String = { UUID().uuidString.lowercased() }
    ) {
        self.client = client
        self.exchange = exchange
        self.isOffline = isOffline
        self.newId = newId
    }

    // MARK: Own routes

    public func wallet(owner: String) async -> CoinsResult<CoinsWallet> {
        await CoinsFailure.result { try CoinsWire.wallet(try await read(Self.root + "wallet", owner: owner)) }
    }

    public func ledger(owner: String, before: Int64?) async -> CoinsResult<CoinsLedgerPage> {
        await CoinsFailure.result {
            var body: [String: Any] = ["limit": CoinsWire.ledgerLimit]
            if let before { body["before"] = before }
            return try CoinsWire.ledger(try await read(Self.root + "ledger", owner: owner, body), before: before)
        }
    }

    public func join(owner: String, installationId: String, termsVersion: String) async -> CoinsResult<CoinsMembership> {
        await membership("join", owner: owner, ["installation_id": installationId, "terms_version": termsVersion]) { $0.joined }
    }

    public func leave(owner: String) async -> CoinsResult<CoinsMembership> {
        await membership("leave", owner: owner, [:]) { !$0.joined }
    }

    public func showGuardian(owner: String, _ show: Bool) async -> CoinsResult<CoinsMembership> {
        await membership("settings", owner: owner, ["show_guardian": show]) { $0.showGuardian == show }
    }

    public func redeem(owner: String, offer: String, operation: String) async -> CoinsResult<CoinsRedemption> {
        await CoinsFailure.result {
            let data = try await command("redeem", owner: owner, ["operation_id": operation, "offer": offer], operation: operation)
            return try CoinsWire.redemption(data, offer: offer, operation: operation)
        }
    }

    public func standing(owner: String, city: Municipality) async -> CoinsResult<OwnStanding> {
        await CoinsFailure.result {
            let body = ["state": city.state.rawValue, "municipality_code": city.ibgeCode]
            return try CoinsWire.standing(try await read(DriverDirectoryRequest.root + "/standing", owner: owner, body))
        }
    }

    /// An answer that does not show what the command asked for is no success.
    private func membership(
        _ name: String, owner: String, _ body: [String: Any], shows: (CoinsMembership) -> Bool
    ) async -> CoinsResult<CoinsMembership> {
        await CoinsFailure.result {
            let membership = try CoinsWire.membership(try await command(name, owner: owner, body, operation: newId()))
            guard shows(membership) else { throw CoinsFailure.unavailable }
            return membership
        }
    }

    private func command(_ name: String, owner: String, _ body: [String: Any], operation: String) async throws -> Data {
        try await post(Self.root + name, owner: owner, body, signed: true, operation: operation)
    }

    private func read(_ path: String, owner: String, _ body: [String: Any] = [:]) async throws -> Data {
        try await post(path, owner: owner, body, signed: false, operation: nil)
    }

    private func post(_ path: String, owner: String, _ body: [String: Any], signed: Bool, operation: String?) async throws -> Data {
        guard !isOffline() else { throw CoinsFailure.offline }
        guard !owner.isEmpty, let scope = client.transport.ownerScope(), scope.hasPrefix("account:\(owner):") else {
            throw CoinsFailure.sessionRequired
        }
        var sentAccess: String?
        func send(rejected: String? = nil) async throws -> Data {
            let response = try await client.ownerPost(
                path: path, expectedScope: scope, requiresDeviceProof: signed, idempotencyKey: operation,
                requiresSameSessionFamily: true, rejectedAccess: rejected
            ) { session in
                sentAccess = session.accessToken
                return DeviceIdentityWire.encode(body.merging(["family_id": session.familyId, "access_token": session.accessToken]) { _, own in own })
            }
            return response.body
        }
        do {
            return try await send()
        } catch let failure as SignedTransportError {
            // Only the session-only reads can be asked again, once, with a new token.
            guard !signed, case .refused(status: 401, _, _) = failure, let sentAccess else { throw failure }
            guard !isOffline() else { throw CoinsFailure.offline }
            return try await send(rejected: sentAccess)
        }
    }

    // MARK: Community reads

    public func missions(_ query: MissionQuery) async -> CoinsResult<MissionList> {
        await CoinsFailure.result {
            var isNear = false
            var place: [String: String]
            switch query {
            case .near(let latitude, let longitude):
                guard latitude.isFinite, longitude.isFinite, abs(latitude) <= 90, abs(longitude) <= 180 else { throw CoinsFailure.unavailable }
                isNear = true
                place = ["lat": Self.rounded(latitude), "lon": Self.rounded(longitude), "radius_m": Self.radiusMeters]
            case .city(let city):
                place = Self.query(city)
            }
            place["limit"] = String(CoinsWire.missionLimit)
            return try CoinsWire.missions(try await get("/v1/community/missions", place), near: isNear)
        }
    }

    public func goal(_ city: Municipality) async -> CoinsResult<CityGoal?> {
        await CoinsFailure.result { try CoinsWire.goal(try await get("/v1/community/goal", Self.query(city)), city: city) }
    }

    public func monthlyRanking(_ area: CommunityDriverArea, city: Municipality?) async -> CoinsResult<MonthlyRanking> {
        await CoinsFailure.result {
            var query = ["limit": String(DriverDirectoryRequest.limit)]
            if area != .brazil {
                guard let city else { throw CoinsFailure.unavailable }
                query["state"] = city.state.rawValue
                if area == .city { query["municipality_code"] = city.ibgeCode }
            }
            // An older server takes "monthly" for the alias of a driver, who has no query, and answers 400.
            return try CoinsWire.ranking(try await get(DriverDirectoryRequest.root + "/monthly", query, older: [400]))
        }
    }

    public func guardian(stationId: String) async -> CoinsResult<StationGuardian?> {
        await CoinsFailure.result {
            // A station outside the directory of the server has no guardian there.
            let id = #"\A[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}\z"#
            guard stationId.range(of: id, options: .regularExpression) != nil else { return nil }
            return try CoinsWire.guardian(try await get("/v1/stations/\(stationId)/guardian"))
        }
    }

    private static func query(_ city: Municipality) -> [String: String] {
        ["state": city.state.rawValue, "municipality_code": city.ibgeCode]
    }

    static func rounded(_ degrees: Double) -> String {
        String(format: "%.4f", locale: Locale(identifier: "en_US_POSIX"), degrees)
    }

    /// `older` are the statuses, besides 404 and 405, of a server that takes the path for something else.
    private func get(_ path: String, _ query: [String: String] = [:], older: Set<Int> = []) async throws -> Data {
        guard !isOffline() else { throw CoinsFailure.offline }
        guard var components = URLComponents(string: client.transport.origin + path) else { throw CoinsFailure.unavailable }
        if !query.isEmpty {
            components.queryItems = query.sorted { $0.key < $1.key }.map { URLQueryItem(name: $0.key, value: $0.value) }
        }
        guard let url = components.url else { throw CoinsFailure.unavailable }
        var request = URLRequest(url: url, cachePolicy: .reloadIgnoringLocalCacheData, timeoutInterval: 20)
        request.setValue("application/json", forHTTPHeaderField: "Accept")
        request.setValue("no-store", forHTTPHeaderField: "Cache-Control")
        let (data, response) = try await exchange.send(request)
        guard response.statusCode == 200 else {
            if older.contains(response.statusCode) { throw CoinsFailure.off }
            throw CoinsFailure(status: response.statusCode, code: SignedRequestProfile.errorCode(from: data))
        }
        return data
    }
}

/// Keeps the answer "the program is off" for ten minutes, so a server without it, or with it switched
/// off, is not asked again on each return to a screen. It never keeps an answer of an open program, a
/// failure of the network or a position, and every command goes to the server.
@MainActor
public final class CoinsClosedMemory: CoinsGateway, CommunityMissionsGateway {
    static let closedFor: TimeInterval = 600

    private struct Kept {
        let at: Date
        /// A refusal stands for every request, a good answer only for the same subject.
        let subject: String?
        let answer: Any
    }

    private enum Route: Hashable { case wallet, missions, goal, ranking, guardian, standing }

    private let coins: CoinsGateway
    private let community: CommunityMissionsGateway
    private let clock: () -> Date
    private var kept: [Route: Kept] = [:]

    public init(coins: CoinsGateway, community: CommunityMissionsGateway, clock: @escaping () -> Date = { Date() }) {
        self.coins = coins
        self.community = community
        self.clock = clock
    }

    private func read<Value>(
        _ route: Route, subject: String? = nil, isClosed: (Value) -> Bool = { _ in false }, _ ask: () async -> CoinsResult<Value>
    ) async -> CoinsResult<Value> {
        if let kept = kept[route], (0...Self.closedFor).contains(clock().timeIntervalSince(kept.at)),
           let answer = kept.answer as? CoinsResult<Value>, answer.failure != nil || kept.subject == subject {
            return answer
        }
        let answer = await ask()
        let closed: Bool
        switch answer {
        case .success(let value): closed = subject != nil && isClosed(value)
        case .failure(let failure): closed = failure == .off
        }
        kept[route] = closed ? Kept(at: clock(), subject: subject, answer: answer) : nil
        return answer
    }

    public func wallet(owner: String) async -> CoinsResult<CoinsWallet> {
        await read(.wallet, subject: owner, isClosed: { !$0.enabled }) { await coins.wallet(owner: owner) }
    }

    public func missions(_ query: MissionQuery) async -> CoinsResult<MissionList> {
        var subject: String?
        if case .city(let city) = query { subject = city.ibgeCode }
        return await read(.missions, subject: subject, isClosed: { $0.coins == nil }) { await community.missions(query) }
    }

    public func goal(_ city: Municipality) async -> CoinsResult<CityGoal?> { await read(.goal) { await community.goal(city) } }

    public func monthlyRanking(_ area: CommunityDriverArea, city: Municipality?) async -> CoinsResult<MonthlyRanking> {
        await read(.ranking) { await community.monthlyRanking(area, city: city) }
    }

    public func guardian(stationId: String) async -> CoinsResult<StationGuardian?> {
        await read(.guardian) { await community.guardian(stationId: stationId) }
    }

    public func standing(owner: String, city: Municipality) async -> CoinsResult<OwnStanding> {
        await read(.standing) { await community.standing(owner: owner, city: city) }
    }

    // A person who acted wants to see what the server says now.

    public func ledger(owner: String, before: Int64?) async -> CoinsResult<CoinsLedgerPage> { await coins.ledger(owner: owner, before: before) }

    public func join(owner: String, installationId: String, termsVersion: String) async -> CoinsResult<CoinsMembership> {
        kept = [:]
        return await coins.join(owner: owner, installationId: installationId, termsVersion: termsVersion)
    }

    public func leave(owner: String) async -> CoinsResult<CoinsMembership> {
        kept = [:]
        return await coins.leave(owner: owner)
    }

    public func showGuardian(owner: String, _ show: Bool) async -> CoinsResult<CoinsMembership> {
        kept = [:]
        return await coins.showGuardian(owner: owner, show)
    }

    public func redeem(owner: String, offer: String, operation: String) async -> CoinsResult<CoinsRedemption> {
        kept = [:]
        return await coins.redeem(owner: owner, offer: offer, operation: operation)
    }
}
