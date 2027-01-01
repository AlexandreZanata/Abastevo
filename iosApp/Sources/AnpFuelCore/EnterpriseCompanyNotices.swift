import Foundation

/// What one notice says. A closed list, plus `other` for a kind that this version of the app does not know yet.
/// The server sends a kind and references, never a sentence, so the app writes the text (B-BR-EMP-844).
public enum EnterpriseNoticeSubject: Equatable, Sendable {
    public enum AdvanceChange: String, Sendable {
        case given = "GIVEN"
        case settlement = "SETTLEMENT"
        case returned = "RETURN"
        case reversal = "REVERSAL"
    }

    public enum Record: String, Sendable {
        case fueling = "FUELING"
        case expense = "EXPENSE"
        case trip = "TRIP"
    }

    /// How many vehicles or services began to need attention (B-BR-EMP-684, BR-MAINT-013, BR-MAINT-009).
    public enum FleetNeed: String, Sendable {
        case tenureEnded = "fleet.tenure.ended"
        case serviceOverdue = "maint.service.overdue"
        case readingMissing = "maint.reading.missing"
    }

    /// Roles a person may pass to another for a limited time.
    static let delegated: Set<String> = ["FLEET_MANAGER", "SUPERVISOR", "FINANCE", "APPROVER"]

    case closure(day: String)
    /// Abastevo suspended the company or ended the suspension (BR-ORG-029).
    case suspension(EnterpriseSuspensionReason, ended: Bool)
    /// Wrong codes ended an invitation that the member sent (BR-IDN-011).
    case invitationLocked
    case reimbursement(reversed: Bool)
    case advance(AdvanceChange)
    case delegation(role: String, ended: Bool)
    /// A record of the member that a reviewer sent back or refused. The reason stays in the record (B-BR-EMP-845).
    case decision(Record, rejected: Bool)
    case findings(Int64)
    case fleet(FleetNeed, Int64)
    case prices(rose: Bool, day: String)
    case other
}

public struct EnterpriseNotice: Equatable, Sendable, Identifiable, CustomStringConvertible {
    public let id: String
    public let subject: EnterpriseNoticeSubject
    public let createdAtMillis: Int64
    public let readAtMillis: Int64?
    public var isUnread: Bool { readAtMillis == nil }
    public var description: String { "EnterpriseNotice(redacted)" }

    public init?(id: String, subject: EnterpriseNoticeSubject, createdAtMillis: Int64, readAtMillis: Int64?) {
        guard EnterpriseValues.isId(id), readAtMillis.map({ $0 >= createdAtMillis }) ?? true else { return nil }
        self.id = id
        self.subject = subject
        self.createdAtMillis = createdAtMillis
        self.readAtMillis = readAtMillis
    }
}

/// Newest first, as the server ordered them.
public struct EnterpriseNoticePage: EnterpriseOwnPage, CustomStringConvertible {
    public let items: [EnterpriseNotice]
    public let next: String?
    public var description: String { "EnterpriseNoticePage(redacted)" }

    public init?(items: [EnterpriseNotice], next: String?) {
        guard Set(items.map(\.id)).count == items.count, next.map({ !$0.isEmpty && !items.isEmpty }) ?? true else { return nil }
        self.items = items
        self.next = next
    }

    /// A repeated notice or cursor refuses the page.
    public func followed(by page: EnterpriseNoticePage) -> EnterpriseNoticePage? {
        guard let next, page.next != next else { return nil }
        return EnterpriseNoticePage(items: items + page.items, next: page.next)
    }

    /// The server confirmed the notice as read; a list of unread notices lets it go.
    func confirming(_ notice: EnterpriseNotice, unreadOnly: Bool) -> EnterpriseNoticePage? {
        guard !notice.isUnread, let index = items.firstIndex(where: { $0.id == notice.id }), items[index].subject == notice.subject,
              items[index].createdAtMillis == notice.createdAtMillis else { return nil }
        var kept = items
        if unreadOnly { kept.remove(at: index) } else { kept[index] = notice }
        // Without items the cursor has nothing to continue; a new consultation starts from the newest again.
        return EnterpriseNoticePage(items: kept, next: kept.isEmpty ? nil : next)
    }
}

/// The notices on the screen. Only the server's own confirmation marks one as read.
public struct EnterpriseNoticeBoard: Equatable, Sendable {
    public typealias List = EnterpriseOwnList<EnterpriseNoticePage>

    public struct Mark: Equatable, Sendable {
        let token: Int
        public let noticeId: String
        public let operationId: String
    }

    public private(set) var list = List()
    /// The server did not confirm this notice as read; asking again repeats the same request.
    public private(set) var unconfirmed: String?
    private var pending: (noticeId: String, operationId: String)?

    public init() {}

    public static func == (left: Self, right: Self) -> Bool {
        left.list == right.list && left.unconfirmed == right.unconfirmed && left.pending?.operationId == right.pending?.operationId
    }

    public mutating func open(online: Bool) -> List.Request? {
        forgetMark()
        return list.open(online: online)
    }

    public mutating func refresh(unreadOnly: Bool) -> List.Request? { list.refresh(filter: unreadOnly) }
    public mutating func more() -> List.Request? { list.more() }

    public mutating func withdraw(_ reason: EnterpriseAccessError? = nil) {
        forgetMark()
        list.withdraw(reason)
    }

    public mutating func settle(_ request: List.Request, _ answer: Result<EnterpriseNoticePage, Error>, nowMillis: Int64) {
        let isCurrent = list.owns(request.token)
        let isShown = list.settle(request, answer, nowMillis: nowMillis)
        // A new list starts without an open mark, and a withdrawn one has nothing left to confirm.
        if isCurrent, (isShown && request.cursor == nil) || list.page == nil { forgetMark() }
    }

    public mutating func markRead(_ noticeId: String) -> Mark? {
        guard list.page?.items.contains(where: { $0.id == noticeId && $0.isUnread }) == true, let token = list.begin() else { return nil }
        let operationId = pending?.noticeId == noticeId ? pending?.operationId : nil
        let mark = Mark(token: token, noticeId: noticeId, operationId: operationId ?? EnterpriseValues.newId())
        pending = (noticeId, mark.operationId)
        return mark
    }

    public mutating func settle(_ mark: Mark, _ answer: Result<EnterpriseNotice, Error>) {
        guard list.owns(mark.token) else { return }
        let failure: EnterpriseAccessError
        switch answer {
        case .success(let notice):
            if notice.id == mark.noticeId, let page = list.page?.confirming(notice, unreadOnly: list.filter) {
                list.finish()
                list.page = page
                return forgetMark()
            }
            failure = .unavailable
        case .failure(let error):
            failure = (error as? EnterpriseAccessError) ?? .unavailable
        }
        list.fail(failure)
        if List.keepsAnswer(failure) { unconfirmed = mark.noticeId } else { forgetMark() }
    }

    private mutating func forgetMark() {
        pending = nil
        unconfirmed = nil
    }
}

/// `/v1/orgs/{org_id}/memberships/{membership_id}/notifications/self/…` (Android `EnterpriseNoticeHttpGateway`).
/// A known kind is read strictly. A kind registered after this version becomes `other`.
public enum EnterpriseNoticeWire {
    static let limit = 20
    private static let itemKeys: Set<String> = ["id", "kind", "template", "params", "link_path", "created_at", "read_at"]

    static func route(_ membershipId: String) -> String { "memberships/\(membershipId)/notifications/self/" }

    static func body(unreadOnly: Bool, cursor: String?) -> [String: Any] {
        var body: [String: Any] = ["limit": limit, "unread_only": unreadOnly]
        if let cursor { body["cursor"] = cursor }
        return body
    }

    static func page(_ json: [String: Any], unreadOnly: Bool) throws -> EnterpriseNoticePage {
        guard Set(json.keys) == ["notices", "next_cursor", "data_mode"] else { throw EnterpriseAccessError.unavailable }
        try EnterpriseOwnWire.mode(json)
        let items = try EnterpriseOwnWire.rows(json, "notices", limit: limit).map(notice)
        let cursor = try EnterpriseOwnWire.text(json, "next_cursor")
        let isCursor = cursor.utf8.count <= 2_048 && cursor.utf8.allSatisfy {
            ($0 >= 0x30 && $0 <= 0x39) || ($0 >= 0x41 && $0 <= 0x5A) || ($0 >= 0x61 && $0 <= 0x7A) || $0 == 0x2D || $0 == 0x5F
        }
        guard isCursor, !unreadOnly || items.allSatisfy(\.isUnread),
              let page = EnterpriseNoticePage(items: items, next: cursor.isEmpty ? nil : cursor) else { throw EnterpriseAccessError.unavailable }
        return page
    }

    static func readReceipt(_ json: [String: Any], noticeId: String, operationId: String) throws -> EnterpriseNotice {
        guard Set(json.keys) == ["notice", "operation_id", "replayed", "data_mode"], let row = json["notice"] as? [String: Any],
              EnterpriseCompanyWire.bool(json["replayed"]) != nil, json["operation_id"] as? String == operationId else {
            throw EnterpriseAccessError.unavailable
        }
        try EnterpriseOwnWire.mode(json)
        let value = try notice(row)
        guard value.id == noticeId, !value.isUnread else { throw EnterpriseAccessError.unavailable }
        return value
    }

    private static func notice(_ row: [String: Any]) throws -> EnterpriseNotice {
        guard Set(row.keys) == itemKeys, let params = row["params"] as? [String: Any] else { throw EnterpriseAccessError.unavailable }
        // A link is only checked. The app never follows it: opening a page needs its own current permission.
        if !(row["link_path"] is NSNull) {
            guard try EnterpriseOwnWire.text(row, "link_path").hasPrefix("/") else { throw EnterpriseAccessError.unavailable }
        }
        let kind = try EnterpriseOwnWire.text(row, "kind")
        let subject = try subject(kind, params)
        let template = try EnterpriseOwnWire.text(row, "template")
        let read: Int64? = row["read_at"] is NSNull ? nil : try EnterpriseOwnWire.instant(row, "read_at")
        guard subject == .other || template == kind,
              let value = EnterpriseNotice(id: try EnterpriseOwnWire.text(row, "id"), subject: subject,
                                           createdAtMillis: try EnterpriseOwnWire.instant(row, "created_at"), readAtMillis: read) else {
            throw EnterpriseAccessError.unavailable
        }
        return value
    }

    private static func subject(_ kind: String, _ params: [String: Any]) throws -> EnterpriseNoticeSubject {
        func only(_ keys: Set<String>) throws {
            guard Set(params.keys) == keys else { throw EnterpriseAccessError.unavailable }
        }
        /// One of two words; anything else refuses the answer.
        func flag(_ key: String, _ no: String, _ yes: String) throws -> Bool {
            let word = try EnterpriseOwnWire.text(params, key)
            guard word == no || word == yes else { throw EnterpriseAccessError.unavailable }
            return word == yes
        }
        func count() throws -> Int64 {
            try only(["count"])
            let raw = try EnterpriseOwnWire.text(params, "count")
            guard raw.utf8.count <= 10, let count = Int64(raw), count > 0, String(count) == raw else { throw EnterpriseAccessError.unavailable }
            return count
        }
        switch kind {
        case "org.lifecycle.closure_requested":
            try only(["closes_on"])
            return .closure(day: try EnterpriseOwnWire.day(params, "closes_on"))
        case "org.lifecycle.suspension_changed":
            try only(["change", "reason"])
            guard let reason = EnterpriseSuspensionReason(rawValue: try EnterpriseOwnWire.text(params, "reason")) else { break }
            return .suspension(reason, ended: try flag("change", "SUSPENDED", "REACTIVATED"))
        case "idn.invitation.locked":
            try only([])
            return .invitationLocked
        case "exp.reimbursement.changed":
            try only(["change"])
            return .reimbursement(reversed: try flag("change", "PAYMENT", "REVERSAL"))
        case "exp.advance.changed":
            try only(["change"])
            guard let change = EnterpriseNoticeSubject.AdvanceChange(rawValue: try EnterpriseOwnWire.text(params, "change")) else { break }
            return .advance(change)
        case "auth.delegation.changed":
            try only(["change", "role"])
            let role = try EnterpriseOwnWire.text(params, "role")
            guard EnterpriseNoticeSubject.delegated.contains(role) else { break }
            return .delegation(role: role, ended: try flag("change", "GIVEN", "ENDED"))
        case "appr.record.decided":
            try only(["record", "outcome"])
            guard let record = EnterpriseNoticeSubject.Record(rawValue: try EnterpriseOwnWire.text(params, "record")) else { break }
            return .decision(record, rejected: try flag("outcome", "RETURNED", "REJECTED"))
        case "find.finding.raised":
            return .findings(try count())
        case "data.watch.changed":
            try only(["change", "source", "survey_end"])
            guard params["source"] as? String == "ANP" else { break }
            return .prices(rose: try flag("change", "DECREASE", "INCREASE"), day: try EnterpriseOwnWire.day(params, "survey_end"))
        default:
            if let need = EnterpriseNoticeSubject.FleetNeed(rawValue: kind) { return .fleet(need, try count()) }
            guard isKind(kind) else { break }
            return .other
        }
        throw EnterpriseAccessError.unavailable
    }

    /// `word.word`, two to six lowercase words that start with a letter.
    private static func isKind(_ kind: String) -> Bool {
        let words = kind.split(separator: ".", omittingEmptySubsequences: false)
        return (2...6).contains(words.count) && words.allSatisfy { word in
            guard let first = word.utf8.first, first >= 0x61, first <= 0x7A else { return false }
            return word.utf8.allSatisfy { ($0 >= 0x61 && $0 <= 0x7A) || ($0 >= 0x30 && $0 <= 0x39) || $0 == 0x5F }
        }
    }
}

public extension EnterpriseCompanyClient {
    /// The notices of this membership only.
    func ownNotices(
        partition: EnterprisePartition, membershipId: String, familyId: String, unreadOnly: Bool, cursor: String?
    ) async throws -> EnterpriseNoticePage {
        guard EnterpriseValues.isId(membershipId) else { throw EnterpriseAccessError.accessDenied }
        let json = try await postForMember(partition, familyId: familyId, route: EnterpriseNoticeWire.route(membershipId) + "list",
                                           body: EnterpriseNoticeWire.body(unreadOnly: unreadOnly, cursor: cursor))
        return try EnterpriseNoticeWire.page(json, unreadOnly: unreadOnly)
    }

    /// The same operation id repeats the same request; the server applies it once.
    func markNoticeRead(
        partition: EnterprisePartition, membershipId: String, familyId: String, noticeId: String, operationId: String
    ) async throws -> EnterpriseNotice {
        guard [membershipId, noticeId, operationId].allSatisfy(EnterpriseValues.isId) else { throw EnterpriseAccessError.accessDenied }
        let json = try await postForMember(partition, familyId: familyId, route: EnterpriseNoticeWire.route(membershipId) + noticeId + "/read",
                                           body: ["schema_version": 1, "operation_id": operationId])
        return try EnterpriseNoticeWire.readReceipt(json, noticeId: noticeId, operationId: operationId)
    }
}
