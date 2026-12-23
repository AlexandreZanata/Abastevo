import Foundation
import XCTest
@testable import AnpFuelCore

final class PersonalInboxTests: XCTestCase {
    private static let family = "11111111-1111-4111-8111-111111111111"
    private static let account = "33333333-3333-4333-8333-333333333333"
    private static let item = "44444444-4444-4444-8444-444444444444"
    private static let topic = "55555555-5555-4555-8555-555555555555"
    private static let operation = "66666666-6666-4666-8666-666666666666"
    private static let origin = "https://abastevo.com.br"
    private static let reply = """
    {"notification_id":"\(item)","kind":"forum.reply","read":false,"created_at":"2026-11-20T11:00:00Z",
    "payload":{"topic_id":"\(topic)","topic_title":"Synthetic topic","comment_id":"\(operation)","author_name":""}}
    """

    func testDeliveryIsBoundedTimedAndIndependentOfReadStatus() throws {
        var state = PersonalInboxState()
        let now: Int64 = 1_800_000_000_000
        XCTAssertTrue(state.reserveRefresh(now: now))
        XCTAssertFalse(state.reserveRefresh(now: now + 10_799_999))
        XCTAssertTrue(state.reserveRefresh(now: now + 10_800_000))
        let notices = (0..<6).map { i in
            PersonalNotice(id: "item-\(i)", content: .reply(topic: Self.topic, title: "Example", author: ""),
                           created: now - Int64(i), read: i == 0)
        }
        let groups = state.pendingBanners(notices, now: now)
        XCTAssertEqual(groups.map(\.count), [1, 1, 1, 2])
        state.covered(groups[0])
        state.covered(groups[3])
        let restored = try JSONDecoder().decode(PersonalInboxState.self, from: JSONEncoder().encode(state))
        XCTAssertEqual(restored.pendingBanners(notices, now: now).flatMap { $0 }.map(\.id), ["item-2", "item-3"])
        XCTAssertFalse(notices[1].read)
    }

    func testUnknownMalformedOrDuplicateItemsCannotBreakAPageOrCreateATarget() throws {
        let malformed = Self.reply.replacingOccurrences(of: Self.topic, with: "https://example.invalid")
        let unknown = Self.reply.replacingOccurrences(of: "forum.reply", with: "other")
        let response = """
        {"items":[\(malformed),\(unknown),null,\(Self.reply),\(Self.reply)],"next_before":"opaque","unread":5}
        """
        let page = try PersonalInboxWire.page(Data(response.utf8))
        XCTAssertEqual(page.items.map(\.id), [Self.item])
        XCTAssertEqual(page.items.first?.content, .reply(topic: Self.topic, title: "Synthetic topic", author: ""))
        XCTAssertEqual(page.next, "opaque")
        XCTAssertEqual(page.unread, 5)
        for bad in [
            response.replacingOccurrences(of: "opaque", with: ""),
            response.replacingOccurrences(of: "opaque", with: String(repeating: "a", count: 513)),
            response.replacingOccurrences(of: "\"unread\":5", with: "\"unread\":-1"),
            #"{"items":[false],"next_before":null}"#,
        ] {
            XCTAssertThrowsError(try PersonalInboxWire.page(Data(bad.utf8)))
        }
    }

    func testContributionDecisionsHaveNoArbitraryTargetOrReasonText() throws {
        for kind in ["validated", "rejected"] {
            let response = """
            {"items":[{"notification_id":"\(Self.item)","kind":"contribution.\(kind)","read":true,
            "created_at":"2026-11-20T11:00:00Z","payload":{"observation_id":"\(Self.operation)",
            "station_id":"\(Self.topic)","station_name":"Example","fuel":"ETHANOL"}}],"next_before":null,"unread":0}
            """
            let page = try PersonalInboxWire.page(Data(response.utf8))
            XCTAssertEqual(page.items.first?.content, .decision(station: "Example", fuel: .ethanol, accepted: kind == "validated"))
            XCTAssertTrue(try XCTUnwrap(page.items.first).read)
        }
    }

    func testFirstWeekIsSilentAndLocalRowsStayBoundedAndSeparate() throws {
        let now: Int64 = 1_800_000_000_000
        var state = PersonalInboxState()
        let first = try XCTUnwrap(AnpSurveyWeekRef(startIso: "2026-11-15", endIso: "2026-11-21"))
        let newest = try XCTUnwrap(AnpSurveyWeekRef(startIso: "2026-11-22", endIso: "2026-11-28"))
        state.recordWeek(first, now: now)
        XCTAssertTrue(state.local.isEmpty)
        state.recordWeek(newest, now: now)
        state.recordWeek(first, now: now)
        state.recordWeek(newest, now: now)
        XCTAssertEqual(state.local.count, 1)
        for n in 1...120 {
            state.recordVehicle(key: "v\(n)", name: "Fixture", price: 5100, now: now + Int64(n))
        }
        XCTAssertEqual(state.local.count, 100)
        state.markLocal(id: nil)
        XCTAssertTrue(state.local.allSatisfy(\.read))
        state.trim(now: now + 31 * 86_400_000)
        XCTAssertTrue(state.local.isEmpty)
    }

    func testCityNoticeKeepsBothSurveysAndOlderNoticesStillOpen() throws {
        let older = try XCTUnwrap(AnpSurveyWeekRef(startIso: "2026-11-15", endIso: "2026-11-21"))
        let newer = try XCTUnwrap(AnpSurveyWeekRef(startIso: "2026-11-22", endIso: "2026-11-28"))
        let city = Municipality(ibgeCode: "5107925", name: "Sorriso", state: .MT)
        func rows(_ week: AnpSurveyWeekRef, _ price: Int64) -> AnpWeekRows {
            AnpWeekRows(week: week, averages: [AnpMunicipalityAverage(
                state: .MT, municipality: "SORRISO", product: .ethanol, stationCount: 5, unit: "R$/l",
                averageMilli: price, minimumMilli: price, maximumMilli: price
            )])
        }
        var state = PersonalInboxState()
        state.recordCity(city, current: rows(newer, 4_100), previous: rows(older, 4_200), now: 1_800_000_000_000)
        let notice = try XCTUnwrap(state.local.first)
        XCTAssertEqual(notice.weeks, PersonalNotice.Weeks(current: newer, previous: older))
        XCTAssertEqual(try JSONDecoder().decode(PersonalNotice.self, from: JSONEncoder().encode(notice)), notice)
        var saved = try XCTUnwrap(JSONSerialization.jsonObject(with: JSONEncoder().encode(notice)) as? [String: Any])
        saved["weeks"] = nil
        let before = try JSONDecoder().decode(PersonalNotice.self, from: JSONSerialization.data(withJSONObject: saved))
        XCTAssertNil(before.weeks)
        XCTAssertEqual(before.content, notice.content)
    }

    func testOnlyFallingPricesAppearInDescendingOrder() {
        let drops = PersonalInboxState.drops(
            current: [.ethanol: 3500, .gasolineRegular: 5000, .dieselS10: 6200, .cng: 3400],
            previous: [.ethanol: 3600, .gasolineRegular: 5400, .dieselS10: 6200]
        )
        XCTAssertEqual(drops.map(\.fuel), [.gasolineRegular, .ethanol])
        XCTAssertEqual(drops.map(\.difference), [400, 100])
    }

    /// Android `MAX_FUELS_IN_BODY`: the same short text in the list and in the system notification.
    func testACityNoticeNamesAtMostThreeFuels() {
        let drops = PersonalInboxState.drops(
            current: [.ethanol: 3500, .gasolineRegular: 5000, .dieselS10: 6000, .cng: 3400],
            previous: [.ethanol: 3600, .gasolineRegular: 5400, .dieselS10: 6300, .cng: 3600]
        )
        XCTAssertEqual(PersonalNotice.shortList(drops) { "\($0.price)" }, "5000, 6000, 3400")
        XCTAssertEqual(PersonalNotice.shortList(Array(drops.prefix(1))) { "\($0.price)" }, "5000")
    }

    func testProtectedCacheNeverCrossesOwnerFamilyOriginOrGuest() throws {
        let directory = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: directory) }
        let store = PersonalInboxStore(directory: directory)
        let first = try XCTUnwrap(AccountDataExportScope(
            origin: Self.origin, ownerScope: "account:first:key", sessionFamilyId: Self.family
        ))
        var state = PersonalInboxState()
        state.cached = try PersonalInboxWire.page(Data("""
        {"items":[\(Self.reply)],"next_before":null,"unread":1}
        """.utf8)).items
        let now = try XCTUnwrap(state.cached.first?.created)
        // Older on-disk inboxes predate reminder settings.
        let old = try JSONEncoder().encode(state)
        XCTAssertNil(try JSONDecoder().decode(PersonalInboxState.self, from: old).reminders)
        state.reminders = DriverReminders()
        state.reminders?.monthly = true
        state.reminders?.watches["item"] = DriverReminders.Watch(station: Self.operation, product: .ethanol, amount: "4,123")
        try store.save(state, origin: Self.origin, scope: first, now: now)
        XCTAssertEqual(try store.load(origin: Self.origin, scope: first, now: now).reminders, state.reminders)
        XCTAssertNil(try store.load(origin: Self.origin, scope: nil, now: now).reminders)
        XCTAssertEqual(try store.load(origin: Self.origin, scope: first, now: now).cached.count, 1)
        XCTAssertTrue(try store.load(origin: Self.origin, scope: nil, now: now).cached.isEmpty)
        for other in [
            AccountDataExportScope(origin: Self.origin, ownerScope: "account:second:key", sessionFamilyId: Self.family),
            AccountDataExportScope(origin: Self.origin, ownerScope: first.ownerScope, sessionFamilyId: Self.operation),
        ] {
            XCTAssertTrue(try store.load(origin: Self.origin, scope: XCTUnwrap(other), now: now).cached.isEmpty)
            XCTAssertNil(try store.load(origin: Self.origin, scope: XCTUnwrap(other), now: now).reminders)
        }
        XCTAssertThrowsError(try store.load(origin: "https://example.invalid", scope: first, now: now))
        store.purgePrivate()
        XCTAssertNil(try store.load(origin: Self.origin, scope: first, now: now).reminders)
        XCTAssertTrue(try store.load(origin: Self.origin, scope: first, now: now).cached.isEmpty)
    }

    private static func session(_ family: String = PersonalInboxTests.family) -> PortableAuth.Session {
        PortableAuth.Session(
            familyId: family, accountId: account, accessToken: "fixture-access", refreshToken: "fixture-refresh",
            accessExpiresAt: 2_000_000_000, absoluteExpiresAt: 2_100_000_000
        )
    }

    private func client(
        sessions: StaticSessions, reply: @escaping @Sendable (URLRequest) -> ScriptedExchange.Reply
    ) throws -> (CommunityWriteClient, ScriptedExchange, AccountDataExportScope) {
        let exchange = ScriptedExchange { FakeIdentityBackend.reply($0, fallback: reply) }
        let transport = SignedRequestTransport(
            origin: Self.origin, signer: try IdentityVectors.signer(),
            identityStore: IosDeviceIdentityKeychainStore(useMemoryOnly: true), exchange: exchange,
            sessions: sessions, nowEpochSeconds: { 1_763_892_000 }
        )
        let scope = try XCTUnwrap(AccountDataExportScope(
            origin: Self.origin, ownerScope: XCTUnwrap(transport.ownerScope()), sessionFamilyId: Self.family
        ))
        return (CommunityWriteClient(transport: transport, exchange: exchange, sessions: sessions, photoBytes: { _ in nil }), exchange, scope)
    }

    func testListUsesSessionAndMarkSignsExactOwnerSelection() async throws {
        let (api, exchange, scope) = try client(sessions: StaticSessions(session: Self.session())) { request in
            request.url?.lastPathComponent == "list" ? .init(200, #"{"items":[],"next_before":null,"unread":0}"#)
                : .init(200, #"{"marked":1}"#)
        }
        _ = try await api.personalInbox(scope: scope, before: "opaque")
        try await api.markPersonalInbox(scope: scope, id: Self.item, operation: Self.operation)
        try await api.markPersonalInbox(scope: scope, id: nil, operation: Self.topic)
        let records = exchange.requests.filter { $0.url?.path.hasPrefix("/v1/notifications/") == true }
        XCTAssertEqual(records.count, 3)
        for (index, request) in records.enumerated() {
            let body = FakeIdentityBackend.json(request)
            XCTAssertNil(request.url?.query)
            XCTAssertEqual(request.httpMethod, "POST")
            XCTAssertEqual(body["family_id"] as? String, Self.family)
            XCTAssertNil(body["refresh_token"])
            XCTAssertNil(body["account_id"])
            XCTAssertEqual(request.value(forHTTPHeaderField: "Cache-Control"), "no-store")
            if index == 0 {
                XCTAssertNil(request.value(forHTTPHeaderField: "Signature"))
                XCTAssertEqual(body["limit"] as? Int, 30)
                XCTAssertEqual(body["before"] as? String, "opaque")
            } else {
                XCTAssertNotNil(request.value(forHTTPHeaderField: "Signature"))
                XCTAssertEqual(request.value(forHTTPHeaderField: "Idempotency-Key"), body["operation_id"] as? String)
                XCTAssertEqual(body["notification_ids"] as? [String], index == 1 ? [Self.item] : nil)
                XCTAssertEqual(body["all"] as? Bool, index == 2 ? true : nil)
            }
        }
    }

    func testNoReceiptForAnotherAccountAndNoPermissionBypass() async throws {
        for status in [200, 401, 503] {
            let (api, _, scope) = try client(sessions: StaticSessions(session: Self.session())) { _ in
                .init(status, #"{"marked":0}"#)
            }
            do {
                try await api.markPersonalInbox(scope: scope, id: Self.item, operation: Self.operation)
                XCTFail("A missing or refused receipt must not mark the item read")
            } catch PersonalInboxError.invalid where status == 200 {
            } catch PersonalInboxError.authRequired where status == 401 {
            } catch PersonalInboxError.unavailable where status == 503 {}
        }
    }

    func testRejectsStaleCursorFamilySwitchAndLocalIdentifierWithoutSendingIt() async throws {
        let sessions = StaticSessions(session: Self.session())
        let (api, exchange, scope) = try client(sessions: sessions) { _ in
            sessions.set(Self.session(Self.operation))
            return .init(200, #"{"items":[],"next_before":null,"unread":0}"#)
        }
        do {
            try await api.markPersonalInbox(scope: scope, id: "local.week", operation: Self.operation)
            XCTFail("Local identifiers must never leave the device")
        } catch {}
        XCTAssertTrue(exchange.requests.isEmpty)
        do {
            _ = try await api.personalInbox(scope: scope, before: nil)
            XCTFail("A changed session must invalidate the response")
        } catch {}
        let (expired, _, owner) = try client(sessions: StaticSessions(session: Self.session())) { _ in .init(400, "{}") }
        do {
            _ = try await expired.personalInbox(scope: owner, before: "expired")
            XCTFail("Unexpected cursor acceptance")
        } catch PersonalInboxError.expiredCursor {}
    }
}
