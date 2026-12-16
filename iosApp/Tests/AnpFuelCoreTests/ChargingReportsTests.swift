import Foundation
import XCTest
@testable import AnpFuelCore

final class ChargingReportsTests: XCTestCase {
    private let placeId = "00000000-0000-4000-8000-000000000401"
    private let groupId = "00000000-0000-4000-8000-000000000411"
    private let reportId = "00000000-0000-4000-8000-000000000421"
    private let origin = "https://abastevo.com.br"
    private let session = PortableAuth.Session(
        familyId: "f0000000-0000-4000-8000-000000000001",
        accountId: "a0000000-0000-4000-8000-000000000001",
        accessToken: "fixture-access",
        refreshToken: "fixture-refresh",
        accessExpiresAt: 2_000_000_000,
        absoluteExpiresAt: 2_100_000_000
    )

    private struct Harness {
        let client: CommunityWriteClient
        let exchange: ScriptedExchange
        let scope: AccountDataExportScope
        let queue: ChargingReportQueue
    }

    private func harness(respond: @escaping @Sendable (URLRequest) -> ScriptedExchange.Reply) throws -> Harness {
        let exchange = ScriptedExchange(respond: respond)
        let sessions = StaticSessions(session: session)
        let transport = SignedRequestTransport(
            origin: origin, signer: try IdentityVectors.signer(),
            identityStore: IosDeviceIdentityKeychainStore(useMemoryOnly: true), exchange: exchange, sessions: sessions
        )
        let owner = try XCTUnwrap(transport.ownerScope())
        let directory = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString, isDirectory: true)
        addTeardownBlock { try? FileManager.default.removeItem(at: directory) }
        return Harness(
            client: CommunityWriteClient(transport: transport, exchange: exchange, sessions: sessions, photoBytes: { _ in nil }),
            exchange: exchange,
            scope: try XCTUnwrap(AccountDataExportScope(origin: origin, ownerScope: owner, sessionFamilyId: session.familyId)),
            queue: ChargingReportQueue(directory: directory)
        )
    }

    private func draft(
        connector: ChargingConnector = .ccs2, day: String = "2026-12-15", note: String = "Funcionou bem",
        event: ChargingObservedEvent? = nil
    ) throws -> ChargingReportDraft {
        try ChargingReportDraft(
            placeId: placeId, connector: connector, priceMilli: 1_800, condition: .offPeak, observedDay: day,
            note: note, event: event
        )
    }

    private func body(_ request: URLRequest) throws -> [String: Any] {
        try XCTUnwrap(DeviceIdentityWire.object(try XCTUnwrap(request.httpBody)))
    }

    /// Answers a submit with its own id and any change with the next revision.
    private static func accept(_ request: URLRequest) -> ScriptedExchange.Reply {
        let sent = request.httpBody.flatMap(DeviceIdentityWire.object) ?? [:]
        guard request.httpMethod == "POST" else {
            return ScriptedExchange.Reply(200, "{\"revision\":\((sent["expected_revision"] as? Int ?? 0) + 1)}")
        }
        return ScriptedExchange.Reply(201, "{\"id\":\"\(sent["id"] as? String ?? "")\"}")
    }

    func testPriceTakesCommaOrDotAndAtMostThreeDecimals() {
        XCTAssertEqual(ChargingReportDraft.priceMilli("1,80"), 1_800)
        XCTAssertEqual(ChargingReportDraft.priceMilli(" 1.805 "), 1_805)
        XCTAssertEqual(ChargingReportDraft.priceMilli("10000"), 10_000_000)
        for refused in ["", "0", "0,000", "1,8055", "1.", ",5", "-1", "1.2.3", "10000,001", "abc"] {
            XCTAssertNil(ChargingReportDraft.priceMilli(refused), refused)
        }
    }

    func testDraftRefusesWhatTheServerWouldRefuse() throws {
        XCTAssertNoThrow(try draft())
        XCTAssertThrowsError(try draft(connector: .type1))
        XCTAssertThrowsError(try draft(day: "2026-02-30"))
        XCTAssertThrowsError(try draft(note: "duas\nlinhas"))
        XCTAssertThrowsError(try draft(note: String(repeating: "é", count: 513)))
        let seen = "2026-12-14T10:00:00Z"
        func event(_ scope: ChargingObservedScope, group: String?, at: String = seen) -> ChargingObservedEvent {
            ChargingObservedEvent(event: .worked, targetScope: scope, connectionGroupId: group, observedAt: at)
        }
        func report(_ event: ChargingObservedEvent) throws -> ChargingReportDraft {
            try ChargingReportDraft(
                placeId: placeId, connector: .ccs2, priceMilli: nil, condition: .standard, observedDay: "2026-12-14",
                note: "", event: event, now: try XCTUnwrap(AbastevoHttpClient.readIsoDate("2026-12-15T10:00:00Z"))
            )
        }
        XCTAssertNoThrow(try report(event(.site, group: nil)))
        XCTAssertNoThrow(try report(event(.connector, group: groupId)))
        XCTAssertThrowsError(try report(event(.site, group: groupId)))
        XCTAssertThrowsError(try report(event(.equipment, group: nil)))
        XCTAssertThrowsError(try report(event(.site, group: nil, at: "2026-12-16T10:00:00Z")), "The future was not observed")
        XCTAssertThrowsError(try report(event(.site, group: nil, at: "ontem")))
    }

    func testPublicReportsNeedVotesAndOwnOnesARevision() throws {
        let row = """
        "id":"\(reportId)","connector_code":"CCS2","condition":"PEAK","observed_day":"2026-12-14","note":"ok",\
        "price_milli_brl_per_kwh":2190,"operational":{"event":"IN_USE","target_scope":"CONNECTOR",\
        "connection_group_id":"\(groupId)","observed_at":"2026-12-14T10:00:00Z"}
        """
        let published = Data("{\"items\":[{\(row),\"helpful\":3,\"not_helpful\":1}]}".utf8)
        let report = try XCTUnwrap(ChargingReport.decode(published, owned: false).first)
        XCTAssertEqual(report.connector, .ccs2)
        XCTAssertEqual(report.priceMilliBrlPerKwh, 2_190)
        XCTAssertEqual(report.operational?.event, .inUse)
        XCTAssertEqual(report.operational?.connectionGroupId, groupId)
        XCTAssertEqual(report.helpful, 3)
        XCTAssertThrowsError(try ChargingReport.decode(published, owned: true))

        let own = Data("{\"items\":[{\(row),\"revision\":2,\"place_id\":\"\(placeId)\"}]}".utf8)
        XCTAssertEqual(try ChargingReport.decode(own, owned: true).first?.revision, 2)
        XCTAssertThrowsError(try ChargingReport.decode(own, owned: false))
        let wrongDay = String(decoding: published, as: UTF8.self).replacingOccurrences(of: "2026-12-14\"", with: "2026-14-12\"")
        XCTAssertThrowsError(try ChargingReport.decode(Data(wrongDay.utf8), owned: false))
    }

    func testEachChangeUsesItsRouteAndKeepsTheSessionInTheBody() async throws {
        let test = try harness { Self.accept($0) }
        let changes: [ChargingReportCommand.Change] = [
            .submit(try draft()), .correct(id: reportId, revision: 4, try draft()), .withdraw(id: reportId, revision: 5),
        ]
        for change in changes {
            let refusal = await test.queue.add(change, scope: test.scope)
            XCTAssertNil(refusal)
        }
        let kept = await test.queue.pending(test.scope)
        let outcome = await test.queue.send(scope: test.scope, client: test.client)
        XCTAssertEqual(outcome, .saved)
        let left = await test.queue.pending(test.scope)
        XCTAssertTrue(left.isEmpty)

        let requests = test.exchange.requests
        XCTAssertEqual(requests.map(\.httpMethod), ["POST", "PUT", "DELETE"])
        XCTAssertEqual(requests.map { $0.url?.path }, [
            "/v1/charging/observations", "/v1/charging/observations/\(reportId)", "/v1/charging/observations/\(reportId)",
        ])
        let bodies = try requests.map(body)
        for sent in bodies {
            XCTAssertEqual((sent["session"] as? [String: Any])?["family_id"] as? String, session.familyId)
        }
        XCTAssertEqual(bodies[0]["id"] as? String, kept[0].id)
        XCTAssertEqual(bodies[0]["price_milli_brl_per_kwh"] as? Int, 1_800)
        XCTAssertNil(bodies[0]["operation_id"], "The submit route refuses unknown fields")
        XCTAssertEqual(bodies[1]["operation_id"] as? String, kept[1].id)
        XCTAssertEqual(bodies[1]["expected_revision"] as? Int, 4)
        XCTAssertEqual(Set(bodies[2].keys), ["session", "expected_revision", "operation_id"])
    }

    func testAFailedCommandStaysFirstAndIsRepeatedWithTheSameId() async throws {
        let server = StatusSwitch(503)
        let test = try harness { request in
            server.status == 200 ? Self.accept(request) : ScriptedExchange.Reply(server.status, "{}")
        }
        _ = await test.queue.add(.submit(try draft(note: "primeiro")), scope: test.scope)
        _ = await test.queue.add(.submit(try draft(note: "segundo")), scope: test.scope)
        let kept = await test.queue.pending(test.scope)
        for (status, error) in [(503, ChargingReportError.offline), (409, .conflict), (403, .refused), (400, .invalid)] {
            server.status = status
            let outcome = await test.queue.send(scope: test.scope, client: test.client)
            XCTAssertEqual(outcome, .failed(error))
            let pending = await test.queue.pending(test.scope)
            XCTAssertEqual(pending.map(\.id), kept.map(\.id))
            XCTAssertEqual(pending.first?.lastError, error)
        }
        server.status = 401
        let refused = await test.queue.send(scope: test.scope, client: test.client)
        XCTAssertEqual(refused, .failed(.signedOut))

        server.status = 200
        let delivered = await test.queue.send(scope: test.scope, client: test.client)
        XCTAssertEqual(delivered, .saved)
        let ids = try test.exchange.requests.map { try body($0)["id"] as? String }
        XCTAssertEqual(ids, Array(repeating: kept[0].id, count: 6) + [kept[1].id])
    }

    func testQueueIsBoundedPrivateToTheAccountAndDiscardable() async throws {
        let test = try harness { Self.accept($0) }
        for _ in 0..<ChargingReportQueue.limit {
            let refusal = await test.queue.add(.withdraw(id: reportId, revision: 1), scope: test.scope)
            XCTAssertNil(refusal)
        }
        let full = await test.queue.add(.withdraw(id: reportId, revision: 1), scope: test.scope)
        XCTAssertEqual(full, .queueFull)
        let other = try XCTUnwrap(AccountDataExportScope(
            origin: origin, ownerScope: "account:b0000000-0000-4000-8000-000000000001:other", sessionFamilyId: session.familyId
        ))
        let foreign = await test.queue.pending(other)
        XCTAssertTrue(foreign.isEmpty)

        let kept = await test.queue.pending(test.scope)
        await test.queue.discard(id: kept[0].id, scope: test.scope)
        let left = await test.queue.pending(test.scope)
        XCTAssertEqual(left.map(\.id), kept.dropFirst().map(\.id))
        await test.queue.purge()
        let purged = await test.queue.pending(test.scope)
        XCTAssertTrue(purged.isEmpty)
    }

    func testVotesAndFlagsMustAnswerForTheSameReport() async throws {
        let id = reportId
        let test = try harness { request in
            request.url?.path.hasSuffix("/report") == true
                ? ScriptedExchange.Reply(201, "{\"observation_id\":\"\(id)\",\"status\":\"received\"}")
                : ScriptedExchange.Reply(201, "{\"observation_id\":\"\(id)\",\"choice\":\"HELPFUL\",\"helpful\":4,\"not_helpful\":0}")
        }
        let tally = try await test.client.voteChargingReport(id: reportId, vote: .helpful, scope: test.scope)
        XCTAssertEqual(tally.helpful, 4)
        try await test.client.flagChargingReport(id: reportId, reason: .privateData, scope: test.scope)
        XCTAssertEqual(try body(test.exchange.requests[1])["reason"] as? String, "PRIVATE_DATA")
        do {
            _ = try await test.client.voteChargingReport(id: placeId, vote: .helpful, scope: test.scope)
            XCTFail("A vote for another report must not be shown")
        } catch {
            XCTAssertEqual(error as? ChargingReportError, .invalid)
        }
    }
}

private final class StatusSwitch: @unchecked Sendable {
    private let lock = NSLock()
    private var value: Int

    init(_ value: Int) { self.value = value }

    var status: Int {
        get { lock.withLock { value } }
        set { lock.withLock { value = newValue } }
    }
}
