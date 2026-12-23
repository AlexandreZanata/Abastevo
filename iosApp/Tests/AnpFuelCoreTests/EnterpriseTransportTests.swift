import XCTest
@testable import AnpFuelCore

/// Device submissions use signed operations. Company author lookups and direct expense
/// corrections use the account session, Origin and CSRF without device proof.
final class EnterpriseTransportTests: XCTestCase {
    private let session = PortableAuth.Session(
        familyId: "f0000000-0000-4000-8000-000000000001",
        accountId: "a0000000-0000-4000-8000-000000000001",
        accessToken: "access-token",
        refreshToken: "refresh-token",
        accessExpiresAt: 2_000_000_000,
        absoluteExpiresAt: 2_100_000_000
    )
    private let origin = "https://abastevo.com.br"
    private let org = "7b0e2a54-0000-4000-8000-000000000101"

    private func makeClient(_ exchange: ScriptedExchange, sessions: StaticSessions) throws -> EnterpriseSyncClient {
        let transport = SignedRequestTransport(
            origin: origin,
            signer: try IdentityVectors.signer(),
            identityStore: IosDeviceIdentityKeychainStore(useMemoryOnly: true),
            exchange: exchange,
            sessions: sessions,
            nowEpochSeconds: { 1_763_892_000 }
        )
        return EnterpriseSyncClient(transport: transport, sessions: sessions, uploads: exchange,
                                    newId: { "7b0e2a54-0000-4000-8000-000000000999" })
    }

    private func operation(_ partition: EnterprisePartition) throws -> EnterpriseSealedOperation {
        let envelope = EnterpriseEnvelope(
            partition: partition,
            membershipId: "7b0e2a54-0000-4000-8000-0000000000c9",
            enrollmentId: "7b0e2a54-0000-4000-8000-00000000012d",
            operationId: "7b0e2a54-0000-4000-8000-000000000191",
            declared: EnterpriseTimeDeclaration(occurredAt: "2026-11-15T12:00:00Z", entryZone: "America/Sao_Paulo", deviceOffsetSeconds: -10_800)
        )
        return try EnterpriseOperationBuilder.submitExpense(
            envelope: envelope, expenseId: "7b0e2a54-0000-4000-8000-000000000201", assetId: "7b0e2a54-0000-4000-8000-000000009721",
            category: "TOLL", paidCentavos: 1250, companyCentavos: 1250, payer: .company
        )
    }

    private static func acknowledgement(for request: URLRequest) -> ScriptedExchange.Reply {
        guard let body = FakeIdentityBackend.json(request)["operations"] as? [[String: Any]],
              let first = body.first,
              let id = first["operation_id"] as? String,
              let digest = first["payload_digest"] as? String else {
            return ScriptedExchange.Reply(400, #"{"error":{"code":"MALFORMED"}}"#)
        }
        return ScriptedExchange.Reply(200, #"{"schema_version":1,"acknowledgements":[{"schema_version":1,"operation_id":"\#(id)","payload_digest":"\#(digest)","result":"ACCEPTED","code":null,"entity_revision":1,"received_at":"2026-11-15T12:00:01Z","review_item_id":null,"warnings":[]}]}"#)
    }

    func testOperationsAreDeliveredSignedWithTheAccountProofInTheBody() async throws {
        let path = "/v1/orgs/\(org)/sync/operations"
        let exchange = ScriptedExchange { request in
            FakeIdentityBackend.reply(request) { request in
                request.url?.path == "/v1/orgs/7b0e2a54-0000-4000-8000-000000000101/sync/operations"
                    ? EnterpriseTransportTests.acknowledgement(for: request)
                    : ScriptedExchange.Reply(404, #"{"error":{"code":"NOT_FOUND"}}"#)
            }
        }
        let sessions = StaticSessions(session: session)
        let client = try makeClient(exchange, sessions: sessions)
        let partition = try XCTUnwrap(EnterprisePartition(accountId: session.accountId, origin: origin, organizationId: org))
        let sealed = try operation(partition)

        let acks = try await client.deliver(partition: partition, operations: [sealed])

        XCTAssertEqual(acks.map { $0.result }, [.accepted])
        let delivery = try XCTUnwrap(exchange.requests.last)
        XCTAssertEqual(delivery.url?.path, path)
        XCTAssertEqual(delivery.httpMethod, "POST")
        XCTAssertEqual(delivery.value(forHTTPHeaderField: "Signature-Keyid"), IdentityVectors.fingerprint)
        XCTAssertNotNil(delivery.value(forHTTPHeaderField: "Signature"))
        XCTAssertNotNil(delivery.value(forHTTPHeaderField: "Signature-Nonce"))
        XCTAssertNil(delivery.value(forHTTPHeaderField: "Cookie"))
        XCTAssertNil(delivery.value(forHTTPHeaderField: "X-CSRF"))
        let body = FakeIdentityBackend.json(delivery)
        XCTAssertEqual(body["family_id"] as? String, session.familyId)
        XCTAssertEqual(body["access_token"] as? String, session.accessToken)
        XCTAssertEqual(body["schema_version"] as? Int, 1)
        XCTAssertEqual(exchange.requests.map { $0.url?.path ?? "" }.filter { $0.hasPrefix("/v1/accounts/bindings") }.count, 1)
    }

    func testHeldRecordsAskForTheirDecisionSignedWithoutDeliveringAgain() async throws {
        let home = try XCTUnwrap(EnterprisePartition(accountId: session.accountId, origin: origin, organizationId: org))
        let sealed = try operation(home)
        let device = EnterpriseEnrollment(
            membershipId: "7b0e2a54-0000-4000-8000-0000000000c9", enrollmentId: "7b0e2a54-0000-4000-8000-00000000012d", revision: 1
        )
        let review = "7b0e2a54-0000-4000-8000-0000000001f1"
        let expected = [EnterpriseReviewExpectation(operationId: sealed.operationId, payloadDigest: sealed.payloadDigest, reviewItemId: review)]
        let record = #""operation_id":"\#(sealed.operationId)","payload_digest":"\#(sealed.payloadDigest)""#
        let source = #""owner_account_id":"\#(session.accountId)","api_origin":"\#(origin)","org_id":"\#(org)""#
        let owner = #""membership_id":"\#(device.membershipId)","enrollment_id":"\#(device.enrollmentId)""#
        let decision = #"{"schema_version":1,\#(record),"review_item_id":"\#(review)","resolution_id":"7b0e2a54-0000-4000-8000-0000000001f2","review_revision":2,"outcome":"REFUSED","reason":"Synthetic decision","resolved_at":"2026-11-15T12:30:00Z","entity_revision":null}"#
        for (request, isBound) in [("7b0e2a54-0000-4000-8000-000000000999", true), ("7b0e2a54-0000-4000-8000-000000000998", false)] {
            let answer = #"{"schema_version":1,"request_id":"\#(request)",\#(source),\#(owner),"results":[{\#(record),"resolution":\#(decision)}]}"#
            let exchange = ScriptedExchange { request in
                FakeIdentityBackend.reply(request) { _ in ScriptedExchange.Reply(200, answer) }
            }
            let client = try makeClient(exchange, sessions: StaticSessions(session: session))
            do {
                let answers = try await client.reviewResults(partition: home, enrollment: device, expected: expected)
                XCTAssertTrue(isBound, "an answer to another question decides nothing")
                XCTAssertEqual(answers.map { $0?.outcome }, [.refused])
            } catch let error as EnterpriseSyncError {
                XCTAssertFalse(isBound)
                XCTAssertEqual(error, .invalidResponse)
            }
            let question = try XCTUnwrap(exchange.requests.last)
            XCTAssertEqual(question.url?.path, "/v1/orgs/\(org)/sync/review-results")
            XCTAssertNotNil(question.value(forHTTPHeaderField: "Signature"))
            XCTAssertNil(question.value(forHTTPHeaderField: "Cookie"))
            let body = FakeIdentityBackend.json(question)
            XCTAssertEqual(body["access_token"] as? String, session.accessToken)
            XCTAssertNil(body["operations"])
            let selectors = try XCTUnwrap(body["selectors"] as? [[String: String]])
            XCTAssertEqual(selectors, [["operation_id": sealed.operationId, "payload_digest": sealed.payloadDigest]])
        }
    }

    func testServerRefusalsKeepTheirEnterpriseCode() async throws {
        let exchange = ScriptedExchange { request in
            FakeIdentityBackend.reply(request) { _ in
                ScriptedExchange.Reply(403, #"{"error":{"code":"DEVICE_REVOKED","message":"revoked"}}"#)
            }
        }
        let sessions = StaticSessions(session: session)
        let client = try makeClient(exchange, sessions: sessions)
        let partition = try XCTUnwrap(EnterprisePartition(accountId: session.accountId, origin: origin, organizationId: org))
        do {
            _ = try await client.deliver(partition: partition, operations: [try operation(partition)])
            XCTFail("a refused delivery must throw")
        } catch let error as EnterpriseSyncError {
            XCTAssertEqual(error, .refused(status: 403, code: "DEVICE_REVOKED", retryAfterSeconds: nil))
            XCTAssertEqual(error.accessError, .deviceRevoked)
        }
    }

    func testAnotherAccountsPartitionIsNeverSentWithThisSession() async throws {
        let exchange = ScriptedExchange { _ in ScriptedExchange.Reply(500, "{}") }
        let sessions = StaticSessions(session: session)
        let client = try makeClient(exchange, sessions: sessions)
        let foreign = try XCTUnwrap(EnterprisePartition(accountId: "b0000000-0000-4000-8000-000000000001", origin: origin, organizationId: org))
        do {
            _ = try await client.deliver(partition: foreign, operations: [try operation(foreign)])
            XCTFail("a foreign partition must not be delivered")
        } catch let error as EnterpriseSyncError {
            XCTAssertEqual(error, .signInRequired)
        }
        XCTAssertTrue(exchange.requests.isEmpty)
    }

    func testDeviceIsDiscoveredOrEnrolledBeforeTheContactVerdict() async throws {
        let member = "7b0e2a54-0000-4000-8000-0000000000c9"
        let device = "7b0e2a54-0000-4000-8000-00000000012d"
        let partition = try XCTUnwrap(EnterprisePartition(accountId: session.accountId, origin: origin, organizationId: org))
        let familyId = session.familyId
        let accountId = session.accountId
        let organization = org
        let apiOrigin = origin
        let exchange = ScriptedExchange { request in
            FakeIdentityBackend.reply(request) { request in
                let record = #"{"id":"\#(device)","membership_id":"\#(member)","label":"iOS","state":"ENROLLED","revision":1,"revocation_class":"","enrolled_at":"2026-11-15T12:00:00Z","last_sync_at":null,"revoked_at":null,"data_mode":"SYNTHETIC"}"#
                switch request.url?.path ?? "" {
                case "/v1/orgs/\(organization)/devices/check":
                    return ScriptedExchange.Reply(404, #"{"error":{"code":"NOT_FOUND"}}"#)
                case "/v1/orgs/\(organization)/devices/enroll":
                    return ScriptedExchange.Reply(200, #"{"device":\#(record),"operation_id":"7b0e2a54-0000-4000-8000-000000000999","reason":"","replayed":false,"data_mode":"SYNTHETIC"}"#)
                case "/v1/orgs/\(organization)/devices/contact":
                    return ScriptedExchange.Reply(200, #"{"schema_version":1,"request_id":"7b0e2a54-0000-4000-8000-000000000999","account_id":"\#(accountId)","api_origin":"\#(apiOrigin)","org_id":"\#(organization)","membership_id":"\#(member)","enrollment_id":"\#(device)","family_id":"\#(familyId)","enrollment_revision":"1","server_time":"2026-11-15T12:00:00Z","verdict":"ACTIVE","access_model":"EXISTING_ACCOUNT","offline_validity_seconds":2592000,"managed_unlock_seconds":null}"#)
                default:
                    return ScriptedExchange.Reply(404, "{}")
                }
            }
        }
        let client = try makeClient(exchange, sessions: StaticSessions(session: session))
        let outcome = try await client.confirmDevice(partition: partition, membershipId: member, known: nil)
        XCTAssertEqual(outcome.verdict, .active)
        XCTAssertEqual(outcome.enrollment.enrollmentId, device)
        let paths = exchange.requests.map { $0.url?.path ?? "" }.filter { $0.hasPrefix("/v1/orgs/") }
        XCTAssertEqual(paths, ["/v1/orgs/\(org)/devices/check", "/v1/orgs/\(org)/devices/enroll", "/v1/orgs/\(org)/devices/contact"])
        for request in exchange.requests where (request.url?.path ?? "").hasPrefix("/v1/orgs/") {
            XCTAssertNotNil(request.value(forHTTPHeaderField: "Signature"))
            XCTAssertNil(request.value(forHTTPHeaderField: "Cookie"))
        }
        let enroll = try XCTUnwrap(exchange.requests.first { $0.url?.path == "/v1/orgs/\(org)/devices/enroll" })
        XCTAssertEqual(FakeIdentityBackend.json(enroll)["label"] as? String, "iOS")
    }

    func testOpenTripFieldIsReadSignedAndAnUnlistedTripIsNoError() async throws {
        let member = "7b0e2a54-0000-4000-8000-0000000000c9"
        let device = "7b0e2a54-0000-4000-8000-00000000012d"
        let trip = "7b0e2a54-0000-4000-8000-000000000301"
        let organization = org
        let exchange = ScriptedExchange { request in
            FakeIdentityBackend.reply(request) { request in
                let body = FakeIdentityBackend.json(request)
                guard request.url?.path == "/v1/orgs/\(organization)/sync/reference", body["trip_id"] as? String == trip else {
                    return ScriptedExchange.Reply(404, #"{"error":{"code":"NOT_FOUND"}}"#)
                }
                return ScriptedExchange.Reply(200, #"{"schema_version":1,"request_id":"7b0e2a54-0000-4000-8000-000000000999","membership_id":"\#(member)","enrollment_id":"\#(device)","field":{"trip_id":"\#(trip)","plan":null,"expired":0,"due_soon":0,"nearest_days":null,"open_maintenance":0,"voucher":{"id":"7b0e2a54-0000-4000-8000-000000000302","product":"ETHANOL","unit":"L","max_quantity_milli":40000,"max_centavos":20000,"valid_until":1800000000,"state":"ISSUED"}}}"# + "\n")
            }
        }
        let client = try makeClient(exchange, sessions: StaticSessions(session: session))
        let partition = try XCTUnwrap(EnterprisePartition(accountId: session.accountId, origin: origin, organizationId: org))
        let enrollment = EnterpriseEnrollment(membershipId: member, enrollmentId: device, revision: 1)

        let field = try await client.tripField(partition: partition, enrollment: enrollment, tripId: trip)
        XCTAssertEqual(field?.authorization?.product, "ETHANOL")
        XCTAssertEqual(field?.authorization?.maximumCentavos, 20_000)
        let read = try XCTUnwrap(exchange.requests.last)
        XCTAssertEqual(read.url?.path, "/v1/orgs/\(org)/sync/reference")
        XCTAssertNotNil(read.value(forHTTPHeaderField: "Signature"))
        XCTAssertNil(read.value(forHTTPHeaderField: "Cookie"))
        let body = FakeIdentityBackend.json(read)
        XCTAssertEqual(body["family_id"] as? String, session.familyId)
        XCTAssertTrue(body["cursor"] is NSNull)
        XCTAssertEqual(body["trip_id"] as? String, trip)

        let unlisted = try await client.tripField(partition: partition, enrollment: enrollment,
                                                  tripId: "7b0e2a54-0000-4000-8000-000000000303")
        XCTAssertNil(unlisted, "the server lists no field until the start is received or after the trip closes")
        let foreign = try XCTUnwrap(EnterprisePartition(accountId: "b0000000-0000-4000-8000-000000000001", origin: origin, organizationId: org))
        let before = exchange.requests.count
        do {
            _ = try await client.tripField(partition: foreign, enrollment: enrollment, tripId: trip)
            XCTFail("another account's partition is never read with this session")
        } catch let error as EnterpriseSyncError {
            XCTAssertEqual(error, .signInRequired)
        }
        XCTAssertEqual(exchange.requests.count, before)
    }

    func testMyTrackingPolicyBindsCookieAndRechecksTheFamilyBeforeAndAfterRead() async throws {
        let partition = try XCTUnwrap(EnterprisePartition(accountId: session.accountId, origin: origin, organizationId: org))
        let member = "00000000-0000-4000-8000-000000000110"
        let device = "00000000-0000-4000-8000-000000000111"
        let account = session.accountId
        let next = PortableAuth.Session(familyId: "00000000-0000-4000-8000-000000000112", accountId: account,
                                        accessToken: "", refreshToken: "", accessExpiresAt: 0, absoluteExpiresAt: 0)
        let path = "/v1/orgs/\(org)/tracking/policy/mine"
        let csrf = "abv_company_csrf_" + String(repeating: "e", count: 64)
        let cookie = "__Host-empresas-session=abv_company_" + String(repeating: "d", count: 64)
        let applicationOrigin = origin
        for scenario in ["permitted", "foreign", "loginChanged", "responseChanged", "forbidden", "duplicate"] {
            let source = StaticSessions(session: session)
            let exchange = ScriptedExchange { request in
                if request.url?.path == EnterpriseCompanyWire.loginPath {
                    if scenario == "loginChanged" { source.set(next) }
                    let reply = #"{"account_id":"\#(account)","csrf_token":"\#(csrf)","authenticated_at":"2026-11-15T12:00:00Z","expires_at":"2026-11-15T20:00:00Z"}"#
                    return ScriptedExchange.Reply(200, reply, headers: ["Set-Cookie": cookie + "; Path=/; HttpOnly; Secure; SameSite=Strict"])
                }
                guard request.url?.path == path, request.url?.query == nil,
                      request.httpMethod == "POST", request.httpBody == Data("{}".utf8),
                      request.value(forHTTPHeaderField: "Origin") == applicationOrigin,
                      request.value(forHTTPHeaderField: "Cookie") == cookie,
                      request.value(forHTTPHeaderField: "X-CSRF") == csrf,
                      request.value(forHTTPHeaderField: "Signature") == nil,
                      request.value(forHTTPHeaderField: "Authorization") == nil else { return ScriptedExchange.Reply(400, "{}") }
                if scenario == "responseChanged" { source.set(next) }
                if scenario == "forbidden" { return ScriptedExchange.Reply(403, #"{"error":{"code":"FORBIDDEN"}}"#) }
                let reply = #"{"policy":"OFF","revision":0,"notice_version":null,"notice_in_force_at":null,"data_mode":"SYNTHETIC"}"#
                return ScriptedExchange.Reply(200, scenario == "duplicate" ? "{\"revision\":0," + reply.dropFirst() : reply)
            }
            let site = scenario == "foreign" ? "https://other.example" : origin
            let client = EnterpriseCompanyClient(origin: site, exchange: exchange, sessions: source)
            do {
                let rule = try await client.trackingPolicy(partition: partition, membershipId: member, enrollmentId: device)
                XCTAssertEqual(scenario, "permitted")
                XCTAssertEqual(rule.mode, .off)
                XCTAssertTrue(rule.matches(membershipId: member, enrollmentId: device))
            } catch let error as EnterpriseAccessError {
                switch scenario {
                case "foreign", "forbidden": XCTAssertEqual(error, .accessDenied)
                case "loginChanged", "responseChanged": XCTAssertEqual(error, .stale)
                case "duplicate": XCTAssertEqual(error, .unavailable)
                default: XCTFail("The valid read must be accepted")
                }
            }
            XCTAssertEqual(exchange.requests.count, scenario == "foreign" ? 0 : scenario == "loginChanged" ? 1 : 2)
        }
    }

    func testCompanyChannelUsesTheCookieAndCsrfButNeverDeviceProof() async throws {
        let secret = String(repeating: "d", count: 64)
        let csrf = "abv_company_csrf_" + String(repeating: "e", count: 64)
        let accountId = session.accountId
        let trip = "7b0e2a54-0000-4000-8000-000000009611"
        let reviewPath = "/v1/orgs/\(org)/trips/mine/\(trip)/review/read"
        let fueling = "7b0e2a54-0000-4000-8000-000000009612"
        let fuelingReviewPath = "/v1/orgs/\(org)/fuelings/\(fueling)/mine/read"
        let cookieHeader = "__Host-empresas-session=abv_company_\(secret); Path=/; Expires=Thu, 19 Nov 2026 20:00:00 GMT; HttpOnly; Secure; SameSite=Strict"
        let exchange = ScriptedExchange { request in
            switch request.url?.path ?? "" {
            case EnterpriseCompanyWire.loginPath:
                return ScriptedExchange.Reply(200, #"{"account_id":"\#(accountId)","csrf_token":"\#(csrf)","authenticated_at":"2026-11-15T12:00:00Z","expires_at":"2026-11-15T20:00:00Z"}"#,
                                              headers: ["Set-Cookie": cookieHeader, "Content-Type": "application/json"])
            case reviewPath, fuelingReviewPath:
                let asked = FakeIdentityBackend.json(request)
                let exactBody = request.url?.path == fuelingReviewPath
                    ? asked.count == 1 && asked["include_values"] as? Bool == true : asked.isEmpty
                guard request.httpMethod == "POST", exactBody,
                      request.value(forHTTPHeaderField: "X-CSRF") == csrf,
                      request.value(forHTTPHeaderField: "Cookie") == "__Host-empresas-session=abv_company_\(secret)" else {
                    return ScriptedExchange.Reply(403, "{}")
                }
                if request.url?.path == fuelingReviewPath {
                    guard request.httpBody != nil else { return ScriptedExchange.Reply(400, "{}") }
                    return ScriptedExchange.Reply(200, #"{"fueling_id":"\#(fueling)","state":"APPROVED","revision":1,"sequence":2,"reason":"","recorded_at":"2026-11-15T16:00:00Z","data_mode":"SYNTHETIC","values":{"product":"DIESEL_S10","unit":"L","quantity":"48000","paid_centavos":"31152","fill":"PARTIAL"}}"#)
                }
                return ScriptedExchange.Reply(200, #"{"trip_id":"\#(trip)","review_state":"RETURNED","revision":1,"sequence":3,"reason":"Fixture","recorded_at":"2026-11-15T16:00:00Z","data_mode":"SYNTHETIC"}"#)
            case EnterpriseCompanyWire.contextsListPath:
                guard request.value(forHTTPHeaderField: "X-CSRF") == csrf,
                      request.value(forHTTPHeaderField: "Cookie") == "__Host-empresas-session=abv_company_\(secret)" else {
                    return ScriptedExchange.Reply(401, #"{"error":{"code":"UNAUTHENTICATED"}}"#)
                }
                return ScriptedExchange.Reply(200, #"{"account_id":"\#(accountId)","organizations":[{"id":"7b0e2a54-0000-4000-8000-000000000101","name":"Transportes A","membership_id":"7b0e2a54-0000-4000-8000-0000000000c9","state":"ACTIVE","suspension_reason":null}],"next_after_org_id":"","suspended_memberships":[{"name":"Transportes B"}]}"#)
            default:
                return ScriptedExchange.Reply(404, "{}")
            }
        }
        let client = EnterpriseCompanyClient(origin: origin, exchange: exchange, sessions: StaticSessions(session: session))
        let listed = try await client.listContexts()
        XCTAssertEqual(listed.contexts.map { $0.name }, ["Transportes A"])
        XCTAssertEqual(listed.suspended, ["Transportes B"])
        XCTAssertEqual(exchange.requests.count, 2)
        for request in exchange.requests {
            XCTAssertEqual(request.value(forHTTPHeaderField: "Origin"), origin)
            XCTAssertNil(request.value(forHTTPHeaderField: "Signature"))
            XCTAssertNil(request.value(forHTTPHeaderField: "Authorization"))
        }
        let login = FakeIdentityBackend.json(exchange.requests[0])
        XCTAssertEqual(login["family_id"] as? String, session.familyId)
        XCTAssertNil(exchange.requests[0].value(forHTTPHeaderField: "Cookie"))

        _ = try await client.listContexts()
        XCTAssertEqual(exchange.requests.count, 3, "an open channel is reused")
        let partition = try XCTUnwrap(EnterprisePartition(accountId: accountId, origin: origin, organizationId: org))
        do {
            _ = try await client.tripAuthorReview(partition: partition, tripId: trip, familyId: "stale")
            XCTFail("The login family changed")
        } catch let error as EnterpriseAccessError {
            XCTAssertEqual(error, .accessDenied)
        }
        XCTAssertEqual(exchange.requests.count, 3)
        let decision = try await client.tripAuthorReview(partition: partition, tripId: trip, familyId: session.familyId)
        XCTAssertEqual(decision.state, .returned)
        XCTAssertEqual(decision.sequence, 3)
        let request = try XCTUnwrap(exchange.requests.last)
        XCTAssertEqual(request.url?.path, reviewPath)
        XCTAssertEqual(request.value(forHTTPHeaderField: "Origin"), origin)
        XCTAssertNil(request.value(forHTTPHeaderField: "Signature"))
        XCTAssertNil(request.value(forHTTPHeaderField: "Authorization"))

        let count = exchange.requests.count
        do {
            _ = try await client.fuelingAuthorReview(partition: partition, fuelingId: fueling, familyId: "stale")
            XCTFail("A stale family cannot request the author's company decision")
        } catch let error as EnterpriseAccessError {
            XCTAssertEqual(error, .accessDenied)
        }
        XCTAssertEqual(exchange.requests.count, count)
        let review = try await client.fuelingAuthorReview(partition: partition, fuelingId: fueling, familyId: session.familyId)
        XCTAssertEqual(review.state, .approved)
        XCTAssertEqual(review.sequence, 2)
        XCTAssertEqual(exchange.requests.count, count + 1)
        let lookup = try XCTUnwrap(exchange.requests.last)
        XCTAssertEqual(lookup.url?.path, fuelingReviewPath)
        XCTAssertEqual(lookup.value(forHTTPHeaderField: "Origin"), origin)
        XCTAssertNil(lookup.value(forHTTPHeaderField: "Signature"))
        XCTAssertNil(lookup.value(forHTTPHeaderField: "Authorization"))
    }

    func testExpenseAuthorPostsOnlyTheReturnedSequenceAndExactAmounts() async throws {
        let partition = try XCTUnwrap(EnterprisePartition(accountId: session.accountId, origin: origin, organizationId: org))
        let original = try operation(partition)
        let item = EnterpriseQueueItem(operation: original, kind: .expense, summary: "", createdAtMillis: 1)
        let enrollment = EnterpriseEnrollment(membershipId: "7b0e2a54-0000-4000-8000-0000000000c9",
                                              enrollmentId: "7b0e2a54-0000-4000-8000-00000000012d", revision: 1)
        let fact = try XCTUnwrap(item.expenseFact(partition: partition, enrollment: enrollment))
        let secret = String(repeating: "d", count: 64)
        let csrf = "abv_company_csrf_" + String(repeating: "e", count: 64)
        let base = "/v1/orgs/\(org)/expenses/\(fact.id)/mine"
        let account = session.accountId
        let site = origin
        let exchange = ScriptedExchange { request in
            guard request.httpMethod == "POST", request.value(forHTTPHeaderField: "Origin") == site,
                  request.value(forHTTPHeaderField: "Signature") == nil, request.value(forHTTPHeaderField: "Authorization") == nil else {
                return ScriptedExchange.Reply(403, "{}")
            }
            if request.url?.path == EnterpriseCompanyWire.loginPath {
                let cookie = "__Host-empresas-session=abv_company_\(secret); Path=/; Expires=Thu, 19 Nov 2026 20:00:00 GMT; HttpOnly; Secure; SameSite=Strict"
                return ScriptedExchange.Reply(200, #"{"account_id":"\#(account)","csrf_token":"\#(csrf)","authenticated_at":"2026-11-15T12:00:00Z","expires_at":"2026-11-15T20:00:00Z"}"#,
                                              headers: ["Set-Cookie": cookie, "Content-Type": "application/json"])
            }
            guard request.value(forHTTPHeaderField: "X-CSRF") == csrf,
                  request.value(forHTTPHeaderField: "Cookie") == "__Host-empresas-session=abv_company_\(secret)" else {
                return ScriptedExchange.Reply(403, "{}")
            }
            let body = FakeIdentityBackend.json(request)
            if request.url?.path == base + "/read", body.isEmpty {
                let amounts = #""category":"TOLL","payer":"COMPANY","paid_centavos":"1250","company_centavos":"1250""#
                return ScriptedExchange.Reply(200, #"""
                {"expense_id":"\#(fact.id)","asset_id":"\#(fact.assetId)","reporting_day":"2026-11-15","sequence":3,
                 "revision":1,"state":"RETURNED",\#(amounts),"attachments":[],"history":[
                    {"kind":"SUBMIT","sequence":1,"revision":1,"state":"SUBMITTED","reason":"","recorded_at":"2026-11-15T12:01:00Z",\#(amounts)},
                    {"kind":"OPEN","sequence":2,"revision":1,"state":"IN_REVIEW","reason":"","recorded_at":"2026-11-15T12:02:00Z",\#(amounts)},
                    {"kind":"RETURN","sequence":3,"revision":1,"state":"RETURNED","reason":"Fixture","recorded_at":"2026-11-15T12:03:00Z",\#(amounts)}
                 ]}
                """#)
            }
            guard request.url?.path == base + "/resubmit", body.count == 7,
                  EnterpriseCompanyWire.integer(body["revision"]) == 3, EnterpriseCompanyWire.integer(body["schema_version"]) == 1,
                  body["paid_centavos"] as? String == "1250", body["company_centavos"] as? String == "1000",
                  body["category"] as? String == "PARKING", body["payer"] as? String == "EMPLOYEE",
                  let op = body["operation_id"] as? String, EnterpriseValues.isId(op) else {
                return ScriptedExchange.Reply(400, "{}")
            }
            return ScriptedExchange.Reply(200, #"{"revision":2,"sequence":4,"state":"SUBMITTED","replayed":false}"#)
        }
        let client = EnterpriseCompanyClient(origin: site, exchange: exchange, sessions: StaticSessions(session: session))
        let previous = try await client.expenseAuthorReview(partition: partition, original: fact, familyId: session.familyId)
        let values = try XCTUnwrap(EnterpriseExpenseValues.entry(category: "PARKING", payer: .employee, paid: "12,50", company: "10"))
        let correction = try XCTUnwrap(EnterpriseExpenseCorrection.prepare(previous, values: values, retry: nil))
        do {
            _ = try await client.correctExpense(partition: partition, correction: correction, familyId: "stale")
            XCTFail("An earlier login must never post the correction")
        } catch let error as EnterpriseAccessError {
            XCTAssertEqual(error, .accessDenied)
        }
        XCTAssertEqual(exchange.requests.count, 2)
        let result = try await client.correctExpense(partition: partition, correction: correction, familyId: session.familyId)
        XCTAssertEqual(result.state, .submitted)
        XCTAssertEqual(result.values, values)
        XCTAssertEqual(exchange.requests.count, 3)
    }

    func testCompanyRefusalsAreShownWithoutLocalEffects() async throws {
        let exchange = ScriptedExchange { request in
            if request.url?.path == EnterpriseCompanyWire.loginPath {
                return ScriptedExchange.Reply(401, #"{"error":{"code":"FRESH_AUTH_REQUIRED"}}"#)
            }
            return ScriptedExchange.Reply(500, "{}")
        }
        let client = EnterpriseCompanyClient(origin: origin, exchange: exchange, sessions: StaticSessions(session: session))
        do {
            _ = try await client.previewInvitation(code: "AIN1.7b0e2a54000040008000000000000201.secret")
            XCTFail("the refused login must surface")
        } catch let error as EnterpriseAccessError {
            XCTAssertEqual(error, .freshAuthRequired)
        }
        let signedOut = EnterpriseCompanyClient(origin: origin, exchange: exchange, sessions: StaticSessions(session: nil))
        do {
            _ = try await signedOut.listContexts()
            XCTFail("a signed-out client never calls the server")
        } catch let error as EnterpriseAccessError {
            XCTAssertEqual(error, .signInRequired)
        }
        XCTAssertEqual(exchange.requests.count, 1)
    }
}

/// B-BR-EMP-780, 844: own balances and own notices travel on the company account channel of the exact member.
extension EnterpriseTransportTests {
    private func companyChannel(_ answer: @escaping @Sendable (URLRequest) -> ScriptedExchange.Reply) -> ScriptedExchange {
        let account = "a0000000-0000-4000-8000-000000000001"
        let csrf = "abv_company_csrf_" + String(repeating: "e", count: 64)
        let cookie = "__Host-empresas-session=abv_company_" + String(repeating: "d", count: 64)
        return ScriptedExchange { request in
            guard request.url?.path == EnterpriseCompanyWire.loginPath else {
                guard request.value(forHTTPHeaderField: "X-CSRF") == csrf, request.value(forHTTPHeaderField: "Cookie") == cookie,
                      request.value(forHTTPHeaderField: "Authorization") == nil, request.value(forHTTPHeaderField: "Signature") == nil else {
                    return ScriptedExchange.Reply(400, "{}")
                }
                return answer(request)
            }
            let reply = #"{"account_id":"\#(account)","csrf_token":"\#(csrf)","authenticated_at":"2026-11-15T12:00:00Z","expires_at":"2026-11-15T20:00:00Z"}"#
            return ScriptedExchange.Reply(200, reply, headers: ["Set-Cookie": cookie + "; Path=/; HttpOnly; Secure; SameSite=Strict"])
        }
    }

    private var member: PortableAuth.Session {
        PortableAuth.Session(familyId: "f0000000-0000-4000-8000-000000000001", accountId: "a0000000-0000-4000-8000-000000000001",
                             accessToken: "access-token", refreshToken: "refresh-token", accessExpiresAt: 2_000_000_000, absoluteExpiresAt: 2_100_000_000)
    }

    private func home(account: String? = nil) throws -> EnterprisePartition {
        try XCTUnwrap(EnterprisePartition(accountId: account ?? member.accountId, origin: "https://abastevo.com.br",
                                          organizationId: "7b0e2a54-0000-4000-8000-000000000101"))
    }

    private func refusal(_ work: () async throws -> Void) async -> EnterpriseAccessError? {
        do { try await work() } catch { return error as? EnterpriseAccessError }
        return nil
    }

    func testOwnReimbursementsAskTheMembersOwnRouteWithTheCompanySession() async throws {
        let employee = "7b0e2a54-0000-4000-8000-000000000005"
        let exchange = companyChannel { _ in
            ScriptedExchange.Reply(200, #"{"items":[],"open_records":0,"open_centavos":"0","next_cursor":"","data_mode":"PILOT"}"#)
        }
        let client = EnterpriseCompanyClient(origin: "https://abastevo.com.br", exchange: exchange, sessions: StaticSessions(session: member))
        let page = try await client.ownReimbursements(partition: home(), employeeId: employee, familyId: member.familyId, history: false, cursor: nil)
        XCTAssertTrue(page.items.isEmpty)
        var sent = try XCTUnwrap(exchange.requests.last)
        XCTAssertEqual(sent.url?.path, "/v1/orgs/7b0e2a54-0000-4000-8000-000000000101/reimbursements/mine/list")
        XCTAssertEqual(Set(FakeIdentityBackend.json(sent).keys), ["limit"])
        _ = try await client.ownReimbursements(partition: home(), employeeId: employee, familyId: member.familyId, history: true, cursor: "next-page")
        sent = try XCTUnwrap(exchange.requests.last)
        XCTAssertEqual(FakeIdentityBackend.json(sent)["history"] as? Bool, true)
        XCTAssertEqual(FakeIdentityBackend.json(sent)["cursor"] as? String, "next-page")

        let asked = exchange.requests.count
        let foreign = try home(account: "a0000000-0000-4000-8000-000000000009")
        let denied = await refusal {
            _ = try await client.ownReimbursements(partition: foreign, employeeId: employee, familyId: member.familyId, history: false, cursor: nil)
        }
        XCTAssertEqual(denied, .accessDenied)
        XCTAssertEqual(exchange.requests.count, asked, "Nothing is asked with another account")
    }

    func testOwnNoticesUseTheMembershipRouteAndKeepTheOperationOfAReadMark() async throws {
        let membership = "7b0e2a54-0000-4000-8000-000000000003"
        let notice = "7b0e2a54-0000-4000-8000-000000000040"
        let operation = "7b0e2a54-0000-4000-8000-000000000090"
        let exchange = companyChannel { request in
            guard request.url?.path.hasSuffix("/read") == true else {
                return ScriptedExchange.Reply(200, #"{"notices":[],"next_cursor":"","data_mode":"PILOT"}"#)
            }
            return ScriptedExchange.Reply(200, #"{"notice":{"id":"\#(notice)","kind":"exp.reimbursement.changed","template":"exp.reimbursement.changed","params":{"change":"PAYMENT"},"link_path":null,"created_at":"2026-12-20T12:00:00Z","read_at":"2026-12-20T13:00:00Z"},"operation_id":"\#(operation)","replayed":false,"data_mode":"PILOT"}"#)
        }
        let client = EnterpriseCompanyClient(origin: "https://abastevo.com.br", exchange: exchange, sessions: StaticSessions(session: member))
        _ = try await client.ownNotices(partition: home(), membershipId: membership, familyId: member.familyId, unreadOnly: true, cursor: nil)
        let prefix = "/v1/orgs/7b0e2a54-0000-4000-8000-000000000101/memberships/\(membership)/notifications/self/"
        var sent = try XCTUnwrap(exchange.requests.last)
        XCTAssertEqual(sent.url?.path, prefix + "list")
        XCTAssertEqual(Set(FakeIdentityBackend.json(sent).keys), ["limit", "unread_only"])
        let read = try await client.markNoticeRead(partition: home(), membershipId: membership, familyId: member.familyId,
                                                   noticeId: notice, operationId: operation)
        XCTAssertFalse(read.isUnread)
        sent = try XCTUnwrap(exchange.requests.last)
        XCTAssertEqual(sent.url?.path, prefix + notice + "/read")
        XCTAssertEqual(Set(FakeIdentityBackend.json(sent).keys), ["schema_version", "operation_id"])
    }

    func testAnOwnListIsWithdrawnOnAnyDenialAndWhenTheSessionChangedOnTheWay() async throws {
        let session = member
        let employee = "7b0e2a54-0000-4000-8000-000000000005"
        let next = PortableAuth.Session(familyId: "f0000000-0000-4000-8000-000000000002", accountId: session.accountId, accessToken: "",
                                        refreshToken: "", accessExpiresAt: 0, absoluteExpiresAt: 0)
        let cases: [(status: Int, changes: Bool, expected: EnterpriseAccessError)] = [
            (403, false, .accessDenied), (404, false, .accessDenied), (503, false, .unavailable), (200, true, .stale),
        ]
        for value in cases {
            let source = StaticSessions(session: session)
            let exchange = companyChannel { _ in
                if value.changes { source.set(next) }
                return ScriptedExchange.Reply(value.status, value.status == 200
                    ? #"{"items":[],"open_records":0,"open_centavos":"0","next_cursor":"","data_mode":"PILOT"}"#
                    : #"{"error":{"code":"ENTITLEMENT_REQUIRED"}}"#)
            }
            let client = EnterpriseCompanyClient(origin: "https://abastevo.com.br", exchange: exchange, sessions: source)
            let error = await refusal {
                _ = try await client.ownReimbursements(partition: home(), employeeId: employee, familyId: session.familyId, history: false, cursor: nil)
            }
            XCTAssertEqual(error, value.expected)
        }
    }
}
