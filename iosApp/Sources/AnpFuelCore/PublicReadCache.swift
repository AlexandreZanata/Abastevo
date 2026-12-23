import Foundation
#if canImport(FoundationNetworking)
import FoundationNetworking
#endif

/// Last successful public reads, scoped by API origin and city, for offline display.
/// Cached rows always carry their save time and source; a community price is
/// shown only until its server `expires_at`, so a stale price is never current.
/// Excluded from backup; private owner data never enters this cache.
/// Zero postfix unwrap operators anywhere in this file.

public struct CachedCommunityItem: Codable, Equatable, Sendable {
    public let observation: CommunityPriceObservation
    public let expiresAtEpochSeconds: Int64

    public init(observation: CommunityPriceObservation, expiresAtEpochSeconds: Int64) {
        self.observation = observation
        self.expiresAtEpochSeconds = expiresAtEpochSeconds
    }

    public func isLive(nowEpochSeconds: Int64) -> Bool {
        expiresAtEpochSeconds > nowEpochSeconds
    }
}

public struct CachedCommunityFeed: Codable, Equatable, Sendable {
    public let origin: String
    public let municipalityCode: String
    public let fuel: FuelProduct
    public let sort: FeedSortOrder?
    public let savedAtEpochSeconds: Int64
    public let items: [CachedCommunityItem]

    /// Items whose server expiry has not passed; expired prices are dropped, never relabelled.
    public func liveObservations(nowEpochSeconds: Int64) -> [CommunityPriceObservation] {
        items.filter { $0.isLive(nowEpochSeconds: nowEpochSeconds) }.map(\.observation)
    }

    public func expiredCount(nowEpochSeconds: Int64) -> Int {
        items.filter { !$0.isLive(nowEpochSeconds: nowEpochSeconds) }.count
    }
}

public struct CachedDirectory: Codable, Equatable, Sendable {
    public let origin: String
    public let municipalityCode: String
    public let savedAtEpochSeconds: Int64
    public let stations: [StationRecord]
}

public struct CachedOfficialPrice: Codable, Equatable, Sendable {
    public let product: FuelProduct
    public let amountMilli: Int64
    public let collectedOn: String
    public let surveyStart: String
    public let surveyEnd: String

    public init(_ price: OfficialStationPrice) {
        product = price.product
        amountMilli = price.amountMilli
        collectedOn = price.collectedOn
        surveyStart = price.surveyStart
        surveyEnd = price.surveyEnd
    }

    public var officialPrice: OfficialStationPrice {
        OfficialStationPrice(
            product: product, amountMilli: amountMilli, collectedOn: collectedOn,
            surveyStart: surveyStart, surveyEnd: surveyEnd
        )
    }
}

public struct CachedStationPrices: Codable, Equatable, Sendable {
    public let origin: String
    public let stationId: String
    public let municipalityCode: String
    public let savedAtEpochSeconds: Int64
    public let prices: [CachedOfficialPrice]
}

public struct PublicReadCacheState: Codable, Equatable, Sendable {
    fileprivate var summaries: [CachedCityPrices] = []
    public var directories: [CachedDirectory]
    public var communityFeeds: [CachedCommunityFeed]
    public var stationPrices: [CachedStationPrices]

    public init(directories: [CachedDirectory] = [], communityFeeds: [CachedCommunityFeed] = [], stationPrices: [CachedStationPrices] = []) {
        self.directories = directories
        self.communityFeeds = communityFeeds
        self.stationPrices = stationPrices
    }

    private enum CodingKeys: String, CodingKey {
        case summaries
        case directories
        case communityFeeds
        case stationPrices
    }

    public init(from decoder: Decoder) throws {
        let values = try decoder.container(keyedBy: CodingKeys.self)
        summaries = (try? values.decodeIfPresent([CachedCityPrices].self, forKey: .summaries)) ?? []
        directories = (try? values.decodeIfPresent([CachedDirectory].self, forKey: .directories)) ?? []
        communityFeeds = (try? values.decodeIfPresent([CachedCommunityFeed].self, forKey: .communityFeeds)) ?? []
        stationPrices = (try? values.decodeIfPresent([CachedStationPrices].self, forKey: .stationPrices)) ?? []
    }
}

public final class PublicReadCache: @unchecked Sendable {
    public static let maxDirectories = 6
    /// The map reads whole cities, and every other public read opens this same file.
    public static let maxStations = 600
    public static let maxCommunityFeeds = 24
    public static let maxStationPrices = 300

    private let fileUrl: URL
    private let lock = NSLock()

    public init(directory: URL = IosLocalStore.defaultDirectory()) {
        try? FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
        fileUrl = directory.appendingPathComponent("public-read-cache-v1.json")
    }

    public func directory(origin: String, municipalityCode: String) -> CachedDirectory? {
        read().directories.first { $0.origin == origin && $0.municipalityCode == municipalityCode }
    }

    public func saveDirectory(origin: String, municipalityCode: String, stations: [StationRecord], now: Date = Date()) {
        mutate { state in
            state.directories.removeAll { $0.origin == origin && $0.municipalityCode == municipalityCode }
            state.directories.insert(CachedDirectory(
                origin: origin, municipalityCode: municipalityCode,
                savedAtEpochSeconds: Int64(now.timeIntervalSince1970), stations: Array(stations.prefix(Self.maxStations))
            ), at: 0)
            state.directories = Array(state.directories.prefix(Self.maxDirectories))
        }
    }

    public func communityFeed(
        origin: String, municipalityCode: String, fuel: FuelProduct, sort: FeedSortOrder = .recent
    ) -> CachedCommunityFeed? {
        read().communityFeeds.first {
            $0.origin == origin && $0.municipalityCode == municipalityCode && $0.fuel == fuel && ($0.sort ?? .recent) == sort
        }
    }

    public func saveCommunityFeed(
        origin: String, municipalityCode: String, fuel: FuelProduct, sort: FeedSortOrder = .recent,
        items: [CachedCommunityItem], now: Date = Date()
    ) {
        let nowSeconds = Int64(now.timeIntervalSince1970)
        mutate { state in
            state.communityFeeds.removeAll {
                $0.origin == origin && $0.municipalityCode == municipalityCode && $0.fuel == fuel && ($0.sort ?? .recent) == sort
            }
            state.communityFeeds.insert(CachedCommunityFeed(
                origin: origin, municipalityCode: municipalityCode, fuel: fuel, sort: sort,
                savedAtEpochSeconds: nowSeconds, items: items.filter { $0.isLive(nowEpochSeconds: nowSeconds) }
            ), at: 0)
            state.communityFeeds = Array(state.communityFeeds.prefix(Self.maxCommunityFeeds))
        }
    }

    public func stationPrices(origin: String, stationId: String) -> CachedStationPrices? {
        read().stationPrices.first { $0.origin == origin && $0.stationId == stationId }
    }

    public func saveStationPrices(origin: String, stationId: String, municipalityCode: String, prices: [OfficialStationPrice], now: Date = Date()) {
        mutate { state in
            state.stationPrices.removeAll { $0.origin == origin && $0.stationId == stationId }
            state.stationPrices.insert(CachedStationPrices(
                origin: origin, stationId: stationId, municipalityCode: municipalityCode,
                savedAtEpochSeconds: Int64(now.timeIntervalSince1970), prices: prices.map { CachedOfficialPrice($0) }
            ), at: 0)
            state.stationPrices = Array(state.stationPrices.prefix(Self.maxStationPrices))
        }
    }

    public func clearDirectories() {
        mutate { $0.directories.removeAll() }
    }

    public func clear() {
        lock.lock()
        defer { lock.unlock() }
        try? FileManager.default.removeItem(at: fileUrl)
    }

    public func storedBytes() -> Int64 {
        let attributes = try? FileManager.default.attributesOfItem(atPath: fileUrl.path)
        return (attributes?[.size] as? NSNumber)?.int64Value ?? 0
    }

    private func read() -> PublicReadCacheState {
        lock.lock()
        defer { lock.unlock() }
        return readLocked()
    }

    private func readLocked() -> PublicReadCacheState {
        guard let data = try? Data(contentsOf: fileUrl),
              let state = try? JSONDecoder().decode(PublicReadCacheState.self, from: data) else {
            return PublicReadCacheState()
        }
        return state
    }

    private func mutate(_ change: (inout PublicReadCacheState) -> Void) {
        lock.lock()
        defer { lock.unlock() }
        var state = readLocked()
        change(&state)
        guard let data = try? JSONEncoder().encode(state) else { return }
        try? data.write(to: fileUrl, options: .atomic)
        var url = fileUrl
        var values = URLResourceValues()
        values.isExcludedFromBackup = true
        try? url.setResourceValues(values)
    }
}

private struct CommunityFeedItemsWire: Decodable {
    struct Item: Decodable {
        let stationId: String
        let stationName: String
        let fuelProduct: String
        let amountMilliBrl: Int64
        let unit: String
        let currency: String
        let source: String
        let condition: String
        let updatedAt: String
        let expiresAt: String
        let confirmations: Int
        let contribution: CommunityContributionReference?
        let ratingsAvg: Double?
        let ratingsCount: Int?
        let stationLegalName: String?
        let stationAddress: [String: String?]?
    }

    let items: [Item]
    let state: String
    let municipalityCode: String
    let fuelProduct: String
    let sort: String?
    let generatedAt: String?
    let nextCursor: String?
}

/// When an open feed reads its first page again (Android `CommunityRefreshPolicy`): a minute after the last good read,
/// later after each failure, and no more after five failures in a row until something else starts a read.
public struct CommunityFeedRefresh: Equatable, Sendable {
    static let staleAfter: TimeInterval = 60
    static let firstRetry: TimeInterval = 15
    static let longestRetry: TimeInterval = 300
    static let maxFailures = 5

    private(set) var lastRead: Date?
    private(set) var lastAttempt: Date?
    private(set) var failures = 0

    public init() {}

    public mutating func succeeded(at now: Date) {
        lastRead = now
        lastAttempt = now
        failures = 0
    }

    public mutating func failed(at now: Date) {
        lastAttempt = now
        failures += 1
    }

    /// Saved prices are on the screen. They are as old as their last good read.
    public mutating func showedSaved(from date: Date) { lastRead = date }

    /// Earlier failures no longer hold the next read.
    public mutating func resume() { failures = 0 }

    public func isDue(at now: Date) -> Bool {
        guard failures < Self.maxFailures else { return false }
        if failures > 0, let lastAttempt {
            let wait = min(Self.longestRetry, Self.firstRetry * Double(1 << (failures - 1)))
            return now.timeIntervalSince(lastAttempt) >= wait || now < lastAttempt
        }
        guard let lastRead else { return true }
        return now.timeIntervalSince(lastRead) >= Self.staleAfter || now < lastRead
    }
}

public struct CommunityFeedPage: Equatable, Sendable {
    public let items: [CachedCommunityItem]
    public let nextCursor: String?

    /// The one price that the page carries for a station. A feed page never repeats a station.
    public func price(of stationId: String) -> CachedCommunityItem? {
        items.first { $0.observation.stationId.caseInsensitiveCompare(stationId) == .orderedSame }
    }
}

public extension AbastevoHttpClient {
    /// The scoped community feed with each row's server expiry and its public, opaque action reference.
    func fetchCommunityFeedItems(
        state: BrazilianState,
        municipalityCode: String,
        fuel: FuelProduct,
        sort: FeedSortOrder
    ) async throws -> [CachedCommunityItem] {
        try await fetchCommunityFeedPage(state: state, municipalityCode: municipalityCode, fuel: fuel, sort: sort).items
    }

    func fetchCommunityFeedPage(
        state: BrazilianState,
        municipalityCode: String,
        fuel: FuelProduct,
        sort: FeedSortOrder,
        after cursor: String? = nil
    ) async throws -> CommunityFeedPage {
        let sortWire = sort.wireCode
        var query = [
            URLQueryItem(name: "state", value: state.rawValue),
            URLQueryItem(name: "municipality_code", value: municipalityCode),
            URLQueryItem(name: "fuel_product", value: fuel.wireCode),
            URLQueryItem(name: "sort", value: sortWire),
            URLQueryItem(name: "limit", value: "20"),
        ]
        if let cursor {
            guard Self.isCommunityFeedCursor(cursor) else { throw HttpClientError.invalidRequest }
            query.append(URLQueryItem(name: "cursor", value: cursor))
        }
        let data = try await publicRead(path: Self.communityFeedPath, query: query)
        return try Self.decodeCommunityFeedPage(data, state: state, municipalityCode: municipalityCode, fuel: fuel, sort: sortWire)
    }

    static func decodeCommunityFeedItems(
        _ data: Data,
        state: BrazilianState,
        municipalityCode: String,
        fuel: FuelProduct
    ) throws -> [CachedCommunityItem] {
        try decodeCommunityFeedPage(data, state: state, municipalityCode: municipalityCode, fuel: fuel).items
    }

    static func decodeCommunityFeedPage(
        _ data: Data,
        state: BrazilianState,
        municipalityCode: String,
        fuel: FuelProduct,
        sort: String? = nil
    ) throws -> CommunityFeedPage {
        let page = try publicDecoder().decode(CommunityFeedItemsWire.self, from: data)
        let generatedAt = page.generatedAt.flatMap(readIsoDate)
        guard page.state == state.rawValue, page.municipalityCode == municipalityCode, page.fuelProduct == fuel.wireCode,
              page.items.count <= 20, page.nextCursor.map(isCommunityFeedCursor) ?? true,
              (sort == nil || page.sort == sort && generatedAt != nil),
              Set(page.items.map(\.stationId)).count == page.items.count else {
            throw HttpClientError.invalidJson
        }
        let items = try page.items.map { row in
            guard UUID(uuidString: row.stationId) != nil, row.source == "COMMUNITY", row.currency == "BRL",
                  row.fuelProduct == fuel.wireCode, row.unit == fuel.unitWire, row.amountMilliBrl > 0,
                  row.confirmations >= 0, (row.ratingsCount ?? 0) >= 0, row.ratingsAvg.map({ (1...5).contains($0) }) ?? true,
                  (row.ratingsAvg == nil) == ((row.ratingsCount ?? 0) == 0), let condition = PriceConditionKind(rawValue: row.condition),
                  row.contribution.map({ $0.isValid && condition == .standard }) ?? true,
                  let updatedAt = readIsoDate(row.updatedAt), let expiresAt = readIsoDate(row.expiresAt),
                  generatedAt.map({ updatedAt <= $0 }) ?? true else {
                throw HttpClientError.invalidJson
            }
            let observation = CommunityPriceObservation(
                id: row.stationId,
                stationId: row.stationId,
                stationName: row.stationName,
                municipalityCode: municipalityCode,
                product: fuel,
                amountMilli: row.amountMilliBrl,
                condition: condition,
                confirmations: row.confirmations,
                disputes: 0,
                helpfulCount: 0,
                notHelpfulCount: 0,
                observedAtLabel: row.updatedAt,
                observedEpochSeconds: Int64(updatedAt.timeIntervalSince1970),
                hasPhotoEvidence: false,
                contribution: row.contribution,
                ratingsAverage: row.ratingsAvg,
                ratingsCount: row.ratingsAvg == nil ? nil : row.ratingsCount,
                stationLegalName: StationDossier.secondaryLegalName(row.stationLegalName, displayName: row.stationName),
                stationAddress: row.stationAddress.map {
                    StationDossierAddress.line($0.compactMapValues { $0 }, state: state)
                }
            )
            return CachedCommunityItem(observation: observation, expiresAtEpochSeconds: Int64(expiresAt.timeIntervalSince1970))
        }
        return CommunityFeedPage(items: items, nextCursor: page.nextCursor)
    }

    private static func isCommunityFeedCursor(_ cursor: String) -> Bool {
        !cursor.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty && cursor.utf8.count <= 4_096
    }
}

/// The selector changes presentation only. Official surveys can omit their bounds.
public enum ExplorePriceMetric: CaseIterable, Hashable, Sendable {
    case average, minimum, maximum

    public func featured(average: Int64?, minimum: Int64?, maximum: Int64?) -> Int64? {
        switch self {
        case .average: return average
        case .minimum: return minimum ?? average
        case .maximum: return maximum ?? average
        }
    }
}

public struct CommunityCityPrices: Codable, Equatable, Sendable {
    public struct Counts: Codable, Equatable, Sendable {
        let total: Int64
        let minimumPrice: Int64
        let maximumPrice: Int64
    }

    public struct Row: Codable, Equatable, Sendable {
        public let product: FuelProduct
        let average: Int64
        let minimum: Int64
        let maximum: Int64
        public let stationCount: Int
        public let updatedAt: Date
        public let expiresAt: Date
        let counts: Counts?

        public func featured(_ metric: ExplorePriceMetric) -> Int64 {
            metric.featured(average: average, minimum: minimum, maximum: maximum) ?? average
        }

        public func confirmations(_ metric: ExplorePriceMetric) -> Int64? {
            metric.featured(average: counts?.total, minimum: counts?.minimumPrice, maximum: counts?.maximumPrice)
        }

        fileprivate func valid(at generation: Date) -> Bool {
            guard minimum >= 1, maximum <= 1_000_000, minimum <= average, average <= maximum,
                  stationCount > 0, stationCount <= Int32.max, updatedAt <= generation, generation < expiresAt else {
                return false
            }
            guard let counts else { return true }
            return counts.minimumPrice >= 0 && counts.minimumPrice <= counts.total &&
                counts.maximumPrice >= 0 && counts.maximumPrice <= counts.total
        }
    }

    public let state: BrazilianState
    public let code: String
    public let generatedAt: Date
    public let items: [Row]

    fileprivate var valid: Bool {
        items.count <= FuelProduct.allCases.count && Set(items.map(\.product)).count == items.count &&
            items.allSatisfy { $0.valid(at: generatedAt) }
    }

    public func live(at now: Date) -> [Row] {
        items.filter { $0.expiresAt > now }
    }
}

private struct CachedCityPrices: Codable, Equatable, Sendable {
    let origin: String
    let page: CommunityCityPrices
}

public extension PublicReadCache {
    func summary(origin: String, state: BrazilianState, code: String) -> CommunityCityPrices? {
        read().summaries.first {
            $0.origin == origin && $0.page.state == state && $0.page.code == code && $0.page.valid
        }?.page
    }

    func saveSummary(_ page: CommunityCityPrices, origin: String) {
        guard page.valid else { return }
        mutate { cache in
            cache.summaries.removeAll {
                $0.origin == origin && $0.page.state == page.state && $0.page.code == page.code
            }
            cache.summaries.insert(CachedCityPrices(origin: origin, page: page), at: 0)
            cache.summaries = Array(cache.summaries.prefix(Self.maxDirectories))
        }
    }
}

private struct CityPricesWire: Decodable {
    struct Row: Decodable {
        let source, currency, condition, fuelProduct, unit, updatedAt, expiresAt: String
        let averageMilliBrl, minimumMilliBrl, maximumMilliBrl: Int64
        let stationCount: Int
        let confirmationCounts: CommunityCityPrices.Counts?
    }
    let state, municipalityCode, generatedAt: String
    let refreshAfterSeconds: Int
    let items: [Row]
}

public extension AbastevoHttpClient {
    func fetchCommunitySummary(city: Municipality) async throws -> CommunityCityPrices {
        let data = try await publicRead(path: "/v1/community/summary", query: [
            URLQueryItem(name: "state", value: city.state.rawValue),
            URLQueryItem(name: "municipality_code", value: city.ibgeCode)
        ], maxBytes: 256 * 1024)
        return try Self.decodeCommunitySummary(data, state: city.state, code: city.ibgeCode)
    }

    static func decodeCommunitySummary(_ data: Data, state: BrazilianState, code: String) throws -> CommunityCityPrices {
        guard data.count <= 256 * 1024 else { throw HttpClientError.oversizedResponse }
        let page = try publicDecoder().decode(CityPricesWire.self, from: data)
        guard page.state == state.rawValue, page.municipalityCode == code,
              let generated = readIsoDate(page.generatedAt), (0...3600).contains(page.refreshAfterSeconds),
              page.items.count <= FuelProduct.allCases.count else { throw HttpClientError.invalidJson }
        let rows = try page.items.map { row -> CommunityCityPrices.Row in
            guard row.source == "COMMUNITY", row.currency == "BRL", row.condition == "STANDARD",
                  let product = FuelProduct.fromWireCode(row.fuelProduct), row.unit == product.unitWire,
                  let updated = readIsoDate(row.updatedAt), let expires = readIsoDate(row.expiresAt) else {
                throw HttpClientError.invalidJson
            }
            return CommunityCityPrices.Row(
                product: product, average: row.averageMilliBrl, minimum: row.minimumMilliBrl,
                maximum: row.maximumMilliBrl, stationCount: row.stationCount,
                updatedAt: updated, expiresAt: expires, counts: row.confirmationCounts
            )
        }
        let ordered = FuelProduct.allCases.compactMap { fuel in rows.first { $0.product == fuel } }
        let result = CommunityCityPrices(state: state, code: code, generatedAt: generated, items: ordered)
        guard ordered.count == rows.count, result.valid else { throw HttpClientError.invalidJson }
        return result
    }
}
