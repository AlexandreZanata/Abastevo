import Foundation
import CoreFoundation

/// Public, platform-specific IDs. A configuration never authorizes an impression on its own.
public struct AdRewardPlacement: Equatable, Sendable {
    public let unit: String

    public init?(app: String, unit: String) {
        guard app.range(of: #"\Aca-app-pub-[0-9]{16}~[0-9]{10}\z"#, options: .regularExpression) != nil,
              unit.range(of: #"\Aca-app-pub-[0-9]{16}/[0-9]{10}\z"#, options: .regularExpression) != nil,
              app.prefix(27) == unit.prefix(27) else { return nil }
        self.unit = unit
    }
}

public enum AdRewardRequest {
    public static let offerPath = "/v1/premium/ad-rewards/offer"
    public static let issuePath = "/v1/premium/ad-rewards/tickets"

    static func valid(_ id: String) -> Bool {
        UUID(uuidString: id)?.uuidString.lowercased() == id
    }

    public static func offer(family: String, access: String, ticket: String?) throws -> Data {
        try body(family: family, access: access, field: "ticket_id", id: ticket)
    }

    public static func issue(family: String, access: String, operation: String) throws -> Data {
        try body(family: family, access: access, field: "operation_id", id: operation)
    }

    public static func signedIssue(
        owner: String, family: String, access: String, operation: String, signer: PremiumRequestSigner
    ) async throws -> AdRewardIssue {
        guard !owner.isEmpty else { throw PremiumApiError.authRequired }
        let bytes = try issue(family: family, access: access, operation: operation)
        let reply = try await signer.premiumSignedPost(
            path: issuePath, body: bytes, accountId: owner, familyId: family, operationId: operation
        )
        return try AdRewardIssue.decode(reply)
    }

    private static func body(family: String, access: String, field: String, id: String?) throws -> Data {
        guard !family.isEmpty, !access.isEmpty else { throw PremiumApiError.authRequired }
        var fields = ["family_id": family, "access_token": access]
        if let id {
            guard valid(id) else { throw PremiumApiError.invalid }
            fields[field] = id
        }
        return try JSONSerialization.data(withJSONObject: fields, options: [.sortedKeys, .withoutEscapingSlashes])
    }
}

private struct RewardFields {
    let object: [String: Any]

    init(_ value: Any?) throws {
        guard let fields = value as? [String: Any] else { throw PremiumApiError.invalid }
        object = fields
    }

    static func decode(_ data: Data) throws -> Self {
        guard data.count <= 512 * 1024 else { throw PremiumApiError.invalid }
        return try Self(JSONSerialization.jsonObject(with: data))
    }

    func text(_ name: String) throws -> String {
        guard let value = object[name] as? String, (1...64).contains(value.utf8.count) else {
            throw PremiumApiError.invalid
        }
        return value
    }

    func flag(_ name: String) throws -> Bool {
        guard let n = object[name] as? NSNumber, CFGetTypeID(n) == CFBooleanGetTypeID() else {
            throw PremiumApiError.invalid
        }
        return n.boolValue
    }

    func number(_ name: String, _ range: ClosedRange<Int>) throws -> Int {
        guard let n = object[name] as? NSNumber, CFGetTypeID(n) != CFBooleanGetTypeID(),
              !["d", "f"].contains(String(cString: n.objCType)), n == NSNumber(value: n.intValue),
              range.contains(n.intValue) else { throw PremiumApiError.invalid }
        return n.intValue
    }

    func date(_ name: String) throws -> String? {
        guard let raw = object[name], !(raw is NSNull) else { return nil }
        let instant = try text(name)
        guard LedgerTime.parse(instant) != nil else { throw PremiumApiError.invalid }
        return instant
    }

    func ticketID() throws -> String {
        let value = try text("ticket_id")
        guard AdRewardRequest.valid(value) else { throw PremiumApiError.invalid }
        return value
    }
}

public struct AdRewardOffer: Equatable, Sendable {
    public struct Ticket: Equatable, Sendable {
        let id: String
        let state: String
        let creditedMinutes: Int
    }

    private let unit: String?
    public let enabled: Bool
    public let minutes: Int
    public let dailyLimit: Int
    public let creditedToday: Int
    public let openTickets: Int
    public let reason: String
    public let earnedUntil: String?
    public let resetsAt: String?
    public let ticket: Ticket?
    private let canRequest: Bool
    public var remaining: Int { max(0, dailyLimit - creditedToday) }
    public var mayRequest: Bool { enabled && canRequest && reason == "ok" && remaining > 0 }

    public func matches(_ configuredUnit: String) -> Bool {
        enabled && !configuredUnit.isEmpty && unit == configuredUnit
    }

    public static func decode(_ data: Data) throws -> Self { try Self(RewardFields.decode(data)) }

    fileprivate init(_ fields: RewardFields) throws {
        unit = fields.object["ios_ad_unit"] as? String
        enabled = try fields.flag("enabled")
        minutes = try fields.number("minutes_per_ad", (enabled ? 1 : 0)...1440)
        dailyLimit = try fields.number("daily_limit", (enabled ? 1 : 0)...48)
        creditedToday = try fields.number("credited_today", 0...1000)
        openTickets = try fields.number("open_tickets", 0...16)
        reason = try fields.text("reason")
        canRequest = try fields.flag("can_request")
        earnedUntil = try fields.date("earned_until")
        resetsAt = try fields.date("day_resets_at")
        if let raw = fields.object["ticket"], !(raw is NSNull) {
            let child = try RewardFields(raw)
            let state = try child.text("state")
            ticket = try Ticket(id: child.ticketID(), state: state,
                                creditedMinutes: child.number("credited_minutes", state == "credited" ? 1...1440 : 0...0))
        } else {
            ticket = nil
        }
    }
}

public struct AdRewardIssue: Equatable, Sendable {
    let id: String
    let expiresAt: Int64
    let offer: AdRewardOffer

    public static func decode(_ data: Data) throws -> Self {
        let fields = try RewardFields.decode(data)
        guard let expires = try fields.date("expires_at"), let instant = LedgerTime.parse(expires) else {
            throw PremiumApiError.invalid
        }
        return try Self(id: fields.ticketID(), expiresAt: instant, offer: AdRewardOffer(RewardFields(fields.object["offer"])))
    }
}

/// One instance for a single account, family, server and generation. Never persist a ticket across sign-in.
@MainActor
public final class AdRewardFlow {
    public enum Playback: Sendable { case unavailable, closed, earned }
    public enum Result: Equatable, Sendable {
        case discard, unavailable, signIn, closed, noAd, confirming, refused
        case credited(String?)
        case limit(AdRewardOffer)
    }

    private var busy = false
    private var unplayed: AdRewardIssue?
    public private(set) var lastOffer: AdRewardOffer?
    public init() {}

    public func watch(
        unit: String, offer: AdRewardOffer, current: () -> Bool,
        read: (String?) async throws -> AdRewardOffer,
        issue: (String) async throws -> AdRewardIssue,
        play: (String) async -> Playback, confirming: () -> Void,
        now: () -> Int64 = { Int64(Date().timeIntervalSince1970 * 1000) },
        wait: () async throws -> Void = { try await Task.sleep(nanoseconds: 2_000_000_000) }
    ) async -> Result {
        guard !busy, current(), !Task.isCancelled, offer.matches(unit), offer.mayRequest else { return .discard }
        busy = true
        defer { busy = false }
        lastOffer = nil
        var candidate = unplayed
        unplayed = nil
        do {
            if let held = candidate {
                candidate = nil
                if held.expiresAt - 300_000 > now() {
                    let fresh = try await read(held.id)
                    guard current(), !Task.isCancelled else { return .discard }
                    guard fresh.matches(unit) else { return .unavailable }
                    if fresh.ticket?.id == held.id, fresh.ticket?.state == "open", held.expiresAt - 300_000 > now() {
                        candidate = held
                    }
                }
            }
            let ticket: AdRewardIssue
            if let candidate {
                ticket = candidate
            } else {
                do {
                    ticket = try await issue(UUID().uuidString.lowercased())
                } catch PremiumApiError.quota {
                    guard current(), !Task.isCancelled else { return .discard }
                    let fresh = try await read(nil)
                    guard current(), !Task.isCancelled else { return .discard }
                    guard fresh.matches(unit), !fresh.mayRequest else { return .unavailable }
                    lastOffer = fresh
                    return .limit(fresh)
                }
            }
            guard current(), !Task.isCancelled else { return .discard }
            guard ticket.expiresAt > now(), ticket.offer.matches(unit), ticket.offer.minutes == offer.minutes else {
                return .unavailable
            }
            let playback = await play(ticket.id)
            guard current(), !Task.isCancelled else { return .discard }
            switch playback {
            case .unavailable: unplayed = ticket; return .noAd
            case .closed: unplayed = ticket; return .closed
            case .earned: confirming()
            }
            // The SDK is never evidence of a credit. A delayed callback can still arrive after this loop.
            for _ in 0..<10 {
                try await wait()
                guard current(), !Task.isCancelled else { return .discard }
                let fresh: AdRewardOffer
                do {
                    fresh = try await read(ticket.id)
                } catch PremiumApiError.authRequired { throw PremiumApiError.authRequired }
                catch PremiumApiError.denied { throw PremiumApiError.denied }
                catch {
                    guard current(), !Task.isCancelled else { return .discard }
                    continue
                }
                guard current(), !Task.isCancelled else { return .discard }
                guard fresh.matches(unit), let receipt = fresh.ticket, receipt.id == ticket.id else { continue }
                lastOffer = fresh
                switch receipt.state {
                case "credited": return .credited(fresh.earnedUntil)
                case "refused", "expired": return .refused
                default: break
                }
            }
            return .confirming
        } catch {
            guard current(), !Task.isCancelled else { return .discard }
            return (error as? PremiumApiError) == .authRequired ? .signIn : .unavailable
        }
    }
}
