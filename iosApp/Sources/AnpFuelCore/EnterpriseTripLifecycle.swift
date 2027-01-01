import Foundation

public enum EnterpriseTripTransitionAction: String, Codable, CaseIterable, Sendable {
    case pause = "trip.pause"
    case resume = "trip.resume"
    case cancel = "trip.cancel"
}

public enum EnterpriseTripLocalState: Equatable, Sendable {
    case running
    case paused
    case cancelled
    case finished
}

/// One local lifecycle declaration. The corresponding queue item owns its server receipt.
public struct EnterpriseTripLifecycleFact: Codable, Equatable, Sendable {
    public let action: EnterpriseTripTransitionAction
    public let operationId: String
    public let declaredAtMillis: Int64
}

public extension EnterpriseTripRecord {
    var localState: EnterpriseTripLocalState {
        if finishOperationId != nil { return .finished }
        switch lifecycle?.last?.action {
        case .pause?: return .paused
        case .cancel?: return .cancelled
        case .resume?, nil: return .running
        }
    }

    var nextLifecycleRevision: Int64 { 1 + Int64(lifecycle?.count ?? 0) }

    func admits(_ action: EnterpriseTripTransitionAction) -> Bool {
        switch (localState, action) {
        case (.running, .pause), (.paused, .resume), (.running, .cancel), (.paused, .cancel):
            return true
        default:
            return false
        }
    }

    mutating func recordTransition(
        _ action: EnterpriseTripTransitionAction, operationId: String, declaredAtMillis: Int64
    ) throws {
        var facts = lifecycle ?? []
        guard admits(action), facts.count < EnterpriseQueue.maxItems,
              EnterpriseValues.isId(operationId), operationId != startOperationId,
              !facts.contains(where: { $0.operationId == operationId }),
              declaredAtMillis >= startedAtMillis, declaredAtMillis >= (facts.last?.declaredAtMillis ?? startedAtMillis) else {
            throw EnterpriseOperationError.malformed
        }
        facts.append(EnterpriseTripLifecycleFact(action: action, operationId: operationId, declaredAtMillis: declaredAtMillis))
        lifecycle = facts
        if action == .cancel { routePlan = nil }
    }

    /// The route plan leaves the phone with the trip, here and in a cancellation (BR-ROUTE-006).
    mutating func recordFinish(operationId: String, declaredAtMillis: Int64) {
        finishOperationId = operationId
        finishedAtMillis = declaredAtMillis
        routePlan = nil
    }
}

public extension EnterpriseOperationBuilder {
    static func transitionTrip(
        envelope: EnterpriseEnvelope, tripId: String, action: EnterpriseTripTransitionAction,
        expectedRevision: Int64, reason: String?, startOperationId: String?
    ) throws -> EnterpriseSealedOperation {
        guard (1...1_000_000).contains(expectedRevision), reason != nil || action != .cancel else {
            throw EnterpriseOperationError.malformed
        }
        if let reason, !EnterpriseValues.isValidText(reason, maxScalars: EnterpriseValues.maxReasonScalars) {
            throw EnterpriseOperationError.malformed
        }
        return try seal(
            envelope: envelope, type: action.rawValue, entityType: "trip", entityId: tripId,
            expectedRevision: expectedRevision, dependsOn: startOperationId.map { [$0] } ?? [],
            softReferences: [], payload: ["reason": reason.map(EnterpriseJson.text) ?? .null]
        )
    }
}

public extension EnterpriseOperationBuilder {
    /// B-BR-EMP-342/363. A review is a distinct entity even though its id is the original trip id.
    static func submitTrip(
        envelope: EnterpriseEnvelope, tripId: String, revision: Int64, finishOperationId: String?
    ) throws -> EnterpriseSealedOperation {
        guard (1...1_000_000).contains(revision) else { throw EnterpriseOperationError.malformed }
        return try seal(
            envelope: envelope, type: "trip.submit", entityType: "trip_review", entityId: tripId,
            expectedRevision: revision, dependsOn: finishOperationId.map { [$0] } ?? [], softReferences: [], payload: [:]
        )
    }
}

/// An author's single authenticated read. Deliberately has no Codable representation.
public struct EnterpriseTripAuthorReview: Equatable, Sendable {
    public enum State: String, Sendable {
        case submitted = "SUBMITTED"
        case inReview = "IN_REVIEW"
        case returned = "RETURNED"
        case rejected = "REJECTED"
        case approved = "APPROVED"
    }
    public let tripId: String
    public let state: State
    public let revision: Int64
    public let sequence: Int64
    public let reason: String
    public let recordedAt: String

    static func read(_ body: [String: Any], tripId: String, mode: EnterpriseDataMode = .synthetic) throws -> Self {
        func count(_ field: String) -> Int64? {
            guard let number = body[field] as? NSNumber, !["d", "f"].contains(String(cString: number.objCType)) else {
                return nil
            }
            return EnterpriseCompanyWire.integer(number)
        }
        guard Set(body.keys) == ["trip_id", "review_state", "revision", "sequence", "reason", "recorded_at", "data_mode"],
              body["data_mode"] as? String == mode.rawValue, EnterpriseValues.isId(tripId),
              body["trip_id"] as? String == tripId, let name = body["review_state"] as? String,
              let state = State(rawValue: name), let revision = count("revision"), (1...1_000_000).contains(revision),
              let sequence = count("sequence"), sequence > 0, let reason = body["reason"] as? String,
              let time = body["recorded_at"] as? String, EnterpriseValues.isCanonicalInstant(time) else {
            throw EnterpriseAccessError.unavailable
        }
        if state == .returned || state == .rejected {
            guard EnterpriseValues.isValidText(reason, maxScalars: 280) else { throw EnterpriseAccessError.unavailable }
        } else if !reason.isEmpty {
            throw EnterpriseAccessError.unavailable
        }
        return Self(tripId: tripId, state: state, revision: revision, sequence: sequence, reason: reason, recordedAt: time)
    }

    public func canReplace(_ earlier: Self?, revision expected: Int64) -> Bool {
        guard revision == expected else { return false }
        guard let earlier else { return true }
        return earlier.tripId == tripId && earlier.revision == revision && (self == earlier || sequence > earlier.sequence)
    }

    public func confirmsReturn(_ earlier: Self?) -> Bool {
        state == .returned && self == earlier
    }
}

public extension EnterprisePartitionSnapshot {
    /// An older trip needs its original start receipt to prove the author after a membership change.
    func ownsTrip(_ trip: EnterpriseTripRecord) -> Bool {
        if let author = trip.authorMembershipId { return author == membershipId }
        guard let start = queue.first(where: { $0.id == trip.startOperationId && $0.kind == .tripStart }),
              start.operation.entityId == trip.id, let body = DeviceIdentityWire.object(start.operation.canonical),
              body["owner_account_id"] as? String == partition.accountId,
              body["api_origin"] as? String == partition.origin,
              body["org_id"] as? String == partition.organizationId,
              body["membership_id"] as? String == membershipId else { return false }
        return true
    }

    func latestTripSubmission(_ trip: EnterpriseTripRecord) -> EnterpriseQueueItem? {
        guard let last = trip.submissionOperationIds?.last else { return nil }
        return queue.first {
            $0.id == last && $0.kind == .tripSubmission && $0.operation.type == "trip.submit" &&
                $0.operation.entityType == "trip_review" && $0.operation.entityId == trip.id
        }
    }

    func acceptedTripRevision(_ tripId: String) -> Int64? {
        guard !locked, let trip = trips.first(where: { $0.id == tripId }), trip.localState == .finished,
              ownsTrip(trip), let ids = trip.submissionOperationIds, Set(ids).count == ids.count,
              let latest = latestTripSubmission(trip), latest.status == .accepted, latest.receivedAt != nil,
              let revision = latest.entityRevision, revision == Int64(ids.count) else { return nil }
        return revision
    }

    func canMarkReady(_ trip: EnterpriseTripRecord) -> Bool {
        guard !locked, trip.localState == .finished, trip.finishedAtMillis != nil,
              trip.submissionOperationIds?.isEmpty != false, ownsTrip(trip),
              let finish = trip.finishOperationId else { return false }
        return !queue.contains { item in
            (item.kind == .tripSubmission && item.operation.entityId == trip.id) ||
                (item.status == .rejected && (item.id == trip.startOperationId || item.id == finish))
        }
    }

    /// Save the resulting snapshot once. No partial update if the queue or operation refuses this command.
    mutating func enqueueTripSubmission(
        envelope: EnterpriseEnvelope, tripId: String, returning review: EnterpriseTripAuthorReview?,
        summary: String, nowMillis: Int64
    ) throws {
        guard !locked, envelope.partition == partition, membershipId == envelope.membershipId,
              enrollment?.membershipId == membershipId, enrollment?.enrollmentId == envelope.enrollmentId,
              let index = trips.firstIndex(where: { $0.id == tripId }) else { throw EnterpriseQueueError.foreignPartition }
        let trip = trips[index]
        let revision: Int64
        let dependency: String?
        if let review {
            guard review.tripId == tripId, review.state == .returned, review.revision < 1_000_000,
                  acceptedTripRevision(tripId) == review.revision else { throw EnterpriseOperationError.malformed }
            if hasUnconfirmedEntries(trip) { throw EnterpriseQueueError.entryNotReceived }
            revision = review.revision
            dependency = nil
        } else {
            guard canMarkReady(trip), let finish = trip.finishOperationId else { throw EnterpriseOperationError.malformed }
            revision = 1
            dependency = finish
        }
        let operation = try EnterpriseOperationBuilder.submitTrip(
            envelope: envelope, tripId: tripId, revision: revision, finishOperationId: dependency
        )
        try EnterpriseQueue.enqueue(EnterpriseQueueItem(operation: operation, kind: .tripSubmission,
                                                        summary: summary, createdAtMillis: nowMillis), into: &self)
        trips[index].submissionOperationIds = (trip.submissionOperationIds ?? []) + [operation.operationId]
    }
}
