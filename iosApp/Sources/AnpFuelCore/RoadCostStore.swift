import CryptoKit
import Foundation

/// Last good copy of each public payload. Swift port of Android `RoadCostStore.kt`. The body and its record are
/// two files; the record carries the body's hash, so an interrupted write reads as no copy.
/// Zero postfix unwrap operators anywhere in this file.
public final class RoadCostStore: @unchecked Sendable {
    public struct Entry: Equatable, Sendable {
        public let body: Data
        public let etag: String?
        public let checkedAt: Int64
    }

    private struct Record: Codable {
        let sha256: String
        let checkedAt: Int64
        let etag: String?
    }

    static let tripPrefix = "trip-"
    static let maxTrips = 20
    private static let bodySuffix = ".json"
    private static let recordSuffix = ".meta"

    private let directory: URL
    private let lock = NSLock()

    /// The cities of a trip are the person's own business, so the copies stay out of backups.
    public init(directory: URL = IosLocalStore.defaultDirectory().appendingPathComponent("road-costs", isDirectory: true)) {
        self.directory = directory
    }

    public func load(_ name: String) -> Entry? {
        lock.lock()
        defer { lock.unlock() }
        guard let data = try? Data(contentsOf: recordFile(name)),
              let record = try? JSONDecoder().decode(Record.self, from: data),
              let body = try? Data(contentsOf: bodyFile(name)), Self.hash(body) == record.sha256 else { return nil }
        return Entry(body: body, etag: record.etag, checkedAt: record.checkedAt)
    }

    public func save(_ name: String, body: Data, etag: String?, checkedAt: Int64) throws {
        lock.lock()
        defer { lock.unlock() }
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
        var folder = directory
        var values = URLResourceValues()
        values.isExcludedFromBackup = true
        try? folder.setResourceValues(values)
        try body.write(to: bodyFile(name), options: .atomic)
        try write(Record(sha256: Self.hash(body), checkedAt: checkedAt, etag: etag), name: name)
        prune()
    }

    /// The server confirmed the copy; only the date changes.
    public func touch(_ name: String, entry: Entry, checkedAt: Int64) throws {
        lock.lock()
        defer { lock.unlock() }
        try write(Record(sha256: Self.hash(entry.body), checkedAt: checkedAt, etag: entry.etag), name: name)
    }

    private func write(_ record: Record, name: String) throws {
        try JSONEncoder().encode(record).write(to: recordFile(name), options: .atomic)
    }

    private func prune() {
        let files = (try? FileManager.default.contentsOfDirectory(
            at: directory, includingPropertiesForKeys: [.contentModificationDateKey]
        )) ?? []
        let trips = files
            .filter { $0.lastPathComponent.hasPrefix(Self.tripPrefix) && $0.lastPathComponent.hasSuffix(Self.bodySuffix) }
            .map { file -> (file: URL, changed: Date) in
                (file, (try? file.resourceValues(forKeys: [.contentModificationDateKey]))?.contentModificationDate ?? .distantPast)
            }
            .sorted { ($0.changed, $0.file.lastPathComponent) > ($1.changed, $1.file.lastPathComponent) }
        for trip in trips.dropFirst(Self.maxTrips) {
            let name = String(trip.file.lastPathComponent.dropLast(Self.bodySuffix.count))
            try? FileManager.default.removeItem(at: recordFile(name))
            try? FileManager.default.removeItem(at: trip.file)
        }
    }

    private func bodyFile(_ name: String) -> URL { directory.appendingPathComponent(name + Self.bodySuffix) }

    private func recordFile(_ name: String) -> URL { directory.appendingPathComponent(name + Self.recordSuffix) }

    private static func hash(_ body: Data) -> String {
        SHA256.hash(data: body).map { byte in
            let text = String(byte, radix: 16)
            return text.count == 1 ? "0" + text : text
        }.joined()
    }
}

/// JSON catalogs shipped with the app for the first run without network; the files are the ones of Android.
public enum ShippedRoadCosts {
    public static let fileExtension = "seed"

    public static func read(_ name: String, bundle: Bundle = .main) -> Data? {
        bundle.url(forResource: name, withExtension: fileExtension).flatMap { try? Data(contentsOf: $0) }
    }
}
