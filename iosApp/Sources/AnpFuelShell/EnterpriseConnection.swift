import Foundation
import Network
import SwiftUI
import AnpFuelCore

/// Whether this iPhone has a network path, for company pages that ask the server only while connected.
@MainActor
final class EnterpriseConnection: ObservableObject {
    /// Starts as connected: the system answers within moments, and a page must not claim to be offline before that.
    @Published private(set) var isConnected = true
    private var monitor: NWPathMonitor?

    func watch() {
        #if DEBUG && targetEnvironment(simulator)
        if InterfaceTestData.showsCompany {
            isConnected = true
            return
        }
        #endif
        monitor?.cancel()
        let path = NWPathMonitor()
        monitor = path
        path.pathUpdateHandler = { [weak self, weak path] state in
            let isReady = state.status == .satisfied
            Task { @MainActor [weak self, weak path] in
                guard let self, let path, path === self.monitor else { return }
                self.isConnected = isReady
            }
        }
        path.start(queue: DispatchQueue(label: "com.anpfuel.company-connection"))
    }

    func stop() {
        monitor?.cancel()
        monitor = nil
    }

    /// The first answer of the system, or false when it does not come in time.
    static func current() async -> Bool {
        #if DEBUG && targetEnvironment(simulator)
        if InterfaceTestData.showsCompany { return true }
        #endif
        let path = NWPathMonitor()
        defer { path.cancel() }
        let states = AsyncStream<Bool> { continuation in
            path.pathUpdateHandler = { continuation.yield($0.status == .satisfied) }
            path.start(queue: DispatchQueue(label: "com.anpfuel.company-connection-once"))
            DispatchQueue.global().asyncAfter(deadline: .now() + 1) { continuation.finish() }
        }
        for await state in states { return state }
        return false
    }
}
