import Foundation
import CryptoKit

/// Downloaded ANP weeks in Application Support, excluded from backup.
/// Each week keeps a manifest with the SHA-256 and size of the two source
/// spreadsheets and of the two stored row files. A stored file whose size or
/// digest no longer matches its manifest is deleted and reported as missing.
/// Zero postfix unwrap operators anywhere in this file.

public enum AnpDigest {
    public static func sha256Hex(_ data: Data) -> String {
        SHA256.hash(data: data).map { byte in
            let text = String(byte, radix: 16)
            return text.count == 1 ? "0" + text : text
        }.joined()
    }
}

/// Size and digest of one downloaded source file.
public struct AnpSourceFileDigest: Codable, Equatable, Sendable {
    public let url: String
    public let sha256: String
    public let bytes: Int64

    public init(url: String, sha256: String, bytes: Int64) {
        self.url = url
        self.sha256 = sha256
        self.bytes = bytes
    }
}

/// What is kept of one week: the averages of its summary, the stations of one state, or both.
public struct AnpWeekManifest: Codable, Equatable, Identifiable, Sendable {
    public let week: AnpSurveyWeekRef
    public internal(set) var summarySource: AnpSourceFileDigest?
    public internal(set) var stationSource: AnpSourceFileDigest?
    public internal(set) var stationScope: BrazilianState?
    public internal(set) var averageRowCount: Int
    public internal(set) var stationRowCount: Int
    public internal(set) var quarantinedRowCount: Int
    public internal(set) var averagesFileSha256: String?
    public internal(set) var averagesFileBytes: Int64?
    public internal(set) var stationsFileSha256: String?
    public internal(set) var stationsFileBytes: Int64?
    public let downloadedAtEpochSeconds: Int64
    public internal(set) var publishedOnIso: String?
    public internal(set) var operationalNote: String?

    // Legacy manifests always use the original file. Write a new state to the
    // other slot before committing its manifest, so an interrupted swap is safe.
    var alternateStationFile: Bool?
    var stationQuarantineCount: Int?
    /// Rows by fuel of the whole station file, by raw value; the kept rows are of one state.
    var stationRowsByFuel: [String: Int]?

    public var id: String { week.id }

    public var hasAverages: Bool { averageRowCount > 0 && averagesFileSha256 != nil }

    public var hasStationData: Bool { stationScope != nil && stationsFileSha256 != nil }

    /// Bytes transferred from gov.br for this week.
    public var downloadedBytes: Int64 { (summarySource?.bytes ?? 0) + (stationSource?.bytes ?? 0) }

    /// Bytes kept on the device for this week.
    public var storedBytes: Int64 { (averagesFileBytes ?? 0) + (stationsFileBytes ?? 0) }

    public func hasStations(of state: BrazilianState?) -> Bool { hasStationData && stationScope == state }

    /// A week that has nothing yet.
    static func empty(_ week: AnpSurveyWeekRef, now: Date) -> AnpWeekManifest {
        AnpWeekManifest(
            week: week, summarySource: nil, stationSource: nil, stationScope: nil, averageRowCount: 0, stationRowCount: 0,
            quarantinedRowCount: 0, averagesFileSha256: nil, averagesFileBytes: nil, stationsFileSha256: nil,
            stationsFileBytes: nil, downloadedAtEpochSeconds: Int64(now.timeIntervalSince1970), publishedOnIso: nil,
            operationalNote: nil
        )
    }

    mutating func removeStations() {
        stationSource = nil
        stationScope = nil
        stationRowCount = 0
        quarantinedRowCount -= stationQuarantineCount ?? 0
        stationsFileSha256 = nil
        stationsFileBytes = nil
        alternateStationFile = nil
        stationQuarantineCount = nil
        stationRowsByFuel = nil
    }
}

/// A file that reached the device and could not be used. Its week may still have the other file.
public struct AnpRefusedFile: Codable, Equatable, Sendable {
    public let week: AnpSurveyWeekRef
    public let kind: AnpPriceTableKind
    /// The link of the page: a corrected file has another one, and is asked for.
    public let url: String

    public init(week: AnpSurveyWeekRef, kind: AnpPriceTableKind, url: String) {
        self.week = week
        self.kind = kind
        self.url = url
    }
}

public struct AnpManualVerification: Codable, Equatable, Sendable {
    public let weekId: String
    public let verifiedAtEpochSeconds: Int64

    public init(weekId: String, verifiedAtEpochSeconds: Int64) {
        self.weekId = weekId
        self.verifiedAtEpochSeconds = verifiedAtEpochSeconds
    }

    /// One national listing check covers every city. A historical selection never inherits it.
    public func applies(
        displayed: AnpSurveyWeekRef?, imported: AnpSurveyWeekRef?, listed: AnpSurveyWeekRef?, now: Int64
    ) -> Bool {
        guard verifiedAtEpochSeconds > 0, verifiedAtEpochSeconds <= now, let displayed,
              displayed == imported, listed == nil || displayed == listed else { return false }
        return weekId == displayed.id
    }
}

public struct AnpStoreState: Codable, Equatable, Sendable {
    public var manifests: [AnpWeekManifest]
    public var lastCatalogCheckEpochSeconds: Int64?
    public var verification: AnpManualVerification?
    /// Price-drop alert key -> survey week id already notified (P23-T01 duplicate suppression).
    public var notifiedWeekByAlert: [String: String]
    public var refusedFiles: [AnpRefusedFile] = []

    public init(
        manifests: [AnpWeekManifest] = [],
        lastCatalogCheckEpochSeconds: Int64? = nil,
        verification: AnpManualVerification? = nil,
        notifiedWeekByAlert: [String: String] = [:]
    ) {
        self.manifests = manifests
        self.lastCatalogCheckEpochSeconds = lastCatalogCheckEpochSeconds
        self.verification = verification
        self.notifiedWeekByAlert = notifiedWeekByAlert
    }

    private enum CodingKeys: String, CodingKey {
        case manifests
        case lastCatalogCheckEpochSeconds
        case verification
        case notifiedWeekByAlert
        case refusedFiles
    }

    public init(from decoder: Decoder) throws {
        let values = try decoder.container(keyedBy: CodingKeys.self)
        manifests = try values.decodeIfPresent([AnpWeekManifest].self, forKey: .manifests) ?? []
        lastCatalogCheckEpochSeconds = try values.decodeIfPresent(Int64.self, forKey: .lastCatalogCheckEpochSeconds)
        // A malformed optional timestamp must not invalidate the price index and notification history.
        verification = try? values.decode(AnpManualVerification.self, forKey: .verification)
        notifiedWeekByAlert = try values.decodeIfPresent([String: String].self, forKey: .notifiedWeekByAlert) ?? [:]
        refusedFiles = (try? values.decode([AnpRefusedFile].self, forKey: .refusedFiles)) ?? []
    }
}

public enum AnpStoreError: Error, Equatable {
    case writeFailed
}

public final class AnpDownloadStore: @unchecked Sendable {
    public let directory: URL
    private let lock = NSLock()
    private let stateFileName = "anp-state-v1.json"

    public init(directory: URL = AnpDownloadStore.defaultDirectory()) {
        self.directory = directory
        try? FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
        Self.excludeFromBackup(directory)
    }

    public static func defaultDirectory() -> URL {
        IosLocalStore.defaultDirectory().appendingPathComponent("anp-weeks", isDirectory: true)
    }

    public func loadState() -> AnpStoreState {
        lock.lock()
        defer { lock.unlock() }
        return readStateLocked()
    }

    @discardableResult
    public func mutateState(_ change: (inout AnpStoreState) -> Void) -> AnpStoreState {
        lock.lock()
        defer { lock.unlock() }
        var state = readStateLocked()
        change(&state)
        writeStateLocked(state)
        return state
    }

    /// Called off the main actor only after a manual listing and a complete or partial import.
    /// Inspect the exact durable file and read back the update before presenting a positive result.
    func confirmManualWeek(_ week: AnpSurveyWeekRef, checkedAt: Int64) throws {
        lock.lock()
        defer { lock.unlock() }
        var state = readStateLocked()
        guard checkedAt > 0, AnpOfficialRules.latestWeek(state.manifests) == week,
              let manifest = state.manifests.first(where: { $0.week == week }),
              manifest.averageRowCount > 0, let data = averagesDataLocked(manifest),
              let rows = try? JSONDecoder().decode([AnpMunicipalityAverage].self, from: data),
              rows.count == manifest.averageRowCount else { throw AnpStoreError.writeFailed }
        let check = AnpManualVerification(weekId: week.id, verifiedAtEpochSeconds: checkedAt)
        state.verification = check
        do {
            try write(JSONEncoder().encode(state), to: stateUrl())
            guard readStateLocked().verification == check else { throw AnpStoreError.writeFailed }
        } catch {
            throw AnpStoreError.writeFailed
        }
    }

    /// Downloaded weeks, newest first.
    public func manifests() -> [AnpWeekManifest] {
        loadState().manifests.sorted { $0.week > $1.week }
    }

    public func manifest(weekId: String) -> AnpWeekManifest? {
        loadState().manifests.first { $0.week.id == weekId }
    }

    /// Persists what came of a week. A file that did not come keeps the copy of it that is already here.
    public func save(
        entry: AnpSurveyCatalogEntry,
        summary: AnpSummaryImport?,
        summarySource: AnpSourceFileDigest?,
        stations: AnpStationImport?,
        stationSource: AnpSourceFileDigest?,
        scope: BrazilianState?,
        now: Date = Date()
    ) throws -> AnpWeekManifest {
        lock.lock()
        defer { lock.unlock() }
        var state = readStateLocked()
        var manifest = state.manifests.first { $0.week == entry.week } ?? .empty(entry.week, now: now)
        manifest.publishedOnIso = entry.publishedOnIso
        manifest.operationalNote = entry.operationalNote
        return try commitLocked(
            manifest, averages: summary.flatMap { rows in summarySource.map { (rows, $0) } },
            stations: stations.flatMap { rows in stationSource.flatMap { source in scope.map { (rows, source, $0) } } }, in: &state
        )
    }

    /// On first run the state is chosen *after* the national summary. Keep that
    /// file intact if the second transfer, decoding or metadata write fails.
    public func addStationDetail(
        week: AnpSurveyWeekRef, detail: AnpStationImport, source: AnpSourceFileDigest, scope: BrazilianState
    ) throws -> AnpWeekManifest {
        lock.lock()
        defer { lock.unlock() }
        var state = readStateLocked()
        guard let current = state.manifests.first(where: { $0.week == week }),
              !current.hasAverages || averagesDataLocked(current) != nil else { throw AnpStoreError.writeFailed }
        return try commitLocked(current, averages: nil, stations: (detail, source, scope), in: &state)
    }

    /// The rows are written before the state that names them, so an interruption leaves what was there.
    private func commitLocked(
        _ current: AnpWeekManifest, averages: (rows: AnpSummaryImport, source: AnpSourceFileDigest)?,
        stations: (rows: AnpStationImport, source: AnpSourceFileDigest, scope: BrazilianState)?, in state: inout AnpStoreState
    ) throws -> AnpWeekManifest {
        guard averages != nil || stations != nil,
              stations.map({ new in new.rows.stations.allSatisfy { $0.state == new.scope } }) ?? true else {
            throw AnpStoreError.writeFailed
        }
        var manifest = current
        var written: [URL] = []
        var replaced: URL?
        do {
            if let averages {
                let data = try JSONEncoder().encode(averages.rows.averages)
                written.append(averagesUrl(current.id))
                try write(data, to: averagesUrl(current.id))
                manifest.summarySource = averages.source
                manifest.averageRowCount = averages.rows.averages.count
                manifest.quarantinedRowCount = averages.rows.quarantinedRows + (current.stationQuarantineCount ?? 0)
                manifest.averagesFileSha256 = AnpDigest.sha256Hex(data)
                manifest.averagesFileBytes = Int64(data.count)
            }
            if let stations {
                let data = try JSONEncoder().encode(stations.rows.stations)
                let alternate = current.hasStationData && current.alternateStationFile != true
                if current.hasStationData { replaced = stationsUrl(current.id, alternate: !alternate) }
                written.append(stationsUrl(current.id, alternate: alternate))
                try write(data, to: stationsUrl(current.id, alternate: alternate))
                manifest.removeStations()
                manifest.stationSource = stations.source
                manifest.stationScope = stations.scope
                manifest.stationRowCount = stations.rows.stations.count
                manifest.quarantinedRowCount += stations.rows.quarantinedRows
                manifest.stationsFileSha256 = AnpDigest.sha256Hex(data)
                manifest.stationsFileBytes = Int64(data.count)
                manifest.alternateStationFile = alternate ? true : nil
                manifest.stationQuarantineCount = stations.rows.quarantinedRows
                manifest.stationRowsByFuel = Dictionary(
                    stations.rows.rowsByFuel.map { ($0.key.rawValue, $0.value) }, uniquingKeysWith: { first, _ in first }
                )
            }
            state.manifests.removeAll { $0.week == current.week }
            state.manifests.append(manifest)
            state.refusedFiles.removeAll { file in
                file.week == current.week && (file.kind == .weeklySummary ? averages != nil : stations != nil)
            }
            if state.verification?.weekId != AnpOfficialRules.latestWeek(state.manifests)?.id { state.verification = nil }
            try write(JSONEncoder().encode(state), to: stateUrl())
        } catch {
            for file in written { try? FileManager.default.removeItem(at: file) }
            throw AnpStoreError.writeFailed
        }
        if let replaced { try? FileManager.default.removeItem(at: replaced) }
        return manifest
    }

    private static let maxRefusedFiles = 16

    /// Remembers a file that could not be used, so that the home screen can say it and an automatic check knows it.
    func noteRefused(_ file: AnpRefusedFile) {
        mutateState { state in
            state.refusedFiles.removeAll { $0 == file }
            state.refusedFiles = Array((state.refusedFiles + [file]).suffix(Self.maxRefusedFiles))
        }
    }

    public func wasRefused(_ url: String) -> Bool { loadState().refusedFiles.contains { $0.url == url } }

    /// Verified municipality averages of a week, or nil when missing or corrupt.
    public func averages(weekId: String) -> [AnpMunicipalityAverage]? {
        lock.lock()
        defer { lock.unlock() }
        guard let manifest = readStateLocked().manifests.first(where: { $0.week.id == weekId }), manifest.hasAverages else {
            return nil
        }
        guard let data = averagesDataLocked(manifest),
              let rows = try? JSONDecoder().decode([AnpMunicipalityAverage].self, from: data) else {
            dropLocked(weekId: weekId)
            return nil
        }
        return rows
    }

    /// Verified station prices of a week (its downloaded state only), or nil.
    public func stations(weekId: String) -> [AnpStationWeekPrice]? {
        lock.lock()
        defer { lock.unlock() }
        guard let manifest = readStateLocked().manifests.first(where: { $0.week.id == weekId }),
              let sha = manifest.stationsFileSha256, let bytes = manifest.stationsFileBytes else { return nil }
        let file = stationsUrl(weekId, alternate: manifest.alternateStationFile == true)
        guard let data = verifiedLocked(file, sha256: sha, bytes: bytes),
              let rows = try? JSONDecoder().decode([AnpStationWeekPrice].self, from: data) else {
            dropLocked(weekId: weekId)
            return nil
        }
        return rows
    }

    /// Rows by fuel of the last kept week with averages, leaving out `week`: the size to compare a new summary with.
    func averageRowsByFuel(beside week: AnpSurveyWeekRef) -> [FuelProduct: Int] {
        for other in manifests() where other.week != week {
            guard let rows = averages(weekId: other.id), !rows.isEmpty else { continue }
            return Dictionary(rows.map { ($0.product, 1) }, uniquingKeysWith: +)
        }
        return [:]
    }

    /// The same for the station files. A file kept by an older version has no count and compares with nothing.
    func stationRowsByFuel(beside week: AnpSurveyWeekRef) -> [FuelProduct: Int] {
        let last = manifests().first { $0.week != week && $0.hasStationData }
        return Dictionary(
            (last?.stationRowsByFuel ?? [:]).compactMap { code, rows in FuelProduct(rawValue: code).map { ($0, rows) } },
            uniquingKeysWith: { first, _ in first }
        )
    }

    public func delete(weekId: String) {
        lock.lock()
        defer { lock.unlock() }
        dropLocked(weekId: weekId)
    }

    /// BR-013: keep station rows for the newest weeks that have them. Municipal averages stay.
    /// The manifests are committed before any file goes, so an interruption never leaves a
    /// week pointing at a missing file. The week on screen keeps its detail.
    @discardableResult
    public func applyStationRetention(weeks: Int, displayed: String? = nil) throws -> Int {
        lock.lock()
        defer { lock.unlock() }
        var state = readStateLocked()
        let expired = state.manifests.filter { $0.stationsFileSha256 != nil }
            .sorted { $0.week > $1.week }
            .dropFirst(max(1, weeks))
            .map(\.week.id)
            .filter { $0 != displayed }
        guard !expired.isEmpty else { return 0 }
        state.manifests = state.manifests.compactMap { manifest in
            guard expired.contains(manifest.id) else { return manifest }
            var kept = manifest
            kept.removeStations()
            return kept.hasAverages ? kept : nil
        }
        do {
            try write(JSONEncoder().encode(state), to: stateUrl())
        } catch {
            throw AnpStoreError.writeFailed
        }
        for weekId in expired {
            try? FileManager.default.removeItem(at: stationsUrl(weekId))
            try? FileManager.default.removeItem(at: stationsUrl(weekId, alternate: true))
        }
        return expired.count
    }

    /// Removes every downloaded survey. The catalog check date and alert history stay.
    public func deleteAllWeeks() throws {
        lock.lock()
        defer { lock.unlock() }
        var state = readStateLocked()
        let weekIds = state.manifests.map(\.week.id)
        state.manifests.removeAll()
        state.refusedFiles.removeAll()
        state.verification = nil
        do {
            try write(JSONEncoder().encode(state), to: stateUrl())
        } catch {
            throw AnpStoreError.writeFailed
        }
        weekIds.forEach(removeFilesLocked)
    }

    public func storedBytes() -> Int64 {
        manifests().reduce(0) { $0 + $1.storedBytes }
    }

    // MARK: - Locked helpers

    private func readStateLocked() -> AnpStoreState {
        guard let data = try? Data(contentsOf: stateUrl()),
              let state = try? JSONDecoder().decode(AnpStoreState.self, from: data) else {
            return AnpStoreState()
        }
        return state
    }

    private func writeStateLocked(_ state: AnpStoreState) {
        guard let data = try? JSONEncoder().encode(state) else { return }
        try? write(data, to: stateUrl())
    }

    private func averagesDataLocked(_ manifest: AnpWeekManifest) -> Data? {
        guard let sha256 = manifest.averagesFileSha256, let bytes = manifest.averagesFileBytes else { return nil }
        return verifiedLocked(averagesUrl(manifest.id), sha256: sha256, bytes: bytes)
    }

    private func verifiedLocked(_ url: URL, sha256: String, bytes: Int64) -> Data? {
        guard let data = try? Data(contentsOf: url), Int64(data.count) == bytes,
              AnpDigest.sha256Hex(data) == sha256 else {
            return nil
        }
        return data
    }

    private func dropLocked(weekId: String) {
        removeFilesLocked(weekId: weekId)
        var state = readStateLocked()
        state.manifests.removeAll { $0.week.id == weekId }
        if state.verification?.weekId == weekId { state.verification = nil }
        writeStateLocked(state)
    }

    private func removeFilesLocked(weekId: String) {
        try? FileManager.default.removeItem(at: averagesUrl(weekId))
        try? FileManager.default.removeItem(at: stationsUrl(weekId))
        try? FileManager.default.removeItem(at: stationsUrl(weekId, alternate: true))
    }

    private func write(_ data: Data, to url: URL) throws {
        try data.write(to: url, options: .atomic)
        Self.excludeFromBackup(url)
    }

    private func stateUrl() -> URL { directory.appendingPathComponent(stateFileName) }
    private func averagesUrl(_ weekId: String) -> URL { directory.appendingPathComponent("\(weekId).averages.json") }
    private func stationsUrl(_ weekId: String, alternate: Bool = false) -> URL {
        directory.appendingPathComponent(weekId + (alternate ? ".alternate.stations.json" : ".stations.json"))
    }

    private static func excludeFromBackup(_ url: URL) {
        var mutableUrl = url
        var values = URLResourceValues()
        values.isExcludedFromBackup = true
        try? mutableUrl.setResourceValues(values)
    }
}
