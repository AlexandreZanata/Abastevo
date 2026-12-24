import Foundation

/// Personal notifications (B-BR-NOTIF-01..05), independent of paid alert rules and delivery.
public struct PersonalNotice: Codable, Equatable, Identifiable, Sendable {
    public struct Drop: Codable, Equatable, Sendable {
        public let fuel: FuelProduct
        public let price: Int64
        public let difference: Int64
    }

    public enum Content: Codable, Equatable, Sendable {
        case reply(topic: String, title: String, author: String)
        case decision(station: String, fuel: FuelProduct?, accepted: Bool)
        case week(AnpSurveyWeekRef)
        case city(Municipality, [Drop])
        case vehicle(name: String, price: Int64)
        case weather(WeatherAlert, Municipality)
        /// Prices of one ANP survey within the limits of the driver's radars (B-BR-NOTIF-11).
        case radar(RadarNotice, AnpSurveyWeekRef)
        case communityRadar(RadarNotice)
    }

    /// The two surveys a city notice compares. Notices saved by earlier versions have none.
    public struct Weeks: Codable, Equatable, Sendable {
        public let current: AnpSurveyWeekRef
        public let previous: AnpSurveyWeekRef
    }

    public let id: String
    public let content: Content
    public let created: Int64
    public var read: Bool
    public var weeks: Weeks?

    /// At most three fuels, the largest drops, so that the text also fits a system notification.
    public static func shortList(_ drops: [Drop], fuel: (Drop) -> String) -> String {
        drops.prefix(3).map(fuel).joined(separator: ", ")
    }

    public var local: Bool {
        switch content {
        case .week, .city, .vehicle, .weather, .radar, .communityRadar: return true
        case .reply, .decision: return false
        }
    }

    /// An INMET alert leaves the inbox when it is over (B-BR-NOTIF-10).
    public func visible(now: Int64) -> Bool {
        if case .weather(let alert, _) = content, alert.isOver(now: now) { return false }
        return created >= 0 && created <= now && now - created < 30 * 86_400_000
    }
}

public struct PersonalInboxPage: Sendable {
    public let items: [PersonalNotice]
    public let next: String?
    public let unread: Int
}

public enum PersonalInboxError: Error {
    case invalid, expiredCursor, authRequired, unavailable
}

enum PersonalInboxWire {
    static let pageSize = 30

    private struct Row: Decodable {
        let notificationId: String
        let kind: String
        let createdAt: String
        let read: Bool
        let payload: Payload

        struct Payload: Decodable {
            let topicId, topicTitle, authorName, commentId: String?
            let stationName, fuel, stationId, observationId: String?
        }

        var notice: PersonalNotice? {
            guard PersonalInboxWire.validId(notificationId), let at = LedgerTime.parse(createdAt) else { return nil }
            let content: PersonalNotice.Content
            switch kind {
            case "forum.reply":
                guard let topic = payload.topicId, PersonalInboxWire.validId(topic),
                      let comment = payload.commentId, PersonalInboxWire.validId(comment),
                      let title = payload.topicTitle, !title.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty,
                      PersonalInboxWire.validText(title, max: 160), let author = payload.authorName, PersonalInboxWire.validText(author, max: 80)
                else { return nil }
                content = .reply(topic: topic, title: title, author: author)
            case "contribution.validated", "contribution.rejected":
                guard let observation = payload.observationId, PersonalInboxWire.validId(observation),
                      let stationId = payload.stationId, PersonalInboxWire.validId(stationId),
                      let station = payload.stationName, PersonalInboxWire.validText(station, max: 160),
                      let fuel = payload.fuel, fuel.range(of: #"\A[A-Z][A-Z0-9_]{0,31}\z"#, options: .regularExpression) != nil
                else { return nil }
                content = .decision(station: station, fuel: FuelProduct.fromWireCode(fuel), accepted: kind == "contribution.validated")
            default: return nil
            }
            return PersonalNotice(id: notificationId, content: content, created: at, read: read)
        }
    }

    private struct Item: Decodable {
        let row: Row?
        init(from decoder: Decoder) throws { row = try? Row(from: decoder) }
    }

    private struct Envelope: Decodable {
        let items: [Item]
        let nextBefore: String?
        let unread: Int
    }

    static func validId(_ value: String) -> Bool {
        UUID(uuidString: value)?.uuidString.lowercased() == value
    }

    private static func validText(_ value: String, max: Int) -> Bool {
        value.unicodeScalars.count <= max && value.rangeOfCharacter(from: .controlCharacters) == nil
    }

    static func validCursor(_ value: String) -> Bool {
        !value.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty && value.utf8.count <= 512
    }

    static func page(_ data: Data) throws -> PersonalInboxPage {
        guard data.count <= 256 * 1024,
              let page = try? AbastevoHttpClient.publicDecoder().decode(Envelope.self, from: data),
              page.items.count <= pageSize, page.unread >= 0,
              page.nextBefore.map(validCursor) ?? true else { throw PersonalInboxError.invalid }
        var seen: Set<String> = []
        let items = page.items.compactMap { $0.row?.notice }.filter { seen.insert($0.id).inserted }
        return PersonalInboxPage(items: items, next: page.nextBefore, unread: page.unread)
    }
}

extension CommunityWriteClient {
    public func personalInbox(scope: AccountDataExportScope, before: String?) async throws -> PersonalInboxPage {
        guard before.map(PersonalInboxWire.validCursor) ?? true else { throw PersonalInboxError.invalid }
        var fields: [String: Any] = ["limit": PersonalInboxWire.pageSize]
        if let before { fields["before"] = before }
        let data: Data
        do {
            data = try await personalRequest(scope: scope, fields: fields, operation: nil)
        } catch PersonalInboxError.invalid where before != nil {
            throw PersonalInboxError.expiredCursor
        }
        let page = try PersonalInboxWire.page(data)
        if let before, page.next == before { throw PersonalInboxError.invalid }
        return page
    }

    /// Nil selects all live account notices. No local identifier is ever accepted here.
    public func markPersonalInbox(scope: AccountDataExportScope, id: String?, operation: String) async throws {
        guard PersonalInboxWire.validId(operation) else { throw PersonalInboxError.invalid }
        var fields: [String: Any] = ["operation_id": operation]
        if let id {
            guard PersonalInboxWire.validId(id) else { throw PersonalInboxError.invalid }
            fields["notification_ids"] = [id]
        } else {
            fields["all"] = true
        }
        let data = try await personalRequest(scope: scope, fields: fields, operation: operation)
        struct Receipt: Decodable { let marked: Int }
        guard let receipt = try? JSONDecoder().decode(Receipt.self, from: data),
              receipt.marked > 0, id == nil || receipt.marked == 1 else { throw PersonalInboxError.invalid }
    }

    private func personalRequest(
        scope: AccountDataExportScope, fields: [String: Any], operation: String?
    ) async throws -> Data {
        guard transport.origin == scope.origin else { throw PersonalInboxError.authRequired }
        do {
            let session = try await ownerSession(expectedScope: scope.ownerScope, expectedFamilyId: scope.sessionFamilyId)
            var payload = fields
            payload["family_id"] = session.familyId
            payload["access_token"] = session.accessToken
            let body = try JSONSerialization.data(withJSONObject: payload, options: [.sortedKeys])
            let response: SignedHttpResponse
            if let operation {
                response = try await transport.signedRequest(
                    method: "POST", path: "/v1/notifications/read", body: body, idempotencyKey: operation,
                    expectedOwnerScope: scope.ownerScope, expectedSessionFamilyId: scope.sessionFamilyId
                )
            } else {
                response = try await transport.plainPost(
                    path: "/v1/notifications/list", body: body,
                    expectedOwnerScope: scope.ownerScope, expectedSessionFamilyId: scope.sessionFamilyId
                )
            }
            guard response.status == 200 else { throw PersonalInboxError.invalid }
            return response.body
        } catch SignedTransportError.refused(let status, _, _) {
            switch status {
            case 400: throw PersonalInboxError.invalid
            case 401, 403: throw PersonalInboxError.authRequired
            default: throw PersonalInboxError.unavailable
            }
        }
    }
}

extension AbastevoHttpClient {
    /// Navigation only accepts an exact public topic from the same origin as the inbox.
    public func personalReplyTopic(id: String) async throws -> ForumPublicPost {
        guard PersonalInboxWire.validId(id) else { throw HttpClientError.invalidRequest }
        let data = try await publicRead(path: "/v1/forum/posts/\(id)", preserveHttpErrors: true)
        struct Envelope: Decodable { let post: ForumPublicPost }
        let post = try Self.publicDecoder().decode(Envelope.self, from: data).post
        guard post.id == id, post.kind == .topic else { throw HttpClientError.invalidJson }
        return post
    }
}

/// Persist only bounded display fields. The cursor, credentials and unfiltered wire payloads stay out of storage.
public struct PersonalInboxState: Codable, Sendable {
    public var reminders: DriverReminders?
    public var cached: [PersonalNotice] = []
    public private(set) var local: [PersonalNotice] = []
    private var latestEnd: String?
    private var shown: [String]?
    private var lastRefresh: Int64?

    public mutating func reserveRefresh(now: Int64) -> Bool {
        guard now >= 0 else { return false }
        if let lastRefresh, lastRefresh >= 0, lastRefresh <= now, now - lastRefresh < 10_800_000 { return false }
        lastRefresh = now
        return true
    }

    public func pendingBanners(_ firstPage: [PersonalNotice], now: Int64) -> [[PersonalNotice]] {
        let previous = Set(shown ?? [])
        let fresh = Self.merge(firstPage, now: now).filter { !$0.read && !$0.local && !previous.contains($0.id) }
        var groups = fresh.prefix(3).map { [$0] }
        if fresh.count > 3 { groups.append(Array(fresh.dropFirst(3))) }
        return groups
    }

    public mutating func covered(_ group: [PersonalNotice]) {
        let ids = group.filter { !$0.local }.map(\.id)
        shown = Array(((shown ?? []).filter { !ids.contains($0) } + ids).suffix(200))
    }

    public init() {}

    public static func merge(_ items: [PersonalNotice], now: Int64) -> [PersonalNotice] {
        var seen: Set<String> = []
        return items.filter { $0.visible(now: now) && seen.insert($0.id).inserted }
            .sorted { $0.created == $1.created ? $0.id < $1.id : $0.created > $1.created }
    }

    mutating func trim(now: Int64) {
        cached = Array(Self.merge(cached.filter { !$0.local && PersonalInboxWire.validId($0.id) }, now: now)
            .prefix(PersonalInboxWire.pageSize))
        local = Array(Self.merge(local.filter { $0.local && $0.id.hasPrefix("local.") }, now: now).prefix(100))
    }

    public mutating func markLocal(id: String?) {
        for index in local.indices where id == nil || local[index].id == id { local[index].read = true }
    }

    private mutating func add(
        _ key: String, _ content: PersonalNotice.Content, weeks: PersonalNotice.Weeks? = nil, now: Int64
    ) {
        guard !local.contains(where: { $0.id == key }) else { return }
        local.append(PersonalNotice(id: key, content: content, created: now, read: false, weeks: weeks))
        trim(now: now)
    }

    public mutating func recordWeek(_ week: AnpSurveyWeekRef, now: Int64) {
        if let latestEnd, latestEnd >= week.endIso { return }
        if latestEnd != nil { add("local.week:\(week.endIso)", .week(week), now: now) }
        latestEnd = week.endIso
    }

    static func drops(current: [FuelProduct: Int64], previous: [FuelProduct: Int64]) -> [PersonalNotice.Drop] {
        current.compactMap { (fuel, price) -> PersonalNotice.Drop? in
            guard let old = previous[fuel], price > 0, price < old else { return nil }
            return PersonalNotice.Drop(fuel: fuel, price: price, difference: old - price)
        }.sorted {
            if $0.difference != $1.difference { return $0.difference > $1.difference }
            return AnpOfficialRules.productOrder($0.fuel) < AnpOfficialRules.productOrder($1.fuel)
        }
    }

    public mutating func recordCity(
        _ city: Municipality, current: AnpWeekRows, previous: AnpWeekRows, now: Int64
    ) {
        guard current.week > previous.week else { return }
        func prices(_ rows: AnpWeekRows) -> [FuelProduct: Int64] {
            var values: [FuelProduct: Int64] = [:]
            for item in AnpOfficialRules.cityAverages(rows.averages, city: city) where values[item.product] == nil {
                values[item.product] = item.averageMilli
            }
            return values
        }
        let drops = Self.drops(current: prices(current), previous: prices(previous))
        if !drops.isEmpty {
            add(
                "local.city:\(city.ibgeCode):\(current.week.endIso)", .city(city, drops),
                weeks: PersonalNotice.Weeks(current: current.week, previous: previous.week), now: now
            )
        }
    }

    public mutating func recordVehicle(key: String, name: String, price: Int64, now: Int64) {
        guard price > 0 else { return }
        add("local.vehicle:\(key)", .vehicle(name: name, price: price), now: now)
    }

    public static func weatherNoticeId(_ alert: String) -> String { "local.weather:\(alert)" }

    /// INMET may extend or correct an alert: its notice follows without becoming new again.
    public mutating func recordWeather(_ alerts: [WeatherAlert], city: Municipality, now: Int64) {
        var told: Set<String> = []
        for index in local.indices {
            guard case .weather(let old, let place) = local[index].content else { continue }
            told.insert(old.id)
            guard let latest = alerts.first(where: { $0.id == old.id }), latest != old, !latest.isOver(now: now) else { continue }
            local[index] = PersonalNotice(
                id: local[index].id, content: .weather(latest, place), created: local[index].created, read: local[index].read
            )
        }
        let fresh = WeatherAlertRule.toNotify(alerts, known: told, now: now).enumerated()
        // One millisecond apart, so the inbox keeps the most severe first.
        local += fresh.map { index, alert in
            PersonalNotice(id: Self.weatherNoticeId(alert.id), content: .weather(alert, city), created: now - Int64(index), read: false)
        }
        trim(now: now)
    }

    /// One ANP notice per city and survey. The city remembers the survey in the same save as the notice.
    public mutating func recordRadar(_ notice: RadarNotice, survey: AnpSurveyWeekRef, now: Int64) {
        add("local.price_radar:\(notice.city.ibgeCode):\(survey.endIso)", .radar(notice, survey), now: now)
        reminders?.told(survey, in: notice.city)
    }

    /// One community notice per city and run, with the prices that were not told yet.
    public mutating func recordCommunityRadar(_ notice: RadarNotice, now: Int64) {
        add("local.price_radar_community:\(notice.city.ibgeCode):\(now)", .communityRadar(notice), now: now)
        reminders?.told(notice, now: now)
    }
}

public final class PersonalInboxStore {
    private let root: URL
    private var privateRoot: URL { root.appendingPathComponent("account", isDirectory: true) }

    public init(directory: URL = IosLocalStore.defaultDirectory()) {
        root = directory.appendingPathComponent("personal-inbox", isDirectory: true)
    }

    private func path(_ origin: String, _ scope: AccountDataExportScope?) throws -> URL {
        guard !origin.isEmpty, scope == nil || scope?.origin == origin else { throw PersonalInboxError.authRequired }
        let fields = [origin, scope?.ownerScope ?? "guest", scope?.sessionFamilyId ?? ""]
        let key = IosDeviceProofSigner.sha256Hex(Data(fields.joined(separator: "\u{0}").utf8))
        return (scope == nil ? root : privateRoot).appendingPathComponent(key)
    }

    public func load(origin: String, scope: AccountDataExportScope?, now: Int64) throws -> PersonalInboxState {
        let file = try path(origin, scope)
        guard FileManager.default.fileExists(atPath: file.path) else { return PersonalInboxState() }
        guard let size = try file.resourceValues(forKeys: [.fileSizeKey]).fileSize, size <= 512 * 1024 else {
            throw PersonalInboxError.invalid
        }
        var state = try JSONDecoder().decode(PersonalInboxState.self, from: Data(contentsOf: file))
        if scope == nil { state.cached = [] }
        state.trim(now: now)
        return state
    }

    public func save(_ values: PersonalInboxState, origin: String, scope: AccountDataExportScope?, now: Int64) throws {
        var state = values
        if scope == nil { state.cached = [] }
        state.trim(now: now)
        var file = try path(origin, scope)
        var folder = file.deletingLastPathComponent()
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        var attributes = URLResourceValues()
        attributes.isExcludedFromBackup = true
        try folder.setResourceValues(attributes)
        let data = try JSONEncoder().encode(state)
        guard data.count <= 512 * 1024 else { throw PersonalInboxError.invalid }
        #if os(iOS)
        try data.write(to: file, options: [.atomic, .completeFileProtection])
        #else
        try data.write(to: file, options: .atomic)
        #endif
        try file.setResourceValues(attributes)
    }

    public func purgePrivate() {
        try? FileManager.default.removeItem(at: privateRoot)
    }
}
