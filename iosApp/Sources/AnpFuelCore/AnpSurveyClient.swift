import Foundation
#if canImport(FoundationNetworking)
import FoundationNetworking
#endif

/// Bounded gov.br transport and week synchronization.
/// Swift port of Android `AnpListingScraper` (4 MiB listing cap), `AnpFileDownloader`
/// (64 MiB cap enforced while reading, approved final URL after redirects, `.xlsx`
/// name, accepted content types, SHA-256), `DiscoverSurveyWeekCatalogUseCase`,
/// `DownloadSurveyWeekUseCase` and `SyncPriceTablesUseCase` outcomes.
/// Automatic refreshes never use expensive or constrained networks (Android
/// `AutoSyncOnWifiRule` default).
/// Zero postfix unwrap operators anywhere in this file.

public enum AnpSurveyClientError: Error, Equatable {
    case refusedUrl
    case httpStatus(Int)
    case tooLarge
    case empty
    case unsupportedContentType
    case transport
    case emptyCatalog
}

public struct AnpDownloadedFile: Sendable {
    public let data: Data
    public let finalUrl: String
    public let contentType: String?
    public let sha256: String

    public var digest: AnpSourceFileDigest {
        AnpSourceFileDigest(url: finalUrl, sha256: sha256, bytes: Int64(data.count))
    }
}

/// Where the page and the files of the survey come from. The tests give the shared files instead of gov.br.
public protocol AnpSurveySource: Sendable {
    func fetchListingHtml(_ page: String, automatic: Bool) async throws -> String
    func downloadTable(
        _ rawUrl: String, automatic: Bool, progress: @escaping @Sendable (Int64, Int64?) -> Void
    ) async throws -> AnpDownloadedFile
}

public final class AnpSurveyClient: AnpSurveySource, @unchecked Sendable {
    public static let maxListingBytes = 4 * 1024 * 1024
    public static let maxDownloadBytes = 64 * 1024 * 1024
    public static let acceptedContentTypes: Set<String> = [
        "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
        "application/octet-stream",
        "application/vnd.ms-excel",
        "binary/octet-stream",
    ]

    private let manualSession: URLSession
    private let automaticSession: URLSession

    public init(wifiOnly: Bool = true) {
        manualSession = URLSession(configuration: Self.configuration(automatic: false))
        let background = Self.configuration(automatic: true)
        background.allowsCellularAccess = !wifiOnly
        background.allowsExpensiveNetworkAccess = !wifiOnly
        automaticSession = URLSession(configuration: background)
    }

    public static func isAcceptedContentType(_ contentType: String?) -> Bool {
        guard let raw = contentType?.trimmingCharacters(in: .whitespacesAndNewlines), !raw.isEmpty else { return true }
        let mime = raw.split(separator: ";", maxSplits: 1, omittingEmptySubsequences: false)
            .first.map { $0.trimmingCharacters(in: .whitespaces).lowercased() } ?? ""
        return acceptedContentTypes.contains(mime)
    }

    public func fetchListingHtml(_ page: String, automatic: Bool) async throws -> String {
        guard AnpEndpoints.isApprovedUrl(page), let url = URL(string: page) else {
            throw AnpSurveyClientError.refusedUrl
        }
        let fetched = try await fetch(url, cap: Self.maxListingBytes, automatic: automatic) { _, _ in }
        return String(decoding: fetched.data, as: UTF8.self)
    }

    public func downloadTable(
        _ rawUrl: String,
        automatic: Bool,
        progress: @escaping @Sendable (Int64, Int64?) -> Void
    ) async throws -> AnpDownloadedFile {
        let trimmed = rawUrl.trimmingCharacters(in: .whitespacesAndNewlines)
        guard AnpPriceTableUrl.isPriceTableUrl(trimmed), AnpEndpoints.isApprovedUrl(trimmed),
              let name = AnpPriceTableUrl.safeFileName(trimmed), name.lowercased().hasSuffix(".xlsx"),
              let url = URL(string: trimmed) else {
            throw AnpSurveyClientError.refusedUrl
        }
        let fetched = try await fetch(url, cap: Self.maxDownloadBytes, automatic: automatic, progress: progress)
        guard !fetched.data.isEmpty else { throw AnpSurveyClientError.empty }
        guard Self.isAcceptedContentType(fetched.contentType) else { throw AnpSurveyClientError.unsupportedContentType }
        return AnpDownloadedFile(
            data: fetched.data,
            finalUrl: fetched.finalUrl,
            contentType: fetched.contentType,
            sha256: AnpDigest.sha256Hex(fetched.data)
        )
    }

    private struct Fetched {
        let data: Data
        let finalUrl: String
        let contentType: String?
    }

    private func fetch(
        _ url: URL,
        cap: Int,
        automatic: Bool,
        progress: @escaping @Sendable (Int64, Int64?) -> Void
    ) async throws -> Fetched {
        var request = URLRequest(url: url)
        request.httpMethod = "GET"
        let session = automatic ? automaticSession : manualSession
        let opened: (URLSession.AsyncBytes, URLResponse)
        do {
            opened = try await session.bytes(for: request)
        } catch {
            if Task.isCancelled { throw CancellationError() }
            throw AnpSurveyClientError.transport
        }
        let (bytes, response) = opened
        guard let http = response as? HTTPURLResponse else { throw AnpSurveyClientError.transport }
        guard (200..<300).contains(http.statusCode) else { throw AnpSurveyClientError.httpStatus(http.statusCode) }
        guard let finalUrl = http.url?.absoluteString, AnpEndpoints.isApprovedUrl(finalUrl) else {
            throw AnpSurveyClientError.refusedUrl
        }
        let declared = http.expectedContentLength
        if declared > Int64(cap) { throw AnpSurveyClientError.tooLarge }
        let expected: Int64? = declared >= 0 ? declared : nil
        var data = Data()
        if let expected, expected > 0 { data.reserveCapacity(Int(expected)) }
        let chunkSize = 64 * 1024
        var chunk: [UInt8] = []
        chunk.reserveCapacity(chunkSize)
        do {
            for try await byte in bytes {
                chunk.append(byte)
                if chunk.count == chunkSize {
                    data.append(contentsOf: chunk)
                    chunk.removeAll(keepingCapacity: true)
                    if data.count > cap { throw AnpSurveyClientError.tooLarge }
                    progress(Int64(data.count), expected)
                }
            }
        } catch let error as AnpSurveyClientError {
            throw error
        } catch {
            if Task.isCancelled { throw CancellationError() }
            throw AnpSurveyClientError.transport
        }
        data.append(contentsOf: chunk)
        if data.count > cap { throw AnpSurveyClientError.tooLarge }
        progress(Int64(data.count), expected)
        return Fetched(data: data, finalUrl: finalUrl, contentType: http.value(forHTTPHeaderField: "Content-Type"))
    }

    private static func configuration(automatic: Bool) -> URLSessionConfiguration {
        let configuration = URLSessionConfiguration.ephemeral
        configuration.timeoutIntervalForRequest = 30
        configuration.timeoutIntervalForResource = 600
        configuration.httpCookieStorage = nil
        configuration.httpShouldSetCookies = false
        configuration.urlCache = nil
        configuration.allowsExpensiveNetworkAccess = !automatic
        configuration.allowsConstrainedNetworkAccess = !automatic
        return configuration
    }
}

public struct AnpDownloadProgress: Equatable, Sendable {
    public enum Stage: String, Equatable, Sendable {
        case summary
        case stations
        case importing
        case saving
    }

    public let stage: Stage
    public let receivedBytes: Int64
    public let expectedBytes: Int64?

    public init(stage: Stage, receivedBytes: Int64 = 0, expectedBytes: Int64? = nil) {
        self.stage = stage
        self.receivedBytes = receivedBytes
        self.expectedBytes = expectedBytes
    }

    public var fraction: Double? {
        guard let expectedBytes, expectedBytes > 0 else { return nil }
        return min(1.0, max(0.0, Double(receivedBytes) / Double(expectedBytes)))
    }
}

/// What a sync left of a week. A sync that brought none of the files that it asked for throws instead.
public struct AnpSyncOutcome: Sendable {
    /// What is kept of the week, or nil when ANP lists nothing of it that is wanted here.
    public let manifest: AnpWeekManifest?
    /// The files that this sync stored; none when everything was here already (Android NO_NEW_DATA).
    public var stored: Set<AnpPriceTableKind> = []
    /// Why a file that was asked for did not come (Android PARTIAL).
    public var failures: [AnpPriceTableKind: Error] = [:]
}

public final class AnpSurveyService: @unchecked Sendable {
    public let store: AnpDownloadStore
    private let client: any AnpSurveySource

    public init(store: AnpDownloadStore = AnpDownloadStore(), client: any AnpSurveySource = AnpSurveyClient()) {
        self.store = store
        self.client = client
    }

    /// UC-009: newest-first listing weeks.
    public func discoverCatalog(automatic: Bool, now: Date = Date()) async throws -> [AnpSurveyCatalogEntry] {
        let catalog = try await listedWeeks(automatic: automatic)
        guard let latest = catalog.first else { throw AnpSurveyClientError.emptyCatalog }
        store.mutateState {
            $0.lastCatalogCheckEpochSeconds = Int64(now.timeIntervalSince1970)
            if $0.verification?.weekId != latest.id { $0.verification = nil }
        }
        return catalog
    }

    /// B-BR-APP-SURVEY-06: only while the page is gone, the same page below the second root is read, and it counts only
    /// when it has the files of a week. Any other failure stays the one of the first page.
    private func listedWeeks(automatic: Bool) async throws -> [AnpSurveyCatalogEntry] {
        func weeks(at page: String) async throws -> [AnpSurveyCatalogEntry] {
            AnpListingParser.parseCatalog(html: try await client.fetchListingHtml(page, automatic: automatic), baseUrl: page)
        }
        do {
            return try await weeks(at: AnpEndpoints.listingPageUrl)
        } catch AnpSurveyClientError.httpStatus(let status) where status == 404 || status == 410 {
            let second = (try? await weeks(at: AnpEndpoints.secondListingPageUrl)) ?? []
            try Task.checkCancellation()
            guard !second.isEmpty else { throw AnpSurveyClientError.httpStatus(status) }
            return second
        }
    }

    /// The listed files of a week that are not on the device: ANP may publish the stations days after the averages. A
    /// station file that could not be used is not asked for again by itself.
    public func missingFiles(_ entry: AnpSurveyCatalogEntry, scope: BrazilianState?, automatic: Bool) -> Set<AnpPriceTableKind> {
        let kept = store.manifest(weekId: entry.id)
        var missing: Set<AnpPriceTableKind> = []
        if entry.summaryUrl != nil, kept?.hasAverages != true { missing.insert(.weeklySummary) }
        if let scope, let stations = entry.stationUrl, kept?.hasStations(of: scope) != true,
           !(automatic && store.wasRefused(stations)) {
            missing.insert(.stationDetail)
        }
        return missing
    }

    /// Downloads, verifies and imports the missing files of one week. One file that fails does not hold the other.
    public func sync(
        entry: AnpSurveyCatalogEntry,
        scope: BrazilianState?,
        automatic: Bool,
        manualLatest: Bool = false,
        progress: @escaping @Sendable (AnpDownloadProgress) -> Void
    ) async throws -> AnpSyncOutcome {
        let outcome = try await importWeek(entry: entry, scope: scope, automatic: automatic, progress: progress)
        if manualLatest && !automatic, outcome.manifest?.hasAverages == true {
            try Task.checkCancellation()
            try store.confirmManualWeek(entry.week, checkedAt: Int64(Date().timeIntervalSince1970))
        }
        return outcome
    }

    private func importWeek(
        entry: AnpSurveyCatalogEntry, scope: BrazilianState?, automatic: Bool,
        progress: @escaping @Sendable (AnpDownloadProgress) -> Void
    ) async throws -> AnpSyncOutcome {
        // Reading the rows also drops a week whose file is damaged.
        _ = store.averages(weekId: entry.id)
        let missing = missingFiles(entry, scope: scope, automatic: automatic)
        guard !missing.isEmpty else { return AnpSyncOutcome(manifest: store.manifest(weekId: entry.id)) }
        var failures: [AnpPriceTableKind: Error] = [:]
        var averages: (rows: AnpSummaryImport, source: AnpSourceFileDigest)?
        var stations: (rows: AnpStationImport, source: AnpSourceFileDigest)?
        let store = store, week = entry.week
        if missing.contains(.weeklySummary), let url = entry.summaryUrl {
            do {
                averages = try await importFile(.weeklySummary, of: week, url: url, automatic: automatic, progress: progress) {
                    try AnpWeekImporter.importSummary(xlsx: $0, week: week, stored: store.averageRowsByFuel(beside: week))
                }
            } catch {
                failures[.weeklySummary] = error
            }
            try Task.checkCancellation()
        }
        if missing.contains(.stationDetail), let url = entry.stationUrl, let scope {
            do {
                stations = try await importFile(.stationDetail, of: week, url: url, automatic: automatic, progress: progress) {
                    try AnpWeekImporter.importStations(
                        xlsx: $0, week: week, scope: scope, stored: store.stationRowsByFuel(beside: week)
                    )
                }
            } catch {
                failures[.stationDetail] = error
            }
            try Task.checkCancellation()
        }
        guard averages != nil || stations != nil else {
            throw failures[.weeklySummary] ?? failures[.stationDetail] ?? AnpSurveyClientError.empty
        }
        progress(AnpDownloadProgress(stage: .saving))
        let manifest = try store.save(
            entry: entry, summary: averages?.rows, summarySource: averages?.source,
            stations: stations?.rows, stationSource: stations?.source, scope: stations == nil ? nil : scope
        )
        return AnpSyncOutcome(manifest: manifest, stored: missing.subtracting(failures.keys), failures: failures)
    }

    /// One file, read off the main thread. A file that arrived and cannot be used is remembered.
    private func importFile<Rows: Sendable>(
        _ kind: AnpPriceTableKind, of week: AnpSurveyWeekRef, url: String, automatic: Bool,
        progress: @escaping @Sendable (AnpDownloadProgress) -> Void, read: @escaping @Sendable (Data) throws -> Rows
    ) async throws -> (Rows, AnpSourceFileDigest) {
        let stage: AnpDownloadProgress.Stage = kind == .weeklySummary ? .summary : .stations
        progress(AnpDownloadProgress(stage: stage))
        let file = try await client.downloadTable(url, automatic: automatic) { received, expected in
            progress(AnpDownloadProgress(stage: stage, receivedBytes: received, expectedBytes: expected))
        }
        try Task.checkCancellation()
        progress(AnpDownloadProgress(stage: .importing, receivedBytes: Int64(file.data.count)))
        do {
            return (try await Task.detached(priority: .utility) { try read(file.data) }.value, file.digest)
        } catch let refusal as AnpSurveyRefusal {
            store.noteRefused(AnpRefusedFile(week: week, kind: kind, url: url))
            throw refusal
        }
    }
}

/// One weekly ANP observation of a directory station (backend `/v1/stations/{id}/official-prices`).
public struct OfficialPriceHistoryEntry: Equatable, Identifiable, Sendable {
    public let revisionId: String
    public let product: FuelProduct
    public let amountMilli: Int64
    public let collectedOn: String
    public let surveyWeek: AnpSurveyWeekRef
    public let sourceUrl: String

    public var id: String { "\(revisionId)-\(product.rawValue)-\(surveyWeek.id)" }
}

private struct OfficialHistoryWire: Decodable {
    struct Entry: Decodable {
        struct Week: Decodable {
            let start: String
            let end: String
        }

        struct Source: Decodable {
            let kind: String
            let url: String
        }

        let revisionId: String
        let surveyWeek: Week
        let collectedOn: String
        let fuelProduct: String
        let unit: String
        let amountMilliBrl: Int64
        let currency: String
        let source: Source
    }

    let items: [Entry]?
}

public extension AbastevoHttpClient {
    /// Newest-first official weekly prices of one station and fuel.
    func fetchOfficialPriceHistory(stationId: String, fuel: FuelProduct, limit: Int = 12) async throws -> [OfficialPriceHistoryEntry] {
        guard UUID(uuidString: stationId) != nil, (1...100).contains(limit) else { throw HttpClientError.invalidRequest }
        let query = [
            URLQueryItem(name: "fuel_product", value: fuel.wireCode),
            URLQueryItem(name: "limit", value: String(limit)),
        ]
        let data = try await publicRead(path: "/v1/stations/\(stationId)/official-prices", query: query)
        return try Self.decodeOfficialHistory(data, fuel: fuel)
    }

    static func decodeOfficialHistory(_ data: Data, fuel: FuelProduct) throws -> [OfficialPriceHistoryEntry] {
        let page = try publicDecoder().decode(OfficialHistoryWire.self, from: data)
        let entries = try (page.items ?? []).map { row -> OfficialPriceHistoryEntry in
            guard UUID(uuidString: row.revisionId) != nil, row.fuelProduct == fuel.wireCode, row.unit == fuel.unitWire,
                  row.currency == "BRL", row.source.kind == "ANP", row.amountMilliBrl > 0,
                  let week = AnpSurveyWeekRef(startIso: row.surveyWeek.start, endIso: row.surveyWeek.end),
                  AnpCalendar.parseIsoDay(row.collectedOn) != nil,
                  week.startIso <= row.collectedOn, row.collectedOn <= week.endIso else {
                throw HttpClientError.invalidJson
            }
            return OfficialPriceHistoryEntry(
                revisionId: row.revisionId, product: fuel, amountMilli: row.amountMilliBrl,
                collectedOn: row.collectedOn, surveyWeek: week, sourceUrl: row.source.url
            )
        }
        return entries.sorted { $0.surveyWeek > $1.surveyWeek }
    }
}
