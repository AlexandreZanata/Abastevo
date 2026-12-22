import Foundation
import XCTest
@testable import AnpFuelCore

final class AdRewardTests: XCTestCase {
    private let unit = "ca-app-pub-1234567890123456/1234567891"
    private let ticket = "66666666-6666-4666-8666-66666666666a"
    private let date = "2026-12-20T12:00:00Z"
    private var now: Int64 { LedgerTime.parse(date) ?? 0 }

    private func raw(_ state: String? = nil, reason: String = "ok") -> String {
        let summary = state.map {
            #"{"ticket_id":"\#(ticket)","state":"\#($0)","credited_minutes":\#($0 == "credited" ? 360 : 0)}"#
        } ?? "null"
        return """
        {"enabled":true,"ios_ad_unit":"\(unit)","minutes_per_ad":360,"daily_limit":4,"credited_today":1,"open_tickets":1,
         "can_request":true,"reason":"\(reason)","earned_until":"\(date)","day_resets_at":"\(date)","ticket":\(summary)}
        """
    }

    private func offer(_ state: String? = nil, reason: String = "ok") throws -> AdRewardOffer {
        try AdRewardOffer.decode(Data(raw(state, reason: reason).utf8))
    }

    private func issue() throws -> AdRewardIssue {
        try AdRewardIssue.decode(Data(#"{"ticket_id":"\#(ticket)","expires_at":"2026-12-20T12:30:00Z","offer":\#(raw())}"#.utf8))
    }

    func testConfigurationAndOfferFailClosed() throws {
        let app = unit.replacingOccurrences(of: "/", with: "~")
        XCTAssertNotNil(AdRewardPlacement(app: app, unit: unit))
        XCTAssertNil(AdRewardPlacement(app: app, unit: unit + "\n"))
        XCTAssertNil(AdRewardPlacement(app: app, unit: unit.replacingOccurrences(of: "123456789012", with: "999999999999")))
        XCTAssertNil(AdRewardPlacement(app: unit, unit: unit))
        let server = try offer()
        XCTAssertTrue(server.matches(unit))
        XCTAssertFalse(server.matches(unit + "x"))
        XCTAssertTrue(server.mayRequest)
        XCTAssertEqual(server.remaining, 3)
        XCTAssertFalse(try offer(reason: "future").mayRequest)
        let android = try AdRewardOffer.decode(Data(raw().replacingOccurrences(of: #""ios_ad_unit":"\#(unit)","#, with: "").utf8))
        XCTAssertFalse(android.matches(unit))
        for (from, to) in [("360", "0"), ("360", "1441"), ("360", "360.0"), ("360", "\"360\""), ("true", "1"),
                           ("daily_limit\":4", "daily_limit\":49"), ("open_tickets\":1", "open_tickets\":-1"),
                           (date, "bad"), (ticket, ticket.uppercased()), ("credited_minutes\":0", "credited_minutes\":30")] {
            let data = Data(raw("open").replacingOccurrences(of: from, with: to).utf8)
            XCTAssertThrowsError(try AdRewardOffer.decode(data), from)
        }
        XCTAssertThrowsError(try AdRewardOffer.decode(Data(raw("credited").replacingOccurrences(of: "credited_minutes\":360", with: "credited_minutes\":0").utf8)))
    }

    func testBodyBindsTheSessionAndOnlyOneIdentifier() throws {
        let bytes = try AdRewardRequest.offer(family: "family", access: "access", ticket: ticket)
        let read = try XCTUnwrap(JSONSerialization.jsonObject(with: bytes) as? [String: String])
        XCTAssertEqual(read, ["family_id": "family", "access_token": "access", "ticket_id": ticket])
        let post = try AdRewardRequest.issue(family: "family", access: "access", operation: ticket)
        let issued = try XCTUnwrap(JSONSerialization.jsonObject(with: post) as? [String: String])
        XCTAssertEqual(issued, ["family_id": "family", "access_token": "access", "operation_id": ticket])
        XCTAssertThrowsError(try AdRewardRequest.offer(family: "", access: "token", ticket: ticket))
        XCTAssertThrowsError(try AdRewardRequest.issue(family: "a", access: "token", operation: ticket.uppercased()))
        XCTAssertThrowsError(try AdRewardRequest.offer(family: "a", access: "", ticket: nil))
        XCTAssertThrowsError(try AdRewardRequest.offer(family: "a", access: "t", ticket: "invalid"))
    }

    @MainActor
    func testEarnedHandlerOnlyStartsConfirmationAndCannotReplay() async throws {
        let run = AdRewardFlow()
        let initial = try offer(), issued = try issue(), confirmed = try offer("credited")
        var ids: [String] = []
        var reads = 0, waits = 0, confirming = 0
        for outcome in [AdRewardFlow.Result.confirming, .credited(date)] {
            let result = await run.watch(unit: unit, offer: initial, current: { true },
                read: { id in
                    XCTAssertEqual(id, self.ticket)
                    reads += 1
                    guard reads > 10 else { throw PremiumApiError.unavailable }
                    return confirmed
                }, issue: { id in ids.append(id); return issued },
                play: { id in XCTAssertEqual(id, self.ticket); return .earned },
                confirming: { confirming += 1 }, now: { self.now }, wait: { waits += 1 })
            XCTAssertEqual(result, outcome)
        }
        XCTAssertEqual(waits, 11)
        XCTAssertEqual(reads, 11)
        XCTAssertEqual(confirming, 2)
        XCTAssertEqual(Set(ids).count, 2)
    }

    @MainActor
    func testEarlyCloseReusesOnlyTheSameOpenTicketWithTimeLeft() async throws {
        let run = AdRewardFlow()
        let initial = try offer(), issued = try issue(), open = try offer("open")
        var issues = 0, reads = 0, plays = 0
        for delta: Int64 in [0, 1, 1_500_000] {
            let result = await run.watch(unit: unit, offer: initial, current: { true },
                read: { id in
                    XCTAssertEqual(id, self.ticket)
                    reads += 1
                    return open
                }, issue: { _ in issues += 1; return issued },
                play: { _ in plays += 1; return .closed },
                confirming: { XCTFail() }, now: { self.now + delta }, wait: { XCTFail() })
            XCTAssertEqual(result, .closed)
        }
        XCTAssertEqual(plays, 3)
        XCTAssertEqual(reads, 1)
        XCTAssertEqual(issues, 2)
    }

    @MainActor
    func testSessionChangesAndQuotasNeverShowAnAd() async throws {
        let run = AdRewardFlow()
        let initial = try offer(), issued = try issue(), limit = try offer(reason: "daily-limit")
        var active = true
        let limited = await run.watch(unit: unit, offer: initial, current: { active },
            read: { id in XCTAssertNil(id); return limit }, issue: { _ in throw PremiumApiError.quota },
            play: { _ in XCTFail(); return .earned }, confirming: { XCTFail() })
        XCTAssertEqual(limited, .limit(limit))
        let changed = await run.watch(unit: unit, offer: initial, current: { active },
            read: { _ in XCTFail(); return initial }, issue: { _ in active = false; return issued },
            play: { _ in XCTFail(); return .earned }, confirming: { XCTFail() }, now: { self.now })
        XCTAssertEqual(changed, .discard)
    }

    @MainActor
    func testOnlyMatchingServerTicketCanCreditAndOnlyOneTapRuns() async throws {
        let run = AdRewardFlow()
        let initial = try offer(), issued = try issue(), refused = try offer("refused")
        let wrong = try AdRewardOffer.decode(Data(raw("credited").replacingOccurrences(of: ticket, with: UUID().uuidString.lowercased()).utf8))
        var reads = 0
        let result = await run.watch(unit: unit, offer: initial, current: { true },
            read: { _ in reads += 1; return reads == 1 ? wrong : refused },
            issue: { _ in issued }, play: { _ in
                let second = await run.watch(unit: self.unit, offer: initial, current: { true },
                    read: { _ in XCTFail(); return initial }, issue: { _ in XCTFail(); return issued },
                    play: { _ in XCTFail(); return .earned }, confirming: { XCTFail() })
                XCTAssertEqual(second, .discard)
                return .earned
            }, confirming: {}, now: { self.now }, wait: {})
        XCTAssertEqual(result, .refused)
        XCTAssertEqual(reads, 2)
    }
}

private actor TicketSigner: PremiumRequestSigner {
    let reply: Data
    private(set) var calls = 0
    init(_ reply: Data) { self.reply = reply }
    func premiumSignedPost(
        path: String, body: Data, accountId: String, familyId: String, operationId: String
    ) throws -> Data {
        calls += 1
        XCTAssertEqual(path, "/v1/premium/ad-rewards/tickets")
        XCTAssertEqual(accountId, "owner")
        XCTAssertEqual(familyId, "family")
        XCTAssertEqual(operationId, "66666666-6666-4666-8666-66666666666a")
        XCTAssertEqual(try AdRewardRequest.issue(family: familyId, access: "session", operation: operationId), body)
        return reply
    }
}

extension AdRewardTests {
    func testSignedIssuanceNeverSubstitutesAccountOrSession() async throws {
        let signer = TicketSigner(Data(#"{"ticket_id":"\#(ticket)","expires_at":"2026-12-20T12:30:00Z","offer":\#(raw())}"#.utf8))
        let result = try await AdRewardRequest.signedIssue(owner: "owner", family: "family", access: "session", operation: ticket, signer: signer)
        XCTAssertEqual(result, try issue())
        do {
            _ = try await AdRewardRequest.signedIssue(owner: "", family: "family", access: "session", operation: ticket, signer: signer)
            XCTFail()
        } catch { XCTAssertEqual(error as? PremiumApiError, .authRequired) }
        let count = await signer.calls
        XCTAssertEqual(count, 1)
    }

    @MainActor
    func testNoPlaybackWithoutTimeMatchingPlacementAndAmount() async throws {
        let run = AdRewardFlow()
        let initial = try offer(), issued = try issue()
        for data in [raw().replacingOccurrences(of: unit, with: "wrong"), raw().replacingOccurrences(of: "360", with: "60"), raw()] {
            let result = await run.watch(unit: unit, offer: initial, current: { true }, read: { _ in XCTFail(); return initial },
                issue: { _ in
                    if data == self.raw() { return issued }
                    return try AdRewardIssue.decode(Data(#"{"ticket_id":"\#(self.ticket)","expires_at":"2026-12-20T12:30:00Z","offer":\#(data)}"#.utf8))
                }, play: { _ in XCTFail(); return .earned }, confirming: { XCTFail() },
                now: { data == self.raw() ? issued.expiresAt : self.now })
            XCTAssertEqual(result, .unavailable)
        }
    }
}

extension AdRewardTests {
    func testBlockedPendingPaidAndUnknownAccountsCannotStartPlayback() throws {
        func allowed(_ state: String, _ source: String?, reason: String = "verified") throws -> Bool {
            let tiers = source.map { #"[{"tier":"PRO","source":"\#($0)","valid_until":"\#(date)"}]"# } ?? "[]"
            let grants = state == "ACTIVE" ? #"["vehicles.multiple"]"# : "[]"
            let data = """
            {"policy_version":1,"reason":"\(reason)","state":"\(state)","retained_data_access":true,
            "payments_configured":false,"tiers":\(tiers),"capabilities":\(grants)}
            """
            return try PremiumStoreBilling.decoder().decode(PremiumStatusWire.self, from: Data(data.utf8)).allowsAdOffer
        }
        for state in ["NONE", "EXPIRED", "REVOKED"] {
            XCTAssertTrue(try allowed(state, nil))
            XCTAssertFalse(try allowed(state, nil, reason: "account-inactive"))
        }
        for state in ["PENDING", "HOLD", "PAUSED", "GRACE", "NEW_STATE"] {
            XCTAssertFalse(try allowed(state, nil))
        }
        for source: String? in [nil, "play", "web", "app_store", "admin", "new-source"] {
            XCTAssertFalse(try allowed("ACTIVE", source))
        }
        XCTAssertTrue(try allowed("ACTIVE", "ads"))
        XCTAssertFalse(try allowed("ACTIVE", "ads", reason: "account-inactive"))
    }

    @MainActor
    func testLosingAccountDuringPlaybackOrPollingDiscardsEveryResponse() async throws {
        let initial = try offer(), issued = try issue(), credited = try offer("credited")
        for stage in 0...2 {
            var active = true
            let flow = AdRewardFlow()
            let result = await flow.watch(unit: unit, offer: initial, current: { active },
                read: { _ in active = false; return credited }, issue: { _ in issued },
                play: { _ in if stage == 0 { active = false }; return .earned },
                confirming: { XCTAssertNotEqual(stage, 0) }, now: { self.now },
                wait: { if stage == 1 { active = false } })
            XCTAssertEqual(result, .discard)
            XCTAssertNil(flow.lastOffer)
        }
    }

    @MainActor
    func testDeclinedConsentAndAnExpiredReceiptDoNotCredit() async throws {
        let initial = try offer(), issued = try issue(), expired = try offer("expired")
        let flow = AdRewardFlow()
        var attempts = 0
        for result in [AdRewardFlow.Result.noAd, .refused] {
            let observed = await flow.watch(unit: unit, offer: initial, current: { true },
                read: { _ in expired }, issue: { _ in attempts += 1; return issued },
                play: { _ in result == .noAd ? .unavailable : .earned }, confirming: {}, now: { self.now }, wait: {})
            XCTAssertEqual(observed, result)
        }
        XCTAssertEqual(attempts, 2)
    }
}
