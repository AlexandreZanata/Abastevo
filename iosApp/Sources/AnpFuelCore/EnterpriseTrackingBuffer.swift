import Foundation

/// A callback can advance only its own explicit, still-open recording period.
struct EnterpriseTrackingRun: Equatable, Sendable, CustomStringConvertible {
    let partition: EnterprisePartition
    let membershipId: String
    let enrollmentId: String
    let tripId: String
    let sessionId: String
    let openingId: String
    var description: String { "EnterpriseTrackingRun(redacted)" }

    func envelope(at millis: Int64) -> EnterpriseEnvelope {
        EnterpriseEnvelope(partition: partition, membershipId: membershipId, enrollmentId: enrollmentId,
                           operationId: EnterpriseValues.newId(), declared: .at(epochMillis: millis, zone: .current))
    }
}

public struct EnterpriseTrackingBufferStats: Equatable, Sendable {
    public enum Reason: String, Sendable { case signalLost, providerDisabled, mockLocation }
    public let pending: Int
    public let acceptedBatches: Int
    public let totalBatches: Int
    public struct Gap: Equatable, Sendable {
        public let reason: Reason
        public let start: Int64
        public let end: Int64?
    }
    public let coarse: Bool
    public let gaps: [Gap]
    public var gap: Reason? { gaps.last.flatMap { $0.end == nil ? $0.reason : nil } }
    public var since: Int64? { gap == nil ? nil : gaps.last?.start }
}

private extension EnterpriseTrackingSession {
    func openings(in journal: EnterpriseTrackingJournal) -> [String] {
        zip(history.dropFirst(), journal.operations).compactMap { step, item in
            step.state == .recording && step.cause == nil ? item.operationId : nil
        }
    }
}

extension EnterprisePartitionSnapshot {
    private struct TrackingContext {
        let index: Int
        let journal: EnterpriseTrackingJournal
        let session: EnterpriseTrackingSession
        let openings: [String]
        let enrollment: EnterpriseEnrollment
    }

    private func trackingContext(_ tripId: String) throws -> TrackingContext {
        guard !locked, let enrollment, membershipId == enrollment.membershipId,
              let index = trips.firstIndex(where: { $0.id == tripId }), let journal = trips[index].trackingJournal,
              let session = trips[index].trackingHistory(partition: partition, membershipId: membershipId,
                                                         enrollmentId: enrollment.enrollmentId)
        else { throw EnterpriseQueueError.tripUnavailable }
        let openings = session.openings(in: journal)
        try journal.buffer?.validated(for: session, openings: openings)
        return TrackingContext(index: index, journal: journal, session: session, openings: openings, enrollment: enrollment)
    }

    private func activeRun(_ context: TrackingContext) -> EnterpriseTrackingRun? {
        let trip = trips[context.index]
        let enrollmentId = context.enrollment.enrollmentId
        guard companyMode != .pilot, let policy = trackingPolicy, policy.mode != .off,
              policy.matches(membershipId: membershipId, enrollmentId: enrollmentId),
              context.session.state == .recording, let opening = context.openings.last,
              openTrip?.id == trip.id, trip.localState == .running, trackingRefusal(tripId: trip.id) == nil,
              let item = queue.first(where: { $0.id == opening }), item.kind == .trackingSession,
              item.operation == context.journal.operations.first(where: { $0.operationId == opening })
        else { return nil }
        return EnterpriseTrackingRun(partition: partition, membershipId: membershipId, enrollmentId: enrollmentId,
                                     tripId: trip.id, sessionId: context.session.reference.id, openingId: opening)
    }

    func trackingRun(tripId: String) -> EnterpriseTrackingRun? {
        guard let context = try? trackingContext(tripId) else { return nil }
        return activeRun(context)
    }

    public func trackingBufferStats(tripId: String) -> EnterpriseTrackingBufferStats? {
        guard let context = try? trackingContext(tripId), let buffer = context.journal.buffer else { return nil }
        let accepted = Set(queue.filter { $0.kind == .trackingBatch && $0.status == .accepted }.map(\.id))
        let gaps = buffer.gaps.compactMap { interval -> EnterpriseTrackingBufferStats.Gap? in
            guard let reason = EnterpriseTrackingBufferStats.Reason(rawValue: interval.reason.rawValue) else { return nil }
            return .init(reason: reason, start: interval.start, end: interval.end)
        }
        return EnterpriseTrackingBufferStats(pending: buffer.pending.count,
                                             acceptedBatches: buffer.sealed.filter { accepted.contains($0.id) }.count,
                                             totalBatches: buffer.sealed.count,
                                             coarse: context.session.coarse, gaps: gaps)
    }

    /// Stage the precision transition and its first fix together. Denial and hidden recording stop before sampling.
    @discardableResult
    mutating func sampleTracking(run: EnterpriseTrackingRun, bootId: String, report: EnterpriseTrackingSampler.Observation,
                                 nowElapsed: Int64, nowWall: Int64, granted: EnterpriseTrackingSession.Permission,
                                 visible: Bool, economy: Bool, summary: String) throws -> EnterpriseTrackingSampler.Outcome {
        let context = try trackingContext(run.tripId)
        guard activeRun(context) == run, (0...253_402_300_799_999).contains(nowWall) else {
            throw EnterpriseQueueError.tripUnavailable
        }
        if granted == .denied || !visible {
            var proposed = self
            try proposed.queueTracking(.event(.interrupt, granted == .denied ? .permissionRevoked : .notificationBlocked),
                                       tripId: run.tripId, envelope: run.envelope(at: nowWall), summary: summary)
            try proposed.flushTracking(tripId: run.tripId, now: nowWall, force: true, summary: summary)
            self = proposed
            return .ignored
        }
        var session = context.session
        var sampler = try context.journal.buffer ?? EnterpriseTrackingSampler(session: session, bootId: bootId)
        try sampler.enter(opening: run.openingId, boot: bootId)
        let facts = EnterpriseTrackingSession.Trip(reference: session.trip, driver: session.owner, state: .inProgress)
        let outcome = try sampler.observe(session: session, scope: partition.organizationId, trip: facts, granted: granted,
                                          visible: visible, observation: report, economy: economy,
                                          nowElapsed: nowElapsed, nowWall: nowWall)
        var proposed = self
        if session.precision == .precise, granted == .approximate,
           outcome == .accepted || outcome == .recorded || outcome == .overflow {
            let at = nowWall - (nowElapsed - report.elapsedMillis)
            try proposed.queueTracking(.event(.reduce, .precisionReduced), tripId: run.tripId,
                                       envelope: run.envelope(at: at), summary: summary)
            session = try proposed.trackingContext(run.tripId).session
            guard session.precision == .approximate else { throw EnterpriseTrackingSession.Failure.invalid }
        }
        proposed.trips[context.index].trackingJournal?.buffer = sampler
        if sampler.due(now: nowWall, force: false) {
            try proposed.flushTracking(tripId: run.tripId, now: nowWall, force: false, summary: summary)
        }
        self = proposed
        return outcome
    }

    /// A stopped session can still seal its unsent points. The dependency belongs to the oldest point.
    @discardableResult
    mutating func sealTracking(tripId: String, now: Int64, force: Bool, summary: String) throws -> EnterpriseQueueItem? {
        let context = try trackingContext(tripId)
        guard let buffer = context.journal.buffer, buffer.due(now: now, force: force), let first = buffer.pending.first,
              let opening = first.openingId else { return nil }
        let envelope = EnterpriseEnvelope(partition: partition, membershipId: membershipId, enrollmentId: context.enrollment.enrollmentId,
                                          operationId: EnterpriseValues.newId(), declared: .at(epochMillis: first.at, zone: .current))
        let index = try trackingTrip(tripId, envelope: envelope)
        let proposal = try buffer.preparing(envelope: envelope, dependency: opening)
        let item = EnterpriseQueueItem(operation: proposal.operation, kind: .trackingBatch, summary: summary, createdAtMillis: first.at)
        trips[index].trackingJournal?.buffer = proposal.updated
        queue.append(item)
        return item
    }

    /// A full queue retains its remaining fixes for a later attempt. No second write is needed.
    @discardableResult
    mutating func flushTracking(tripId: String, now: Int64, force: Bool, summary: String) throws -> Bool {
        var changed = false
        while retainedCommandCount < EnterpriseQueue.maxItems,
              try sealTracking(tripId: tripId, now: now, force: force, summary: summary) != nil {
            changed = true
        }
        return changed
    }

    /// Heartbeat only for a caller with an existing grant. Opening a gap seals the entire preceding prefix.
    mutating func tickTracking(run: EnterpriseTrackingRun, boot: String, now: Int64, enabled: Bool, summary: String) throws {
        let context = try trackingContext(run.tripId)
        guard activeRun(context) == run, let at = context.session.history.last?.at,
              let start = EnterpriseValues.parseInstantMillis(at), now >= start, now <= 253_402_300_799_999
        else { throw EnterpriseQueueError.tripUnavailable }
        var buffer = try context.journal.buffer ?? EnterpriseTrackingSampler(session: context.session, bootId: boot)
        try buffer.enter(opening: run.openingId, boot: boot)
        buffer.tick(now: now, enabled: enabled, periodStart: start)
        var proposed = self
        proposed.trips[context.index].trackingJournal?.buffer = buffer
        try proposed.flushTracking(tripId: run.tripId, now: now, force: buffer.gaps.last?.end == nil && !buffer.gaps.isEmpty,
                                   summary: summary)
        self = proposed
    }

    /// B-BR-EMP-544. The last proof precedes process death. Reopening the trip must never extend coverage.
    @discardableResult
    mutating func recoverTracking(tripId: String, collecting: EnterpriseTrackingRun?, boot: String?,
                                  granted: EnterpriseTrackingSession.Permission?, visible: Bool?, summary: String) throws -> Bool {
        let context = try trackingContext(tripId)
        let buffer = context.journal.buffer
        guard trackingRefusal(tripId: tripId) == nil, let last = context.session.history.last,
              let transition = EnterpriseValues.parseInstantMillis(last.at) else { return false }
        if let collecting, activeRun(context) == collecting { return false }
        let trip = trips[context.index]
        var proposed = self
        let stopped = context.session.state == .recording && trip.localState == .running
        let at = max(transition, (buffer?.checkpoint ?? -1) + 1, trip.finishedAtMillis ?? 0, trip.lifecycle?.last?.declaredAtMillis ?? 0)
        guard (0...253_402_300_799_999).contains(at) else { throw EnterpriseTrackingSession.Failure.invalid }
        let envelope = EnterpriseEnvelope(partition: partition, membershipId: membershipId, enrollmentId: context.enrollment.enrollmentId,
                                          operationId: EnterpriseValues.newId(), declared: .at(epochMillis: at, zone: .current))
        if stopped {
            let cause: EnterpriseTrackingSession.Cause
            if let previous = buffer?.bootId, let boot, previous != boot { cause = .deviceRestarted }
            else if granted == .denied { cause = .permissionRevoked }
            else if visible == false { cause = .notificationBlocked }
            else { cause = .processStopped }
            try proposed.queueTracking(.event(.interrupt, cause), tripId: tripId, envelope: envelope, summary: summary)
        } else {
            try proposed.followTracking(tripId: tripId, envelope: envelope, summary: summary)
        }
        if buffer?.pending.isEmpty == false {
            try proposed.flushTracking(tripId: tripId, now: at, force: true, summary: summary)
        }
        guard proposed != self else { return false }
        self = proposed
        return true
    }

    /// No collector is installed in the shipping shell. Recovery can stop an orphan, never grant permission.
    public mutating func recoverUncollectedTracking(tripId: String, summary: String) throws -> Bool {
        guard trips.first(where: { $0.id == tripId })?.trackingJournal != nil else { return false }
        return try recoverTracking(tripId: tripId, collecting: nil, boot: nil, granted: nil, visible: nil, summary: summary)
    }

    /// Require the exact accepted opening and all earlier batch receipts, even after a restart or dismissal.
    func readyTrackingBatch(journal: EnterpriseTrackingJournal, session: EnterpriseTrackingSession,
                            enrollment: EnterpriseEnrollment, batches: [String: EnterpriseQueueItem]) -> String? {
        let openings = session.openings(in: journal)
        guard let buffer = journal.buffer, (try? buffer.validated(for: session, openings: openings)) != nil,
              trackingRefusal(tripId: session.trip.id) == nil else { return nil }
        for (index, key) in buffer.sealed.enumerated() {
            guard let item = batches[key.id], item.operation.payloadDigest == key.digest else { return nil }
            if item.status.isFinal { continue }
            guard item.status == .pending, openings.contains(key.dependency),
                  let opening = queue.first(where: { $0.id == key.dependency }), opening.status == .accepted,
                  opening.kind == .trackingSession, journal.operations.contains(opening.operation) else { return nil }
            let envelope = EnterpriseEnvelope(partition: partition, membershipId: membershipId, enrollmentId: enrollment.enrollmentId,
                                              operationId: key.id, declared: key.declared)
            guard let batch = try? EnterpriseTrackingBatch.read(item.operation.canonical, envelope: envelope),
                  batch.tripId == session.trip.id, batch.sessionId == session.reference.id,
                  batch.sequence == Int64(index) + 1, batch.dependsOn == [key.dependency],
                  (try? batch.seal(envelope: envelope)) == item.operation else { return nil }
            return key.id
        }
        return nil
    }
}
