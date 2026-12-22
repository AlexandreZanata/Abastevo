import Foundation

/// B-BR-EMP-497. Session records are private trip data. The protected snapshot is the unit of change.
extension EnterprisePartitionSnapshot {
    /// Every displayed status is backed by that command's exact bytes and its own receipt.
    public func trackingRecords(tripId: String) -> [EnterpriseQueueItem] {
        guard !locked, let enrollment, membershipId == enrollment.membershipId,
              let trip = trips.first(where: { $0.id == tripId }), let journal = trip.trackingJournal,
              trip.trackingHistory(partition: partition, membershipId: membershipId, enrollmentId: enrollment.enrollmentId) != nil
        else { return [] }
        let items = Dictionary(queue.filter { $0.kind == .trackingSession }.map { ($0.id, $0) }, uniquingKeysWith: { first, _ in first })
        return journal.operations.compactMap { operation in
            guard let item = items[operation.operationId], item.operation == operation else { return nil }
            return item
        }
    }

    public func trackingRefusal(tripId: String) -> EnterpriseQueueItem? {
        guard let trip = trips.first(where: { $0.id == tripId }), let journal = trip.trackingJournal,
              let enrollment, journal.matches(partition: partition, membershipId: membershipId,
                                              enrollmentId: enrollment.enrollmentId) else { return nil }
        let ids = Set(journal.operations.map(\.operationId))
        return queue.first { $0.kind == .trackingSession && ids.contains($0.id) && $0.status == .rejected }
    }

    /// A new tracking command must name the protected start for this exact device.
    func trackingTrip(_ tripId: String, envelope: EnterpriseEnvelope) throws -> Int {
        guard !locked else { throw EnterpriseQueueError.locked }
        guard retainedCommandCount < EnterpriseQueue.maxItems else { throw EnterpriseQueueError.full }
        guard partition == envelope.partition, membershipId == envelope.membershipId,
              let enrollment, enrollment.membershipId == membershipId, enrollment.enrollmentId == envelope.enrollmentId else {
            throw EnterpriseQueueError.foreignPartition
        }
        guard !queue.contains(where: { $0.id == envelope.operationId }) else { throw EnterpriseQueueError.duplicate }
        guard let index = trips.firstIndex(where: { $0.id == tripId }), trips[index].authorMembershipId == membershipId,
              trackingRefusal(tripId: tripId) == nil,
              let start = queue.first(where: { $0.id == trips[index].startOperationId }), start.kind == .tripStart,
              start.status != .rejected, start.operation.entityId == tripId, start.operation.type == EnterpriseOperationBuilder.tripStart,
              let body = try EnterpriseCanonicalJson.parse(start.operation.canonical).objectValue,
              body["owner_account_id"] == .text(partition.accountId), body["api_origin"] == .text(partition.origin),
              body["org_id"] == .text(partition.organizationId), body["membership_id"] == .text(membershipId),
              body["enrollment_id"] == .text(enrollment.enrollmentId), body["operation_id"] == .text(start.id),
              body["entity"]?.objectValue?["id"] == .text(tripId) else { throw EnterpriseQueueError.tripUnavailable }
        return index
    }

    /// Form the operation and replay the domain before publishing either half of the change.
    @discardableResult
    mutating func queueTracking(_ command: EnterpriseTrackingOperation.Command, tripId: String,
                                envelope: EnterpriseEnvelope, summary: String) throws -> EnterpriseQueueItem {
        let index = try trackingTrip(tripId, envelope: envelope)
        var trip = trips[index]
        let prior = trip.trackingJournal?.operations.last
        let sessionId = prior?.entityId ?? EnterpriseValues.newId()
        var dependencies = [prior?.operationId ?? trip.startOperationId]
        let type: String
        var payload: [String: EnterpriseJson] = ["trip_id": .text(tripId)]
        switch command {
        case .action(let resume, let origin, let permission, let visible):
            guard companyMode != .pilot, origin == .tripScreen, openTrip?.id == tripId, trip.localState == .running else {
                throw EnterpriseQueueError.tripUnavailable
            }
            type = resume ? "gps.session.resume" : "gps.session.start"
            payload["origin"] = .text(origin.rawValue)
            payload["permission"] = .text(permission.rawValue)
            payload["notification_visible"] = .bool(visible)
        case .event(let event, let cause):
            type = "gps.session." + event.rawValue.lowercased()
            payload["cause"] = .text(cause.rawValue)
            switch cause {
            case .tripCompleted:
                guard let finish = trip.finishOperationId else { throw EnterpriseQueueError.tripUnavailable }
                dependencies.append(finish)
            case .tripPaused, .tripCancelled:
                guard let last = trip.lifecycle?.last else { throw EnterpriseQueueError.tripUnavailable }
                dependencies.append(last.operationId)
            case .membershipEnded, .deviceRevoked:
                // These are server decisions. A driver must never originate them.
                throw EnterpriseQueueError.recordUnavailable
            default: break
            }
        }
        let operation = try EnterpriseTrackingOperation.seal(envelope: envelope, type: type, sessionId: sessionId,
                                                             dependsOn: dependencies, payload: payload)
        try trip.recordTracking(operation, envelope: envelope, policy: trackingPolicy)
        guard let created = EnterpriseValues.parseInstantMillis(envelope.declared.occurredAt) else {
            throw EnterpriseQueueError.recordUnavailable
        }
        let item = EnterpriseQueueItem(operation: operation, kind: .trackingSession, summary: summary, createdAtMillis: created)
        guard created >= (trip.trackingJournal?.buffer?.checkpoint ?? 0) else {
            throw EnterpriseTrackingSession.Failure.outOfOrder
        }
        if case let .event(event, _) = command, event != .reduce {
            trip.trackingJournal?.buffer?.close(at: created)
        }
        trips[index] = trip
        queue.append(item)
        return item
    }

    /// A trip resume alone may never restart collection.
    @discardableResult
    public mutating func followTracking(tripId: String, envelope: EnterpriseEnvelope,
                                        summary: String) throws -> EnterpriseQueueItem? {
        guard let trip = trips.first(where: { $0.id == tripId }), trip.trackingJournal != nil,
              trackingRefusal(tripId: tripId) == nil else { return nil }
        guard let session = trip.trackingHistory(partition: partition, membershipId: membershipId,
                                                enrollmentId: envelope.enrollmentId) else { throw EnterpriseQueueError.foreignPartition }
        guard !session.state.terminal else { return nil }
        let command: EnterpriseTrackingOperation.Command
        switch trip.localState {
        case .running: return nil
        case .paused:
            guard session.state == .recording else { return nil }
            command = .event(.suspend, .tripPaused)
        case .cancelled: command = .event(.end, .tripCancelled)
        case .finished: command = .event(.end, .tripCompleted)
        }
        var proposed = self
        let item = try proposed.queueTracking(command, tripId: tripId, envelope: envelope, summary: summary)
        try proposed.flushTracking(tripId: tripId, now: item.createdAtMillis, force: true, summary: summary)
        self = proposed
        return item
    }

    /// Recheck the journal once per affected trip before crossing the signed transport boundary.
    /// A second dependency (finish, pause or cancellation) does not replace the prior session command.
    func readyTrackingCommands(status: [String: EnterpriseQueueStatus]) -> Set<String> {
        let pending = queue.filter { $0.kind.isTracking && $0.status == .pending }
        guard let enrollment, enrollment.membershipId == membershipId, !pending.isEmpty else { return [] }
        let waiting = Dictionary(pending.filter { $0.kind == .trackingSession }.map { ($0.id, $0.operation) }, uniquingKeysWith: { first, _ in first })
        var result = Set<String>()
        let batches = Dictionary(queue.filter { $0.kind == .trackingBatch }.map { ($0.id, $0) }, uniquingKeysWith: { first, _ in first })
        for trip in trips {
            guard let journal = trip.trackingJournal,
                  journal.operations.contains(where: { waiting[$0.operationId] != nil }) ||
                    journal.buffer?.sealed.contains(where: { status[$0.id] == .pending }) == true,
                  let session = trip.trackingHistory(partition: partition, membershipId: membershipId, enrollmentId: enrollment.enrollmentId)
            else { continue }
            if let batch = readyTrackingBatch(journal: journal, session: session, enrollment: enrollment, batches: batches) {
                result.insert(batch)
            }
            for operation in journal.operations where waiting[operation.operationId] == operation {
                guard let fields = try? EnterpriseTrackingWire.read(operation.canonical),
                      fields.dependsOn.allSatisfy({ status[$0]?.isFinal == true }) else { continue }
                result.insert(operation.operationId)
            }
        }
        return result
    }
}
