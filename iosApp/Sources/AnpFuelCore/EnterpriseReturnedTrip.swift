import Foundation

/// A trip that the company returned takes one more kind of record: a note at its finish (B-BR-EMP-782). The return itself is
/// the server's decision and is never stored, so the caller reads it first and the server decides again.
public extension EnterpriseTripRecord {
    /// Only a submitted trip, and only exactly at its finish.
    mutating func recordReturnedNote(_ note: EnterpriseTripEventFact) throws {
        var facts = events ?? []
        guard localState == .finished, submissionOperationIds?.isEmpty == false, note.type == .note,
              note.declaredAtMillis == finishedAtMillis, facts.count < Self.maxEvents,
              EnterpriseValues.isId(note.operationId), EnterpriseValues.isId(note.eventId),
              note.operationId != startOperationId, note.operationId != finishOperationId,
              submissionOperationIds?.contains(note.operationId) != true,
              lifecycle?.contains(where: { $0.operationId == note.operationId }) != true,
              !facts.contains(where: { $0.operationId == note.operationId || $0.eventId == note.eventId }) else {
            throw EnterpriseOperationError.malformed
        }
        facts.append(note)
        events = facts
    }
}

public extension EnterprisePartitionSnapshot {
    /// A logbook entry still waits for its final receipt, so the trip cannot be sent back yet: the new submission names only
    /// the finish, and the entry would arrive after the new revision.
    func hasUnconfirmedEntries(_ trip: EnterpriseTripRecord) -> Bool {
        let entries = Set((trip.events ?? []).map(\.operationId))
        return queue.contains { entries.contains($0.id) && !$0.status.isFinal }
    }

    /// Saves the note of the exact return the author reads, with the finish's own time declaration (EDR-440).
    mutating func enqueueReturnedNote(
        operationId: String, eventId: String, returning review: EnterpriseTripAuthorReview, text: String, summary: String, nowMillis: Int64
    ) throws {
        guard let enrollment, enrollment.membershipId == membershipId, let index = trips.firstIndex(where: { $0.id == review.tripId }),
              review.state == .returned, acceptedTripRevision(review.tripId) == review.revision,
              let finishedAt = trips[index].finishedAtMillis,
              let declared = finishDeclaration(trips[index]) else { throw EnterpriseOperationError.malformed }
        let words = text.trimmingCharacters(in: .whitespacesAndNewlines)
        var trip = trips[index]
        let start = queue.first { $0.id == trip.startOperationId }
        let envelope = EnterpriseEnvelope(partition: partition, membershipId: membershipId, enrollmentId: enrollment.enrollmentId,
                                          operationId: operationId, declared: declared)
        let operation = try EnterpriseOperationBuilder.recordTripEvent(
            envelope: envelope, eventId: eventId, tripId: trip.id, type: EnterpriseTripEventType.note.rawValue, text: words,
            startOperationId: start?.status == .accepted ? nil : trip.startOperationId
        )
        try trip.recordReturnedNote(EnterpriseTripEventFact(operationId: operationId, eventId: eventId, type: .note, text: words,
                                                            declaredAtMillis: finishedAt))
        try EnterpriseQueue.enqueue(
            EnterpriseQueueItem(operation: operation, kind: .tripEvent, summary: summary, createdAtMillis: nowMillis), into: &self
        )
        trips[index] = trip
    }

    private func finishDeclaration(_ trip: EnterpriseTripRecord) -> EnterpriseTimeDeclaration? {
        guard let finish = queue.first(where: { $0.id == trip.finishOperationId && $0.kind == .tripFinish }),
              let fields = (try? EnterpriseCanonicalJson.parse(
                  finish.operation.canonical, maxBytes: EnterpriseCanonicalJson.maxOperationBytes, maxDepth: EnterpriseCanonicalJson.maxOperationDepth
              ))?.objectValue,
              let occurredAt = fields["occurred_at"]?.textValue, let zone = fields["entry_zone"]?.textValue,
              let offset = fields["device_offset_seconds"]?.integerLexeme.flatMap({ Int64($0) }) else { return nil }
        return EnterpriseTimeDeclaration(occurredAt: occurredAt, entryZone: zone, deviceOffsetSeconds: offset)
    }
}
