import Foundation

/// Community charging reports (backend EE-12/13/22, B-BR-IOS-EV). Swift port of Android
/// `ChargingObservation`, `ChargingObservationHttpClient`, `ChargingPendingStore` and `ChargingCommunityUseCase`.
/// A report is a dated claim about one place. It carries no position, route or home context.
/// Zero postfix unwrap operators anywhere in this file.
public enum ChargingReportCondition: String, CaseIterable, Codable, Sendable {
    case standard = "STANDARD"
    case offPeak = "OFF_PEAK"
    case peak = "PEAK"
    case member = "MEMBER"
    case unknown = "UNKNOWN"
}

public enum ChargingReportVote: String, Sendable {
    case helpful = "HELPFUL"
    case notHelpful = "NOT_HELPFUL"
}

public enum ChargingReportReason: String, CaseIterable, Sendable {
    case inaccurate = "INACCURATE"
    case spam = "SPAM"
    case privateData = "PRIVATE_DATA"
    case other = "OTHER"
}

public enum ChargingObservedStatus: String, CaseIterable, Codable, Sendable {
    case worked = "WORKED"
    case didNotWork = "DID_NOT_WORK"
    case inUse = "IN_USE"
    case accessRestricted = "ACCESS_RESTRICTED"
}

public enum ChargingObservedScope: String, CaseIterable, Codable, Sendable {
    case site = "SITE"
    case equipment = "EQUIPMENT"
    case connector = "CONNECTOR"
}

/// What somebody saw at one instant. It never says what is available now.
public struct ChargingObservedEvent: Codable, Equatable, Sendable {
    public let event: ChargingObservedStatus
    public let targetScope: ChargingObservedScope
    public let connectionGroupId: String?
    public let observedAt: String

    public init(event: ChargingObservedStatus, targetScope: ChargingObservedScope, connectionGroupId: String?, observedAt: String) {
        self.event = event
        self.targetScope = targetScope
        self.connectionGroupId = connectionGroupId
        self.observedAt = observedAt
    }

    public var observedDate: Date? { AbastevoHttpClient.readIsoDate(observedAt) }

    var isWellFormed: Bool {
        let groupFits = targetScope == .site
            ? connectionGroupId == nil : connectionGroupId.map(ChargingWireRules.isCanonicalId) ?? false
        return groupFits && observedDate != nil
    }

    fileprivate var fields: [String: Any] {
        var fields = ["event": event.rawValue, "target_scope": targetScope.rawValue, "observed_at": observedAt]
        fields["connection_group_id"] = connectionGroupId
        return fields
    }
}

public enum ChargingReportError: String, Error, Codable, Sendable {
    case signedOut
    case conflict
    case refused
    case invalid
    case offline

    public static func from(_ error: Error) -> ChargingReportError {
        switch error {
        case let known as ChargingReportError: return known
        case CommunityWriteError.signInRequired, SignedTransportError.sessionRequired: return .signedOut
        case SignedTransportError.refused(let status, _, _): return refusal(status)
        case is CommunityWriteError, is DecodingError, HttpClientError.invalidJson: return .invalid
        default: return .offline
        }
    }

    private static func refusal(_ status: Int) -> ChargingReportError {
        switch status {
        case 401: return .signedOut
        case 403, 429: return .refused
        case 409: return .conflict
        case 400, 404: return .invalid
        default: return .offline
        }
    }
}

public struct ChargingReportDraft: Codable, Equatable, Sendable {
    public static let maxNoteBytes = 1_024
    static let prices: ClosedRange<Int64> = 1...10_000_000

    public let placeId: String
    public let connector: ChargingConnector
    public let priceMilli: Int64?
    public let condition: ChargingReportCondition
    public let observedDay: String
    public let note: String
    public let event: ChargingObservedEvent?

    /// Refuses what the server would refuse, so a bad report never holds the queue.
    public init(
        placeId: String, connector: ChargingConnector, priceMilli: Int64?, condition: ChargingReportCondition,
        observedDay: String, note: String, event: ChargingObservedEvent?, now: Date = Date()
    ) throws {
        guard ChargingWireRules.isCanonicalId(placeId), connector.acceptsReports,
              priceMilli.map({ Self.prices.contains($0) }) ?? true,
              AnpCalendar.parseIsoDay(observedDay) != nil,
              note.utf8.count <= Self.maxNoteBytes, !ChargingWireRules.hasControl(note) else {
            throw ChargingReportError.invalid
        }
        if let event {
            guard event.isWellFormed, let seen = event.observedDate, seen <= now else { throw ChargingReportError.invalid }
        }
        self.placeId = placeId
        self.connector = connector
        self.priceMilli = priceMilli
        self.condition = condition
        self.observedDay = observedDay
        self.note = note
        self.event = event
    }

    /// Reais per kWh as typed, with a comma or a dot and at most three decimals.
    public static func priceMilli(_ text: String) -> Int64? {
        let parts = text.filter { $0 != " " }.replacingOccurrences(of: ",", with: ".")
            .split(separator: ".", omittingEmptySubsequences: false)
        guard let whole = parts.first, parts.count <= 2, whole.count <= 5, AnpCalendar.isAsciiDigits(whole),
              let units = Int64(whole) else { return nil }
        var milli: Int64 = 0
        if parts.count == 2 {
            let fraction = parts[1]
            guard fraction.count <= 3, AnpCalendar.isAsciiDigits(fraction),
                  let decimals = Int64(fraction.padding(toLength: 3, withPad: "0", startingAt: 0)) else { return nil }
            milli = decimals
        }
        let total = units * 1_000 + milli
        return prices.contains(total) ? total : nil
    }

    fileprivate var fields: [String: Any] {
        var fields: [String: Any] = [
            "place_id": placeId, "connector_code": connector.rawValue, "condition": condition.rawValue,
            "observed_day": observedDay, "note": note,
        ]
        if let priceMilli { fields["price_milli_brl_per_kwh"] = priceMilli }
        if let event { fields["operational"] = event.fields }
        return fields
    }
}

extension ChargingConnector {
    /// The report routes know only the first connector vocabulary (Android `supportsCommunityReport`).
    public var acceptsReports: Bool {
        switch self {
        case .ccs2, .type2, .chademo, .nacs, .unknown: return true
        case .type1, .ccs1, .gbtAc, .gbtDc, .nbr14136, .teslaLegacy: return false
        }
    }
}

/// One published report. Only the owner's read carries the place and revision, and only the public one the votes.
public struct ChargingReport: Decodable, Equatable, Identifiable, Sendable {
    public let id: String
    public let connectorCode: String
    public let condition: ChargingReportCondition
    public let observedDay: String
    public let note: String?
    public let priceMilliBrlPerKwh: Int64?
    public let operational: ChargingObservedEvent?
    public let placeId: String?
    public let revision: Int64?
    public private(set) var helpful: Int64?
    public private(set) var notHelpful: Int64?

    public var connector: ChargingConnector { .wire(connectorCode) }

    public mutating func apply(_ tally: ChargingReportTally) {
        helpful = tally.helpful
        notHelpful = tally.notHelpful
    }

    fileprivate struct Page: Decodable {
        let items: [ChargingReport]
    }

    static func decode(_ data: Data, owned: Bool) throws -> [ChargingReport] {
        let items = try AbastevoHttpClient.publicDecoder().decode(Page.self, from: data).items
        guard items.count <= ChargingWireRules.maxRows, items.allSatisfy({ $0.isWellFormed(owned: owned) }) else {
            throw HttpClientError.invalidJson
        }
        return items
    }

    private func isWellFormed(owned: Bool) -> Bool {
        let counted = owned ? (revision ?? 0) > 0 : (helpful ?? -1) >= 0 && (notHelpful ?? -1) >= 0
        guard counted, ChargingWireRules.isCanonicalId(id), AnpCalendar.parseIsoDay(observedDay) != nil,
              (note ?? "").utf8.count <= ChargingReportDraft.maxNoteBytes else { return false }
        if let price = priceMilliBrlPerKwh, !ChargingReportDraft.prices.contains(price) { return false }
        return operational?.isWellFormed ?? true
    }
}

public struct ChargingReportTally: Decodable, Equatable, Sendable {
    public let observationId: String
    public let helpful: Int64
    public let notHelpful: Int64
}

/// One write kept on the device until the server answers. The id is the idempotency key, so a lost answer repeats
/// the same command instead of creating another report.
public struct ChargingReportCommand: Codable, Equatable, Identifiable, Sendable {
    public enum Change: Codable, Equatable, Sendable {
        case submit(ChargingReportDraft)
        case correct(id: String, revision: Int64, ChargingReportDraft)
        case withdraw(id: String, revision: Int64)
    }

    public let id: String
    public let change: Change
    public internal(set) var lastError: ChargingReportError?

    public init(_ change: Change, id: String = UUID().uuidString.lowercased()) {
        self.id = id
        self.change = change
    }
}

public enum ChargingReportOutcome: Equatable, Sendable {
    case saved
    case queueFull
    case storageFailed
    case failed(ChargingReportError)
}

/// The pending commands of each account and origin, sent one at a time in the order they were made.
/// A refused command stays first until the person resends or discards it, as on Android.
public actor ChargingReportQueue {
    public static let limit = 50
    private let fileUrl: URL
    private var delivery: Task<ChargingReportOutcome, Never>?

    public init(directory: URL = IosLocalStore.defaultDirectory()) {
        fileUrl = directory.appendingPathComponent("charging-reports-v1.json")
    }

    public func pending(_ scope: AccountDataExportScope) -> [ChargingReportCommand] {
        read()[Self.key(scope)] ?? []
    }

    /// Nil when the command is kept; otherwise why it was not.
    public func add(_ change: ChargingReportCommand.Change, scope: AccountDataExportScope) -> ChargingReportOutcome? {
        let commands = pending(scope)
        guard commands.count < Self.limit else { return .queueFull }
        return write(commands + [ChargingReportCommand(change)], scope: scope) ? nil : .storageFailed
    }

    @discardableResult
    public func discard(id: String, scope: AccountDataExportScope) -> Bool {
        write(pending(scope).filter { $0.id != id }, scope: scope)
    }

    /// Sends what is pending. A second call waits for the first one and then looks again.
    public func send(scope: AccountDataExportScope, client: CommunityWriteClient) async -> ChargingReportOutcome {
        while let current = delivery { _ = await current.value }
        let task = Task {
            let outcome = await self.drain(scope: scope, client: client)
            self.delivery = nil
            return outcome
        }
        delivery = task
        return await task.value
    }

    public func purge() {
        try? FileManager.default.removeItem(at: fileUrl)
    }

    private func drain(scope: AccountDataExportScope, client: CommunityWriteClient) async -> ChargingReportOutcome {
        while let command = pending(scope).first {
            do {
                try await client.sendChargingReport(command, scope: scope)
            } catch {
                let failure = ChargingReportError.from(error)
                if failure != .signedOut { mark(command.id, failure, scope: scope) }
                return .failed(failure)
            }
            guard discard(id: command.id, scope: scope) else { return .storageFailed }
        }
        return .saved
    }

    /// The account may have left the device while the command was on its way, so nothing is written back then.
    private func mark(_ id: String, _ failure: ChargingReportError, scope: AccountDataExportScope) {
        var commands = pending(scope)
        guard let index = commands.firstIndex(where: { $0.id == id }) else { return }
        commands[index].lastError = failure
        _ = write(commands, scope: scope)
    }

    private static func key(_ scope: AccountDataExportScope) -> String { scope.origin + "|" + scope.ownerScope }

    private func read() -> [String: [ChargingReportCommand]] {
        guard let data = try? Data(contentsOf: fileUrl) else { return [:] }
        return (try? JSONDecoder().decode([String: [ChargingReportCommand]].self, from: data)) ?? [:]
    }

    private func write(_ commands: [ChargingReportCommand], scope: AccountDataExportScope) -> Bool {
        var all = read()
        let key = Self.key(scope)
        guard !commands.isEmpty || all[key] != nil else { return true }
        all[key] = commands.isEmpty ? nil : commands
        do {
            try FileManager.default.createDirectory(at: fileUrl.deletingLastPathComponent(), withIntermediateDirectories: true)
            try JSONEncoder().encode(all).write(to: fileUrl, options: .atomic)
        } catch {
            return false
        }
        var file = fileUrl
        var values = URLResourceValues()
        values.isExcludedFromBackup = true
        try? file.setResourceValues(values)
        return true
    }
}

extension AbastevoHttpClient {
    /// The published reports about one place, without authors.
    public func chargingReports(placeId: String) async throws -> [ChargingReport] {
        guard ChargingWireRules.isCanonicalId(placeId) else { throw HttpClientError.invalidRequest }
        let data = try await publicRead(
            path: ChargingReportWire.path + "/history",
            query: [URLQueryItem(name: "place_id", value: placeId), URLQueryItem(name: "limit", value: "20")]
        )
        return try ChargingReport.decode(data, owned: false)
    }
}

private enum ChargingReportWire {
    static let path = "/v1/charging/observations"

    struct Created: Decodable { let id: String }
    struct Revised: Decodable { let revision: Int64 }
    struct Flagged: Decodable {
        let observationId: String
        let status: String
    }

    static func decode<T: Decodable>(_ type: T.Type, _ data: Data) throws -> T {
        try AbastevoHttpClient.publicDecoder().decode(type, from: data)
    }
}

extension CommunityWriteClient {
    public func ownChargingReports(placeId: String, scope: AccountDataExportScope) async throws -> [ChargingReport] {
        guard ChargingWireRules.isCanonicalId(placeId) else { throw ChargingReportError.invalid }
        let data = try await chargingRequest("POST", "/mine", scope: scope, fields: ["limit": 20, "place_id": placeId])
        return try ChargingReport.decode(data, owned: true).filter { $0.placeId == placeId }
    }

    func sendChargingReport(_ command: ChargingReportCommand, scope: AccountDataExportScope) async throws {
        switch command.change {
        case .submit(let draft):
            var fields = draft.fields
            fields["id"] = command.id
            let data = try await chargingRequest("POST", "", scope: scope, fields: fields)
            guard try ChargingReportWire.decode(ChargingReportWire.Created.self, data).id == command.id else {
                throw ChargingReportError.invalid
            }
        case .correct(let id, let revision, let draft):
            var fields = draft.fields
            fields["id"] = id
            try await changeChargingReport("PUT", id: id, revision: revision, command: command.id, fields: fields, scope: scope)
        case .withdraw(let id, let revision):
            try await changeChargingReport("DELETE", id: id, revision: revision, command: command.id, fields: [:], scope: scope)
        }
    }

    private func changeChargingReport(
        _ method: String, id: String, revision: Int64, command: String, fields: [String: Any], scope: AccountDataExportScope
    ) async throws {
        guard ChargingWireRules.isCanonicalId(id), revision > 0 else { throw ChargingReportError.invalid }
        var fields = fields
        fields["expected_revision"] = revision
        fields["operation_id"] = command
        let data = try await chargingRequest(method, "/" + id, scope: scope, fields: fields)
        guard try ChargingReportWire.decode(ChargingReportWire.Revised.self, data).revision > revision else {
            throw ChargingReportError.invalid
        }
    }

    public func voteChargingReport(
        id: String, vote: ChargingReportVote, scope: AccountDataExportScope
    ) async throws -> ChargingReportTally {
        guard ChargingWireRules.isCanonicalId(id) else { throw ChargingReportError.invalid }
        let data = try await chargingRequest("POST", "/\(id)/helpfulness", scope: scope, fields: [
            "choice": vote.rawValue, "client_submission_id": UUID().uuidString.lowercased(),
        ])
        let tally = try ChargingReportWire.decode(ChargingReportTally.self, data)
        guard tally.observationId == id, tally.helpful >= 0, tally.notHelpful >= 0 else { throw ChargingReportError.invalid }
        return tally
    }

    public func flagChargingReport(id: String, reason: ChargingReportReason, scope: AccountDataExportScope) async throws {
        guard ChargingWireRules.isCanonicalId(id) else { throw ChargingReportError.invalid }
        let data = try await chargingRequest("POST", "/\(id)/report", scope: scope, fields: ["reason": reason.rawValue, "detail": ""])
        let receipt = try ChargingReportWire.decode(ChargingReportWire.Flagged.self, data)
        guard receipt.observationId == id, receipt.status == "received" else { throw ChargingReportError.invalid }
    }

    private func chargingRequest(
        _ method: String, _ suffix: String, scope: AccountDataExportScope, fields: [String: Any]
    ) async throws -> Data {
        guard scope.origin == transport.origin else { throw SignedTransportError.sessionRequired }
        let session = try await ownerSession(expectedScope: scope.ownerScope, expectedFamilyId: scope.sessionFamilyId)
        var payload = fields
        payload["session"] = ["family_id": session.familyId, "access_token": session.accessToken]
        guard let body = DeviceIdentityWire.encode(payload) else { throw ChargingReportError.invalid }
        return try await transport.plainRequest(
            method: method, path: ChargingReportWire.path + suffix, body: body,
            expectedOwnerScope: scope.ownerScope, expectedSessionFamilyId: scope.sessionFamilyId
        ).body
    }
}
