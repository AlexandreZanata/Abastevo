import CoreGraphics
import SwiftUI
import AnpFuelCore

/// Name and photo of the signed-in person at the top of the profile (Android `ProfileHeaderViewModel`).
///
/// The device copy shows first. A request goes out only when that copy is missing or old, and never twice in a
/// minute after a failure, so changing tabs costs nothing.
@MainActor
final class ProfileHeaderModel: ObservableObject {
    @Published private(set) var publicName: String?
    @Published private(set) var photo: CGImage?

    private static let failurePause: TimeInterval = 60
    private let store = OwnerDriverStore()
    private var scope: AccountDataExportScope?
    private var saved: OwnerDriverSnapshot?
    private var failedAt: Date?
    private var reading: UUID?

    /// Shows the device copy and reads what is missing.
    func open(on host: AppStateViewModel) async {
        guard host.currentAccountIdOrNil != nil else { return forget() }
        // The account is still there while a sign-in step runs or the network is off; the copy stays on screen.
        guard let owner = host.accountDataExportScope else { return }
        if owner != scope {
            forget()
            scope = owner
            show(store.load(owner))
        }
        guard let missing = OwnerDriverSnapshot.missing(saved, now: Self.now), reading == nil, !isPaused else { return }
        let ticket = UUID()
        reading = ticket
        defer { if reading == ticket { reading = nil } }
        do {
            var driver = saved?.driver
            if missing == .profile { driver = try await host.communityGateway.ownPublicDriver(scope: owner).driver }
            guard let driver, reading == ticket, scope == owner else { return }
            var bytes = driver.alias == saved?.driver.alias ? saved?.photo : nil
            if driver.hasPhoto, bytes == nil {
                // The name is worth keeping even when the photo does not arrive.
                record(driver, photo: nil, scope: owner)
                bytes = try await CommunityDriverDirectory(environment: host.snapshot.apiEnvironment).photo(driver)
            }
            guard reading == ticket, scope == owner else { return }
            record(driver, photo: bytes, scope: owner)
        } catch {
            if reading == ticket, !Task.isCancelled { failedAt = Date() }
        }
    }

    /// The owner's page has just read, published or removed the photo: the header follows without another request.
    func record(_ driver: CommunityDriver, photo: Data?, scope owner: AccountDataExportScope) {
        let snapshot = OwnerDriverSnapshot(driver: driver, photo: photo, readAt: Self.now)
        scope = owner
        store.save(snapshot, for: owner)
        show(snapshot)
    }

    /// The person changed the public name: the copy still shows the photo, but its name is old.
    func expire() {
        guard let scope, let saved else { return }
        let old = saved.expired
        store.save(old, for: scope)
        self.saved = old
    }

    /// Bytes already on the device for this driver, so the owner's page does not lose them when it only reads the name.
    func knownPhoto(of driver: CommunityDriver) -> Data? {
        saved?.driver.alias == driver.alias ? saved?.photo : nil
    }

    func purge() {
        store.purge()
        forget()
    }

    private var isPaused: Bool {
        guard let failedAt else { return false }
        return (0...Self.failurePause).contains(-failedAt.timeIntervalSinceNow)
    }

    private func show(_ snapshot: OwnerDriverSnapshot?) {
        if snapshot?.photo != saved?.photo || photo == nil {
            photo = snapshot?.photo.flatMap { try? CommunityAvatar.display($0, thumbnail: false) }
        }
        saved = snapshot
        publicName = snapshot?.driver.publicName
    }

    private func forget() {
        scope = nil
        saved = nil
        failedAt = nil
        reading = nil
        publicName = nil
        photo = nil
    }

    private static var now: Int64 { Int64(Date().timeIntervalSince1970 * 1_000) }
}
