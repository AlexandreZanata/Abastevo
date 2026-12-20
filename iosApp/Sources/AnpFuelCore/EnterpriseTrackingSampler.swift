import Foundation

/// Pure company sampling-v1. A location adapter must first establish authority to supply a report.
struct EnterpriseTrackingSampler: Equatable, Sendable, CustomStringConvertible {
    typealias Session = EnterpriseTrackingSession
    typealias Batch = EnterpriseTrackingBatch

    enum Outcome: Equatable, Sendable { case recorded, accepted, dropped, overflow, ignored }
    enum GapReason: Equatable, Sendable { case signalLost, providerDisabled, mockLocation }

    struct Gap: Equatable, Sendable {
        let reason: GapReason
        let start: Int64
        let end: Int64?
    }

    struct Observation: Sendable, CustomStringConvertible {
        let latitude: Double
        let longitude: Double
        let accuracy: Double?
        let speed: Double?
        let bearing: Double?
        let mock: Bool
        let elapsedMillis: Int64
        var description: String { "Observation(redacted)" }
    }

    struct Fix: Equatable, Sendable, CustomStringConvertible {
        let at: Int64
        let elapsed: Int64
        let latE7: Int64
        let lonE7: Int64
        let accuracy: Int64
        let speed: Int64?
        let bearing: Int64?
        let coarse: Bool
        var description: String { "Fix(redacted)" }

        func metres(from other: Fix) -> Double {
            let radians = Double.pi / 1_800_000_000
            let lat1 = Double(other.latE7) * radians
            let lat2 = Double(latE7) * radians
            let dLat = sin((lat2 - lat1) / 2)
            let dLon = sin(Double(lonE7 - other.lonE7) * radians / 2)
            let h = dLat * dLat + cos(lat1) * cos(lat2) * dLon * dLon
            return 2 * 6_371_008.8 * asin(min(1, sqrt(max(0, h))))
        }

        func shouldRecord(after last: Fix?, economy: Bool) -> Bool {
            guard let last else { return true }
            let interval = at - last.at
            if interval >= 120_000 { return true }
            if coarse { return false }
            if (speed ?? 0) < 150 { return metres(from: last) >= 50 }
            if interval >= (economy ? 30_000 : 10_000) { return true }
            guard !economy, interval >= 5_000, let bearing, let previous = last.bearing else { return false }
            let angle = abs(bearing - previous)
            return min(angle, 360 - angle) >= 30
        }
    }

    let reference: Session.Reference
    let trip: Session.Reference
    let owner: Session.Reference
    private(set) var bootId: String
    private(set) var pending: [Fix] = []
    private(set) var gaps: [Gap] = []
    private(set) var dropped = Batch.Dropped(accuracy: 0, stale: 0, jump: 0, mock: 0)
    private(set) var overflow: Int64 = 0
    private(set) var recorded: Int64 = 0
    private var lastAccepted: Fix?
    private var lastRecorded: Fix?
    private var mockSinceAccepted = false
    var description: String { "EnterpriseTrackingSampler(redacted)" }

    init(session: Session, bootId: String) throws {
        guard Batch.validBoot(bootId) else { throw Session.Failure.invalid }
        self.bootId = bootId
        reference = session.reference
        trip = session.trip
        owner = session.owner
    }

    private mutating func drop(accuracy: Int64 = 0, stale: Int64 = 0, jump: Int64 = 0, mock: Int64 = 0) -> Outcome {
        dropped = Batch.Dropped(accuracy: min(1_000_000, dropped.accuracy + accuracy), stale: min(1_000_000, dropped.stale + stale),
                                jump: min(1_000_000, dropped.jump + jump), mock: min(1_000_000, dropped.mock + mock))
        if mock > 0 { mockSinceAccepted = true }
        return .dropped
    }

    mutating func observe(session: Session, scope: String, trip current: Session.Trip, granted: Session.Permission,
                          visible: Bool, observation report: Observation, economy: Bool,
                          nowElapsed: Int64, nowWall: Int64) throws -> Outcome {
        guard session.reference == reference, session.trip == trip, session.owner == owner else { throw Session.Failure.scope }
        guard visible, granted != .denied, let precision = try session.collecting(scope: scope, trip: current),
              let raw = session.history.last?.at, let start = EnterpriseValues.parseInstantMillis(raw) else { return .ignored }
        guard (-90...90).contains(report.latitude), (-180...180).contains(report.longitude) else { return .ignored }
        if report.mock { return drop(mock: 1) }
        guard (0...9_007_199_254_740_992).contains(report.elapsedMillis), nowElapsed >= report.elapsedMillis,
              nowElapsed - report.elapsedMillis <= 15_000, (0...253_402_300_799_999).contains(nowWall) else { return drop(stale: 1) }
        let at = nowWall - (nowElapsed - report.elapsedMillis)
        guard at >= start, at != start || EnterpriseValues.formatInstant(epochMillis: start).dropLast() >= raw.dropLast() else {
            return drop(stale: 1)
        }
        let coarse = precision == .approximate || granted == .approximate
        guard let accuracy = report.accuracy, accuracy.isFinite, accuracy >= 0, coarse || accuracy <= 50 else {
            return drop(accuracy: 1)
        }
        let speed = report.speed.flatMap { value -> Int64? in
            guard value.isFinite, value >= 0 else { return nil }
            return Int64(floor(min(1_000, value) * 100 + 0.5))
        }
        let bearing = report.bearing.flatMap { value -> Int64? in
            guard value.isFinite else { return nil }
            return (Int64(floor(value.truncatingRemainder(dividingBy: 360) + 0.5)) + 360) % 360
        }
        let fix = Fix(at: at, elapsed: report.elapsedMillis, latE7: Int64(floor(report.latitude * 1e7 + 0.5)),
                      lonE7: Int64(floor(report.longitude * 1e7 + 0.5)), accuracy: Int64(min(10_000, ceil(accuracy))),
                      speed: speed, bearing: bearing, coarse: coarse)
        if let last = lastAccepted {
            guard at > last.at else { return .ignored }
            if !coarse, fix.metres(from: last) > Double(at - last.at) * 0.07 { return drop(jump: 1) }
        }
        close(at: at)
        mockSinceAccepted = false
        lastAccepted = fix
        guard fix.shouldRecord(after: lastRecorded, economy: economy) else { return .accepted }
        guard pending.count < 2_000 else {
            overflow += 1
            return .overflow
        }
        pending.append(fix)
        lastRecorded = fix
        recorded += 1
        return .recorded
    }

    mutating func tick(now: Int64, enabled: Bool, periodStart: Int64) {
        guard gaps.count < 500, gaps.last?.end != nil || gaps.isEmpty, periodStart >= 0, now >= periodStart else { return }
        let start = max(lastAccepted?.at ?? periodStart, periodStart)
        guard now >= start, !enabled || now - start > 180_000 else { return }
        let reason: GapReason = enabled ? (mockSinceAccepted ? .mockLocation : .signalLost) : .providerDisabled
        gaps.append(Gap(reason: reason, start: start, end: nil))
    }

    mutating func close(at: Int64) {
        guard let open = gaps.last, open.end == nil else { return }
        gaps[gaps.count - 1] = Gap(reason: open.reason, start: open.start, end: max(open.start, at))
    }

    func due(now: Int64, force: Bool) -> Bool {
        guard let first = pending.first else { return false }
        return force || pending.count >= 200 || now >= first.at + 60_000
    }

    var nextRun: [Fix] {
        guard let first = pending.first else { return [] }
        // If the very first pending point was the last fix before loss of signal, seal it on its own.
        let boundary = gaps.lazy.filter { $0.start >= first.at && ($0.end ?? Int64.max) > first.at }.map(\.start).min() ?? Int64.max
        return Array(pending.prefix(200).prefix { $0.at <= boundary && $0.at - first.at <= 86_400_000 })
    }

    private(set) var nextSequence: Int64 = 1
    private(set) var batchOperationIds: [String] = []

    /// Return a proposal only. The caller must persist the operation and new buffer in the same protected write.
    func preparing(envelope: EnterpriseEnvelope, dependency: String) throws -> (operation: EnterpriseSealedOperation, updated: Self) {
        let run = nextRun
        guard let first = run.first, envelope.partition.organizationId == reference.organization,
              envelope.membershipId == owner.id, envelope.declared.occurredAt == EnterpriseValues.formatInstant(epochMillis: first.at),
              EnterpriseValues.isId(dependency), dependency != envelope.operationId, !batchOperationIds.contains(envelope.operationId),
              nextSequence < 2_147_483_647 else { throw EnterpriseOperationError.malformed }
        let rows = run.map {
            Batch.Fix(offsetMillis: $0.at - first.at, latE7: $0.latE7, lonE7: $0.lonE7, accuracy: $0.accuracy,
                      speed: $0.speed, bearing: $0.bearing, flags: $0.coarse ? 1 : 0)
        }
        // Find the longest prefix fitting the sealed size limit, even with large deltas.
        func prefix(_ count: Int) throws -> EnterpriseSealedOperation {
            let batch = Batch(sessionId: reference.id, tripId: trip.id, sequence: nextSequence,
                              bootId: bootId, baseElapsedMillis: first.elapsed, fixes: Array(rows.prefix(count)),
                              dropped: dropped, dependsOn: [dependency])
            return try batch.seal(envelope: envelope)
        }
        var count = rows.count
        var operation: EnterpriseSealedOperation
        do {
            operation = try prefix(count)
        } catch EnterpriseOperationError.malformed {
            var high = count
            count = 1
            operation = try prefix(count)
            while high - count > 1 {
                let mid = (count + high) / 2
                if let fitting = try? prefix(mid) {
                    operation = fitting
                    count = mid
                } else {
                    high = mid
                }
            }
        }
        var updated = self
        updated.pending.removeFirst(count)
        updated.dropped = Batch.Dropped(accuracy: 0, stale: 0, jump: 0, mock: 0)
        updated.nextSequence += 1
        updated.batchOperationIds.append(operation.operationId)
        return (operation, updated)
    }
}
