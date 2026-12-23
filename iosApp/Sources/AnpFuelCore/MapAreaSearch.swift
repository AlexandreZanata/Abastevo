import Foundation

/// The stations around the middle of the map (Android `MapDiscoveryViewModel.onViewport`): one read, 300 ms after the map
/// stops. Neither the place nor the answer is ever stored, because together they tell where a person looked.
@MainActor
public final class MapAreaSearch {
    public private(set) var stations: [StationRecord] = [] {
        didSet { if stations != oldValue { onChange?(stations) } }
    }
    public var onChange: (([StationRecord]) -> Void)?

    private let pause: @Sendable () async throws -> Void
    private var area: MapSearchArea?
    private var running: Task<Void, Never>?

    public init(pause: @escaping @Sendable () async throws -> Void = { try await Task.sleep(for: .milliseconds(300)) }) {
        self.pause = pause
    }

    /// The map stopped here. A read for an earlier place is cancelled.
    public func show(_ next: MapSearchArea, read: @escaping @MainActor (MapSearchArea) async throws -> [StationRecord]) {
        guard next != area else { return }
        area = next
        let earlier = running
        earlier?.cancel()
        running = Task { [weak self, pause] in
            let settled = (try? await pause()) != nil
            // Even a cancelled read counts until it ends, so two never run together.
            await earlier?.value
            guard settled, !Task.isCancelled else { return }
            let rows = try? await read(next)
            guard !Task.isCancelled, let self, self.area == next else { return }
            if let rows { self.stations = rows } else { self.area = nil }
        }
    }

    /// The map is not on screen. Its pins stay for the return.
    public func stop() {
        running?.cancel()
        area = nil
    }

    /// Another city, account or server.
    public func clear() {
        stop()
        stations = []
    }

    /// Everything already asked has an answer.
    func settle() async { await running?.value }
}
