import Foundation
import XCTest
@testable import AnpFuelCore

final class AccountDataExportTests: XCTestCase {
    private let origin = "https://backend.example"
    private let owner = "account:00000000-0000-4000-8000-000000000010:fixture"
    private let family = "00000000-0000-4000-8000-000000000011"
    private let rowA = "00000000-0000-4000-8000-000000000021"
    private let rowB = "00000000-0000-4000-8000-000000000022"
    private let vehicle = "00000000-0000-4000-8000-000000000023"

    func testExportFollowsAllLedgerDatasetsAndRetainsSuccessfulPagesAfterFailure() async throws {
        let scope = try XCTUnwrap(AccountDataExportScope(origin: origin, ownerScope: owner, sessionFamilyId: family))
        var refuelCursors: [String] = []
        var seen: Set<AccountDataExport.SectionID> = []
        let export = try await AccountExportPlan.build(scope: scope, localForumReceipts: [], verifyScope: {}) { read, cursor in
            seen.insert(read.section)
            switch read.section {
            case .refuels:
                refuelCursors.append(cursor ?? "")
                if cursor == "page-two" {
                    return try self.ledgerPage(dataset: .refuel, id: self.rowB, next: "page-three")
                }
                if cursor == "page-three" {
                    throw SignedTransportError.refused(status: 503, code: "ledger.unavailable", retryAfterSeconds: nil)
                }
                return try self.ledgerPage(dataset: .refuel, id: self.rowA, next: "page-two")
            case .expenses:
                return try self.ledgerPage(dataset: .expense, id: self.rowB, next: "")
            case .stationClaims:
                throw SignedTransportError.refused(status: 503, code: "profile.integration-pending", retryAfterSeconds: nil)
            default:
                return try self.emptyPage(read)
            }
        }

        XCTAssertEqual(refuelCursors, ["", "page-two", "page-three"])
        XCTAssertTrue(seen.isSuperset(of: [.refuels, .expenses, .charges, .cloudVehicles, .subscriptions]))
        let refuels = try summary(.refuels, in: export)
        XCTAssertEqual(refuels.status, .partial)
        XCTAssertEqual(refuels.recordCount, 2)
        XCTAssertEqual(refuels.issues, [.serviceUnavailable])
        XCTAssertEqual(try summary(.expenses, in: export).status, .complete)
        XCTAssertEqual(try summary(.stationClaims, in: export).status, .unavailable)
        XCTAssertEqual(try summary(.trainingConsent, in: export).issues, [.currentContributorOnly])
        XCTAssertEqual(try summary(.cloudSnapshots, in: export).issues, [.boundCloudDeviceRequired])
        XCTAssertTrue(export.isPartial)

        let document = try XCTUnwrap(JSONSerialization.jsonObject(with: export.json) as? [String: Any])
        XCTAssertEqual(document["status"] as? String, "partial")
        let archive = String(decoding: export.json, as: UTF8.self)
        XCTAssertTrue(archive.contains("9007199254740993"))
        for secret in ["not-exported", "page-two", "page-three", "purchaseToken", "privateKey", "latitude", family, owner] {
            XCTAssertFalse(archive.contains(secret))
        }
    }

    func testExportStopsCursorCycleAndIdentifiesUnpaginatedListLimit() async throws {
        let scope = try XCTUnwrap(AccountDataExportScope(origin: origin, ownerScope: owner, sessionFamilyId: family))
        var subscriptionCalls = 0
        let export = try await AccountExportPlan.build(scope: scope, localForumReceipts: [], verifyScope: {}) { read, _ in
            switch read.section {
            case .subscriptions:
                subscriptionCalls += 1
                return Data(#"{"items":[{"provider":"apple","product_id":"premium","state":"active","verified_at":"2026-01-01T00:00:00Z"}],"next_cursor":"repeat"}"#.utf8)
            case .stationSuggestions:
                let items = (0..<20).map { _ in ["id": UUID().uuidString, "state": "queued"] }
                return try JSONSerialization.data(withJSONObject: ["items": items])
            default:
                return try self.emptyPage(read)
            }
        }
        XCTAssertEqual(subscriptionCalls, 2)
        XCTAssertEqual(try summary(.subscriptions, in: export).recordCount, 1)
        XCTAssertEqual(try summary(.subscriptions, in: export).issues, [.invalidResponse])
        XCTAssertEqual(try summary(.stationSuggestions, in: export).issues, [.listLimitReached])
    }

    func testForumExportUsesOnlyAcceptedReceiptsForExactOwnerAndOrigin() async throws {
        let scope = try XCTUnwrap(AccountDataExportScope(origin: origin, ownerScope: owner, sessionFamilyId: family))
        let otherScope = "account:00000000-0000-4000-8000-000000000032:fixture"
        let local = [
            CommunityOutboxItem(id: rowA, kind: .forumTopic, ownerScope: owner, origin: origin,
                                createdAtMillis: 0, status: .accepted, receiptId: rowA),
            CommunityOutboxItem(id: rowB, kind: .forumComment, ownerScope: otherScope, origin: origin,
                                createdAtMillis: 0, status: .accepted, receiptId: rowB),
            CommunityOutboxItem(id: rowB, kind: .forumComment, ownerScope: owner, origin: "https://other.example",
                                createdAtMillis: 0, status: .accepted, receiptId: rowB),
            CommunityOutboxItem(id: rowB, kind: .forumComment, ownerScope: owner, origin: origin,
                                createdAtMillis: 0, status: .pending, receiptId: rowB),
        ]
        var conversations: [[String: String]] = []
        let export = try await AccountExportPlan.build(scope: scope, localForumReceipts: local, verifyScope: {}) { read, _ in
            if read.section == .forum {
                conversations.append(read.parameters)
                if let topic = read.parameters["topic_id"] {
                    return Data(#"{"topic":{"id":"\#(topic)","title":"Example title","body_text":"Owned topic"}}"#.utf8)
                }
                return Data(#"{"comments":[{"id":"\#(self.rowB)","post_id":"\#(self.vehicle)","body_text":"Other conversation"}]}"#.utf8)
            }
            return try self.emptyPage(read)
        }
        XCTAssertEqual(conversations, [["topic_id": rowA], ["post_id": rowA]])
        XCTAssertEqual(try summary(.forum, in: export).status, .partial)
        XCTAssertEqual(try summary(.forum, in: export).recordCount, 1)
        XCTAssertEqual(try summary(.forum, in: export).issues, [.knownForumItemsOnly, .invalidResponse])
        XCTAssertFalse(String(decoding: export.json, as: UTF8.self).contains("Other conversation"))
    }

    func testScopeChangeAfterResponseDiscardsTheWholeArchive() async throws {
        let scope = try XCTUnwrap(AccountDataExportScope(origin: origin, ownerScope: owner, sessionFamilyId: family))
        var scopeStillActive = true
        var reads = 0
        do {
            _ = try await AccountExportPlan.build(scope: scope, localForumReceipts: [], verifyScope: {
                if !scopeStillActive { throw SignedTransportError.sessionRequired }
            }) { read, _ in
                reads += 1
                scopeStillActive = false
                return try self.emptyPage(read)
            }
            XCTFail("Changing the session must discard all data collected by that export.")
        } catch let error as SignedTransportError {
            XCTAssertEqual(error, .sessionRequired)
        }
        XCTAssertEqual(reads, 1)
    }

    func testOwnerReadAuthEnvelopesAndObservationCursor() throws {
        let session = PortableAuth.Session(
            familyId: family, accountId: rowA, accessToken: "fixture-token", refreshToken: "fixture-refresh",
            accessExpiresAt: 12345, absoluteExpiresAt: 67890
        )
        let observations = try XCTUnwrap(AccountExportPlan.reads.first { $0.section == .priceObservations })
        XCTAssertEqual(observations.auth, .contributor)
        XCTAssertEqual(try observations.query(cursor: "abc-123_"), "limit=100&cursor=abc-123_")
        XCTAssertThrowsError(try observations.query(cursor: "abc&limit=1"))

        let charging = try XCTUnwrap(AccountExportPlan.reads.first { $0.section == .chargingObservations })
        XCTAssertEqual(charging.auth, .nestedSession)
        let chargeBody = try body(charging, session: session, cursor: nil)
        XCTAssertEqual(chargeBody["session"] as? [String: String], ["family_id": family, "access_token": "fixture-token"])
        XCTAssertNil(chargeBody["account_id"])
        XCTAssertNil(chargeBody["cursor"])
        XCTAssertEqual(chargeBody["limit"] as? Int, 100)

        let ledger = try XCTUnwrap(AccountExportPlan.reads.first { $0.section == .charges })
        XCTAssertEqual(ledger.auth, .session)
        let ledgerBody = try body(ledger, session: session, cursor: "page-two")
        XCTAssertEqual(ledgerBody["dataset"] as? String, "charge")
        XCTAssertEqual(ledgerBody["cursor"] as? String, "page-two")
        XCTAssertNil(ledgerBody["vehicle_id"])
        XCTAssertNil(ledgerBody["refresh_token"])

        let quality = try XCTUnwrap(AccountExportPlan.reads.first { $0.section == .qualityReports })
        XCTAssertEqual(quality.auth, .signedSession)
        let qualityBody = try body(quality, session: session, cursor: rowA)
        XCTAssertEqual(qualityBody["after_id"] as? String, rowA)
        XCTAssertEqual(qualityBody["family_id"] as? String, family)
        XCTAssertNil(qualityBody["cursor"])
        XCTAssertNil(qualityBody["limit"])
    }

    private func emptyPage(_ read: AccountExportRead) throws -> Data {
        let reply: [String: Any]
        switch read.shape {
        case .page(let items, let cursor):
            reply = [items: [], cursor: ""]
        case .list(let items, _):
            reply = [items: []]
        case .object:
            switch read.section {
            case .cloudStatus: reply = ["epoch": 1, "revision": 0, "consent_revision": 0, "enabled_datasets": []]
            case .trainingConsent: reply = ["granted": false]
            case .forumReactions: reply = ["post_reaction": "NONE", "comments": []]
            default: reply = [:]
            }
        }
        return try JSONSerialization.data(withJSONObject: reply)
    }

    private func ledgerPage(dataset: LedgerDataset, id: String, next: String) throws -> Data {
        try JSONSerialization.data(withJSONObject: [
            "items": [[
                "dataset": dataset.rawValue, "id": id, "vehicle_id": vehicle, "occurred_at": "2026-01-01T00:00:00Z",
                "revision": 1, "voided": false, "accesstoken": "not-exported",
                "payload": ["total_centavos": Int64(9_007_199_254_740_993), "privateKey": "not-exported",
                            "purchaseToken": "not-exported", "latitude": 1.23],
            ]],
            "next_cursor": next,
        ])
    }

    private func body(_ read: AccountExportRead, session: PortableAuth.Session, cursor: String?) throws -> [String: Any] {
        let data = try XCTUnwrap(read.body(session: session, cursor: cursor))
        return try XCTUnwrap(JSONSerialization.jsonObject(with: data) as? [String: Any])
    }

    private func summary(_ id: AccountDataExport.SectionID, in export: AccountDataExport) throws -> AccountDataExport.Section {
        try XCTUnwrap(export.sections.first { $0.id == id })
    }
}

/// Account archive contract, using the real session-only transport with a scripted server.
final class AccountArchiveTests: XCTestCase {
    private let id = "a0000000-0000-4000-8000-000000000001"
    private let origin = "https://archive.example.invalid"

    private final class Signer: DeviceProofSigning {
        func ensurePublicJwk() -> IosDeviceProofSigner.PublicJwk? {
            IosDeviceProofSigner.PublicJwk(x: IdentityVectors.jwkX, y: IdentityVectors.jwkY, fingerprint: IdentityVectors.fingerprint)
        }

        func signProofLines(_ lines: [String]) -> String? { nil }
        func signBindingStatement(_ statement: String) -> String? { nil }
    }

    private func fixture(
        _ exchange: ScriptedExchange, sessions: StaticSessions = StaticSessions(session: nil)
    ) throws -> (CommunityWriteClient, AccountDataExportScope) {
        let session = PortableAuth.Session(
            familyId: "f0000000-0000-4000-8000-000000000001", accountId: id,
            accessToken: "synthetic", refreshToken: "not-on-wire",
            accessExpiresAt: 4_000_000_000, absoluteExpiresAt: 4_100_000_000
        )
        sessions.set(session)
        let transport = SignedRequestTransport(
            origin: origin, signer: Signer(), identityStore: IosDeviceIdentityKeychainStore(useMemoryOnly: true),
            exchange: exchange, sessions: sessions
        )
        let client = CommunityWriteClient(transport: transport, exchange: exchange, sessions: sessions, photoBytes: { _ in nil })
        let scope = try XCTUnwrap(AccountDataExportScope(
            origin: origin, ownerScope: try XCTUnwrap(transport.ownerScope()), sessionFamilyId: session.familyId
        ))
        return (client, scope)
    }

    func testChecksTypedAvailabilityBeforeRequestAndRecognizesStates() async throws {
        let packets: [(Int, String, AccountArchiveStatus)] = [
            (404, "", .off), (404, #"{"error":{"code":"other"}}"#, .off),
            (404, #"{"error":{"code":"account.export-not-found"}}"#, .available),
            (401, "", .signIn), (429, "", .limited), (503, "", .unavailable),
            (200, "bad", .unavailable)
        ]
        for (code, body, expected) in packets {
            let exchange = ScriptedExchange { _ in .init(code, body) }
            let (client, scope) = try fixture(exchange)
            let result = await client.accountArchive(scope: scope)
            XCTAssertEqual(result, expected)
            let sent = try XCTUnwrap(exchange.requests.first)
            XCTAssertEqual(sent.url?.path, "/v1/accounts/exports/status")
            XCTAssertEqual(sent.httpMethod, "POST")
            XCTAssertEqual(sent.value(forHTTPHeaderField: "Cache-Control"), "no-store")
            XCTAssertEqual(Set(FakeIdentityBackend.json(sent).keys), ["family_id", "access_token"])
        }
        let states: [(String, AccountArchiveStatus)] = [
            ("REQUESTED", .pending), ("EXPIRED", .expired), ("FAILED", .failed), ("READY", .unavailable)
        ]
        for (name, expected) in states {
            let body = #"{"export":{"format":"account-export-v1","id":"\#(id)","status":"\#(name)"}}"#
            let exchange = ScriptedExchange { _ in .init(200, body) }
            let (client, scope) = try fixture(exchange)
            let result = await client.accountArchive(scope: scope)
            XCTAssertEqual(result, expected)
        }
    }

    func testDownloadAcceptsOnlyIntactBytesOfTheChosenArchiveAndNeverRetries() async throws {
        let file = #"{"profile":"\#(String(repeating: "x", count: SignedRequestTransport.maxResponseBytes))"}"#
        let size = file.utf8.count
        let hash = AnpDigest.sha256Hex(Data(file.utf8))
        let ready = #"{"export":{"format":"account-export-v1","id":"\#(id)","status":"READY","size_bytes":\#(size),"sha256":"\#(hash)"}}"#
        let pending = #"{"export":{"format":"account-export-v1","id":"\#(id)","status":"REQUESTED"}}"#
        for mode in ["ready", "truncated", "header", "digest", "expired", "change"] {
            let sessions = StaticSessions(session: nil)
            let exchange = ScriptedExchange { request in
                switch request.url?.path {
                case "/v1/accounts/exports": return .init(202, pending)
                case "/v1/accounts/exports/status": return .init(200, ready)
                case "/v1/accounts/exports/download":
                    if mode == "expired" { return .init(410, "") }
                    if mode == "change" { sessions.set(nil) }
                    let bytes = mode == "digest" ? file.replacingOccurrences(of: "profile", with: "changed") : file
                    return .init(200, mode == "truncated" ? "{}" : bytes, headers: [
                        "Content-Length": String(size), "Content-Type": "application/json",
                        "X-Content-SHA256": mode == "header" ? "bad" : hash
                    ])
                default: return .init(500, "")
                }
            }
            let (client, scope) = try fixture(exchange, sessions: sessions)
            let requested = await client.accountArchive(scope: scope, create: true)
            XCTAssertEqual(requested, .pending)
            guard case .ready(let ticket) = await client.accountArchive(scope: scope) else { return XCTFail("missing ticket") }
            do {
                let bytes = try await client.downloadAccountArchive(ticket)
                XCTAssertEqual(mode, "ready")
                XCTAssertTrue(bytes == Data(file.utf8))
            } catch {
                let state = AccountArchiveStatus.failure(error, probe: false)
                XCTAssertNotEqual(mode, "ready")
                XCTAssertEqual(state, mode == "expired" ? .expired : mode == "change" ? .signIn : .unavailable)
            }
            XCTAssertEqual(exchange.requests.count, 3)
            XCTAssertEqual(FakeIdentityBackend.json(exchange.requests[2])["export_id"] as? String, id)
        }
    }

    func testStreamLimitStopsBeforeAddingAnExcessByte() async throws {
        let stream = AsyncStream<UInt8> { continuation in
            continuation.yield(1)
            continuation.yield(2)
            continuation.finish()
        }
        do {
            _ = try await UrlSessionSignedExchange.collectArchive(stream, limit: 1)
            XCTFail("Oversized archive accepted")
        } catch {
            XCTAssertEqual(error as? SignedTransportError, .oversizedResponse)
        }
    }

    func testSaveCreatesVerifiedJSONOnlyInTheSelectedDirectory() async throws {
        let folder = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: false)
        defer { try? FileManager.default.removeItem(at: folder) }
        let data = "{}"
        let digest = AnpDigest.sha256Hex(Data(data.utf8))
        let exchange = ScriptedExchange { _ in
            .init(200, data, headers: [
                "Content-Type": "application/json", "Content-Length": "2", "X-Content-SHA256": digest
            ])
        }
        let (client, scope) = try fixture(exchange)
        let ticket = AccountArchiveTicket(scope: scope, id: id, size: 2, digest: digest)
        try await client.saveAccountArchive(ticket, in: folder)
        try await client.saveAccountArchive(ticket, in: folder)
        let files = try FileManager.default.contentsOfDirectory(at: folder, includingPropertiesForKeys: nil)
        XCTAssertEqual(files.count, 2)
        for file in files {
            XCTAssertEqual(file.pathExtension, "json")
            XCTAssertEqual(try Data(contentsOf: file), Data(data.utf8))
        }
    }

    func testFamilyReplacementDuringPickerStopsBeforeSending() async throws {
        let sessions = StaticSessions(session: nil)
        let exchange = ScriptedExchange { _ in .init(503, "") }
        let (client, scope) = try fixture(exchange, sessions: sessions)
        sessions.set(PortableAuth.Session(
            familyId: "f0000000-0000-4000-8000-000000000002", accountId: id, accessToken: "other",
            refreshToken: "other", accessExpiresAt: 4_000_000_000, absoluteExpiresAt: 4_100_000_000
        ))
        let result = await client.accountArchive(scope: scope, create: true)
        XCTAssertEqual(result, .signIn)
        XCTAssertTrue(exchange.requests.isEmpty)
    }
}
