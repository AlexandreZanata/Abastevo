import AnpFuelCore
import Foundation

/// What the author typed to change a returned or still open fueling.
enum EnterpriseFuelingChangeForm {
    case correction(quantity: String, paid: String, fill: EnterpriseFuelingFill)
    case cancellation(reason: String)
}

/// The driver's records besides starting and finishing a trip. Each one is signed and saved on this device
/// before any delivery, and the company decides it.
extension EnterpriseCoordinator {
    /// The protected copy of the company a page was opened for. Nil after another company or account is selected.
    func heldSnapshot(_ partition: EnterprisePartition, membershipId: String) -> EnterprisePartitionSnapshot? {
        guard let active, active.partition == partition, active.summary.membershipId == membershipId,
              partition.accountId == accountId, partition.origin == origin, let snapshot, snapshot.partition == partition,
              snapshot.membershipId == membershipId, snapshot.enrollment == active.enrollment else { return nil }
        return snapshot
    }

    /// New records need an active company and a partition that still takes work.
    var offersNewWork: Bool { active.map { !$0.locked && $0.summary.offersNewWork } ?? false }

    /// BR-ROUTE-006: the driver takes the plan that waits. The signed note names that exact revision, as on Android.
    func acceptRoutePlan(
        _ plan: EnterpriseRoutePlan, tripId: String, expectedPartition: EnterprisePartition
    ) -> Result<Void, AppValidationError> {
        guard tripRoute(tripId: tripId)?.pending == plan else {
            return .failure(AppValidationError(String(localized: "android.enterprise_work_route_unavailable")))
        }
        return recordTripEvent(tripId: tripId, type: .note, text: EnterpriseRouteHandover.acknowledgement(plan),
                               expectedPartition: expectedPartition, accepting: plan)
    }

    /// B-BR-IOS-EMP-LOG: one logbook fact, kept with its open trip. It never changes the trip.
    func recordTripEvent(
        tripId: String, type: EnterpriseTripEventType, text: String, expectedPartition: EnterprisePartition,
        accepting plan: EnterpriseRoutePlan? = nil
    ) -> Result<Void, AppValidationError> {
        do {
            let current = try writableCompany()
            guard current.partition == expectedPartition, let original = snapshot?.openTrip(id: tripId) else {
                throw AppValidationError(String(localized: "android.enterprise_trips_refusal_not_open"))
            }
            let now = Self.nowMillis()
            guard now >= original.startedAtMillis else {
                throw AppValidationError(String(localized: "android.enterprise_trips_refusal_before_start"))
            }
            let start = snapshot?.queue.first { $0.id == original.startOperationId }
            let written = text.trimmingCharacters(in: .whitespacesAndNewlines)
            let words = written.isEmpty ? nil : written
            let eventId = EnterpriseValues.newId()
            let operation = try EnterpriseOperationBuilder.recordTripEvent(
                envelope: makeEnvelope(current, now: now), eventId: eventId, tripId: tripId, type: type.rawValue, text: words,
                startOperationId: start?.status == .accepted ? nil : original.startOperationId
            )
            guard (original.events?.count ?? 0) < EnterpriseTripRecord.maxEvents else {
                throw AppValidationError(String(localized: "android.enterprise_trips_refusal_full"))
            }
            var changed = original
            try changed.recordEvent(EnterpriseTripEventFact(
                operationId: operation.operationId, eventId: eventId, type: type, text: words, declaredAtMillis: now
            ))
            let item = EnterpriseQueueItem(
                operation: operation, kind: .tripEvent, summary: EnterpriseTripLabels.event(type), createdAtMillis: now
            )
            try enqueue(item, partition: current.partition) { held in
                if let index = held.trips.firstIndex(where: { $0.id == tripId }) { held.trips[index] = changed }
                if let plan { held.keepRoutePlan(plan, tripId: tripId) }
            }
            return .success(())
        } catch EnterpriseQueueError.recordUnavailable {
            return .failure(AppValidationError(String(localized: "android.enterprise_trips_refusal_not_open")))
        } catch is EnterpriseOperationError {
            return .failure(AppValidationError(String(localized: "android.enterprise_trips_capture_invalid")))
        } catch {
            return .failure(Self.validation(error))
        }
    }

    /// B-BR-IOS-EMP-LOG: a problem with the vehicle of the open trip.
    func reportIncident(
        tripId: String, draft: EnterpriseIncidentDraft, expectedPartition: EnterprisePartition
    ) -> Result<Void, AppValidationError> {
        do {
            let current = try writableCompany()
            guard current.partition == expectedPartition, let employee = current.employeeId,
                  let trip = snapshot?.incidentTrip(tripId: tripId, employeeId: employee) else {
                throw AppValidationError(String(localized: "android.enterprise_trips_refusal_not_open"))
            }
            let now = Self.nowMillis()
            let operation = try EnterpriseIncidentOperations.build(
                envelope: makeEnvelope(current, now: now), reportId: EnterpriseValues.newId(), assetId: trip.assetId,
                tripId: tripId, draft: draft
            )
            let item = EnterpriseQueueItem(
                operation: operation, kind: .incident, summary: EnterpriseTripLabels.incident(draft.kind), createdAtMillis: now
            )
            try enqueue(item, partition: current.partition) { _ in }
            return .success(())
        } catch EnterpriseQueueError.recordUnavailable {
            return .failure(AppValidationError(String(localized: "android.enterprise_trips_refusal_not_open")))
        } catch is EnterpriseOperationError {
            return .failure(AppValidationError(String(localized: "android.enterprise_trips_save_failed")))
        } catch {
            return .failure(Self.validation(error))
        }
    }

    /// B-BR-IOS-EMP-LOG: a reading taken now, apart from any trip or fueling.
    func saveReading(
        assetId: String, meterId: String, raw: String, expectedPartition: EnterprisePartition
    ) -> Result<Void, AppValidationError> {
        do {
            let current = try writableCompany()
            guard current.partition == expectedPartition, let asset = findAsset(assetId),
                  let meter = asset.meters.first(where: { $0.id == meterId }),
                  let value = EnterpriseMeterReadingOperations.typed(raw, meter: meter) else {
                throw EnterpriseOperationError.malformed
            }
            let now = Self.nowMillis()
            let operation = try EnterpriseMeterReadingOperations.build(
                envelope: makeEnvelope(current, now: now), readingId: EnterpriseValues.newId(), assetId: asset.id,
                meterId: meter.id, segmentId: meter.segmentId, kind: meter.kind, value: value
            )
            let title = String(localized: "android.enterprise_readings_title")
            let item = EnterpriseQueueItem(
                operation: operation, kind: .meterReading, summary: "\(title) · \(Self.assetLabel(asset))", createdAtMillis: now
            )
            try enqueue(item, partition: current.partition) { _ in }
            return .success(())
        } catch EnterpriseQueueError.recordUnavailable {
            return .failure(AppValidationError(String(localized: "android.enterprise_readings_unavailable")))
        } catch is EnterpriseOperationError {
            return .failure(AppValidationError(String(localized: "android.enterprise_readings_invalid")))
        } catch {
            return .failure(Self.validation(error))
        }
    }

    /// B-BR-IOS-EMP-FUEL-CHANGE: the author signs against the exact company revision they have just read.
    func changeFueling(
        _ binding: EnterpriseFuelingReviewBinding, decision: EnterpriseFuelingAuthorReview, form: EnterpriseFuelingChangeForm
    ) -> Result<Void, AppValidationError> {
        let unavailable = AppValidationError(String(localized: "android.enterprise_fuelings_change_unavailable"))
        do {
            let current = try writableCompany()
            guard current.partition == binding.partition, fuelingReviewBinding(binding.operationId) == binding,
                  let held = snapshot, let entry = held.queue.first(where: { $0.id == binding.operationId }),
                  let fact = EnterpriseFuelingOperations.fact(entry.operation, partition: binding.partition) else {
                return .failure(unavailable)
            }
            let changes = held.fuelingChanges(fact)
            let now = Self.nowMillis()
            let envelope = makeEnvelope(current, now: now)
            let operation: EnterpriseSealedOperation
            let summary: String
            switch form {
            case .correction(let quantity, let paid, let fill):
                guard changes.canCorrect(decision) else { return .failure(unavailable) }
                guard let amount = EnterpriseFuelingOperations.quantity(quantity),
                      let total = EnterpriseFuelingOperations.money(paid) else { throw EnterpriseOperationError.malformed }
                operation = try EnterpriseFuelingAuthorOperations.correction(
                    envelope: envelope, fuelingId: binding.fuelingId, revision: decision.revision,
                    quantity: String(amount), paidTotal: String(total), fill: fill.rawValue
                )
                summary = String(localized: "android.enterprise_fuelings_change_correct")
            case .cancellation(let reason):
                guard changes.canCancel(decision) else { return .failure(unavailable) }
                operation = try EnterpriseFuelingAuthorOperations.cancellation(
                    envelope: envelope, fuelingId: binding.fuelingId, revision: decision.revision,
                    reason: reason.trimmingCharacters(in: .whitespacesAndNewlines)
                )
                summary = String(localized: "android.enterprise_fuelings_change_cancel")
            }
            let item = EnterpriseQueueItem(operation: operation, kind: .fuelingChange, summary: summary, createdAtMillis: now)
            try enqueue(item, partition: current.partition) { _ in }
            return .success(())
        } catch EnterpriseQueueError.recordUnavailable {
            return .failure(unavailable)
        } catch is EnterpriseOperationError {
            return .failure(AppValidationError(String(localized: "android.enterprise_fuelings_capture_invalid")))
        } catch {
            return .failure(Self.validation(error))
        }
    }

    /// Offers these records again now. Only the ones whose automatic attempts ran out need a new start.
    func sendRecordsNow(_ ids: [String], partition: EnterprisePartition, membershipId: String) {
        guard let held = heldSnapshot(partition, membershipId: membershipId), !isOfflineProbe() else { return }
        let wanted = Set(ids)
        let paused = held.queue.filter { wanted.contains($0.id) && $0.status == .exhausted }.map(\.id)
            + held.attachments.filter { wanted.contains($0.ownerOperationId) && $0.status == .exhausted }.map(\.id)
        for id in paused { retryNow(id) }
        deliverNow(asked: true)
    }
}
