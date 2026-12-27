import Foundation
import XCTest
@testable import AnpFuelCore

final class StationIntakeTests: XCTestCase {
    private static let stationId = "d6c74c23-63db-4c24-a2e5-408cb23bad26"
    private let operationId = "c0000000-0000-4000-8000-000000000004"
    private let origin = "https://abastevo.com.br"
    private let session = PortableAuth.Session(
        familyId: "f0000000-0000-4000-8000-000000000001",
        accountId: "a0000000-0000-4000-8000-000000000001",
        accessToken: "fixture-intake-access", refreshToken: "fixture-intake-refresh",
        accessExpiresAt: 2_000_000_000, absoluteExpiresAt: 2_100_000_000
    )

    func testRegistryCNPJHandlesLettersLeadingZerosAndChecksum() throws {
        #if SWIFT_PACKAGE
        var url = URL(fileURLWithPath: #filePath)
        for _ in 0..<4 { url.deleteLastPathComponent() }
        url = url.appendingPathComponent("contracts/testdata/registry/registry-api-sample.json")
        #else
        let url = try XCTUnwrap(Bundle(for: Self.self).url(forResource: "registry-api-sample", withExtension: "json"))
        #endif
        let root = try XCTUnwrap(DeviceIdentityWire.object(Data(contentsOf: url)))
        let value = try XCTUnwrap(root["value"] as? [String: Any])
        let items = try XCTUnwrap(value["items"] as? [[String: Any]])
        XCTAssertEqual(items.count, 3)
        for item in items {
            let cnpj = try XCTUnwrap(item["cnpj"] as? String)
            XCTAssertEqual(BrazilianCNPJ.normalized(cnpj), cnpj)
            XCTAssertEqual(BrazilianCNPJ.normalized(cnpj.lowercased()), cnpj)
        }
        XCTAssertEqual(BrazilianCNPJ.normalized("04.218.406/0001-04"), "04218406000104")
        XCTAssertNil(BrazilianCNPJ.normalized("04.218.406/0001-05"))
        XCTAssertNil(BrazilianCNPJ.normalized("04.218.406/0001-04!"))
    }

    func testProposalFieldsDifferBetweenStationAndCharger() throws {
        let station = try StationIntakeProposal(displayName: " Fixture station ", municipalityCode: "3550308",
                                                state: .SP, cnpj: "04.218.406/0001-04", chargingSite: false)
        let stationFields = try station.wireFields()
        XCTAssertEqual(stationFields, ["display_name": "Fixture station", "municipality_code": "3550308",
                                       "state": "SP", "cnpj_normalized": "04218406000104"])
        let charger = try StationIntakeProposal(displayName: "", municipalityCode: "3550308", state: .SP,
                                                publicAddress: " Rua de Teste ", chargingSite: true)
        let chargerFields = try charger.wireFields()
        XCTAssertEqual(chargerFields, ["display_name": "", "municipality_code": "3550308", "state": "SP",
                                       "kind": "charging_site", "public_address": "Rua de Teste"])
        XCTAssertThrowsError(try StationIntakeProposal(displayName: "", municipalityCode: "3550308", state: .SP, chargingSite: false))
        XCTAssertThrowsError(try StationIntakeProposal(displayName: "", municipalityCode: "3550308", state: .SP, chargingSite: true))
        XCTAssertThrowsError(try StationIntakeProposal(displayName: "", municipalityCode: "3550308", state: .SP, publicAddress: "123", chargingSite: true))
        XCTAssertThrowsError(try StationIntakeProposal(displayName: "Fixture", municipalityCode: "35-50308", state: .SP, chargingSite: false))
        XCTAssertThrowsError(try StationIntakeProposal(displayName: "Fixture", municipalityCode: "3550308", state: .SP, cnpj: "12ABC34501DE35", chargingSite: true))
        XCTAssertThrowsError(try StationIntakeProposal(displayName: String(repeating: "é", count: 81), municipalityCode: "3550308",
                                                       state: .SP, chargingSite: true))
    }

    private func harness(_ sessions: SignedSessionSource, response: @escaping @Sendable (URLRequest) -> ScriptedExchange.Reply)
        throws -> (CommunityWriteClient, ScriptedExchange, String) {
        let exchange = ScriptedExchange(respond: response)
        let transport = SignedRequestTransport(origin: origin, signer: try IdentityVectors.signer(),
                                               identityStore: IosDeviceIdentityKeychainStore(useMemoryOnly: true),
                                               exchange: exchange, sessions: sessions)
        let client = CommunityWriteClient(transport: transport, exchange: exchange, sessions: sessions, photoBytes: { _ in nil })
        return (client, exchange, try XCTUnwrap(transport.ownerScope()))
    }

    func testSessionOnlySubmitReplaysExactProposalAndOwnerCanReadAndCancel() async throws {
        let row = #"{"id":"\#(Self.stationId)","client_submission_id":"\#(operationId)","state":"pending","created_at":"2026-11-24T12:00:00Z"}"#
        let sessions = StaticSessions(session: session)
        let (client, exchange, scope) = try harness(sessions) { request in
            switch request.url?.path {
            case "/v1/stations/suggestions/mine": return .init(200, #"{"items":[\#(row)]}"#)
            case "/v1/stations/suggestions/\(Self.stationId)/cancel": return .init(200, #"{"status":"cancelled"}"#)
            default: return .init(200, row)
            }
        }
        let proposal = try StationIntakeProposal(displayName: "Fixture", municipalityCode: "3550308", state: .SP, chargingSite: false)
        let item = CommunityOutboxItem(id: operationId, kind: .stationSuggestion, ownerScope: scope,
                                       origin: origin, createdAtMillis: 0, stationProposal: proposal)
        let first = try await client.submitStationSuggestion(item)
        let replay = try await client.submitStationSuggestion(item)
        XCTAssertEqual(first, replay)
        XCTAssertEqual(first.id, Self.stationId)

        let list = try await client.ownedStationSuggestions(expectedScope: scope)
        let status = try await client.stationSuggestionStatus(id: Self.stationId, expectedScope: scope)
        XCTAssertEqual(list, [status])
        try await client.cancelStationSuggestion(id: Self.stationId, operationId: operationId, expectedScope: scope)

        XCTAssertEqual(exchange.requests.count, 5)
        XCTAssertEqual(exchange.requests[0].httpBody, exchange.requests[1].httpBody)
        XCTAssertEqual(exchange.requests.last?.value(forHTTPHeaderField: "Idempotency-Key"), operationId)
        for request in exchange.requests {
            XCTAssertNil(request.value(forHTTPHeaderField: "Signature"))
            XCTAssertNil(request.url?.query)
            XCTAssertEqual(FakeIdentityBackend.json(request)["family_id"] as? String, session.familyId)
        }
        let fields = FakeIdentityBackend.json(exchange.requests[0])
        XCTAssertEqual(fields["client_submission_id"] as? String, operationId)
        let sent = try XCTUnwrap(fields["proposal"] as? [String: String])
        XCTAssertNil(sent["latitude"])
        XCTAssertNil(sent["evidence_ref"])
    }

    /// The account server answers 429 or 5xx to the renewal, then recovers.
    private final class BusyRenewal: SignedSessionSource, @unchecked Sendable {
        private let sessions: StaticSessions
        private let lock = NSLock()
        private var failures: Int

        init(_ session: PortableAuth.Session, failures: Int) {
            sessions = StaticSessions(session: session)
            self.failures = failures
        }

        func currentAccountId() -> String? { sessions.currentAccountId() }
        func liveSession() async -> PortableAuth.Session? { await sessions.liveSession() }

        func renewedSession(rejectedAccess: String?) async throws -> PortableAuth.Session? {
            let fails = lock.withLock { () -> Bool in
                failures -= 1
                return failures >= 0
            }
            if fails { throw SignedTransportError.originUnavailable }
            return await sessions.liveSession()
        }
    }

    func testASuggestionWaitsWhileTheSessionCannotBeRenewedAndIsSentOnce() async throws {
        let row = #"{"id":"\#(Self.stationId)","client_submission_id":"\#(operationId)","state":"pending","created_at":"2026-11-24T12:00:00Z"}"#
        let (client, exchange, scope) = try harness(BusyRenewal(session, failures: 2)) { _ in .init(200, row) }
        let proposal = try StationIntakeProposal(displayName: "Fixture", municipalityCode: "3550308", state: .SP, chargingSite: false)
        var item = CommunityOutboxItem(id: operationId, kind: .stationSuggestion, ownerScope: scope,
                                       origin: origin, createdAtMillis: 0, stationProposal: proposal)
        for attempt in 1...2 {
            let now = item.nextEligibleMillis
            let context = CommunityDispatchContext(nowMillis: now, ownerScope: scope, origin: origin, hasAccount: true)
            item = await CommunityOutboxDispatcher.run(item, context: context, gateway: client, clock: { now })
            XCTAssertEqual(item.status, .pending)
            XCTAssertEqual(item.attempts, attempt)
            XCTAssertGreaterThan(item.nextEligibleMillis, now)
            XCTAssertTrue(exchange.requests.isEmpty)
        }
        let context = CommunityDispatchContext(nowMillis: item.nextEligibleMillis, ownerScope: scope, origin: origin, hasAccount: true)
        item = await CommunityOutboxDispatcher.run(item, context: context, gateway: client)
        XCTAssertEqual(item.status, .accepted)
        XCTAssertEqual(item.receiptId, Self.stationId)
        XCTAssertEqual(exchange.requests.count, 1)
        XCTAssertEqual(FakeIdentityBackend.json(try XCTUnwrap(exchange.requests.first))["client_submission_id"] as? String, operationId)
    }

    func testRefusalsAndWrongOwnerLeaveNoAcceptedRecord() async throws {
        let proposal = try StationIntakeProposal(displayName: "Fixture", municipalityCode: "3550308", state: .SP, chargingSite: false)
        for (status, code) in [(400, "intake.invalid"), (401, "intake.session-invalid"),
                               (403, "intake.author-forbidden"), (409, "intake.idempotency-conflict"),
                               (429, "intake.quota-exceeded")] {
            let sessions = StaticSessions(session: session)
            let (client, exchange, scope) = try harness(sessions) { _ in
                .init(status, #"{"error":{"code":"\#(code)"}}"#)
            }
            let item = CommunityOutboxItem(id: operationId, kind: .stationSuggestion, ownerScope: scope,
                                           origin: origin, createdAtMillis: 0, stationProposal: proposal)
            do {
                _ = try await client.submitStationSuggestion(item)
                XCTFail("Expected suggestion refusal \(status)")
            } catch {
                if status == 429 {
                    XCTAssertEqual(error as? CommunityWriteError, .invalid(code))
                } else {
                    XCTAssertEqual(error as? SignedTransportError, .refused(status: status, code: code, retryAfterSeconds: nil))
                }
            }
            sessions.set(nil)
            do {
                _ = try await client.ownedStationSuggestions(expectedScope: scope)
                XCTFail("Expected the former scope to refuse")
            } catch {
                XCTAssertEqual(error as? SignedTransportError, .sessionRequired)
            }
            XCTAssertEqual(exchange.requests.count, 1)
        }
    }

    func testProposalIdentitySurvivesRetryAndRemainsOwnerAndOriginScoped() async throws {
        let directory = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString, isDirectory: true)
        defer { try? FileManager.default.removeItem(at: directory) }
        let store = CommunityOutboxStore(directory: directory)
        let scope = "account:fixture:fp:abcdef"
        let proposal = try StationIntakeProposal(displayName: "Fixture", municipalityCode: "3550308", state: .SP, chargingSite: false)
        let item = CommunityOutboxItem(id: operationId, kind: .stationSuggestion, ownerScope: scope,
                                       origin: origin, createdAtMillis: 0, stationProposal: proposal)
        let gateway = FakeCommunityGateway()
        gateway.receipt = .failure(SignedTransportError.refused(status: 503, code: "intake.unavailable", retryAfterSeconds: 120))
        let context = CommunityDispatchContext(nowMillis: 0, ownerScope: scope, origin: origin, hasAccount: true)
        let waiting = await CommunityOutboxDispatcher.run(item, context: context, gateway: gateway, clock: { 0 })
        XCTAssertEqual(waiting.status, .pending)
        XCTAssertEqual(waiting.nextEligibleMillis, 120_000)
        store.save([waiting])
        let reopened = CommunityOutboxStore(directory: directory)
        let restored = try XCTUnwrap(reopened.load().first)
        XCTAssertEqual(restored.id, operationId)
        XCTAssertEqual(restored.stationProposal, proposal)
        XCTAssertNil(CommunityOutbox.nextEligible([restored], nowMillis: 119_999))
        XCTAssertEqual(CommunityOutbox.nextEligible([restored], nowMillis: 120_000)?.id, operationId)
        let foreign = CommunityDispatchContext(nowMillis: 120_000, ownerScope: scope, origin: "https://other.example", hasAccount: true)
        let refused = await CommunityOutboxDispatcher.run(restored, context: foreign, gateway: gateway)
        XCTAssertEqual(refused.lastCode, CommunityOutbox.ownerChangedCode)

        gateway.receipt = .success(CommunityWriteReceipt(id: Self.stationId, state: "pending"))
        let eligible = CommunityDispatchContext(nowMillis: 120_000, ownerScope: scope, origin: origin, hasAccount: true)
        let accepted = await CommunityOutboxDispatcher.run(restored, context: eligible, gateway: gateway)
        XCTAssertEqual(accepted.status, .accepted)
        XCTAssertEqual(gateway.submittedItems.map(\.id), [operationId, operationId])
        reopened.purge()
        XCTAssertTrue(store.load().isEmpty)
    }
}

extension StationIntakeTests {
    private var correctionID: String { "e0000000-0000-4000-8000-000000000005" }

    private func correctionRow(status: String = "pending", field: String = "display_name") -> String {
        #"{"id":"\#(correctionID)","station_id":"\#(Self.stationId)","client_submission_id":"\#(operationId)","field":"\#(field)","status":"\#(status)","created_at":"2026-11-24T12:00:00Z"}"#
    }

    private func correctionScope(_ owner: String = "account:fixture:device") throws -> AccountDataExportScope {
        try XCTUnwrap(AccountDataExportScope(origin: origin, ownerScope: owner, sessionFamilyId: session.familyId))
    }

    func testCorrectionsScopeOneFieldAndNeverIncludeGPSOrFreeFormMetadata() throws {
        let owner = try correctionScope()
        func draft(_ field: StationCorrection.Field, _ input: String, _ city: String = "3550308",
                   _ state: BrazilianState? = .SP, station: String = StationIntakeTests.stationId) -> StationCorrection.Submission? {
            StationCorrection.Submission(stationId: station, field: field, input: input, municipalityCode: city,
                                         state: state, operationId: operationId, scope: owner)
        }
        XCTAssertEqual(draft(.displayName, " Fixture ")?.value, ["value": "Fixture"])
        XCTAssertEqual(draft(.address, " Street ")?.value, ["street": "Street", "municipality_code": "3550308", "state": "SP"])
        XCTAssertEqual(draft(.operatingStatus, "")?.value, ["status": "permanently_closed"])
        XCTAssertNil(draft(.address, "Street", "3550308", nil))
        XCTAssertNil(draft(.address, "Street", "355-308"))
        XCTAssertNil(draft(.displayName, "Name", station: "survey-cnpj"))
        XCTAssertNil(draft(.displayName, "   "))
        XCTAssertNil(draft(.displayName, "<tag>"))
        XCTAssertNil(draft(.displayName, "Name\nAnother"))
        XCTAssertNil(draft(.displayName, String(repeating: "é", count: 161)))
        XCTAssertNotNil(draft(.displayName, String(repeating: "é", count: 160)))
        XCTAssertNil(draft(.location, ""))
        XCTAssertNil(draft(.brand, "Brand"))
    }

    func testCorrectionsSignEditsReplayAndRestrictTheOwnerWindow() async throws {
        let row = correctionRow()
        let other = row.replacingOccurrences(of: Self.stationId, with: "d0000000-0000-4000-8000-000000000006")
            .replacingOccurrences(of: correctionID, with: "e0000000-0000-4000-8000-000000000007")
            .replacingOccurrences(of: operationId, with: "earlier-key")
        let sessions = StaticSessions(session: session)
        let (client, exchange, owner) = try harness(sessions) { request in
            FakeIdentityBackend.reply(request) { target in
                switch target.url?.lastPathComponent {
                case "mine": return .init(200, #"{"items":[\#(row),\#(other)]}"#)
                case "cancel": return .init(200, #"{"status":"cancelled"}"#)
                default: return .init(200, row)
                }
            }
        }
        let scope = try correctionScope(owner)
        let draft = try XCTUnwrap(StationCorrection.Submission(
            stationId: Self.stationId, field: .displayName, input: "Fixture", municipalityCode: "",
            state: nil, operationId: operationId, scope: scope
        ))
        let initial = try await client.submitStationCorrection(draft)
        let replay = try await client.submitStationCorrection(draft)
        let history = try await client.stationCorrections(stationId: Self.stationId, scope: scope)
        let current = try await client.stationCorrectionStatus(initial, scope: scope)
        let cancelled = try await client.cancelStationCorrection(initial, scope: scope)
        XCTAssertEqual(initial, replay)
        XCTAssertEqual(history, [initial])
        XCTAssertEqual(current, initial)
        XCTAssertEqual(cancelled.status, .cancelled)
        let requests = exchange.requests.filter { $0.url?.path.hasPrefix("/v1/stations/") == true }
        XCTAssertEqual(requests.map { $0.url?.lastPathComponent }, ["corrections", "corrections", "mine", "status", "cancel"])
        for request in requests {
            let body = FakeIdentityBackend.json(request)
            XCTAssertEqual(request.value(forHTTPHeaderField: "Cache-Control"), "no-store")
            XCTAssertNil(request.url?.query)
            XCTAssertEqual(body["family_id"] as? String, session.familyId)
            XCTAssertNotNil(body["access_token"])
            if request.url?.lastPathComponent == "corrections" {
                XCTAssertNotNil(request.value(forHTTPHeaderField: "Signature"))
                XCTAssertEqual(request.url?.path, "/v1/stations/\(Self.stationId)/corrections")
                XCTAssertEqual(Set(body.keys), ["access_token", "family_id", "client_submission_id", "field", "proposed_value"])
                XCTAssertEqual(body["client_submission_id"] as? String, operationId)
                XCTAssertEqual(body["proposed_value"] as? [String: String], ["value": "Fixture"])
            } else {
                XCTAssertEqual(Set(body.keys), ["access_token", "family_id"])
                if request.url?.lastPathComponent == "cancel" { XCTAssertNotNil(request.value(forHTTPHeaderField: "Signature")) }
            }
        }
        let count = exchange.requests.count
        sessions.set(nil)
        do {
            _ = try await client.stationCorrectionStatus(initial, scope: scope)
            XCTFail("An earlier session must not read owner history")
        } catch {}
        XCTAssertEqual(exchange.requests.count, count)
    }

    func testCorrectionReceiptsRejectMismatchesAndClosedCancellation() async throws {
        let row = correctionRow()
        let first = correctionRow(status: "auto_verified")
        let expected = try correctionScope()
        for changed in [row.replacingOccurrences(of: operationId, with: "other"),
                        row.replacingOccurrences(of: Self.stationId, with: correctionID),
                        correctionRow(field: "brand"), row.replacingOccurrences(of: "2026-11-24T12:00:00Z", with: "bad")] {
            XCTAssertThrowsError(try StationCorrection.decode(
                Data(changed.utf8), scope: expected, stationId: Self.stationId, operationId: operationId, field: .displayName
            ))
        }
        let (client, exchange, owner) = try harness(StaticSessions(session: session)) { _ in
            .init(200, #"{"items":[\#(first),\#(first)]}"#)
        }
        let scope = try correctionScope(owner)
        do {
            _ = try await client.stationCorrections(stationId: Self.stationId, scope: scope)
            XCTFail("Duplicate receipts must not create ambiguous rows")
        } catch CommunityWriteError.invalidReceipt {}
        let current = try StationCorrection.decode(
            Data(first.utf8), scope: scope, stationId: Self.stationId, operationId: operationId, field: .displayName
        )
        XCTAssertTrue(current.status.isOpen)
        XCTAssertFalse(current.canCancel)
        do {
            _ = try await client.cancelStationCorrection(current, scope: scope)
            XCTFail("Only pending records may be cancelled")
        } catch CommunityWriteError.invalidReceipt {}
        do {
            _ = try await client.stationCorrectionStatus(current, scope: expected)
            XCTFail("A receipt from another scope must not be sent")
        } catch CommunityWriteError.invalidReceipt {}
        XCTAssertEqual(exchange.requests.count, 1)
    }

    func testCorrectionOwnerResponseDiscardedOnFamilyReplacementAndRefusal() async throws {
        let replacement = PortableAuth.Session(
            familyId: "f0000000-0000-4000-8000-000000000002", accountId: session.accountId,
            accessToken: session.accessToken, refreshToken: session.refreshToken,
            accessExpiresAt: session.accessExpiresAt, absoluteExpiresAt: session.absoluteExpiresAt
        )
        let sessions = StaticSessions(session: session)
        let (client, _, owner) = try harness(sessions) { _ in
            sessions.set(replacement)
            return .init(200, #"{"items":[]}"#)
        }
        let scope = try correctionScope(owner)
        do {
            _ = try await client.stationCorrections(stationId: Self.stationId, scope: scope)
            XCTFail("A replacement family cannot inherit the previous owner's response")
        } catch SignedTransportError.sessionRequired {}
        for (status, code) in [(400, "correction.invalid"), (401, "correction.session-invalid"),
                               (403, "correction.author-forbidden"), (404, "correction.not-found"),
                               (409, "correction.open"), (409, "correction.closed"),
                               (409, "correction.idempotency-conflict"), (429, "correction.quota-exceeded")] {
            let (blocked, _, active) = try harness(StaticSessions(session: session)) { _ in
                .init(status, #"{"error":{"code":"\#(code)"}}"#)
            }
            do {
                _ = try await blocked.stationCorrections(stationId: Self.stationId, scope: correctionScope(active))
                XCTFail("A refusal is not a successful empty response")
            } catch {
                XCTAssertEqual(error as? SignedTransportError, .refused(status: status, code: code, retryAfterSeconds: nil))
            }
        }
    }
}
