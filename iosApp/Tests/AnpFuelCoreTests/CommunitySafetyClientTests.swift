import Foundation
import XCTest
@testable import AnpFuelCore

final class CommunitySafetyClientTests: XCTestCase {
    private static let itemId = "a1000000-0000-4000-8000-000000000001"
    private static let foreignId = "a1000000-0000-4000-8000-000000000002"
    private static let blockId = "b1000000-0000-4000-8000-000000000001"
    private static let reportId = "c1000000-0000-4000-8000-000000000001"
    private static let caseId = "c1000000-0000-4000-8000-000000000002"
    private static let operationId = "d1000000-0000-4000-8000-000000000001"

    private struct Harness {
        let client: CommunityWriteClient
        let exchange: ScriptedExchange
        let scope: String

        var calls: [URLRequest] {
            exchange.requests.filter {
                guard let path = $0.url?.path else { return false }
                return path.hasPrefix("/v1/community/") || path.hasSuffix("/report")
            }
        }
    }

    private struct DelayedHiddenExchange: SignedHttpExchange {
        let base: ScriptedExchange
        let delay: Duration

        func send(_ request: URLRequest) async throws -> (Data, HTTPURLResponse) {
            if request.url?.path == "/v1/community/blocks/hidden" {
                try await Task.sleep(for: delay)
            }
            return try await base.send(request)
        }
    }

    private static func session(_ id: String = "a0000000-0000-4000-8000-000000000001") -> PortableAuth.Session {
        PortableAuth.Session(
            familyId: "f0000000-0000-4000-8000-000000000001",
            accountId: id,
            accessToken: "fixture-safety-access",
            refreshToken: "fixture-safety-refresh",
            accessExpiresAt: 2_000_000_000,
            absoluteExpiresAt: 2_100_000_000
        )
    }

    private func harness(
        sessions: StaticSessions? = nil,
        origin: String = "https://abastevo.com.br",
        hiddenDelay: Duration? = nil,
        responding: @escaping @Sendable (URLRequest) -> ScriptedExchange.Reply
    ) throws -> Harness {
        let sessions = sessions ?? StaticSessions(session: Self.session())
        let exchange = ScriptedExchange { request in
            FakeIdentityBackend.reply(request) { responding($0) }
        }
        let network: any SignedHttpExchange
        if let hiddenDelay {
            network = DelayedHiddenExchange(base: exchange, delay: hiddenDelay)
        } else {
            network = exchange
        }
        let transport = SignedRequestTransport(
            origin: origin,
            signer: try IdentityVectors.signer(),
            identityStore: IosDeviceIdentityKeychainStore(useMemoryOnly: true),
            exchange: network,
            sessions: sessions,
            nowEpochSeconds: { 1_763_892_000 }
        )
        return Harness(
            client: CommunityWriteClient(transport: transport, exchange: network, sessions: sessions, photoBytes: { _ in nil }),
            exchange: exchange,
            scope: try XCTUnwrap(transport.ownerScope())
        )
    }

    // MARK: CTB-03/04/08/10

    func testProjectContributorPublicPageOnlyOpensCanonicalProviderLinks() throws {
        let raw = Data("""
        {"items":[{"display_name":"Example","github_login":"sample-dev","contributor_since":"2026-01",
        "roles":["development"],"links":[{"platform":"github","handle":"sample-dev","url":"https://github.com/sample-dev"},
        {"platform":"gitlab","handle":"sample","url":"https://gitlab.com.invalid/sample"}]}],"next_cursor":"opaque"}
        """.utf8)
        let page = try ProjectContributorWire.publicPage(raw)
        XCTAssertEqual(page.nextCursor, "opaque")
        let item = try XCTUnwrap(page.items.first)
        XCTAssertEqual(item.githubLogin, "sample-dev")
        XCTAssertEqual(item.links?.compactMap(\.safeURL).count, 1)
        for bad in ["http://github.com/example", "https://github.com@invalid.test/example",
                    "https://github.com/example?other", "https://github.com/different"] {
            XCTAssertNil(ProjectContributorLink(platform: "github", handle: "example", url: bad).safeURL)
        }
        XCTAssertThrowsError(try ProjectContributorWire.publicPage(Data(repeating: 0, count: 262_145)))
        let token = String(repeating: "a", count: 4097)
        XCTAssertThrowsError(try ProjectContributorWire.publicPage(Data("{\"items\":[],\"next_cursor\":\"\(token)\"}".utf8)))
    }

    func testContributorProfileValidationAndProofBoundaries() throws {
        var edit = ProjectProfileDraft()
        XCTAssertFalse(edit.isPublic)
        XCTAssertEqual(edit.issue, .name)
        edit.displayName = "  E\u{301}xample  "
        XCTAssertEqual(edit.normalizedName, "Éxample")
        edit.isPublic = true
        XCTAssertEqual(edit.issue, .consent)
        edit.consent = true
        edit.first = ProjectHandle(platform: "github", handle: "sample-dev")
        edit.second = ProjectHandle(platform: "github", handle: "other")
        XCTAssertEqual(edit.issue, .links)
        edit.second = ProjectHandle(platform: "bluesky", handle: "example.test")
        XCTAssertNil(edit.issue)
        for invalid in ["-name", "end-", "two--dashes", "unsafe/name", String(repeating: "a", count: 40)] {
            XCTAssertFalse(ProjectContributorWire.validLogin(invalid))
        }
        XCTAssertFalse(ProjectContributorWire.validGist("https://example.invalid/a"))
        XCTAssertFalse(ProjectContributorWire.validGist(String(repeating: "a", count: 129)))
        XCTAssertTrue(ProjectContributorWire.validGist("abcd1234"))
        let claim = try ProjectContributorWire.decodeClaim(Data("""
        {"claim_id":"\(Self.itemId)","github_login":"sample-dev","state":"WITHDRAWN","proof_status":"UNVERIFIED",
        "created_at":"2026-01-01T10:00:00Z","expires_at":"2026-01-31T10:00:00Z"}
        """.utf8))
        XCTAssertFalse(claim.isPending)
        XCTAssertThrowsError(try ProjectContributorWire.request(.withdraw(claim), session: Self.session()))
    }

    func testContributorActionsBindFamilyAndOnlySendHandlesAndOneOperation() async throws {
        let fixture = try harness { request in
            switch request.url?.path {
            case "/v1/contributor/claims":
                let issued = "abastevo-contributor-" + String(repeating: "A", count: 16)
                return .init(201, #"{"claim_id":"\#(Self.itemId)","code":"\#(issued)"}"#)
            case "/v1/contributor/profile":
                return .init(200, """
                {"profile":{"display_name":"Example","links":[{"platform":"github","handle":"sample-dev",
                "url":"https://github.com/sample-dev"}],"visibility":"HIDDEN","public_consent":false,
                "show_roles_publicly":false},"roles":[]}
                """)
            default: return .init(403, "{}")
            }
        }
        let owner = try XCTUnwrap(AccountDataExportScope(
            origin: "https://abastevo.com.br", ownerScope: fixture.scope, sessionFamilyId: Self.session().familyId
        ))
        let action = ProjectContributorAction.open(login: "sample-dev", operationID: Self.operationId)
        for _ in 0..<2 {
            let reply = try await fixture.client.projectContributors(action, owner: owner)
            guard case .issued(let claim) = reply else { return XCTFail("Missing issued code") }
            XCTAssertEqual(claim.claimId, Self.itemId)
        }
        var draft = ProjectProfileDraft()
        draft.displayName = "Example"
        draft.first = ProjectHandle(platform: "github", handle: "sample-dev")
        _ = try await fixture.client.projectContributors(.save(draft), owner: owner)
        let stale = try XCTUnwrap(AccountDataExportScope(
            origin: owner.origin, ownerScope: fixture.scope, sessionFamilyId: Self.foreignId
        ))
        do {
            _ = try await fixture.client.projectContributors(.claims, owner: stale)
            XCTFail("A different family cannot read the previous owner's claims")
        } catch {}
        let requests = fixture.exchange.requests.filter { $0.url?.path.hasPrefix("/v1/contributor/") == true }
        XCTAssertEqual(requests.count, 3)
        for request in requests {
            let body = FakeIdentityBackend.json(request)
            XCTAssertEqual(request.value(forHTTPHeaderField: "Cache-Control"), "no-store")
            XCTAssertEqual(body["family_id"] as? String, Self.session().familyId)
            XCTAssertNil(body["account_id"])
            XCTAssertNil(body["refresh_token"])
            if request.url?.path == "/v1/contributor/claims" {
                XCTAssertEqual(body["operation_id"] as? String, Self.operationId)
            } else {
                let links = try XCTUnwrap(body["links"] as? [[String: String]])
                XCTAssertEqual(links, [["platform": "github", "handle": "sample-dev"]])
            }
        }
    }

    func testContributorRejectsForeignProofAndUnconfirmedProfileChanges() throws {
        func receipt(id: String, status: String, gist: String) -> Data {
            Data("""
            {"claim_id":"\(id)","github_login":"sample-dev","state":"PENDING","proof_status":"\(status)",
            "gist_id":"\(gist)","created_at":"2026-01-01T10:00:00Z","expires_at":"2026-01-31T10:00:00Z"}
            """.utf8)
        }
        let expected = try ProjectContributorWire.decodeClaim(receipt(id: Self.itemId, status: "UNVERIFIED", gist: "old"))
        let proof = ProjectContributorAction.proof(expected, gist: "abc123")
        let request = try ProjectContributorWire.request(proof, session: Self.session())
        XCTAssertEqual(request.path, "/v1/contributor/claims/\(Self.itemId)/proof")
        for body in [
            receipt(id: Self.foreignId, status: "VERIFIED", gist: "abc123"),
            receipt(id: Self.itemId, status: "VERIFIED", gist: "other"),
            receipt(id: Self.itemId, status: "UNKNOWN", gist: "abc123")
        ] {
            XCTAssertThrowsError(try ProjectContributorWire.reply(SignedHttpResponse(status: 200, body: body), for: proof))
        }
        let valid = receipt(id: Self.itemId, status: "UNVERIFIED", gist: "abc123")
        guard case .changed(let updated) = try ProjectContributorWire.reply(
            SignedHttpResponse(status: 200, body: valid), for: proof
        ) else { return XCTFail("Expected proof status") }
        XCTAssertEqual(updated.proofStatus, "UNVERIFIED")
        XCTAssertTrue(updated.isPending)
        var draft = ProjectProfileDraft()
        draft.displayName = "Example"
        let empty = SignedHttpResponse(status: 200, body: Data(#"{"profile":null,"roles":[]}"#.utf8))
        XCTAssertThrowsError(try ProjectContributorWire.reply(empty, for: .save(draft)))
        draft.isPublic = true
        XCTAssertThrowsError(try ProjectContributorWire.request(.save(draft), session: Self.session()))
    }

    func testContributorQuotaAndOwnerRefusalsStayVisible() async throws {
        for status in [401, 403, 409, 429] {
            let fixture = try harness { _ in .init(status, "{}") }
            let owner = try XCTUnwrap(AccountDataExportScope(
                origin: "https://abastevo.com.br", ownerScope: fixture.scope, sessionFamilyId: Self.session().familyId
            ))
            do {
                _ = try await fixture.client.projectContributors(.profile, owner: owner)
                XCTFail("A refused read cannot open the profile editor")
            } catch SignedTransportError.refused(let received, _, _) {
                XCTAssertEqual(received, status)
            }
            XCTAssertEqual(fixture.exchange.requests.count, 1)
        }
    }

    func testReportDetailsAndReferenceBoundaries() {
        let canonical = CommunitySafetyReference(kind: .forumPost, id: "  \(Self.itemId.uppercased()) ")
        XCTAssertTrue(canonical.isWellFormed)
        XCTAssertEqual(canonical.id, Self.itemId)
        XCTAssertFalse(CommunitySafetyReference(kind: .forumPost, id: "../\(Self.itemId)").isWellFormed)
        XCTAssertNil(CommunitySafetyWire.normalizedUserDetail(" \r\n "))
        XCTAssertEqual(CommunitySafetyWire.normalizedUserDetail(" a\r\nb "), "a\nb")
        XCTAssertTrue(CommunitySafetyWire.userDetailFits(String(repeating: "🚲", count: 200)))
        XCTAssertFalse(CommunitySafetyWire.userDetailFits(String(repeating: "e\u{301}", count: 101)))
        XCTAssertTrue(CommunitySafetyWire.forumDetailFits(String(repeating: "🚲", count: 250)))
        XCTAssertFalse(CommunitySafetyWire.forumDetailFits(String(repeating: "🚲", count: 251)))
        XCTAssertEqual(CommunitySafetyWire.normalizedForumDetail(" a\r\nb "), "a\r\nb")
    }

    func testSignedUserReportReplayAndBlockLifecycle() async throws {
        let row = #"{"block_id":"\#(Self.blockId)","label":"Alias","source_kind":"FORUM_POST","created_at":"2025-11-23T10:00:00Z"}"#
        let item = #"{"content_kind":"FORUM_POST","content_id":"\#(Self.itemId)"}"#
        let foreign = #"{"content_kind":"FORUM_POST","content_id":"\#(Self.foreignId)"}"#
        let fixture = try harness { request in
            switch request.url?.path ?? "" {
            case "/v1/community/user-reports":
                return .init(200, #"{"receipt":{"report_id":"\#(Self.reportId)","reason":"SPAM","created_at":"2025-11-23T10:00:00Z","replayed":true}}"#)
            case "/v1/community/blocks":
                return .init(200, #"{"block":\#(row),"replayed":false}"#)
            case "/v1/community/blocks/list":
                return .init(200, #"{"items":[\#(row)]}"#)
            case "/v1/community/blocks/hidden":
                return .init(200, #"{"hidden":[\#(item),\#(foreign),{"content_kind":"UNKNOWN","content_id":"\#(Self.itemId)"}]}"#)
            case "/v1/community/blocks/\(Self.blockId)/remove":
                return .init(200, #"{"removed":true}"#)
            default:
                return .init(404, "{}")
            }
        }
        let reference = CommunitySafetyReference(kind: .forumPost, id: Self.itemId)
        let receipt = try await fixture.client.reportCommunityUser(reference, reason: .hate, detail: "  line\r\nnext ",
                                                                   operationId: Self.operationId, expectedScope: fixture.scope)
        XCTAssertEqual(receipt.reportId, Self.reportId)
        XCTAssertEqual(receipt.reason, .spam, "a repeat returns the original report reason")
        XCTAssertTrue(receipt.replayed)

        let block = try await fixture.client.blockCommunityUser(reference, operationId: Self.operationId, expectedScope: fixture.scope)
        let blocks = try await fixture.client.listCommunityBlocks(expectedScope: fixture.scope)
        let hidden = try await fixture.client.hiddenCommunityContent([reference, reference], expectedScope: fixture.scope)
        try await fixture.client.removeCommunityBlock(id: Self.blockId, operationId: Self.operationId, expectedScope: fixture.scope)
        XCTAssertEqual(block.user.label, "Alias")
        XCTAssertFalse(block.replayed)
        XCTAssertEqual(blocks, [block.user])
        XCTAssertEqual(hidden, [reference])

        let calls = fixture.calls
        XCTAssertEqual(calls.count, 5)
        for call in calls {
            XCTAssertEqual(call.value(forHTTPHeaderField: "Cache-Control"), "no-store")
            XCTAssertNotNil(call.value(forHTTPHeaderField: "Signature"))
            XCTAssertEqual(FakeIdentityBackend.json(call)["family_id"] as? String, Self.session().familyId)
            XCTAssertNil(FakeIdentityBackend.json(call)["account_id"])
            XCTAssertNil(FakeIdentityBackend.json(call)["operation_id"])
        }
        let posted = FakeIdentityBackend.json(try XCTUnwrap(calls.first))
        XCTAssertEqual(posted["detail"] as? String, "line\nnext")
        XCTAssertEqual(posted["reason"] as? String, "HATE")
        let list = try XCTUnwrap(calls.first(where: { $0.url?.path.hasSuffix("/list") == true }))
        XCTAssertEqual(Set(FakeIdentityBackend.json(list).keys), ["family_id", "access_token"])
        let lookup = try XCTUnwrap(calls.first(where: { $0.url?.path.hasSuffix("/hidden") == true }))
        XCTAssertEqual((FakeIdentityBackend.json(lookup)["items"] as? [[String: String]])?.count, 1)
    }

    func testContentReportsUseDistinctAuthoritiesAndReceipts() async throws {
        let fixture = try harness { request in
            let path = request.url?.path ?? ""
            if path.hasPrefix("/v1/feedback/") { return .init(202, #"{"status":"reported"}"#) }
            let kind = path.hasPrefix("/v1/forum/posts/") ? "FORUM_POST" : "FORUM_COMMENT"
            return .init(200, #"{"receipt":{"report_id":"\#(Self.reportId)","case_id":"\#(Self.caseId)","target_type":"\#(kind)","target_id":"\#(Self.itemId)","reason":"DEFAMATION","status":"OPEN","created_at":"2025-11-23T10:00:00Z","replayed":false}}"#)
        }
        let topic = CommunitySafetyReference(kind: .forumPost, id: Self.itemId)
        let reply = CommunitySafetyReference(kind: .forumComment, id: Self.itemId)
        let station = CommunitySafetyReference(kind: .stationComment, id: Self.itemId)
        let topicReceipt = try await fixture.client.reportForumContent(topic, reason: .defamation, detail: " commentary ",
                                                                      operationId: Self.operationId, expectedScope: fixture.scope)
        let replyReceipt = try await fixture.client.reportForumContent(reply, reason: .defamation, detail: nil,
                                                                      operationId: Self.operationId, expectedScope: fixture.scope)
        try await fixture.client.reportStationComment(station, reason: .offensive, operationId: Self.operationId, expectedScope: fixture.scope)

        XCTAssertEqual(topicReceipt.caseId, Self.caseId)
        XCTAssertEqual(replyReceipt.targetType, "FORUM_COMMENT")
        let calls = fixture.calls
        XCTAssertEqual(calls.map { $0.url?.path }, [
            "/v1/forum/posts/\(Self.itemId)/report",
            "/v1/forum/comments/\(Self.itemId)/report",
            "/v1/feedback/comments/\(Self.itemId)/report",
        ])
        XCTAssertEqual(calls.map { $0.value(forHTTPHeaderField: "Signature") != nil }, [true, true, false])
        let stationCall = try XCTUnwrap(calls.last)
        let stationBody = FakeIdentityBackend.json(stationCall)
        XCTAssertEqual(stationBody["reason"] as? String, "offensive")
        XCTAssertEqual(Set(stationBody.keys), ["reason", "family_id", "access_token"])
    }

    func testRefusalsStayTypedAndExplicitReattemptKeepsIdempotencyKey() async throws {
        let refusals: [(Int, String)] = [
            (400, "safety.bad-request"), (400, "safety.self-target"), (401, "safety.auth-required"),
            (404, "safety.not-found"), (408, "request.timeout"), (409, "safety.block-limit"),
            (429, "safety.rate-limited"), (503, "safety.unavailable"),
        ]
        for (status, code) in refusals {
            let fixture = try harness { _ in
                .init(status, #"{"error":{"code":"\#(code)"}}"#, headers: status == 429 ? ["Retry-After": "52"] : [:])
            }
            let reference = CommunitySafetyReference(kind: .forumPost, id: Self.itemId)
            for _ in 0..<2 {
                do {
                    _ = try await fixture.client.blockCommunityUser(reference, operationId: Self.operationId, expectedScope: fixture.scope)
                    XCTFail("The server refused \(code)")
                } catch {
                    XCTAssertEqual(CommunitySafetyError.from(error),
                                   .refused(status: status, code: code, retryAfterSeconds: status == 429 ? 52 : nil))
                }
            }
            XCTAssertEqual(fixture.calls.count, 2, "The route is attempted once per action")
            XCTAssertEqual(fixture.calls.map { $0.value(forHTTPHeaderField: "Idempotency-Key") },
                           [Self.operationId, Self.operationId])
            XCTAssertEqual(fixture.calls.first?.httpBody, fixture.calls.last?.httpBody)
        }
    }

    func testValidationAndHiddenBatchBoundFailBeforeNetwork() async throws {
        let fixture = try harness { _ in .init(500, "{}") }
        let references = (0...CommunitySafetyWire.maxHiddenBatch).map {
            let tail = String(repeating: "0", count: 12 - String($0).count) + String($0)
            return CommunitySafetyReference(kind: .stationComment, id: "a1000000-0000-4000-8000-\(tail)")
        }
        do {
            _ = try await fixture.client.hiddenCommunityContent(references, expectedScope: fixture.scope)
            XCTFail("A 101-item batch is invalid")
        } catch {
            XCTAssertEqual(CommunitySafetyError.from(error), .invalidTarget)
        }
        do {
            let reference = try XCTUnwrap(references.first)
            _ = try await fixture.client.reportCommunityUser(reference, reason: .other,
                detail: String(repeating: "🚲", count: 201), operationId: Self.operationId, expectedScope: fixture.scope)
            XCTFail("Oversized report detail is invalid")
        } catch {
            XCTAssertEqual(CommunitySafetyError.from(error), .invalidDetail)
        }
        XCTAssertTrue(fixture.exchange.requests.isEmpty)
    }

    func testHiddenFilteringBatchesKeepsLocalBlockAndFailsOpenPerRequest() async throws {
        let references = (0...CommunitySafetyWire.maxHiddenBatch + 1).map {
            let tail = String(repeating: "0", count: 12 - String($0).count) + String($0)
            return CommunitySafetyReference(kind: .stationComment, id: "a1000000-0000-4000-8000-\(tail)")
        }
        let known = try XCTUnwrap(references.first)
        let hiddenOnServer = references[1]
        let fixture = try harness { request in
            let items = FakeIdentityBackend.json(request)["items"] as? [[String: String]]
            if items?.count == CommunitySafetyWire.maxHiddenBatch {
                return .init(200, #"{"hidden":[{"content_kind":"STATION_COMMENT","content_id":"\#(hiddenOnServer.id)"}]}"#)
            }
            return .init(503, #"{"error":{"code":"safety.unavailable"}}"#)
        }
        let result = await fixture.client.resolveHiddenCommunityContent(
            references + [hiddenOnServer], immediatelyHidden: [known], knownBlockCount: 1, expectedScope: fixture.scope
        )
        XCTAssertEqual(result?.hidden, [known, hiddenOnServer])
        XCTAssertEqual(result?.blockCount, 1)
        let batchSizes = fixture.calls.compactMap { request in
            (FakeIdentityBackend.json(request)["items"] as? [[String: String]])?.count
        }
        XCTAssertEqual(batchSizes, [100, 1])
    }

    func testHiddenTimeoutKeepsLocalBlockAndLeavesOtherContentVisible() async throws {
        let fixture = try harness(hiddenDelay: .seconds(1)) { _ in
            .init(200, #"{"hidden":[{"content_kind":"FORUM_COMMENT","content_id":"\#(Self.foreignId)"}]}"#)
        }
        let known = CommunitySafetyReference(kind: .forumComment, id: Self.itemId)
        let wait = CommunitySafetyReference(kind: .forumComment, id: Self.foreignId)
        let result = await fixture.client.resolveHiddenCommunityContent(
            [known, wait], immediatelyHidden: [known], knownBlockCount: 1,
            expectedScope: fixture.scope, budget: .milliseconds(20)
        )
        XCTAssertEqual(result?.hidden, [known])
    }

    func testHiddenFilteringSkipsNetworkForKnownEmptyBlockList() async throws {
        let fixture = try harness { _ in .init(500, "{}") }
        let ref = CommunitySafetyReference(kind: .forumPost, id: Self.itemId)
        let result = await fixture.client.resolveHiddenCommunityContent(
            [ref], immediatelyHidden: [], knownBlockCount: 0, expectedScope: fixture.scope
        )
        XCTAssertEqual(result?.hidden, [])
        XCTAssertEqual(result?.blockCount, 0)
        XCTAssertTrue(fixture.exchange.requests.isEmpty)
    }

    func testWrongFeedbackStatusAndCrossTargetForumReceiptAreRefused() async throws {
        let fixture = try harness { request in
            if request.url?.path.hasPrefix("/v1/feedback/") == true { return .init(200, #"{"status":"reported"}"#) }
            return .init(200, #"{"receipt":{"report_id":"\#(Self.reportId)","case_id":"\#(Self.caseId)","target_type":"FORUM_COMMENT","target_id":"\#(Self.foreignId)","reason":"SPAM","status":"OPEN","created_at":"2025-11-23T10:00:00Z","replayed":false}}"#)
        }
        do {
            try await fixture.client.reportStationComment(CommunitySafetyReference(kind: .stationComment, id: Self.itemId),
                reason: .spam, operationId: Self.operationId, expectedScope: fixture.scope)
            XCTFail("Only the HTTP 202 acknowledgment counts")
        } catch {
            XCTAssertEqual(CommunitySafetyError.from(error), .invalidResponse)
        }
        do {
            _ = try await fixture.client.reportForumContent(CommunitySafetyReference(kind: .forumComment, id: Self.itemId),
                reason: .spam, detail: nil, operationId: Self.operationId, expectedScope: fixture.scope)
            XCTFail("A receipt for another target is not a confirmation")
        } catch {
            XCTAssertEqual(CommunitySafetyError.from(error), .invalidResponse)
        }
    }

    func testOwnerChangeBeforeResponseRefusesAndFreshOriginUsesServerList() async throws {
        let sessions = StaticSessions(session: Self.session())
        let old = try harness(sessions: sessions) { _ in
            sessions.set(Self.session("a0000000-0000-4000-8000-000000000002"))
            return .init(200, "{\"items\":[]}")
        }
        do {
            _ = try await old.client.listCommunityBlocks(expectedScope: old.scope)
            XCTFail("A private result must not survive an account change")
        } catch {
            XCTAssertEqual(old.calls.count, 1)
        }
        let fresh = try harness(sessions: sessions, origin: "https://teste.abastevo.com.br") { _ in .init(200, "{\"items\":[]}") }
        let freshBlocks = try await fresh.client.listCommunityBlocks(expectedScope: fresh.scope)
        XCTAssertTrue(freshBlocks.isEmpty)
        XCTAssertEqual(fresh.calls.first?.url?.host, "teste.abastevo.com.br")
    }
}
