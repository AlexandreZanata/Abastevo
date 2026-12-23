import Foundation

/// The signed-in person's own public name and photo, kept so that the profile opens complete and without a request.
public struct OwnerDriverSnapshot: Codable, Equatable, Sendable {
    public enum Missing: Equatable, Sendable { case profile, photo }

    static let lifetime: Int64 = 30 * 60_000

    public let driver: CommunityDriver
    public let photo: Data?
    let readAt: Int64

    public init(driver: CommunityDriver, photo: Data?, readAt: Int64) {
        self.driver = driver
        self.photo = driver.hasPhoto ? photo : nil
        self.readAt = readAt
    }

    /// The same copy, read again at the next opening.
    public var expired: OwnerDriverSnapshot { OwnerDriverSnapshot(driver: driver, photo: photo, readAt: 0) }

    /// What still has to be read, or nil when the device already holds a recent profile and its photo.
    public static func missing(_ saved: OwnerDriverSnapshot?, now: Int64) -> Missing? {
        guard let saved, (0...lifetime).contains(now - saved.readAt) else { return .profile }
        return saved.driver.hasPhoto && saved.photo == nil ? .photo : nil
    }
}

/// One protected file with the owner in its name. It never enters a backup, and logout or erasure removes it.
public final class OwnerDriverStore {
    private let root: URL

    public init(directory: URL = IosLocalStore.defaultDirectory()) {
        root = directory.appendingPathComponent("owner-driver", isDirectory: true)
    }

    private func file(_ scope: AccountDataExportScope) -> URL {
        let key = [scope.origin, scope.ownerScope].joined(separator: "\u{0}")
        return root.appendingPathComponent(IosDeviceProofSigner.sha256Hex(Data(key.utf8)))
    }

    public func load(_ scope: AccountDataExportScope) -> OwnerDriverSnapshot? {
        guard let data = try? Data(contentsOf: file(scope)), data.count <= 1_024 * 1_024 else { return nil }
        return try? JSONDecoder().decode(OwnerDriverSnapshot.self, from: data)
    }

    public func save(_ snapshot: OwnerDriverSnapshot, for scope: AccountDataExportScope) {
        purge()
        guard let data = try? JSONEncoder().encode(snapshot) else { return }
        try? FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        var folder = root
        var attributes = URLResourceValues()
        attributes.isExcludedFromBackup = true
        try? folder.setResourceValues(attributes)
        #if os(iOS)
        try? data.write(to: file(scope), options: [.atomic, .completeFileProtection])
        #else
        try? data.write(to: file(scope), options: .atomic)
        #endif
    }

    public func purge() {
        try? FileManager.default.removeItem(at: root)
    }
}
