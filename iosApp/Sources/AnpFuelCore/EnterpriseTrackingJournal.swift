import Foundation

extension EnterpriseTrackingSession {
    public struct Interruption: Equatable, Sendable {
        public let cause: Cause
        public let at: String
        public let end: String?
    }

    /// A failed resume updates the attempt log without losing the original interruption.
    public var interruptions: [Interruption] {
        var result: [Interruption] = []
        var open: Transition?
        for (before, after) in zip(history, history.dropFirst()) {
            if let first = open, let cause = first.cause, after.state == .recording || after.state == .ended {
                result.append(Interruption(cause: cause, at: first.at, end: after.at))
                open = nil
            } else if before.state == .recording, after.state == .interrupted || after.state == .suspended {
                open = after
            }
        }
        if let open, let cause = open.cause { result.append(Interruption(cause: cause, at: open.at, end: nil)) }
        return result
    }
}

/// The protected trip keeps its own command receipts. The private buffer never feeds personal navigation.
struct EnterpriseTrackingJournal: Codable, Equatable, Sendable, CustomStringConvertible {
    private typealias Session = EnterpriseTrackingSession

    private struct Entry: Codable, Equatable, Sendable {
        let operation: EnterpriseSealedOperation
        let declared: EnterpriseTimeDeclaration
        let lifecycleCount: Int
        let finished: Bool
    }

    private let partition: EnterprisePartition
    private let membershipId: String
    private let enrollmentId: String
    private let policy: EnterpriseTrackingPolicy
    var buffer: EnterpriseTrackingSampler?
    private var entries: [Entry] = []
    var operations: [EnterpriseSealedOperation] { entries.map(\.operation) }
    var description: String { "EnterpriseTrackingJournal(redacted)" }

    init(envelope: EnterpriseEnvelope, policy: EnterpriseTrackingPolicy) {
        partition = envelope.partition
        membershipId = envelope.membershipId
        enrollmentId = envelope.enrollmentId
        self.policy = policy
    }

    func matches(partition: EnterprisePartition, membershipId: String, enrollmentId: String) -> Bool {
        self.partition == partition && self.membershipId == membershipId && self.enrollmentId == enrollmentId &&
        policy.matches(membershipId: membershipId, enrollmentId: enrollmentId) && policy.mode != .off
    }

    mutating func append(_ operation: EnterpriseSealedOperation, declared: EnterpriseTimeDeclaration, trip: EnterpriseTripRecord) {
        entries.append(Entry(operation: operation, declared: declared, lifecycleCount: trip.lifecycle?.count ?? 0,
                             finished: trip.finishOperationId != nil))
    }

    /// Validate the historical lifecycle prefix, even if the trip has since been paused or completed.
    func replay(_ trip: EnterpriseTripRecord) throws -> EnterpriseTrackingSession {
        guard trip.authorMembershipId == membershipId, trip.startedAtMillis > 0,
              EnterpriseValues.isId(trip.startOperationId), EnterpriseValues.isId(partition.accountId),
              EnterpriseValues.isCanonicalOrigin(partition.origin) else { throw EnterpriseOperationError.malformed }
        let organization = partition.organizationId
        let driver = try Session.Reference(organization: organization, id: membershipId)
        let tripReference = try Session.Reference(organization: organization, id: trip.id)
        let lifecycle = trip.lifecycle ?? []
        var session: Session?
        var previous: String?
        var count = 0
        var seen = Set([trip.startOperationId] + lifecycle.map(\.operationId))
        if let finish = trip.finishOperationId { seen.insert(finish) }
        for entry in entries {
            let item = entry.operation
            guard entry.lifecycleCount >= count, entry.lifecycleCount <= lifecycle.count,
                  seen.insert(item.operationId).inserted else { throw EnterpriseOperationError.malformed }
            count = entry.lifecycleCount
            let envelope = EnterpriseEnvelope(partition: partition, membershipId: membershipId, enrollmentId: enrollmentId,
                                              operationId: item.operationId, declared: entry.declared)
            let fact = try EnterpriseTrackingOperation.read(item.canonical, envelope: envelope)
            guard let fields = try EnterpriseCanonicalJson.parse(item.canonical).objectValue,
                  fields["payload_digest"]?.textValue == item.payloadDigest,
                  fact.type == item.type, item.entityType == "tracking_session", item.entityId == fact.sessionId,
                  fact.tripId == trip.id, session == nil || session?.reference.id == fact.sessionId,
                  let atMillis = EnterpriseValues.parseInstantMillis(fact.declared.occurredAt),
                  atMillis >= trip.startedAtMillis else { throw EnterpriseOperationError.malformed }
            let step = lifecycle.prefix(count).last
            let state: Session.TripState
            if entry.finished {
                guard count == lifecycle.count, trip.finishOperationId != nil, trip.finishedAtMillis != nil else {
                    throw EnterpriseOperationError.malformed
                }
                state = .completed
            } else {
                switch step?.action {
                case .pause?: state = .paused
                case .cancel?: state = .cancelled
                case .resume?, nil: state = .inProgress
                }
            }
            let facts = Session.Trip(reference: tripReference, driver: driver, state: state)
            let at = fact.declared.occurredAt
            var required = [previous ?? trip.startOperationId]
            switch fact.command {
            case .action(let resume, let origin, let permission, let visible):
                if session == nil, !resume {
                    session = try Session.open(scope: organization, session: Session.Reference(organization: organization, id: fact.sessionId),
                                               trip: facts, author: driver, origin: origin, policy: policy.mode, at: at, existing: nil)
                }
                guard let active = session else { throw EnterpriseOperationError.malformed }
                session = try active.request(resume: resume, scope: organization, trip: facts, author: driver, origin: origin,
                                             permission: permission, visible: visible, at: at)
            case .event(let kind, let cause):
                guard let active = session else { throw EnterpriseOperationError.malformed }
                if cause == .tripCompleted {
                    guard let finish = trip.finishOperationId, let end = trip.finishedAtMillis,
                          at == EnterpriseValues.formatInstant(epochMillis: end) else { throw EnterpriseOperationError.malformed }
                    required.append(finish)
                } else if cause == .tripPaused || cause == .tripCancelled {
                    guard let step else { throw EnterpriseOperationError.malformed }
                    required.append(step.operationId)
                }
                session = try active.event(kind, scope: organization, trip: facts, cause: cause, author: driver, at: at)
            }
            guard required.sorted() == fact.dependsOn else { throw EnterpriseOperationError.malformed }
            previous = fact.operationId
        }
        guard let session else { throw EnterpriseOperationError.malformed }
        return session
    }
}

extension EnterpriseTripRecord {
    mutating func recordTracking(_ operation: EnterpriseSealedOperation, envelope: EnterpriseEnvelope,
                                 policy: EnterpriseTrackingPolicy?) throws {
        guard operation.operationId == envelope.operationId else { throw EnterpriseOperationError.malformed }
        var journal: EnterpriseTrackingJournal
        if let trackingJournal {
            journal = trackingJournal
        } else if let policy {
            journal = EnterpriseTrackingJournal(envelope: envelope, policy: policy)
        } else {
            throw EnterpriseOperationError.malformed
        }
        guard journal.matches(partition: envelope.partition, membershipId: envelope.membershipId,
                              enrollmentId: envelope.enrollmentId) else { throw EnterpriseOperationError.malformed }
        if operation.type == "gps.session.start" || operation.type == "gps.session.resume" {
            guard let policy, policy.mode != .off, policy.matches(membershipId: envelope.membershipId,
                                                                   enrollmentId: envelope.enrollmentId) else {
                throw EnterpriseOperationError.malformed
            }
        }
        journal.append(operation, declared: envelope.declared, trip: self)
        _ = try journal.replay(self)
        trackingJournal = journal
    }

    public func trackingHistory(partition: EnterprisePartition, membershipId: String, enrollmentId: String) -> EnterpriseTrackingSession? {
        guard let trackingJournal, trackingJournal.matches(partition: partition, membershipId: membershipId,
                                                          enrollmentId: enrollmentId) else { return nil }
        return try? trackingJournal.replay(self)
    }
}
