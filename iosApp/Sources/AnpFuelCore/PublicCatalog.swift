import Foundation

/// B-BR-IOS-CATALOG. Android `SyncPublicCatalogUseCase`: an optional, complete copy of the
/// selected city's public station directory. Never station details, contributions or location.
public enum PublicCatalogRule {
    public static let refreshSeconds: Int64 = 86_400
    /// Android's periodic worker waits this long between attempts.
    public static let retrySeconds: TimeInterval = 15 * 60
    public static let maxPages = 60

    public static func isDue(savedAt: Int64?, now: Int64) -> Bool {
        guard let savedAt, savedAt <= now else { return true }
        return now - savedAt >= refreshSeconds
    }

    /// Every page of the city, or nil when the choice changed or the listing did not end.
    /// A partial traversal is never returned, so it cannot be shown as the whole city.
    public static func collect(
        maxPages: Int = PublicCatalogRule.maxPages,
        page: (String?) async throws -> StationDirectoryPage,
        current: @Sendable @MainActor () -> Bool
    ) async throws -> [StationRecord]? {
        var stations: [StationRecord] = []
        var ids = Set<String>()
        var cursors = Set<String>()
        var cursor: String?
        for _ in 0..<maxPages {
            try Task.checkCancellation()
            guard await current() else { return nil }
            let result = try await page(cursor)
            stations.append(contentsOf: result.stations.filter { ids.insert($0.id).inserted })
            guard let next = result.nextCursor, !next.isEmpty else { return await current() ? stations : nil }
            guard cursors.insert(next).inserted else { throw HttpClientError.invalidJson }
            cursor = next
        }
        return nil
    }
}

/// One city at a time in its own file, so ordinary cache reads never decode it.
public final class PublicCatalogStore: @unchecked Sendable {
    private let fileUrl: URL
    private let lock = NSLock()

    public init(directory: URL = IosLocalStore.defaultDirectory()) {
        try? FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
        fileUrl = directory.appendingPathComponent("public-catalog-v1.json")
    }

    public func directory(origin: String, municipalityCode: String) -> CachedDirectory? {
        lock.lock()
        defer { lock.unlock() }
        guard let data = try? Data(contentsOf: fileUrl),
              let held = try? JSONDecoder().decode(CachedDirectory.self, from: data),
              held.origin == origin, held.municipalityCode == municipalityCode else { return nil }
        return held
    }

    public func save(origin: String, municipalityCode: String, stations: [StationRecord], now: Date = Date()) throws {
        let data = try JSONEncoder().encode(CachedDirectory(
            origin: origin, municipalityCode: municipalityCode,
            savedAtEpochSeconds: Int64(now.timeIntervalSince1970), stations: stations
        ))
        lock.lock()
        defer { lock.unlock() }
        try data.write(to: fileUrl, options: .atomic)
        var url = fileUrl
        var values = URLResourceValues()
        values.isExcludedFromBackup = true
        try? url.setResourceValues(values)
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
}
