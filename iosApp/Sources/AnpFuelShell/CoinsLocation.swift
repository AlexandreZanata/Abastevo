import AnpFuelCore
import CoreLocation
import Foundation

/// The position for Abastevo Coins: with the photo of a member, while the camera is open (B-BR-LOC-05), and for the
/// missions near the phone. It reads one position at a time, only with the permission the person already gave, and never
/// in the background. Nothing here is written down.
@MainActor
final class CoinsLocation: NSObject, CoinsLocating, PresenceFixSource, @preconcurrency CLLocationManagerDelegate {
    enum Access: Equatable {
        case undecided, denied, approximate, precise

        var allowsReading: Bool { self == .approximate || self == .precise }
    }

    /// A new position while the camera stays open. The receipt takes one of the last minute.
    private static let pause: Duration = .seconds(10)
    private static let pauseAfterFailure: Duration = .seconds(2)
    private static let validity: TimeInterval = 60

    private let manager = CLLocationManager()
    private(set) var newestFix: PresenceFix?
    private var isLooking = false
    private var isReading = false
    private var nextRead: Task<Void, Never>?
    private var questions: [CheckedContinuation<Void, Never>] = []

    override init() {
        super.init()
        manager.delegate = self
        manager.desiredAccuracy = kCLLocationAccuracyBest
    }

    var access: Access {
        switch manager.authorizationStatus {
        case .notDetermined: return .undecided
        case .authorizedWhenInUse, .authorizedAlways:
            return manager.accuracyAuthorization == .fullAccuracy ? .precise : .approximate
        default: return .denied
        }
    }

    var canRead: Bool { access.allowsReading }
    var isPrecise: Bool { access == .precise }
    var canAsk: Bool { access == .undecided }

    /// The question of the system, once. A person who answered before changes it in the settings.
    func ask() async {
        guard access == .undecided else { return }
        await withCheckedContinuation { waiting in
            questions.append(waiting)
            if questions.count == 1 { manager.requestWhenInUseAuthorization() }
        }
    }

    // MARK: While the camera is open

    func start() {
        guard !isLooking else { return }
        isLooking = true
        read()
    }

    func stop() {
        isLooking = false
        nextRead?.cancel()
        nextRead = nil
        newestFix = nil
    }

    // MARK: Near the phone

    /// Nil without permission or when no position came in time; the read then goes on for the next call.
    func position(within wait: TimeInterval) async -> (latitude: Double, longitude: Double)? {
        guard access.allowsReading else { return nil }
        let end = Date.now.addingTimeInterval(wait)
        if fresh == nil { read() }
        while !Task.isCancelled {
            if let fix = fresh {
                if !isLooking { newestFix = nil }
                return (fix.latitude, fix.longitude)
            }
            guard isReading, .now < end else { return nil }
            try? await Task.sleep(for: .milliseconds(100))
        }
        return nil
    }

    private var fresh: PresenceFix? {
        newestFix.flatMap { (0...Self.validity).contains(Date.now.timeIntervalSince($0.capturedAt)) ? $0 : nil }
    }

    private func read() {
        guard !isReading, access.allowsReading else { return }
        isReading = true
        manager.requestLocation()
    }

    private func readAgain(after pause: Duration) {
        isReading = false
        guard isLooking else { return }
        nextRead?.cancel()
        nextRead = Task { [weak self] in
            try? await Task.sleep(for: pause)
            guard !Task.isCancelled, let self, self.isLooking else { return }
            self.read()
        }
    }

    // MARK: Answers of the system

    func locationManager(_ manager: CLLocationManager, didUpdateLocations locations: [CLLocation]) {
        if let fix = locations.last {
            newestFix = PresenceFix(
                latitude: fix.coordinate.latitude, longitude: fix.coordinate.longitude, accuracyMeters: fix.horizontalAccuracy,
                capturedAt: fix.timestamp, sourceIsKnown: fix.sourceInformation != nil,
                isSimulated: fix.sourceInformation?.isSimulatedBySoftware == true
            ).keeping(newestFix, at: .now)
        }
        readAgain(after: Self.pause)
    }

    func locationManager(_ manager: CLLocationManager, didFailWithError error: Error) {
        readAgain(after: Self.pauseAfterFailure)
    }

    func locationManagerDidChangeAuthorization(_ manager: CLLocationManager) {
        guard manager.authorizationStatus != .notDetermined else { return }
        let answered = questions
        questions = []
        answered.forEach { $0.resume() }
        if isLooking { read() }
    }
}
