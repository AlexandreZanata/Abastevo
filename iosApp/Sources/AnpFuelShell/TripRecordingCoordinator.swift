import AnpFuelCore
import CoreLocation
import Foundation
import Observation

/// Records a trip the person started (Android `TripRecordingService`, B-BR-MAP25-05). The points go only to the owner's
/// protected file. A closed app never resumes; what was kept waits for "save" or "discard".
@MainActor
@Observable
final class TripRecordingCoordinator {
    enum Problem: Equatable {
        case locationBlocked, guidanceActive, recordingExists, ownerChanged, storage
    }

    private struct Run {
        let id = UUID()
        let name: String
        let scope: SavedMapScope
        let isCurrent: () -> Bool
        var last: SavedMapTripPoint?
    }

    /// Kept points of the recording still to be saved or discarded; nil when there is none.
    private(set) var keptPoints: Int?
    private(set) var isCollecting = false
    private(set) var problem: Problem?
    @ObservationIgnored private var run: Run?
    @ObservationIgnored private let location: ActiveNavigationLocation
    @ObservationIgnored private let store: SavedMapStore

    init(location: ActiveNavigationLocation, store: SavedMapStore) {
        self.location = location
        self.store = store
    }

    func start(name: String, in scope: SavedMapScope, guidanceActive: Bool, isCurrent: @escaping () -> Bool) {
        guard run == nil else { return }
        if guidanceActive {
            problem = .guidanceActive
            return
        }
        if keptPoints != nil {
            problem = .recordingExists
            return
        }
        problem = nil
        let started = Run(name: name, scope: scope, isCurrent: isCurrent)
        run = started
        location.start(consumer: .trip, activity: .otherNavigation) { [weak self] event in
            self?.receive(event, runId: started.id)
        }
    }

    /// Ends the location updates. The kept points stay for an explicit decision.
    func stopCollecting() {
        guard run != nil else { return }
        run = nil
        isCollecting = false
        location.stop(consumer: .trip)
    }

    /// Reads what this owner still has to decide. A recording of another owner ends here.
    func refresh(in scope: SavedMapScope?) {
        if let run {
            guard run.scope != scope else { return }
            fail(.ownerChanged)
        }
        do {
            keptPoints = try scope.flatMap { try store.recording(in: $0) }?.points.count
        } catch {
            keptPoints = nil
            problem = .storage
        }
    }

    private func fail(_ reason: Problem) {
        stopCollecting()
        problem = reason
    }

    private func receive(_ event: ActiveNavigationLocation.Event, runId: UUID) {
        guard let current = run, current.id == runId else { return }
        guard current.isCurrent() else {
            fail(.ownerChanged)
            return
        }
        switch event {
        case .requestingPermission, .weakSignal: break
        case .active: begin(current)
        case .permissionDenied, .serviceUnavailable: fail(.locationBlocked)
        case .fix(let fix): keep(fix)
        }
    }

    /// The file starts only once the location is allowed, so a refusal leaves nothing behind.
    private func begin(_ current: Run) {
        guard !isCollecting else { return }
        do {
            let now = Int64(Date().timeIntervalSince1970 * 1_000)
            guard try store.beginRecording(name: current.name, nowMillis: now, in: current.scope) != nil else {
                fail(.recordingExists)
                return
            }
            keptPoints = 0
            isCollecting = true
        } catch {
            fail(.storage)
        }
    }

    private func keep(_ fix: CLLocation) {
        guard isCollecting, let current = run, let kept = keptPoints, kept < SavedMapBounds.trackPoints else { return }
        let admitted = NavigationGuidanceFix(
            point: EvRoutePoint(latitude: fix.coordinate.latitude, longitude: fix.coordinate.longitude),
            accuracyMeters: fix.horizontalAccuracy, timestamp: fix.timestamp, receivedAt: Date(),
            receivedUptimeNanos: DispatchTime.now().uptimeNanoseconds
        )
        guard let admitted, let point = SavedTrackPolicy.point(
            from: admitted, altitudeMeters: fix.verticalAccuracy > 0 ? fix.altitude : nil, previous: current.last
        ) else { return }
        do {
            try store.appendRecording(point, in: current.scope)
            run?.last = point
            keptPoints = kept + 1
        } catch {
            fail(.storage)
        }
    }
}

extension TripRecordingCoordinator.Problem {
    var message: String {
        switch self {
        case .locationBlocked: String(localized: "map.recording.blocked")
        case .guidanceActive: String(localized: "android.map25_msg_guidance_active")
        case .recordingExists: String(localized: "android.map25_msg_recording_exists")
        case .ownerChanged: SavedMapError.scopeChanged.savedMessage
        case .storage: SavedMapError.localStorage.savedMessage
        }
    }
}
