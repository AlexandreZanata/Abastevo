import Foundation

/// One reading of the two clocks of the phone. The monotonic one keeps counting while the phone sleeps.
public struct DriverClock: Codable, Equatable, Sendable {
    public let elapsedMillis: Int64
    public let utcMillis: Int64

    public init(elapsedMillis: Int64, utcMillis: Int64) {
        self.elapsedMillis = elapsedMillis
        self.utcMillis = utcMillis
    }

    /// A restart of the phone sets the monotonic clock back, which `DriverShiftClock` reads as a gap.
    public static func now() -> DriverClock {
        var time = timespec()
        clock_gettime(CLOCK_MONOTONIC_RAW, &time)
        return DriverClock(
            elapsedMillis: Int64(time.tv_sec) * 1_000 + Int64(time.tv_nsec) / 1_000_000,
            utcMillis: Int64(Date().timeIntervalSince1970 * 1_000)
        )
    }
}

/// Worked time of one shift (Android `DriverShift`). Time that no checkpoint covered is never
/// counted by itself: it becomes a gap, and the driver says how much of it was work.
public struct DriverShiftClock: Codable, Equatable, Sendable {
    public enum State: String, Codable, Sendable {
        case running, paused, closed, recoveryRequired
    }

    public enum Action: Equatable, Sendable {
        case pause, resume, end, checkpoint, recover
    }

    /// Android keeps one checkpoint every 30 s and accepts at most 60 s without one.
    public static let checkpointSeconds: Double = 30
    static let maximumCheckpointGapMillis: Int64 = 60_000
    static let wallToleranceMillis: Int64 = 1_000
    static let maximumGaps = 50

    public struct Gap: Codable, Equatable, Identifiable, Sendable {
        public enum Reason: String, Codable, Sendable {
            case processRecovery = "process-recovery"
            case clockDiscontinuity = "clock-discontinuity"
            case checkpointGap = "checkpoint-gap"
        }

        public let id: String
        public let reason: Reason
        public let previous: DriverClock
        public let next: DriverClock

        /// Nil when the clock went back, so nobody can say how long the gap was.
        public var wallMillis: Int64? {
            let (wall, overflow) = next.utcMillis.subtractingReportingOverflow(previous.utcMillis)
            return overflow || wall < 0 ? nil : wall
        }
    }

    public private(set) var state: State
    public private(set) var last: DriverClock
    public private(set) var activeMillis: Int64
    /// Gaps the driver has not reviewed yet. A reviewed one leaves its minutes in `activeMillis`.
    public private(set) var gaps: [Gap]

    public var activeMinutes: Int { Int(activeMillis / 60_000) }

    public init(startedAt clock: DriverClock) {
        state = .running
        last = clock
        activeMillis = 0
        gaps = []
    }

    /// A shift saved before the clock existed: all of its time awaits the driver's review.
    public static func recovering(startedAtMillis: Int64, now: DriverClock, gapId: String) -> DriverShiftClock {
        var clock = DriverShiftClock(startedAt: DriverClock(elapsedMillis: 0, utcMillis: startedAtMillis))
        clock.openGap(gapId, .processRecovery, now)
        return clock
    }

    /// Refuses an action the state does not allow. `gapId` names the gap this action may open.
    public func applying(_ action: Action, at now: DriverClock, gapId: String) throws -> DriverShiftClock {
        if action == .end, !gaps.isEmpty { throw DriverWorkError.gapsPending }
        guard allows(action) else { throw DriverWorkError.shiftChanged }
        var next = self
        if action == .recover, state == .running {
            try next.openGapChecked(gapId, .processRecovery, now)
            return next
        }
        let (mono, monoOverflow) = now.elapsedMillis.subtractingReportingOverflow(last.elapsedMillis)
        let (wall, wallOverflow) = now.utcMillis.subtractingReportingOverflow(last.utcMillis)
        guard !monoOverflow, !wallOverflow, mono >= 0, wall >= 0, abs(wall - mono) <= Self.wallToleranceMillis else {
            try next.openGapChecked(gapId, .clockDiscontinuity, now)
            return next
        }
        if state == .running, mono > Self.maximumCheckpointGapMillis {
            try next.openGapChecked(gapId, .checkpointGap, now)
            return next
        }
        if state == .running { next.activeMillis = try Self.sum(activeMillis, mono) }
        next.last = now
        switch action {
        case .resume, .checkpoint: next.state = .running
        case .pause, .recover: next.state = .paused
        case .end: next.state = .closed
        }
        return next
    }

    /// Counts the minutes the driver confirms for a gap, never more than the gap itself.
    public func reviewing(gapId: String, workedMinutes: Int64, at now: DriverClock) throws -> DriverShiftClock {
        guard state == .recoveryRequired || state == .paused,
              let index = gaps.firstIndex(where: { $0.id == gapId }) else {
            throw DriverWorkError.gapMissing
        }
        guard workedMinutes >= 0, workedMinutes <= Int64.max / 60_000 else { throw DriverWorkError.gapMinutes }
        let worked = workedMinutes * 60_000
        if worked > (gaps[index].wallMillis ?? 0) { throw DriverWorkError.gapTooLong }
        var next = self
        next.gaps.remove(at: index)
        next.activeMillis = try Self.sum(activeMillis, worked)
        next.state = .paused
        next.last = now
        return next
    }

    private func allows(_ action: Action) -> Bool {
        switch action {
        case .resume: return state == .paused
        case .pause, .checkpoint: return state == .running
        case .end, .recover: return state == .running || state == .paused
        }
    }

    private mutating func openGapChecked(_ id: String, _ reason: Gap.Reason, _ now: DriverClock) throws {
        guard gaps.count < Self.maximumGaps else { throw DriverWorkError.gapsPending }
        openGap(id, reason, now)
    }

    private mutating func openGap(_ id: String, _ reason: Gap.Reason, _ now: DriverClock) {
        gaps.append(Gap(id: id, reason: reason, previous: last, next: now))
        state = .recoveryRequired
        last = now
    }

    private static func sum(_ lhs: Int64, _ rhs: Int64) throws -> Int64 {
        let (total, overflow) = lhs.addingReportingOverflow(rhs)
        guard !overflow else { throw DriverWorkError.shiftChanged }
        return total
    }
}
