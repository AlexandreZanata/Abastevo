import XCTest
@testable import AnpFuelCore

/// The coins routes in front of a scripted server, with the examples that the backend checks against its contract.
@MainActor
final class CoinsClientTests: XCTestCase {
    private typealias Edit = (inout [String: Any]) -> Void
    private static let account = "a0000000-0000-4000-8000-000000000001"
    private static let family = "f0000000-0000-4000-8000-000000000001"
    private static let station = "a0000000-0000-4000-8000-000000000001"
    private let city = Municipality(ibgeCode: "5107925", name: "Cidade Modelo", state: .MT)

    private final class Server: @unchecked Sendable {
        private let lock = NSLock()
        private var status = 200
        private var body = Data()

        func answer(_ next: Any, status code: Int = 200) {
            let data = next as? Data ?? (try? JSONSerialization.data(withJSONObject: next)) ?? Data()
            lock.withLock { (status, body) = (code, data) }
        }

        func refuse(_ code: Int, _ name: String) { answer(["error": ["code": name, "message": "m", "trace_id": "t"]], status: code) }

        func reply(_ request: URLRequest) -> ScriptedExchange.Reply {
            lock.withLock { ScriptedExchange.Reply(status, String(decoding: body, as: UTF8.self)) }
        }
    }

    @MainActor
    private final class OfflineSwitch { var isOn = false }

    /// The key of the vectors without its cryptography, which has tests of its own.
    private final class Signer: DeviceProofSigning {
        func ensurePublicJwk() -> IosDeviceProofSigner.PublicJwk? {
            IosDeviceProofSigner.PublicJwk(x: IdentityVectors.jwkX, y: IdentityVectors.jwkY, fingerprint: IdentityVectors.fingerprint)
        }

        func signProofLines(_ lines: [String]) -> String? { IdentityVectors.registerSignature }
        func signBindingStatement(_ statement: String) -> String? { IdentityVectors.derSignature }
    }

    private struct Phone {
        let server: Server
        let work: OfflineSwitch
        let sessions: StaticSessions
        let exchange: ScriptedExchange
        let client: CoinsClient

        /// The requests of the program, without the identity ceremony.
        var asked: [URLRequest] { exchange.requests.filter { $0.url?.path.hasPrefix("/v1/coins/") == true || $0.url?.path.contains("communit") == true || $0.url?.path.contains("/guardian") == true } }
    }

    private func phone() throws -> Phone {
        let session = PortableAuth.Session(familyId: Self.family, accountId: Self.account, accessToken: "secret-access", refreshToken: "secret-refresh",
                                           accessExpiresAt: 4_000_000_000, absoluteExpiresAt: 4_100_000_000)
        let sessions = StaticSessions(session: session)
        let server = Server()
        let exchange = ScriptedExchange { FakeIdentityBackend.reply($0) { server.reply($0) } }
        let transport = SignedRequestTransport(origin: "https://abastevo.com.br", signer: Signer(),
                                               identityStore: IosDeviceIdentityKeychainStore(useMemoryOnly: true), exchange: exchange, sessions: sessions,
                                               nowEpochSeconds: { 1_763_892_000 })
        let writer = CommunityWriteClient(transport: transport, exchange: exchange, sessions: sessions, photoBytes: { _ in nil })
        let work = OfflineSwitch()
        let client = CoinsClient(client: writer, exchange: exchange, isOffline: { work.isOn })
        return Phone(server: server, work: work, sessions: sessions, exchange: exchange, client: client)
    }

    private static func object(_ path: String, _ name: String) throws -> Any {
        #if SWIFT_PACKAGE
        var root = URL(fileURLWithPath: #filePath)
        for _ in 0..<4 { root.deleteLastPathComponent() }
        let url = root.appendingPathComponent(path).appendingPathComponent(name).appendingPathExtension("json")
        #else
        let url = try XCTUnwrap(Bundle(for: CoinsClientTests.self).url(forResource: name, withExtension: "json"))
        #endif
        return try JSONSerialization.jsonObject(with: Data(contentsOf: url))
    }

    private func example(_ name: String, _ edit: Edit = { _ in }) throws -> [String: Any] {
        let file = try XCTUnwrap(Self.object("contracts/testdata/api", name) as? [String: Any])
        var value = try XCTUnwrap(file["value"] as? [String: Any])
        edit(&value)
        return value
    }

    /// What the real API process answered; the backend compares it on every run.
    private func recorded(_ request: String, _ edit: Edit = { _ in }) throws -> [String: Any] {
        let answers = try XCTUnwrap(Self.object("backend/cmd/api/testdata", "expected_public_reads") as? [[String: Any]])
        var body = try XCTUnwrap(answers.first { $0["request"] as? String == request }?["body"] as? [String: Any])
        let dates = ["generated_at": "2026-12-22T15:00:00.123456Z", "week_starts_at": "2026-12-21T03:00:00Z",
                     "week_ends_at": "2026-12-28T03:00:00Z", "month": "2026-12"]
        for (name, date) in dates where body[name] != nil { body[name] = date }
        edit(&body)
        return body
    }

    private func change(_ list: String, _ index: Int, _ edit: @escaping Edit) -> Edit {
        { root in
            guard var rows = root[list] as? [[String: Any]] else { return }
            edit(&rows[index])
            root[list] = rows
        }
    }

    private func change(_ child: String, _ edit: @escaping Edit) -> Edit {
        { root in
            guard var row = root[child] as? [String: Any] else { return }
            edit(&row)
            root[child] = row
        }
    }

    private func body(_ request: URLRequest?) -> NSDictionary { FakeIdentityBackend.json(request ?? URLRequest(url: URL(fileURLWithPath: "/"))) as NSDictionary }
    private func date(_ text: String) -> Date { CoinsSample.date(text) }

    // MARK: Own routes

    /// B-BR-COIN-20.
    func testTheWalletIsReadWithTheSessionInTheBodyAndNoCache() async throws {
        let phone = try phone()
        phone.server.answer(try example("coins-wallet-valid"))
        let answer = await phone.client.wallet(owner: Self.account)
        let wallet = try answer.get()
        XCTAssertTrue(wallet.enabled)
        XCTAssertEqual(wallet.currentTermsVersion, CoinsPolicy.termsVersion)
        XCTAssertEqual(wallet.membership, CoinsMembership(joined: true))
        XCTAssertEqual([wallet.balance, wallet.pendingCoins], [65, 20])
        XCTAssertEqual([wallet.limits.dayVisits, wallet.limits.dayLimit, wallet.limits.weekCoins, wallet.limits.weekLimit], [2, 3, 45, 100])
        XCTAssertEqual(wallet.limits.dayResetsAt, date("2026-12-23T03:00:00Z"))
        XCTAssertEqual([wallet.firstExchange.visits, wallet.firstExchange.visitsNeeded, wallet.firstExchange.days, wallet.firstExchange.daysNeeded], [3, 5, 2, 3])
        XCTAssertEqual(wallet.offers.map(\.reason), [.firstExchange])
        XCTAssertNil(wallet.premiumUntil)
        XCTAssertEqual(wallet.visits.map(\.state), [.open, .pending, .credited, .closed, .credited])
        XCTAssertTrue(wallet.visits[1].inReview)
        XCTAssertEqual(wallet.visits[1].releaseAt, date("2026-12-24T12:00:00Z"))
        XCTAssertEqual(wallet.visits[3].reason, .noLocation)
        XCTAssertNil(wallet.visits[4].stationId)
        XCTAssertEqual(wallet.ownStationIds, ["a0000000-0000-4000-8000-000000000009"])

        let sent = try XCTUnwrap(phone.asked.first)
        XCTAssertEqual(sent.url?.path, "/v1/coins/wallet")
        XCTAssertEqual(body(sent), ["family_id": Self.family, "access_token": "secret-access"])
        XCTAssertNil(sent.value(forHTTPHeaderField: "Signature"))
    }

    func testValuesAndFieldsOfANewerServerAreNoFailureAndNoSuccess() async throws {
        let phone = try phone()
        phone.server.answer(try example("coins-wallet-valid") { root in
            root["new_field"] = ["x": 1]
            change("offers", 0) { $0["reason"] = "moon-phase"; $0["available"] = true }(&root)
            change("visits", 2) { $0["state"] = "FROZEN" }(&root)
            change("visits", 3) { $0["reason"] = "other-planet" }(&root)
        })
        let wallet = try await phone.client.wallet(owner: Self.account).get()
        XCTAssertEqual(wallet.offers.first?.reason, .unknown)
        XCTAssertEqual(wallet.visits[2].state, .unknown)
        XCTAssertEqual(wallet.visits[3].reason, .unknown)
    }

    func testAWalletThatContradictsTheRulesIsUnavailable() async throws {
        let phone = try phone()
        let visits = try XCTUnwrap(try example("coins-wallet-valid")["visits"] as? [[String: Any]])
        let offers = try XCTUnwrap(try example("coins-wallet-valid")["offers"] as? [[String: Any]])
        let edits: [Edit] = [
            { $0["balance"] = -1 }, { $0["balance"] = 1.5 }, { $0["balance"] = "65" }, { $0["balance"] = 4_000_000_000 },
            { $0["pending_coins"] = -1 }, { $0["balance"] = nil }, { $0["membership"] = nil }, { $0["enabled"] = "true" },
            { $0["premium_until"] = "0001-01-01T00:00:00Z" }, { $0["premium_until"] = "tomorrow" },
            change("limits") { $0["day_resets_at"] = "9999-01-01T00:00:00Z" },
            change("visits", 1) { $0["release_at"] = "2026-12-22T11:59:59Z" },
            change("visits", 0) { $0["received_at"] = NSNull() },
            { $0["visits"] = Array(repeating: visits[2], count: 21) }, { $0["offers"] = Array(repeating: offers[0], count: 9) },
            { $0["visits"] = ["text"] }, { $0["own_station_ids"] = nil }, { $0["own_station_ids"] = [1] },
            { $0["own_station_ids"] = Array(repeating: "a", count: 101) },
        ]
        var bad = try edits.map { try JSONSerialization.data(withJSONObject: try example("coins-wallet-valid", $0)) }
        bad += ["", "[]", "<html>", "{", "{}", String(repeating: " ", count: 200_000)].map { Data($0.utf8) }
        for (index, data) in bad.enumerated() {
            phone.server.answer(data)
            let answer = await phone.client.wallet(owner: Self.account)
            XCTAssertEqual(answer, .failure(.unavailable), "\(index)")
        }
    }

    /// B-BR-COIN-14.
    func testTheLedgerIsReadPageByPage() async throws {
        let phone = try phone()
        phone.server.answer(try example("coins-ledger-valid"))
        let page = try await phone.client.ledger(owner: Self.account, before: nil).get()
        XCTAssertEqual(page.entries.map(\.kind), [.reversal, .redeem, .earn])
        XCTAssertEqual(page.entries.map(\.coins), [-10, -100, 10])
        XCTAssertEqual(page.entries[1].premiumUntil, date("2026-12-29T12:00:00Z"))
        XCTAssertEqual(page.nextBefore, 4)
        phone.server.answer(["items": [Any](), "next_before": NSNull()] as [String: Any])
        let last = try await phone.client.ledger(owner: Self.account, before: 4).get()
        XCTAssertNil(last.nextBefore)
        XCTAssertNil(body(phone.asked.first)["before"])
        XCTAssertEqual(body(phone.asked.last)["before"] as? Int, 4)
        XCTAssertEqual(body(phone.asked.last)["limit"] as? Int, 20)

        let rows = try XCTUnwrap(try example("coins-ledger-valid")["items"] as? [[String: Any]])
        let edits: [Edit] = [
            change("items", 1) { $0["sequence"] = 9 }, change("items", 0) { $0["sequence"] = 0 }, { $0["next_before"] = 5 },
            change("items", 0) { $0["coins"] = 10 }, change("items", 1) { $0["coins"] = 0 }, change("items", 2) { $0["coins"] = -10 },
            change("items", 2) { $0["balance_after"] = -1 },
            { $0["items"] = (0...20).map { index in rows[2].merging(["sequence": 100 - index]) { _, new in new } } },
        ]
        for edit in edits {
            phone.server.answer(try example("coins-ledger-valid", edit))
            let answer = await phone.client.ledger(owner: Self.account, before: nil)
            XCTAssertEqual(answer, .failure(.unavailable))
        }
        phone.server.answer(try example("coins-ledger-valid"))
        let older = await phone.client.ledger(owner: Self.account, before: 9)
        XCTAssertEqual(older, .failure(.unavailable), "a page must be older than its cursor")
    }

    /// B-BR-COIN-01.
    func testCommandsAreSignedAndEachHasItsOwnOperation() async throws {
        let phone = try phone()
        phone.server.answer(try example("coins-membership-valid"))
        let joined = await phone.client.join(owner: Self.account, installationId: "installation", termsVersion: "coins-terms-v1")
        XCTAssertEqual(joined, .success(CoinsMembership(joined: true)))
        let stillIn = await phone.client.leave(owner: Self.account)
        XCTAssertEqual(stillIn, .failure(.unavailable), "an answer that does not show what was asked is no success")
        let hidden = await phone.client.showGuardian(owner: Self.account, true)
        XCTAssertEqual(hidden, .failure(.unavailable))
        phone.server.answer(try example("coins-membership-valid") { $0["show_guardian"] = true })
        let shown = await phone.client.showGuardian(owner: Self.account, true)
        XCTAssertEqual(shown, .success(CoinsMembership(joined: true, showGuardian: true)))
        phone.server.answer(try example("coins-membership-valid") { $0["joined"] = false })
        let left = await phone.client.leave(owner: Self.account)
        XCTAssertEqual(left, .success(CoinsMembership(joined: false)))

        XCTAssertEqual(phone.asked.map { $0.url?.lastPathComponent }, ["join", "leave", "settings", "settings", "leave"])
        XCTAssertEqual(body(phone.asked[0]), ["family_id": Self.family, "access_token": "secret-access", "installation_id": "installation", "terms_version": "coins-terms-v1"])
        XCTAssertEqual(body(phone.asked[3])["show_guardian"] as? Bool, true)
        let operations = phone.asked.compactMap { $0.value(forHTTPHeaderField: SignedRequestProfile.headerIdempotencyKey) }
        XCTAssertEqual(Set(operations).count, 5)
    }

    /// B-BR-COIN-16.
    func testAnExchangeCountsOnlyWithItsOwnOperationAndOffer() async throws {
        let phone = try phone()
        let good = try example("coins-redemption-valid")
        let operation = try XCTUnwrap(good["operation_id"] as? String)
        phone.server.answer(good)
        for _ in 0..<2 {
            let done = await phone.client.redeem(owner: Self.account, offer: "premium-7d", operation: operation)
            XCTAssertEqual(done, .success(CoinsRedemption(balance: 10, premiumUntil: date("2026-12-29T12:00:00Z"))))
        }
        XCTAssertEqual(phone.asked[0].value(forHTTPHeaderField: SignedRequestProfile.headerIdempotencyKey), operation)
        XCTAssertEqual(body(phone.asked[0]), ["family_id": Self.family, "access_token": "secret-access", "operation_id": operation, "offer": "premium-7d"])
        let other = await phone.client.redeem(owner: Self.account, offer: "premium-7d", operation: UUID().uuidString)
        let bigger = await phone.client.redeem(owner: Self.account, offer: "premium-30d", operation: operation)
        XCTAssertEqual([other, bigger], [.failure(.unavailable), .failure(.unavailable)])
        let edits: [Edit] = [{ $0["balance"] = -1 }, { $0["premium_until"] = NSNull() }, { $0["premium_until"] = "2026-12-22T12:00:00Z" }, { $0["offer"] = nil }]
        for edit in edits {
            phone.server.answer(try example("coins-redemption-valid", edit))
            let answer = await phone.client.redeem(owner: Self.account, offer: "premium-7d", operation: operation)
            XCTAssertEqual(answer, .failure(.unavailable))
        }
    }

    /// B-BR-COIN-19: a server without the routes answers off, and other answers decide nothing.
    func testEveryStableCodeHasItsFailureAndAnUnknownOneDecidesNothing() async throws {
        let codes: [(Int, String, CoinsFailure)] = [
            (503, "coins.off", .off), (401, "coins.auth-required", .sessionRequired), (409, "coins.device-in-use", .deviceInUse),
            (409, "coins.terms-outdated", .termsOutdated), (409, "coins.not-joined", .notJoined), (409, "coins.first-exchange", .firstExchange),
            (409, "coins.insufficient", .insufficientBalance), (409, "coins.premium-active", .premiumActive),
            (409, "coins.premium-bank-full", .premiumBankFull), (409, "coins.suspended", .suspended), (400, "coins.invalid", .unavailable),
            (409, "coins.conflict", .unavailable), (429, "coins.quota", .unavailable), (503, "coins.unavailable", .unavailable),
            (409, "coins.from-the-future", .unavailable), (401, "driver-profile.unauthorized", .sessionRequired),
        ]
        let phone = try phone()
        for (status, code, failure) in codes {
            phone.server.refuse(status, code)
            let read = await phone.client.wallet(owner: Self.account)
            XCTAssertEqual(read, .failure(failure), code)
            let command = await phone.client.redeem(owner: Self.account, offer: "premium-7d", operation: "op")
            XCTAssertEqual(command, .failure(failure), code)
        }
        for (status, failure) in [(404, .off), (405, .off), (401, .sessionRequired), (403, .unavailable), (204, .unavailable), (500, .unavailable), (307, .unavailable)] as [(Int, CoinsFailure)] {
            phone.server.answer(Data("404 page not found".utf8), status: status)
            let read = await phone.client.wallet(owner: Self.account)
            XCTAssertEqual(read, .failure(failure), "\(status)")
        }
        phone.server.answer(Data("404 page not found".utf8), status: 404)
        let answers: [CoinsFailure?] = [
            await phone.client.ledger(owner: Self.account, before: nil).failure, await phone.client.join(owner: Self.account, installationId: "i", termsVersion: "t").failure,
            await phone.client.missions(.city(city)).failure, await phone.client.goal(city).failure, await phone.client.monthlyRanking(.city, city: city).failure,
            await phone.client.guardian(stationId: Self.station).failure, await phone.client.standing(owner: Self.account, city: city).failure,
        ]
        XCTAssertEqual(answers, Array(repeating: .off, count: 7))
        XCTAssertEqual(CoinsFailure(URLError(.notConnectedToInternet)), .offline)
        XCTAssertEqual(CoinsFailure(SignedTransportError.offline), .offline)
        XCTAssertEqual(CoinsFailure(SignedTransportError.signingUnavailable), .unavailable)
    }

    func testOnlyARefusedReadCanRotateAndTryOnce() async throws {
        final class Rotating: SignedSessionSource, @unchecked Sendable {
            let store: StaticSessions
            init(_ session: PortableAuth.Session) { store = StaticSessions(session: session) }
            func currentAccountId() -> String? { store.currentAccountId() }
            func liveSession() async -> PortableAuth.Session? { await store.liveSession() }
            func renewedSession(rejectedAccess: String?) async throws -> PortableAuth.Session? {
                let before = await store.liveSession()
                if let before, before.accessToken == rejectedAccess {
                    store.set(PortableAuth.Session(
                        familyId: before.familyId, accountId: before.accountId, accessToken: "next", refreshToken: "rotated",
                        accessExpiresAt: before.accessExpiresAt, absoluteExpiresAt: before.absoluteExpiresAt
                    ))
                }
                return await store.liveSession()
            }
        }
        let sessions = Rotating(PortableAuth.Session(
            familyId: Self.family, accountId: Self.account, accessToken: "first", refreshToken: "example",
            accessExpiresAt: 4_000_000_000, absoluteExpiresAt: 4_100_000_000
        ))
        let server = Server()
        server.refuse(401, "coins.auth-required")
        let exchange = ScriptedExchange { FakeIdentityBackend.reply($0) { server.reply($0) } }
        let transport = SignedRequestTransport(
            origin: "https://portal.example", signer: Signer(), identityStore: IosDeviceIdentityKeychainStore(useMemoryOnly: true),
            exchange: exchange, sessions: sessions, nowEpochSeconds: { 1_763_892_000 }
        )
        let writer = CommunityWriteClient(transport: transport, exchange: exchange, sessions: sessions, photoBytes: { _ in nil })
        let client = CoinsClient(client: writer, exchange: exchange)
        let result = await client.wallet(owner: Self.account)
        XCTAssertEqual(result, .failure(.sessionRequired))
        let asks = exchange.requests.filter { $0.url?.path == "/v1/coins/wallet" }
        XCTAssertEqual(asks.map { FakeIdentityBackend.json($0)["access_token"] as? String }, ["first", "next"])
        _ = await client.redeem(owner: Self.account, offer: "premium-7d", operation: "op")
        XCTAssertEqual(exchange.requests.filter { $0.url?.path == "/v1/coins/redeem" }.count, 1)
    }

    func testNothingIsAskedForAnAccountThatLeft() async throws {
        let phone = try phone()
        phone.server.answer(try example("coins-wallet-valid"))
        phone.sessions.set(nil)
        for owner in [Self.account, "", "b"] {
            let answer = await phone.client.wallet(owner: owner)
            XCTAssertEqual(answer, .failure(.sessionRequired))
        }
        XCTAssertTrue(phone.asked.isEmpty)
        XCTAssertFalse("\(CoinsMalformed("balance")) \(CoinsFailure.off)".contains("secret"))
    }

    /// Offline work, and a person who did not accept the documents yet, send nothing.
    func testNothingLeavesThePhoneWhileTheAppWorksOffline() async throws {
        let phone = try phone()
        phone.server.answer(try example("coins-wallet-valid"))
        phone.work.isOn = true
        let answers = [
            await phone.client.wallet(owner: Self.account).failure, await phone.client.missions(.city(city)).failure,
            await phone.client.redeem(owner: Self.account, offer: "premium-7d", operation: "op").failure,
        ]
        XCTAssertEqual(answers, [.offline, .offline, .offline])
        XCTAssertTrue(phone.exchange.requests.isEmpty)
    }

    // MARK: Community reads

    /// B-BR-COIN-22.
    func testMissionsOfACityCarryNoPositionAndTheOnesNearSendItRounded() async throws {
        let phone = try phone()
        let route = "/v1/community/missions?state=MT&municipality_code=5107925"
        phone.server.answer(try recorded(route))
        let list = try await phone.client.missions(.city(city)).get()
        XCTAssertNil(list.coins)
        XCTAssertEqual(list.missions.map(\.stationName), ["Posto Alfa", "Posto Beta"])
        XCTAssertTrue(list.missions.allSatisfy { $0.distanceMeters == nil && $0.lastPriceOn == nil && $0.hasPin })
        XCTAssertEqual(phone.asked[0].url?.query, "limit=50&municipality_code=5107925&state=MT")
        XCTAssertEqual(phone.asked[0].value(forHTTPHeaderField: "Cache-Control"), "no-store")

        let near = MissionQuery.near(latitude: -12.543216, longitude: -55.712349)
        phone.server.answer(try recorded("/v1/community/missions?lat=-12.54&lon=-55.71&radius_m=2000&limit=1") { root in
            root["coins"] = 20
            change("items", 0) { $0["last_price_day"] = "2026-12-14"; $0["distance_m"] = 350.4 }(&root)
        })
        let around = try await phone.client.missions(near).get()
        XCTAssertEqual(around.coins, 20)
        XCTAssertEqual(around.missions.first?.lastPriceOn, CoinDay(iso: "2026-12-14"))
        XCTAssertEqual(around.missions.first?.distanceMeters, 350.4)
        XCTAssertEqual(phone.asked[1].url?.query, "lat=-12.5432&limit=50&lon=-55.7123&radius_m=15000")

        let first = try XCTUnwrap((try recorded(route)["items"] as? [[String: Any]])?.first)
        let edits: [Edit] = [
            { $0["coins"] = 0 }, { $0["coins"] = -5 }, { $0["items"] = Array(repeating: first, count: 51) }, { $0["generated_at"] = nil },
            change("items", 0) { $0["distance_m"] = 10 }, change("items", 0) { $0["last_price_day"] = "2026-12-23" },
            change("items", 0) { $0["last_price_day"] = "yesterday" }, change("items", 0) { $0["station_name"] = " " },
            change("items", 0) { [self] row in change("coordinates") { $0["lat"] = 91 }(&row) },
            change("items", 0) { [self] row in change("coordinates") { $0["lon"] = nil }(&row) },
        ]
        for (index, edit) in edits.enumerated() {
            phone.server.answer(try recorded(route, edit))
            let answer = await phone.client.missions(.city(city))
            XCTAssertEqual(answer, .failure(.unavailable), "\(index)")
        }
        phone.server.answer(try recorded(route))
        let withoutDistances = await phone.client.missions(near)
        XCTAssertEqual(withoutDistances, .failure(.unavailable), "a search by position has distances")
        let count = phone.asked.count
        let nowhere = await phone.client.missions(.near(latitude: .nan, longitude: 0))
        XCTAssertEqual(nowhere, .failure(.unavailable))
        XCTAssertEqual(phone.asked.count, count)
    }

    /// B-BR-COIN-21.
    func testTheGoalOfACityAndACityWithoutStationsHasNone() async throws {
        let phone = try phone()
        let route = "/v1/community/goal?state=MT&municipality_code=5107925"
        phone.server.answer(try recorded(route))
        let goal = await phone.client.goal(city)
        XCTAssertEqual(goal, .success(CityGoal(city: city, activeStations: 2, stationsWithPrice: 0, goal: 2)))
        phone.server.answer(try recorded(route) { $0["stations"] = 0; $0["goal"] = 0 })
        let none = await phone.client.goal(city)
        XCTAssertEqual(none, .success(nil))
        let edits: [Edit] = [{ $0["updated"] = 3 }, { $0["goal"] = 3 }, { $0["goal"] = 0 }, { $0["stations"] = -1 }, { $0["municipality_code"] = "3550308" }, { $0["state"] = "SP" }]
        for edit in edits {
            phone.server.answer(try recorded(route, edit))
            let answer = await phone.client.goal(city)
            XCTAssertEqual(answer, .failure(.unavailable))
        }
    }

    /// B-BR-COIN-23.
    func testTheMonthlyRankingOfEachArea() async throws {
        let phone = try phone()
        phone.server.answer(try example("community-monthly-valid"))
        let ranking = try await phone.client.monthlyRanking(.city, city: city).get()
        XCTAssertEqual(ranking.month, CoinMonth(iso: "2026-12"))
        XCTAssertEqual(ranking.drivers.map(\.place), [1, 2, 3])
        XCTAssertEqual(ranking.drivers.map(\.visits), [18, 14, 14])
        XCTAssertEqual(ranking.drivers.map(\.driver.publicName), ["Ana Modelo", nil, nil])
        XCTAssertEqual(ranking.drivers.map(\.driver.hasPhoto), [true, false, false])
        XCTAssertEqual(phone.asked[0].url?.query, "limit=20&municipality_code=5107925&state=MT")
        phone.server.answer(try recorded("/v1/community/drivers/monthly"))
        let brazil = try await phone.client.monthlyRanking(.brazil, city: nil).get()
        XCTAssertTrue(brazil.drivers.isEmpty)
        XCTAssertEqual(phone.asked[1].url?.query, "limit=20")
        let edits: [Edit] = [
            change("items", 1) { $0["visits"] = 19 }, change("items", 1) { $0["public_alias"] = "aaaa-bbbb-0001" },
            change("items", 2) { $0["visits"] = 0 }, change("items", 2) { $0["public_alias"] = "../wallet" }, { $0["month"] = "2026-13" },
        ]
        for edit in edits {
            phone.server.answer(try example("community-monthly-valid", edit))
            let answer = await phone.client.monthlyRanking(.brazil, city: nil)
            XCTAssertEqual(answer, .failure(.unavailable))
        }
        phone.server.refuse(400, "driver-profile.invalid")
        let older = await phone.client.monthlyRanking(.brazil, city: nil)
        XCTAssertEqual(older, .failure(.off), "B-BR-COIN-19: an older server reads the monthly ranking as an alias")
    }

    /// B-BR-COIN-24.
    func testTheGuardianOfAStationOrNone() async throws {
        let phone = try phone()
        phone.server.answer(try example("community-guardian-valid"))
        let found = try await phone.client.guardian(stationId: Self.station).get()
        let guardian = try XCTUnwrap(found)
        XCTAssertEqual([guardian.driver.alias, guardian.driver.shownName, "\(guardian.days)"], ["aaaa-bbbb-0001", "Ana Modelo", "4"])
        XCTAssertEqual(phone.asked[0].url?.path, "/v1/stations/\(Self.station)/guardian")
        phone.server.answer(["guardian": NSNull()])
        let none = await phone.client.guardian(stationId: Self.station)
        XCTAssertEqual(none, .success(nil))
        for bad in [try example("community-guardian-valid", change("guardian") { $0["days"] = 2 }), try example("community-guardian-valid", change("guardian") { $0["days"] = 32 }), [:]] {
            phone.server.answer(bad)
            let answer = await phone.client.guardian(stationId: Self.station)
            XCTAssertEqual(answer, .failure(.unavailable))
        }
        let asked = phone.asked.count
        for id in ["", "11222333000181", "../../coins/wallet", "\(Self.station)?x=1"] {
            let answer = await phone.client.guardian(stationId: id)
            XCTAssertEqual(answer, .success(nil))
        }
        XCTAssertEqual(phone.asked.count, asked, "an identifier of another source is not sent")
    }

    /// B-BR-COIN-25.
    func testTheOwnStandingGoesInTheBodyWithTheSession() async throws {
        let phone = try phone()
        phone.server.answer(try example("community-standing-valid"))
        let standing = try await phone.client.standing(owner: Self.account, city: city).get()
        XCTAssertEqual(standing.inCity, AreaStanding(place: 1, visits: 9))
        XCTAssertEqual(standing.inState, AreaStanding(place: 4, visits: 9, visitsOfPlaceAbove: 11))
        XCTAssertEqual(standing.inBrazil, AreaStanding(place: nil, visits: 9))
        XCTAssertEqual(standing.guardianOf, [OwnGuardianship(stationId: "a0000000-0000-4000-8000-000000000005", stationName: "Posto Central", days: 4)])
        XCTAssertNil(phone.asked[0].url?.query)
        XCTAssertEqual(body(phone.asked[0]), ["family_id": Self.family, "access_token": "secret-access", "state": "MT", "municipality_code": "5107925"])
        let edits: [Edit] = [{ $0["place"] = 0 }, { $0["visits"] = 0 }, { $0["visits_above"] = 3 }, { $0["place"] = 1 }, { $0["place"] = NSNull() }]
        for edit in edits {
            phone.server.answer(try example("community-standing-valid", change("state", edit)))
            let answer = await phone.client.standing(owner: Self.account, city: city)
            XCTAssertEqual(answer, .failure(.unavailable))
        }
    }

    // MARK: Photo receipt

    /// B-BR-COIN-03: a position never costs the photo.
    func testAReceiptCarriesTheLocationAndFallsBackWithoutIt() async throws {
        let now: Int64 = 1_790_000_000_000
        let refusesLocation = Server()
        let session = PortableAuth.Session(familyId: Self.family, accountId: Self.account, accessToken: "secret-access", refreshToken: "r",
                                           accessExpiresAt: 4_000_000_000, absoluteExpiresAt: 4_100_000_000)
        let sessions = StaticSessions(session: session)
        let time = CommunityWire.formatRfc3339Millis
        let grant = "{\"policy_version\":\"\(CommunityWire.photoCapturePolicy)\",\"capture_id\":\"\(Self.station)\",\"station_id\":\"\(Self.station)\","
            + "\"issued_at\":\"\(time(now))\",\"camera_expires_at\":\"\(time(now + 60_000))\",\"expires_at\":\"\(time(now + 600_000))\"}"
        let exchange = ScriptedExchange { request in
            FakeIdentityBackend.reply(request) { request in
                let refusal = refusesLocation.reply(request)
                return FakeIdentityBackend.json(request)["location"] != nil && refusal.status != 200 ? refusal : ScriptedExchange.Reply(201, grant)
            }
        }
        let transport = SignedRequestTransport(origin: "https://abastevo.com.br", signer: Signer(),
                                               identityStore: IosDeviceIdentityKeychainStore(useMemoryOnly: true), exchange: exchange, sessions: sessions,
                                               nowEpochSeconds: { 1_763_892_000 })
        let client = CommunityWriteClient(transport: transport, exchange: exchange, sessions: sessions, photoBytes: { _ in nil }, nowMillis: { now })
        let scope = try XCTUnwrap(transport.ownerScope())
        let fix = PresenceFix(latitude: -12.5, longitude: -55.7, accuracyMeters: 12, capturedAt: Date(timeIntervalSince1970: 1_789_999_999), sourceIsKnown: true, isSimulated: false)
        let captures = { exchange.requests.filter { $0.url?.path == CommunityWire.photoCapturesPath } }

        let plain = try await client.authorizePhotoCapture(stationId: Self.station, clientCaptureId: Self.family, expectedOwnerScope: scope)
        XCTAssertNotEqual(plain.locationSent, true)
        XCTAssertNil(FakeIdentityBackend.json(captures()[0])["location"])
        let located = try await client.authorizePhotoCapture(stationId: Self.station, clientCaptureId: Self.family, expectedOwnerScope: scope, fix: fix)
        XCTAssertEqual(located.locationSent, true)
        let evidence = try XCTUnwrap(FakeIdentityBackend.json(captures()[1])["location"] as? NSDictionary)
        XCTAssertEqual(evidence, ["verdict": "VERIFIED", "permission_granted": true, "has_fix": true, "source_info_present": true, "simulated": false,
                                  "accuracy_m": 12, "manual": false, "captured_at": time(1_789_999_999_000), "lat": -12.5, "lon": -55.7])
        XCTAssertFalse("\(fix)".contains("12.5"))

        for code in ["community.capture-invalid", "community.location-forged"] {
            refusesLocation.refuse(400, code)
            let before = captures().count
            let kept = try await client.authorizePhotoCapture(stationId: Self.station, clientCaptureId: Self.family, expectedOwnerScope: scope, fix: fix)
            XCTAssertNotEqual(kept.locationSent, true, code)
            XCTAssertEqual(captures().count, before + 2)
        }
        for (status, code) in [(429, "community.quota"), (503, "community.unavailable"), (400, "community.other")] {
            refusesLocation.refuse(status, code)
            let before = captures().count
            do {
                _ = try await client.authorizePhotoCapture(stationId: Self.station, clientCaptureId: Self.family, expectedOwnerScope: scope, fix: fix)
                XCTFail(code)
            } catch {}
            XCTAssertEqual(captures().count, before + 1, "no other refusal permits a second write")
        }
    }
}
