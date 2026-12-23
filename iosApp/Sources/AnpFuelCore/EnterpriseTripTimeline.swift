import Foundation

/// One record of a trip in the order it happened, with the queue item that proves its delivery, if still held.
public struct EnterpriseTripTimelineEntry: Equatable, Sendable, Identifiable {
    public enum Content: Equatable, Sendable {
        case start(EnterpriseMeterEvidence?)
        case event(EnterpriseTripEventFact)
        case lifecycle(EnterpriseTripLifecycleFact)
        case incident(EnterpriseIncidentFact)
        case finish(EnterpriseMeterEvidence?)
        case submission
    }

    /// The operation that recorded it.
    public let id: String
    public let atMillis: Int64
    public let content: Content
    public let item: EnterpriseQueueItem?
}

public enum EnterpriseClosingItemKind: Sendable {
    case departureReading
    case finalReading
    case fueling
    case expense
}

/// A photo the server holds is available, never verified or certified.
public enum EnterpriseClosingEvidence: Sendable {
    case missing
    case pending
    case available
}

/// One line of the closing check (B-BR-EMP-522..526): its own record state and its own photo state.
/// Amounts are shown per item and never added up.
public struct EnterpriseClosingItem: Equatable, Sendable, Identifiable {
    public let id: String
    public let kind: EnterpriseClosingItemKind
    public let atMillis: Int64
    public let item: EnterpriseQueueItem?
    public let evidence: EnterpriseClosingEvidence
    public let paidCentavos: Int64?
}

public extension EnterpriseQueueItem {
    /// The departure or final reading of a trip command, or the stated absence.
    var tripEvidence: EnterpriseMeterEvidence? {
        guard kind == .tripStart || kind == .tripFinish, let top = try? EnterpriseCanonicalJson.parse(
            operation.canonical, maxBytes: EnterpriseCanonicalJson.maxOperationBytes, maxDepth: EnterpriseCanonicalJson.maxOperationDepth
        ), let payload = top["payload"] else { return nil }
        if let reason = payload["missing_reading_reason"]?.textValue { return .missing(reason: reason) }
        guard let reading = payload["reading"], let meter = reading["meter_id"]?.textValue, let segment = reading["segment_id"]?.textValue,
              let readingId = reading["reading_id"]?.textValue, let rawKind = reading["kind"]?.textValue,
              let kind = EnterpriseMeterKind(rawValue: rawKind), let rawValue = reading["value"]?.textValue,
              let value = Int64(rawValue) else { return nil }
        return .reading(meterId: meter, segmentId: segment, kind: kind, readingId: readingId, value: value, modulus: nil)
    }

    /// Why the driver paused, resumed or cancelled the trip, when they gave a reason.
    var transitionReason: String? {
        guard kind == .tripLifecycle, let top = try? EnterpriseCanonicalJson.parse(
            operation.canonical, maxBytes: EnterpriseCanonicalJson.maxOperationBytes, maxDepth: EnterpriseCanonicalJson.maxOperationDepth
        ) else { return nil }
        return top["payload"]?["reason"]?.textValue
    }

    /// A photo of the reading documents the reading record of this exact command (EMP-DOC-004).
    var tripReadingId: String? {
        guard case .reading(_, _, _, let readingId, _, _)? = tripEvidence else { return nil }
        return readingId
    }
}

public extension EnterprisePartitionSnapshot {
    /// The meters a finish can name: the one read at departure first, then the vehicle's current ones, once each. The vehicle
    /// may leave the driver's list during the trip, and the departure's own meter stays.
    func finishMeters(_ trip: EnterpriseTripRecord) -> [EnterpriseReferenceMeter] {
        let listed = reference?.assets.first { $0.id == trip.assetId }?.meters ?? []
        guard case .reading(let id, let segment, let kind, _, _, let modulus)? =
                queue.first(where: { $0.id == trip.startOperationId })?.tripEvidence else { return listed }
        let departure = listed.first { $0.id == id && $0.segmentId == segment }
            ?? EnterpriseReferenceMeter(id: id, kind: kind, modulus: modulus, segmentId: segment, installedAt: "")
        return [departure] + listed.filter { $0.choiceId != departure.choiceId }
    }

    /// The start first, then logbook events, pauses and problems by time, then the finish and the latest submission.
    func timeline(of trip: EnterpriseTripRecord) -> [EnterpriseTripTimelineEntry] {
        func held(_ id: String?) -> EnterpriseQueueItem? {
            guard let id else { return nil }
            return queue.first { $0.id == id }
        }
        let start = held(trip.startOperationId)
        var between: [EnterpriseTripTimelineEntry] = (trip.events ?? []).map {
            EnterpriseTripTimelineEntry(id: $0.operationId, atMillis: $0.declaredAtMillis, content: .event($0), item: held($0.operationId))
        }
        between += (trip.lifecycle ?? []).map {
            EnterpriseTripTimelineEntry(id: $0.operationId, atMillis: $0.declaredAtMillis, content: .lifecycle($0), item: held($0.operationId))
        }
        between += incidents(tripId: trip.id).map {
            EnterpriseTripTimelineEntry(
                id: $0.id, atMillis: EnterpriseValues.parseInstantMillis($0.fact.occurredAt) ?? $0.item.createdAtMillis,
                content: .incident($0.fact), item: $0.item
            )
        }
        between.sort { $0.atMillis == $1.atMillis ? $0.id < $1.id : $0.atMillis < $1.atMillis }
        var entries = [EnterpriseTripTimelineEntry(
            id: trip.startOperationId, atMillis: trip.startedAtMillis, content: .start(start?.tripEvidence), item: start
        )] + between
        if let finish = trip.finishOperationId {
            let item = held(finish)
            entries.append(EnterpriseTripTimelineEntry(
                id: finish, atMillis: trip.finishedAtMillis ?? item?.createdAtMillis ?? trip.startedAtMillis,
                content: .finish(item?.tripEvidence), item: item
            ))
        }
        if let submission = latestTripSubmission(trip) {
            entries.append(EnterpriseTripTimelineEntry(
                id: submission.id, atMillis: submission.createdAtMillis, content: .submission, item: submission
            ))
        }
        return entries
    }

    /// What this device recorded for a finished trip: its readings, then the costs that name it or, when they name no
    /// trip, happened in its vehicle between the start and the finish. Device-local only.
    func closingItems(of trip: EnterpriseTripRecord) -> [EnterpriseClosingItem] {
        guard trip.localState == .finished, let enrollment else { return [] }
        func state(_ photos: [EnterpriseAttachmentItem]) -> EnterpriseClosingEvidence {
            let usable = photos.filter { $0.status != .refused }
            if usable.isEmpty { return .missing }
            return usable.allSatisfy { $0.status == .delivered } ? .available : .pending
        }
        func reading(_ kind: EnterpriseClosingItemKind, _ operationId: String, at millis: Int64) -> EnterpriseClosingItem {
            let item = queue.first { $0.id == operationId }
            let readingId = item?.tripReadingId
            let photos = attachments.filter { $0.ownerOperationId == operationId && $0.targetKind == "METER_READING" && $0.targetId == readingId }
            return EnterpriseClosingItem(id: operationId, kind: kind, atMillis: millis, item: item, evidence: state(photos), paidCentavos: nil)
        }
        func belongs(assetId: String, linked: String?, at millis: Int64) -> Bool {
            guard assetId == trip.assetId else { return false }
            if let linked { return linked == trip.id }
            return millis >= trip.startedAtMillis && millis <= (trip.finishedAtMillis ?? Int64.max)
        }
        var costs: [EnterpriseClosingItem] = []
        for item in queue {
            if item.kind == .fueling, let fact = EnterpriseFuelingOperations.fact(item.operation, partition: partition),
               belongs(assetId: fact.assetId, linked: fact.linkedTripId, at: item.createdAtMillis) {
                costs.append(EnterpriseClosingItem(
                    id: item.id, kind: .fueling, atMillis: item.createdAtMillis, item: item,
                    evidence: state(attachments.filter(item.ownsFuelingReceipt)), paidCentavos: fact.paidCentavos
                ))
            } else if item.kind == .expense, let fact = item.expenseFact(partition: partition, enrollment: enrollment),
                      belongs(assetId: fact.assetId, linked: fact.linkedTripId, at: item.createdAtMillis) {
                costs.append(EnterpriseClosingItem(
                    id: item.id, kind: .expense, atMillis: item.createdAtMillis, item: item,
                    evidence: state(attachments.filter(item.ownsExpenseReceipt)), paidCentavos: fact.values.paid
                ))
            }
        }
        costs.sort { $0.atMillis == $1.atMillis ? $0.id < $1.id : $0.atMillis < $1.atMillis }
        var items = [reading(.departureReading, trip.startOperationId, at: trip.startedAtMillis)] + costs
        if let finish = trip.finishOperationId {
            items.append(reading(.finalReading, finish, at: trip.finishedAtMillis ?? trip.startedAtMillis))
        }
        return items
    }

    /// The record a photo of this trip command would document, while the company did not refuse the command.
    func readingPhotoTarget(_ operationId: String) -> String? {
        guard !locked, let item = queue.first(where: { $0.id == operationId }), item.status != .rejected,
              trips.contains(where: { $0.startOperationId == operationId || $0.finishOperationId == operationId }) else { return nil }
        return item.tripReadingId
    }
}
