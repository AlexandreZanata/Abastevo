import Foundation

/// One approved cost that the member paid: a direct expense, or a fueling with the category `FUEL` (B-BR-EMP-780).
/// The server holds the balance. An answer that contradicts itself is refused and nothing is kept on the device.
public struct EnterpriseReimbursement: Equatable, Sendable, Identifiable, CustomStringConvertible {
    /// Derived from the amount owed and the amount paid. `overpaid` waits for the member to return the excess.
    public enum State: String, Sendable {
        case open = "OPEN"
        case partlyPaid = "PARTIALLY_SETTLED"
        case settled = "SETTLED"
        case overpaid = "OVERPAID"
    }

    public static let fuel = "FUEL"

    public let id: String
    public let category: String
    /// `YYYY-MM-DD` in the company's own calendar.
    public let reportingDay: String
    public let revision: Int64
    /// Exact centavos.
    public let due: Int64
    public let paid: Int64
    public var description: String { "EnterpriseReimbursement(redacted)" }

    public init?(expenseId: String, category: String, reportingDay: String, revision: Int64, due: Int64, paid: Int64) {
        let money = 0...EnterpriseValues.maxCentavos
        guard EnterpriseValues.isId(expenseId), category == Self.fuel || EnterpriseOperationBuilder.expenseCategories.contains(category),
              EnterpriseOwnWire.isDay(reportingDay), revision > 0, money.contains(due), money.contains(paid) else { return nil }
        self.id = expenseId
        self.category = category
        self.reportingDay = reportingDay
        self.revision = revision
        self.due = due
        self.paid = paid
    }

    public var state: State {
        if paid > due { return .overpaid }
        if paid == due { return .settled }
        return paid == 0 ? .open : .partlyPaid
    }

    public var remaining: Int64 { max(0, due - paid) }
    /// What the member has to give back after a paid cost was cancelled.
    public var toReturn: Int64 { max(0, paid - due) }
}

public struct EnterpriseReimbursementPage: EnterpriseOwnPage, CustomStringConvertible {
    public let items: [EnterpriseReimbursement]
    public let openRecords: Int64
    /// What the company still owes over the whole list, not over these items only. It can pass a signed 64-bit number.
    public let openTotal: UInt64
    public let next: String?
    public var description: String { "EnterpriseReimbursementPage(redacted)" }

    public init?(items: [EnterpriseReimbursement], openRecords: Int64, openTotal: UInt64, next: String?) {
        guard openRecords >= 0, Set(items.map(\.id)).count == items.count,
              next.map({ !$0.isEmpty && !items.isEmpty }) ?? true else { return nil }
        self.items = items
        self.openRecords = openRecords
        self.openTotal = openTotal
        self.next = next
    }

    /// The newer totals replace the earlier ones; a repeated cost or cursor refuses the page.
    public func followed(by page: EnterpriseReimbursementPage) -> EnterpriseReimbursementPage? {
        guard let next, page.next != next else { return nil }
        return EnterpriseReimbursementPage(items: items + page.items, openRecords: page.openRecords, openTotal: page.openTotal, next: page.next)
    }
}

/// `POST /v1/orgs/{org_id}/reimbursements/mine/list` (Android `EnterpriseReimbursementHttpGateway`).
public enum EnterpriseReimbursementWire {
    static let limit = 50
    static let route = "reimbursements/mine/list"
    private static let keys: Set<String> = ["items", "open_records", "open_centavos", "next_cursor", "data_mode"]
    private static let itemKeys: Set<String> = [
        "expense_id", "source", "category", "asset_id", "reporting_day", "employee_id", "employee_name", "state", "revision",
        "due_centavos", "paid_centavos", "remaining_centavos",
    ]

    static func body(history: Bool, cursor: String?) -> [String: Any] {
        var body: [String: Any] = ["limit": limit]
        if history { body["history"] = true }
        if let cursor { body["cursor"] = cursor }
        return body
    }

    static func page(_ json: [String: Any], employeeId: String, history: Bool) throws -> EnterpriseReimbursementPage {
        guard Set(json.keys) == keys else { throw EnterpriseAccessError.unavailable }
        // This route does not repeat the company's own mode, so only the vocabulary is checked.
        try EnterpriseOwnWire.mode(json)
        let cursor = try EnterpriseOwnWire.text(json, "next_cursor")
        let items = try EnterpriseOwnWire.rows(json, "items", limit: limit).map { try cost($0, employeeId: employeeId) }
        let total = try EnterpriseOwnWire.text(json, "open_centavos")
        guard cursor.utf8.count <= 2_048, history || !items.contains(where: { $0.state == .settled }),
              total.utf8.count <= 19, let openTotal = UInt64(total), String(openTotal) == total,
              let page = EnterpriseReimbursementPage(items: items, openRecords: try EnterpriseOwnWire.whole(json, "open_records"),
                                                     openTotal: openTotal, next: cursor.isEmpty ? nil : cursor) else {
            throw EnterpriseAccessError.unavailable
        }
        return page
    }

    private static func cost(_ row: [String: Any], employeeId: String) throws -> EnterpriseReimbursement {
        guard Set(row.keys) == itemKeys else { throw EnterpriseAccessError.unavailable }
        guard try EnterpriseOwnWire.id(row, "employee_id") == employeeId else { throw EnterpriseAccessError.accessDenied }
        _ = try EnterpriseOwnWire.id(row, "asset_id")
        guard try EnterpriseOwnWire.text(row, "employee_name").count <= 200,
              let value = EnterpriseReimbursement(
                  expenseId: try EnterpriseOwnWire.text(row, "expense_id"), category: try EnterpriseOwnWire.text(row, "category"),
                  reportingDay: try EnterpriseOwnWire.day(row, "reporting_day"), revision: try EnterpriseOwnWire.whole(row, "revision"),
                  due: try centavos(row, "due_centavos"), paid: try centavos(row, "paid_centavos")
              ) else { throw EnterpriseAccessError.unavailable }
        let source = try EnterpriseOwnWire.text(row, "source")
        // The state and the rest are the server's words for the same two amounts; a contradiction is not an answer.
        guard source == (value.category == EnterpriseReimbursement.fuel ? "FUELING" : "DIRECT"),
              try EnterpriseOwnWire.text(row, "state") == value.state.rawValue,
              try centavos(row, "remaining_centavos") == value.remaining else { throw EnterpriseAccessError.unavailable }
        return value
    }

    private static func centavos(_ row: [String: Any], _ key: String) throws -> Int64 {
        let raw = try EnterpriseOwnWire.text(row, key)
        guard let value = Int64(raw), String(value) == raw, (0...EnterpriseValues.maxCentavos).contains(value) else {
            throw EnterpriseAccessError.unavailable
        }
        return value
    }
}

public extension EnterpriseCompanyClient {
    /// The balances of this member only. The answer is refused whole when one cost names another employee record.
    func ownReimbursements(
        partition: EnterprisePartition, employeeId: String, familyId: String, history: Bool, cursor: String?
    ) async throws -> EnterpriseReimbursementPage {
        guard EnterpriseValues.isId(employeeId) else { throw EnterpriseAccessError.unavailable }
        let json = try await postForMember(partition, familyId: familyId, route: EnterpriseReimbursementWire.route,
                                           body: EnterpriseReimbursementWire.body(history: history, cursor: cursor))
        return try EnterpriseReimbursementWire.page(json, employeeId: employeeId, history: history)
    }
}
