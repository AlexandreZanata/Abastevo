import Foundation

/// A position of the phone for one photo receipt. It never prints.
public struct PresenceFix: Equatable, Sendable, CustomStringConvertible {
    public var latitude: Double
    public var longitude: Double
    public var accuracyMeters: Double
    public var capturedAt: Date
    /// iOS told whether the position is simulated.
    public var sourceIsKnown: Bool
    public var isSimulated: Bool

    public init(latitude: Double, longitude: Double, accuracyMeters: Double, capturedAt: Date, sourceIsKnown: Bool, isSimulated: Bool) {
        self.latitude = latitude
        self.longitude = longitude
        self.accuracyMeters = accuracyMeters
        self.capturedAt = capturedAt
        self.sourceIsKnown = sourceIsKnown
        self.isSimulated = isSimulated
    }

    public var description: String { "PresenceFix(private)" }

    /// The server refuses more than 120 s; half of it leaves room for a slow network and clock.
    static let maxAge: TimeInterval = 60

    /// Real, recent and precise. The decision of the server remains the one that counts.
    func isEligible(at now: Date) -> Bool {
        let age = now.timeIntervalSince(capturedAt)
        return sourceIsKnown && !isSimulated && latitude.isFinite && abs(latitude) <= 90 && longitude.isFinite && abs(longitude) <= 180
            && (0...100).contains(accuracyMeters) && (0...Self.maxAge).contains(age)
    }

    /// The one to remember after this answer: a position too coarse for a receipt never hides a better one that still serves.
    public func keeping(_ known: PresenceFix?, at now: Date) -> PresenceFix {
        guard let known, known.isEligible(at: now), !(0...100).contains(accuracyMeters) else { return self }
        return known
    }

    /// The server derives a band from it and keeps nothing else.
    var evidence: [String: Any] {
        [
            "verdict": "VERIFIED", "permission_granted": true, "has_fix": true, "source_info_present": sourceIsKnown,
            "simulated": isSimulated, "accuracy_m": accuracyMeters, "manual": false,
            "captured_at": CommunityWire.formatRfc3339Millis(Int64(capturedAt.timeIntervalSince1970 * 1000)),
            "lat": latitude, "lon": longitude,
        ]
    }
}

/// Where the position comes from. It never asks for a permission.
@MainActor
public protocol PresenceFixSource: AnyObject {
    /// The newest position, or nil without permission or before the first one.
    var newestFix: PresenceFix? { get }
    /// Looks for the position until `stop`.
    func start()
    func stop()
}

/// B-BR-COIN-03 and B-BR-LOC-05: only an account that joined Abastevo Coins sends its position with the
/// photo receipt, and only a real, recent and precise one. Everyone else never causes a location read
/// here. The fix lives for this one request; nothing keeps or logs it.
@MainActor
public final class CoinsPresence {
    /// The driver waits for the camera meanwhile.
    static let wait: TimeInterval = 3
    static let step: TimeInterval = 0.25
    /// The wallet may still be on its way when the camera opens, as after a new sign-in.
    static let joinedChecks = 10

    private let hasJoined: () -> Bool
    private let owner: () -> String?
    private let source: PresenceFixSource
    private let clock: () -> Date
    private let sleep: (TimeInterval) async -> Void

    public init(
        account: CoinsAccount, source: PresenceFixSource, clock: @escaping () -> Date = { Date() },
        sleep: @escaping (TimeInterval) async -> Void = { try? await Task.sleep(nanoseconds: UInt64($0 * 1_000_000_000)) }
    ) {
        hasJoined = { account.hasJoined }
        owner = { account.owner }
        self.source = source
        self.clock = clock
        self.sleep = sleep
    }

    /// The fix that goes with a photo receipt, or nil when the request must stay without location.
    public func fixForReceipt() async -> PresenceFix? {
        guard hasJoined() else { return nil }
        let person = owner()
        var waited: TimeInterval = 0
        while true {
            // Leaving or switching account during the wait takes the position back.
            guard !Task.isCancelled, hasJoined(), owner() == person else { return nil }
            if let fix = source.newestFix, fix.isEligible(at: clock()) { return fix }
            guard waited < Self.wait else { return nil }
            await sleep(Self.step)
            waited += Self.step
        }
    }

    /// Runs while the camera is open and ends with it: a first fix often takes longer than the shutter may
    /// wait. Nothing happens for who sends no location.
    public func whileCameraIsOpen() async {
        for _ in 0..<Self.joinedChecks {
            if Task.isCancelled { return }
            if hasJoined() {
                source.start()
                defer { source.stop() }
                while !Task.isCancelled { await sleep(1) }
                return
            }
            await sleep(1)
        }
    }
}
