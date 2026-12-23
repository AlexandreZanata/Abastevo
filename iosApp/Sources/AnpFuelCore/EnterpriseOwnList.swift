import Foundation

/// One page of the member's own data on the company account channel. Never `Codable`: it lives in memory only.
public protocol EnterpriseOwnPage: Equatable, Sendable {
    /// Continues the list from this answer, if the server has more.
    var next: String? { get }
    /// Nil when the page does not continue this one.
    func followed(by page: Self) -> Self?
}

/// What the screen shows of an own list (Android `OwnReimbursementFlow` and `CompanyNoticeFlow`). Nothing is stored, summed
/// or guessed: the page is the latest answer of the server with the time this device received it.
public struct EnterpriseOwnList<Page: EnterpriseOwnPage>: Equatable, Sendable, CustomStringConvertible {
    public struct Request: Equatable, Sendable {
        let token: Int
        /// The one switch of the list: also the settled costs, or only the new notices.
        public let filter: Bool
        public let cursor: String?
    }

    /// The screen has an owner. Without one only a new opening asks again.
    public private(set) var isOpen = false
    public private(set) var isBusy = false
    public internal(set) var page: Page?
    public private(set) var filter = false
    public private(set) var checkedAtMillis: Int64?
    public private(set) var error: EnterpriseAccessError?
    private var token = 0

    public var description: String { "EnterpriseOwnList(redacted)" }

    public init() {}

    /// Offline it shows nothing; the screen says that the consultation needs a connection.
    public mutating func open(online: Bool) -> Request? {
        withdraw()
        isOpen = true
        return online ? begin(filter: false, cursor: nil) : nil
    }

    public mutating func refresh(filter: Bool) -> Request? { begin(filter: filter, cursor: nil) }

    public mutating func more() -> Request? {
        guard let next = page?.next else { return nil }
        return begin(filter: filter, cursor: next)
    }

    /// The company, account, session or screen is gone. A late answer of the earlier owner is ignored.
    public mutating func withdraw(_ reason: EnterpriseAccessError? = nil) {
        let last = token
        self = Self()
        token = last + 1
        error = reason
    }

    /// True when the answer became the visible list.
    @discardableResult
    public mutating func settle(_ request: Request, _ answer: Result<Page, Error>, nowMillis: Int64) -> Bool {
        guard owns(request.token) else { return false }
        switch answer {
        case .success(let received):
            guard let joined = request.cursor == nil ? received : page?.followed(by: received) else {
                fail(.unavailable)
                return false
            }
            finish()
            page = joined
            filter = request.filter
            checkedAtMillis = nowMillis
            return true
        case .failure(let failure):
            fail((failure as? EnterpriseAccessError) ?? .unavailable)
            return false
        }
    }

    // MARK: - Steps shared with a change of one item

    mutating func begin() -> Int? {
        guard isOpen, !isBusy else { return nil }
        token += 1
        isBusy = true
        error = nil
        return token
    }

    func owns(_ asked: Int) -> Bool { isOpen && isBusy && asked == token }

    mutating func finish() {
        isBusy = false
        error = nil
    }

    /// An outage keeps the earlier answer with its own time. A denial or a lost session withdraws it.
    mutating func fail(_ failure: EnterpriseAccessError) {
        if failure == .stale { return withdraw(failure) }
        isBusy = false
        error = failure
        guard !Self.keepsAnswer(failure) else { return }
        page = nil
        filter = false
        checkedAtMillis = nil
    }

    static func keepsAnswer(_ failure: EnterpriseAccessError) -> Bool {
        failure == .unavailable || failure == .rateLimited || failure == .offline
    }

    private mutating func begin(filter: Bool, cursor: String?) -> Request? {
        begin().map { Request(token: $0, filter: filter, cursor: cursor) }
    }
}

/// Strict readers shared by the own lists. A contradiction refuses the whole answer.
enum EnterpriseOwnWire {
    static func text(_ json: [String: Any], _ key: String) throws -> String {
        guard let value = json[key] as? String else { throw EnterpriseAccessError.unavailable }
        return value
    }

    static func id(_ json: [String: Any], _ key: String) throws -> String {
        let value = try text(json, key)
        guard EnterpriseValues.isId(value) else { throw EnterpriseAccessError.unavailable }
        return value
    }

    static func day(_ json: [String: Any], _ key: String) throws -> String {
        let value = try text(json, key)
        guard isDay(value) else { throw EnterpriseAccessError.unavailable }
        return value
    }

    static func instant(_ json: [String: Any], _ key: String) throws -> Int64 {
        guard let value = EnterpriseValues.parseInstantMillis(try text(json, key)) else { throw EnterpriseAccessError.unavailable }
        return value
    }

    /// A JSON integer, never a text, a decimal or a boolean.
    static func whole(_ json: [String: Any], _ key: String) throws -> Int64 {
        guard let number = json[key] as? NSNumber, !["d", "f"].contains(String(cString: number.objCType)),
              let value = EnterpriseCompanyWire.integer(number) else { throw EnterpriseAccessError.unavailable }
        return value
    }

    static func rows(_ json: [String: Any], _ key: String, limit: Int) throws -> [[String: Any]] {
        guard let rows = json[key] as? [[String: Any]], rows.count <= limit else { throw EnterpriseAccessError.unavailable }
        return rows
    }

    static func mode(_ json: [String: Any]) throws {
        guard EnterpriseDataMode.read(json["data_mode"]) != nil else { throw EnterpriseAccessError.unavailable }
    }

    static func isDay(_ value: String) -> Bool {
        value.utf8.count == 10 && EnterpriseValues.isCanonicalInstant(value + "T00:00:00Z")
    }
}
