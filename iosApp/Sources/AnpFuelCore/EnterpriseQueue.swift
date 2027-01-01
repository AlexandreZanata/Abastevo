import Foundation

/// Delivery state of one protected company command. No send attempt becomes acceptance.
public enum EnterpriseQueueStatus: String, Codable, Sendable {
    /// Saved on this device; waiting for (re)delivery.
    case pending = "PENDING"
    /// ACCEPTED by the server with an entity revision and receipt time.
    case accepted = "ACCEPTED"
    /// ACCEPTED_FOR_REVIEW: received, a company reviewer decides.
    case inReview = "IN_REVIEW"
    /// REJECTED: a final refusal with its server code.
    case rejected = "REJECTED"
    /// The bounded automatic retries were used; held until the person retries.
    case exhausted = "EXHAUSTED"

    public var isFinal: Bool {
        return self == .accepted || self == .inReview || self == .rejected
    }

    /// The server received the command (accepted or kept for review).
    public var isReceived: Bool {
        return self == .accepted || self == .inReview
    }
}

public enum EnterpriseCommandKind: String, Codable, Sendable {
    case tripStart = "TRIP_START"
    case trackingSession = "TRACKING_SESSION"
    case trackingBatch = "TRACKING_BATCH"

    var isTracking: Bool { self == .trackingSession || self == .trackingBatch }
    case missionResponse = "MISSION_RESPONSE"
    case tripLifecycle = "TRIP_LIFECYCLE"
    case tripFinish = "TRIP_FINISH"
    case tripSubmission = "TRIP_SUBMISSION"
    case expense = "EXPENSE"
    case fueling = "FUELING"
    case checklist = "CHECKLIST"
    case tripEvent = "TRIP_EVENT"
    case incident = "INCIDENT"
    case meterReading = "METER_READING"
    case fuelingChange = "FUELING_CHANGE"

    /// A refusal of one of these records answers the whole request, so it never travels with another command.
    var travelsAlone: Bool { self == .missionResponse || self == .incident }
}

public struct EnterpriseQueueItem: Codable, Equatable, Sendable, Identifiable {
    public let operation: EnterpriseSealedOperation
    public let kind: EnterpriseCommandKind
    /// The person's own local description of the command, shown only on this device.
    public let summary: String
    public let createdAtMillis: Int64
    public var status: EnterpriseQueueStatus
    public var attempts: Int
    public var nextAttemptAtMillis: Int64
    public var lastCode: String?
    public var receivedAt: String?
    public var entityRevision: Int64?
    public var dismissedFromQueue: Bool?
    /// The server found a difference in this device's clock.
    public var clockSkew: Bool?
    /// The review item named by an ACCEPTED_FOR_REVIEW receipt, and the company's later decision on it.
    public var reviewItemId: String?
    public var resolution: EnterpriseReviewResolution?
    /// Asking for the decision has its own pace, apart from delivery attempts.
    public var reviewAttempts: Int?
    public var nextReviewAtMillis: Int64?

    public var id: String { operation.operationId }

    public init(operation: EnterpriseSealedOperation, kind: EnterpriseCommandKind, summary: String, createdAtMillis: Int64) {
        self.operation = operation
        self.kind = kind
        self.summary = summary
        self.createdAtMillis = createdAtMillis
        self.status = .pending
        self.attempts = 0
        self.nextAttemptAtMillis = 0
        self.lastCode = nil
        self.receivedAt = nil
        self.entityRevision = nil
        self.dismissedFromQueue = nil
    }
}

public enum EnterpriseAttachmentStatus: String, Codable, Sendable {
    /// Waiting until the owning command is received by the server.
    case waitingOwner = "WAITING_OWNER"
    case pending = "PENDING"
    /// The server holds the content (RECEIVED or STORED); the local copy is gone.
    case delivered = "DELIVERED"
    /// A final refusal or a quarantined, failed, replaced or deleted document.
    case refused = "REFUSED"
    case exhausted = "EXHAUSTED"
}

/// One receipt photo declared for an expense; bytes live in a protected file until delivered.
public struct EnterpriseAttachmentItem: Codable, Equatable, Sendable, Identifiable {
    public let documentId: String
    public let declarationId: String
    public let linkId: String
    public let sha256: String
    public let bytes: Int64
    public let targetKind: String
    public let targetId: String
    public let ownerOperationId: String
    public var status: EnterpriseAttachmentStatus
    public var attempts: Int
    public var nextAttemptAtMillis: Int64
    public var lastCode: String?

    public var id: String { documentId }

    public init(documentId: String, declarationId: String, linkId: String, sha256: String, bytes: Int64,
                targetKind: String, targetId: String, ownerOperationId: String) {
        self.documentId = documentId
        self.declarationId = declarationId
        self.linkId = linkId
        self.sha256 = sha256
        self.bytes = bytes
        self.targetKind = targetKind
        self.targetId = targetId
        self.ownerOperationId = ownerOperationId
        self.status = .waitingOwner
        self.attempts = 0
        self.nextAttemptAtMillis = 0
        self.lastCode = nil
    }
}

/// A trip started on this device. The server decides its state; this is the local logbook copy.
public struct EnterpriseTripRecord: Codable, Equatable, Sendable, Identifiable {
    public let id: String
    public let assetId: String
    public let assetLabel: String
    public let startOperationId: String
    public let startedAtMillis: Int64
    public let startMeterId: String?
    public let missionId: String?
    /// The departure checklist run the start names; absent in snapshots written before it was kept.
    public let departureRunId: String?
    public var lifecycle: [EnterpriseTripLifecycleFact]?
    /// Set only by `recordFinish`.
    public internal(set) var finishOperationId: String?
    public internal(set) var finishedAtMillis: Int64?
    /// Logbook facts in recorded order; absent in snapshots written before iOS kept them.
    public internal(set) var events: [EnterpriseTripEventFact]?
    /// Optional so pre-submission logbooks still decode. Review reasons never enter the snapshot.
    public let authorMembershipId: String?
    /// The driver took a vehicle that the company did not assign now, and knew that the company reviews the choice.
    public let reviewWarningAccepted: Bool?
    var trackingJournal: EnterpriseTrackingJournal?
    public internal(set) var submissionOperationIds: [String]?
    /// The route plan that the driver follows; absent in snapshots written before it was kept (BR-ROUTE-006).
    public internal(set) var routePlan: EnterpriseRoutePlan?

    public var isOpen: Bool { localState == .running || localState == .paused }

    public init(id: String, assetId: String, assetLabel: String, startOperationId: String, startedAtMillis: Int64, startMeterId: String?,
                missionId: String? = nil, departureRunId: String? = nil, authorMembershipId: String? = nil,
                reviewWarningAccepted: Bool? = nil) {
        self.id = id
        self.assetId = assetId
        self.assetLabel = assetLabel
        self.startOperationId = startOperationId
        self.startedAtMillis = startedAtMillis
        self.startMeterId = startMeterId
        self.missionId = missionId
        self.departureRunId = departureRunId
        self.lifecycle = nil
        self.finishOperationId = nil
        self.finishedAtMillis = nil
        self.events = nil
        self.authorMembershipId = authorMembershipId
        self.reviewWarningAccepted = reviewWarningAccepted
        self.submissionOperationIds = nil
        self.routePlan = nil
    }
}

/// Everything this device holds for one organization partition.
public struct EnterprisePartitionSnapshot: Codable, Equatable, Sendable {
    public static let currentVersion = 1

    public let schemaVersion: Int
    public let partition: EnterprisePartition
    public var membershipId: String
    public var enrollment: EnterpriseEnrollment?
    /// ACCESS_ENDED: no new command; held work is still offered to the server.
    public var locked: Bool
    public var queue: [EnterpriseQueueItem]
    public var attachments: [EnterpriseAttachmentItem]
    public var trips: [EnterpriseTripRecord]
    public var reference: EnterpriseReferenceCache?
    public internal(set) var companyMode: EnterpriseDataMode?
    public var trackingPolicy: EnterpriseTrackingPolicy?
    public var missionInbox: EnterpriseMissionInbox?
    public var returnChecklists: EnterpriseReturnChecklistBook?
    /// Departure, return and spot checklists filled outside the end of a trip, unfinished ones included.
    public var checklistRuns: EnterpriseChecklistRunBook?

    public init(partition: EnterprisePartition, membershipId: String) {
        self.schemaVersion = Self.currentVersion
        self.partition = partition
        self.membershipId = membershipId
        self.enrollment = nil
        self.locked = false
        self.queue = []
        self.attachments = []
        self.trips = []
        self.reference = nil
        self.missionInbox = nil
    }

    /// The latest trip in progress; a trip whose start the server refused is not in progress.
    public var openTrip: EnterpriseTripRecord? { inProgress { _ in true } }

    /// Android's rule: every vehicle has at most one trip in progress, and several vehicles can each have one.
    public func openTrip(id: String) -> EnterpriseTripRecord? { inProgress { $0.id == id } }

    public func openTrip(assetId: String) -> EnterpriseTripRecord? { inProgress { $0.assetId == assetId } }

    private func inProgress(_ matches: (EnterpriseTripRecord) -> Bool) -> EnterpriseTripRecord? {
        trips.last { trip in
            matches(trip) && trip.isOpen && queue.first(where: { $0.id == trip.startOperationId })?.status != .rejected
        }
    }

    public var unsentCount: Int {
        return queue.filter { !$0.status.isFinal }.count + attachments.filter { $0.status == .pending || $0.status == .waitingOwner || $0.status == .exhausted }.count
    }

    /// Hidden source receipts stay in protected local history without filling the delivery queue.
    public var retainedCommandCount: Int {
        return queue.filter { $0.dismissedFromQueue != true }.count
    }
}

public extension EnterprisePartitionSnapshot {
    /// Finished trips listed for a late cost (B-BR-EMP-638).
    static let offeredFinishedTrips = 5

    /// The trips a new cost of this vehicle may name: the open one, then the latest finished ones.
    func offeredCostTrips(assetId: String, employeeId: String) -> [EnterpriseTripRecord] {
        let eligible = costTrips(assetId: assetId, employeeId: employeeId)
        return eligible.filter(\.isOpen) + eligible.filter { !$0.isOpen }.prefix(Self.offeredFinishedTrips)
    }

    /// Every trip a cost may name: this driver's own accepted or waiting start on the same asset, open first and
    /// then finished ones, latest finish first. A cancelled trip takes no cost.
    func costTrips(assetId: String, employeeId: String) -> [EnterpriseTripRecord] {
        guard !locked, EnterpriseValues.isId(assetId), EnterpriseValues.isId(employeeId),
              let enrollment, enrollment.membershipId == membershipId else { return [] }
        let eligible = trips.filter { trip in
            guard trip.isOpen || (trip.localState == .finished && trip.finishedAtMillis != nil), trip.assetId == assetId, ownsTrip(trip),
                  let start = queue.first(where: { $0.id == trip.startOperationId && $0.kind == .tripStart }),
                  start.status != .rejected, start.status != .inReview, start.operation.type == EnterpriseOperationBuilder.tripStart,
                  start.operation.entityType == "trip", start.operation.entityId == trip.id,
                  let fields = start.operation.costEnvelope(partition: partition, enrollment: enrollment),
                  fields["payload"]?["driver_employee_id"]?.textValue == employeeId,
                  fields["payload"]?["asset_id"]?.textValue == assetId else { return false }
            return true
        }
        return eligible.sorted { left, right in
            if left.isOpen != right.isOpen { return left.isOpen }
            let first = left.finishedAtMillis ?? left.startedAtMillis
            let second = right.finishedAtMillis ?? right.startedAtMillis
            return first == second ? left.id < right.id : first > second
        }
    }
}

public extension EnterpriseQueueItem {
    var requestedCostTrip: Bool {
        guard kind == .expense || kind == .fueling, !holdsOrphanCost else { return false }
        return (try? operation.costTripId()) != nil
    }

    /// The review holds an operation. There is no cost record to which a receipt can yet be delivered.
    var holdsOrphanCost: Bool {
        (kind == .expense || kind == .fueling) && status == .inReview && lastCode == "ORPHAN_REFERENCE"
    }
}

public enum EnterpriseQueueError: Error, Equatable, Sendable {
    case locked
    case full
    case duplicate
    case foreignPartition
    case tripUnavailable
    /// The record no longer admits this command; nothing was saved.
    case recordUnavailable
    /// A returned trip goes back only after every logbook entry has its final receipt (B-BR-EMP-782).
    case entryNotReceived
}

/// Pure queue transitions: creation order, bounded retries with backoff and `Retry-After`,
/// final receipts and isolation by partition. Mirrors Android `EnterpriseOperationQueue`
/// except the explicit attempt bound required on iOS.
/// Zero postfix unwrap operators anywhere in this file.
public enum EnterpriseQueue {
    public static let maxItems = 500
    public static let maxAttempts = 25
    public static let batchLimit = 10
    public static let baseBackoffMillis: Int64 = 30_000
    /// Equal to the Android queue backoff cap (6 hours).
    public static let maxBackoffMillis: Int64 = 21_600_000
    /// Local final code of a trip command whose start the server refused; it is never sent.
    public static let startRejectedCode = "START_REJECTED"

    private static func validateCost(
        _ item: EnterpriseQueueItem, in snapshot: EnterprisePartitionSnapshot, employeeId: String?
    ) throws {
        guard item.kind == .expense || item.kind == .fueling else { return }
        let operation = item.operation
        guard let tripId = try operation.costTripId() else { return }
        guard let employeeId, let enrollment = snapshot.enrollment,
              let fields = operation.costEnvelope(partition: snapshot.partition, enrollment: enrollment),
              fields["payload"]?["trip_id"] == .null, let asset = fields["payload"]?["asset_id"]?.textValue,
              snapshot.costTrips(assetId: asset, employeeId: employeeId).contains(where: { $0.id == tripId }) else {
            throw EnterpriseQueueError.tripUnavailable
        }
        if item.kind == .fueling {
            guard item.ownedFuelingId(partition: snapshot.partition, enrollment: enrollment, employeeId: employeeId) != nil else {
                throw EnterpriseQueueError.tripUnavailable
            }
        } else if operation.type != EnterpriseOperationBuilder.expenseSubmit || operation.entityType != "expense" {
            throw EnterpriseQueueError.tripUnavailable
        }
    }

    /// The records that own no local copy: the sealed operation itself must be one this device can read back.
    private static func validateRecord(
        _ item: EnterpriseQueueItem, in snapshot: EnterprisePartitionSnapshot, employeeId: String?
    ) throws {
        switch item.kind {
        case .incident:
            // B-BR-EMP-370/371: an open trip of this driver, its own vehicle and a moment after its start.
            guard let enrollment = snapshot.enrollment, let employeeId,
                  let fact = EnterpriseIncidentOperations.fact(item.operation, partition: snapshot.partition, enrollment: enrollment),
                  let tripId = fact.tripId, let trip = snapshot.incidentTrip(tripId: tripId, employeeId: employeeId),
                  trip.assetId == fact.assetId, let declared = EnterpriseValues.parseInstantMillis(fact.occurredAt),
                  declared >= trip.startedAtMillis else { throw EnterpriseQueueError.recordUnavailable }
        case .meterReading:
            guard let enrollment = snapshot.enrollment, EnterpriseMeterReadingOperations.fact(
                item.operation, partition: snapshot.partition, enrollment: enrollment
            ) != nil else { throw EnterpriseQueueError.recordUnavailable }
        case .fuelingChange:
            guard let enrollment = snapshot.enrollment, let employeeId,
                  let change = EnterpriseFuelingAuthorOperations.read(
                      item.operation, partition: snapshot.partition, enrollment: enrollment
                  ),
                  let owner = snapshot.queue.first(where: { $0.kind == .fueling && $0.operation.entityId == change.fuelingId }),
                  owner.acceptedFuelingId(partition: snapshot.partition, enrollment: enrollment, employeeId: employeeId) != nil,
                  let fueling = EnterpriseFuelingOperations.fact(owner.operation, partition: snapshot.partition) else {
                throw EnterpriseQueueError.recordUnavailable
            }
            let changes = snapshot.fuelingChanges(fueling)
            guard !changes.isCancelled, !changes.hasWaiting else { throw EnterpriseQueueError.recordUnavailable }
        default:
            break
        }
    }

    public static func enqueue(
        _ item: EnterpriseQueueItem, into snapshot: inout EnterprisePartitionSnapshot, employeeId: String? = nil
    ) throws {
        if snapshot.locked { throw EnterpriseQueueError.locked }
        // Fueling history is retained like Android (EDR-295); a dismissed fueling no longer fills the queue.
        if snapshot.retainedCommandCount >= maxItems { throw EnterpriseQueueError.full }
        if snapshot.queue.contains(where: { $0.id == item.id }) { throw EnterpriseQueueError.duplicate }
        // Only the typed producers may commit a tracking operation together with its trip.
        guard !item.kind.isTracking, !item.operation.type.hasPrefix("gps."),
              item.operation.entityType != "tracking_session" else { throw EnterpriseQueueError.recordUnavailable }
        try validateCost(item, in: snapshot, employeeId: employeeId)
        try validateRecord(item, in: snapshot, employeeId: employeeId)
        snapshot.queue.append(item)
    }

    /// Due commands in creation order. A held trip chain does not prevent an unrelated delivery.
    public static func dueBatch(_ snapshot: EnterprisePartitionSnapshot, nowMillis: Int64, limit: Int = batchLimit) -> [EnterpriseQueueItem] {
        var batch: [EnterpriseQueueItem] = []
        for scheduled in commandSchedule(snapshot) where scheduled.at <= nowMillis {
            if batch.count >= limit { break }
            let item = scheduled.item
            if item.kind.travelsAlone {
                return batch.isEmpty ? [item] : batch
            }
            batch.append(item)
        }
        return batch
    }

    /// The command each trip command waits for: a logbook event waits for the start, a lifecycle step or finish for the step before it,
    /// and a start waits for the departure checklist run it names (Android EDR-352).
    static func prerequisites(_ snapshot: EnterprisePartitionSnapshot) -> [String: String] {
        var prerequisite: [String: String] = [:]
        for trip in snapshot.trips {
            if let run = trip.departureRunId,
               let checklist = snapshot.queue.first(where: {
                   $0.kind == .checklist && $0.operation.entityType == "checklist_run" && $0.operation.entityId == run
               }) {
                prerequisite[trip.startOperationId] = checklist.id
            }
            for event in trip.events ?? [] { prerequisite[event.operationId] = trip.startOperationId }
            var latest = trip.startOperationId
            for fact in trip.lifecycle ?? [] {
                prerequisite[fact.operationId] = latest
                latest = fact.operationId
            }
            if let finish = trip.finishOperationId {
                prerequisite[finish] = latest
                if let first = trip.submissionOperationIds?.first { prerequisite[first] = finish }
            }
        }
        // A cost waits for the trip start locally. Never put that ordering into depends_on.
        let starts = Dictionary(snapshot.queue.compactMap { item -> (String, String)? in
            guard item.kind == .tripStart, !item.status.isFinal else { return nil }
            return (item.operation.entityId, item.id)
        }, uniquingKeysWith: { first, _ in first })
        if !starts.isEmpty {
            for item in snapshot.queue where item.status == .pending && (item.kind == .expense || item.kind == .fueling) {
                if let id = try? item.operation.costTripId(), let start = starts[id] { prerequisite[item.id] = start }
            }
        }
        return prerequisite
    }

    private static func commandSchedule(_ snapshot: EnterprisePartitionSnapshot) -> [(item: EnterpriseQueueItem, at: Int64)] {
        let prerequisite = prerequisites(snapshot)
        let status = Dictionary(snapshot.queue.map { ($0.id, $0.status) }, uniquingKeysWith: { first, _ in first })
        let readyTracking = snapshot.readyTrackingCommands(status: status)
        return snapshot.queue.compactMap { item in
            guard item.status == .pending else { return nil }
            if item.kind.isTracking || item.operation.type.hasPrefix("gps.") || item.operation.entityType == "tracking_session" {
                guard item.kind.isTracking, readyTracking.contains(item.id) else { return nil }
            }
            // A predecessor still held on this device (pending, even when due in the same pass, or
            // paused) holds its dependent. A final or dismissed predecessor releases it: the server
            // answers DEPENDENCY_PENDING or holds a stale revision for review, as on Android.
            if let prior = prerequisite[item.id].flatMap({ status[$0] }), !prior.isFinal { return nil }
            return (item, item.nextAttemptAtMillis)
        }
    }

    /// Applies the acknowledgements of one delivered batch.
    public static func apply(_ acknowledgements: [EnterpriseAcknowledgement], to snapshot: inout EnterprisePartitionSnapshot,
                             nowMillis: Int64, retryAfterMillis: Int64? = nil) {
        for ack in acknowledgements {
            guard let index = snapshot.queue.firstIndex(where: { $0.id == ack.operationId && $0.operation.payloadDigest == ack.payloadDigest }) else {
                continue
            }
            var item = snapshot.queue[index]
            if (item.kind == .tripSubmission || item.kind.isTracking) && item.status.isFinal { continue }
            if ack.result != .retry { item.clockSkew = ack.warnings.contains("CLOCK_SKEW") ? true : nil }
            switch ack.result {
            case .accepted:
                if item.kind == .tripSubmission {
                    guard let ids = snapshot.trips.first(where: { $0.id == item.operation.entityId })?.submissionOperationIds,
                          ids.last == item.id, ack.entityRevision == Int64(ids.count), ack.receivedAt != nil else {
                        snapshot.queue[index] = failed(item, code: "UNAVAILABLE", nowMillis: nowMillis, retryAfterMillis: retryAfterMillis)
                        continue
                    }
                }
                item.status = .accepted
                item.entityRevision = ack.entityRevision
                item.receivedAt = ack.receivedAt
                item.lastCode = nil
            case .acceptedForReview:
                item.status = .inReview
                item.receivedAt = ack.receivedAt
                item.lastCode = ack.code
                item.reviewItemId = ack.reviewItemId
            case .rejected:
                item.status = .rejected
                item.receivedAt = ack.receivedAt
                item.lastCode = ack.code
            case .retry:
                item = failed(item, code: ack.code, nowMillis: nowMillis, retryAfterMillis: retryAfterMillis)
            }
            snapshot.queue[index] = item
        }
        refuseCommandsOfRejectedStarts(in: &snapshot)
        releaseAttachments(in: &snapshot)
    }

    /// A trip whose start the server refused never exists there: its unsent lifecycle steps and finish
    /// become final locally with `START_REJECTED`, so they are never sent and can be dismissed.
    public static func refuseCommandsOfRejectedStarts(in snapshot: inout EnterprisePartitionSnapshot) {
        for trip in snapshot.trips where snapshot.queue.first(where: { $0.id == trip.startOperationId })?.status == .rejected {
            var dependents = Set((trip.lifecycle ?? []).map { $0.operationId })
            if let finish = trip.finishOperationId { dependents.insert(finish) }
            dependents.formUnion((trip.events ?? []).map { $0.operationId })
            dependents.formUnion(trip.submissionOperationIds ?? [])
            dependents.formUnion(trip.trackingJournal?.operations.map(\.operationId) ?? [])
            dependents.formUnion(trip.trackingJournal?.buffer?.batchOperationIds ?? [])
            for index in snapshot.queue.indices where dependents.contains(snapshot.queue[index].id) {
                let status = snapshot.queue[index].status
                guard status == .pending || status == .exhausted else { continue }
                snapshot.queue[index].status = .rejected
                snapshot.queue[index].lastCode = startRejectedCode
                snapshot.queue[index].nextAttemptAtMillis = 0
            }
        }
    }

    /// A whole-delivery failure: every sent command keeps its place and backs off.
    public static func applyFailure(ids: [String], code: String, countsAttempt: Bool, to snapshot: inout EnterprisePartitionSnapshot,
                                    nowMillis: Int64, retryAfterMillis: Int64?) {
        for id in ids {
            guard let index = snapshot.queue.firstIndex(where: { $0.id == id }), snapshot.queue[index].status == .pending else { continue }
            if countsAttempt {
                snapshot.queue[index] = failed(snapshot.queue[index], code: code, nowMillis: nowMillis, retryAfterMillis: retryAfterMillis)
            } else {
                snapshot.queue[index].lastCode = code
                snapshot.queue[index].nextAttemptAtMillis = nowMillis + max(baseBackoffMillis, min(retryAfterMillis ?? 0, maxBackoffMillis))
            }
        }
    }

    static func failed(_ item: EnterpriseQueueItem, code: String?, nowMillis: Int64, retryAfterMillis: Int64?) -> EnterpriseQueueItem {
        var next = item
        next.attempts += 1
        next.lastCode = code
        if next.attempts >= maxAttempts {
            next.status = .exhausted
            next.nextAttemptAtMillis = 0
            return next
        }
        next.status = .pending
        next.nextAttemptAtMillis = nowMillis + backoffMillis(attempts: next.attempts, retryAfterMillis: retryAfterMillis)
        return next
    }

    /// Exponential from 30 seconds, never shorter than `Retry-After`, capped at 6 hours.
    public static func backoffMillis(attempts: Int, retryAfterMillis: Int64?) -> Int64 {
        let exponent = max(0, min(attempts - 1, 20))
        let exponential = min(maxBackoffMillis, baseBackoffMillis << Int64(exponent))
        let hinted = min(maxBackoffMillis, max(0, retryAfterMillis ?? 0))
        return max(exponential, hinted)
    }

    /// The person retries held work: attempts restart and the command is due now.
    public static func retryNow(id: String, in snapshot: inout EnterprisePartitionSnapshot) {
        if let index = snapshot.queue.firstIndex(where: { $0.id == id }), !snapshot.queue[index].status.isFinal {
            snapshot.queue[index].status = .pending
            snapshot.queue[index].attempts = 0
            snapshot.queue[index].nextAttemptAtMillis = 0
        }
        if let index = snapshot.attachments.firstIndex(where: { $0.id == id }), snapshot.attachments[index].status == .exhausted {
            snapshot.attachments[index].status = .pending
            snapshot.attachments[index].attempts = 0
            snapshot.attachments[index].nextAttemptAtMillis = 0
        }
    }

    /// Only a final server receipt can leave the visible list; unsent company work is never discarded here.
    public static func dismiss(id: String, in snapshot: inout EnterprisePartitionSnapshot) {
        if let index = snapshot.queue.firstIndex(where: { $0.id == id }), canDismiss(snapshot.queue[index], in: snapshot) {
            // A kept trip still reads its start, events and finish: authorship, readings, timeline and late costs.
            let tripRecord = snapshot.trips.contains { trip in
                trip.startOperationId == id || trip.finishOperationId == id || trip.events?.contains { $0.operationId == id } == true ||
                (trip.trackingJournal != nil && trip.lifecycle?.contains { $0.operationId == id } == true)
            }
            let isOwnRecord: Bool
            switch snapshot.queue[index].kind {
            case .fueling, .tripSubmission, .incident, .meterReading, .fuelingChange, .trackingSession, .trackingBatch:
                isOwnRecord = true
            default:
                isOwnRecord = false
            }
            if snapshot.missionInbox?.releaseDismissedAnswer(id) == false { return }
            let isChecklistRun = snapshot.checklistRuns?.holds(operationId: id) == true
            // A refusal only leaves the pending list: the record and its receipt stay in the local history (B-BR-EMP-167).
            if tripRecord || isOwnRecord || isChecklistRun || snapshot.queue[index].isRefused || snapshot.queue[index].hasAcceptedExpenseReceipt {
                snapshot.queue[index].dismissedFromQueue = true
            } else {
                snapshot.queue.remove(at: index)
            }
        }
        snapshot.attachments.removeAll { $0.id == id && ($0.status == .delivered || $0.status == .refused) }
    }

    /// A final receipt may leave the list once nothing local still reads it. Final lifecycle receipts no
    /// longer hold their dependents; a refused or held start stays while its trip is kept, the open trip's
    /// return checklist completion stays, and a mission answer stays while its inbox line still needs it.
    public static func canDismiss(_ item: EnterpriseQueueItem, in snapshot: EnterprisePartitionSnapshot) -> Bool {
        guard item.status.isFinal, item.dismissedFromQueue != true else { return false }
        // Hiding a held record would also hide the decision it still waits for.
        if item.awaitsDecision && item.reviewItemId != nil { return false }
        if item.holdsOrphanCost && snapshot.attachments.contains(where: {
            $0.ownerOperationId == item.id && $0.status != .delivered && $0.status != .refused
        }) { return false }
        if item.status != .accepted, item.kind == .tripStart,
           snapshot.trips.contains(where: { $0.startOperationId == item.id }) { return false }
        if let completion = snapshot.returnChecklists?.completion(operationId: item.id),
           snapshot.openTrip(id: completion.tripId) != nil { return false }
        if item.kind == .missionResponse, let inbox = snapshot.missionInbox, !inbox.canReleaseDismissedAnswer(item.id) {
            return false
        }
        return true
    }

    /// Receipts of a received owner become due; receipts of a rejected owner are refused locally.
    static func releaseAttachments(in snapshot: inout EnterprisePartitionSnapshot) {
        for index in snapshot.attachments.indices where snapshot.attachments[index].status == .waitingOwner {
            let ownerId = snapshot.attachments[index].ownerOperationId
            let owner = snapshot.queue.first(where: { $0.id == ownerId })
            if owner?.holdsOrphanCost == true { continue }
            if owner?.status.isReceived == true {
                snapshot.attachments[index].status = .pending
            } else if owner?.status == .rejected {
                snapshot.attachments[index].status = .refused
                snapshot.attachments[index].lastCode = "OWNER_REJECTED"
            }
        }
    }

    /// Earlier app versions could release photos on any held receipt. Keep those copies local too.
    private static func eligibleReceipts(_ snapshot: EnterprisePartitionSnapshot) -> [EnterpriseAttachmentItem] {
        let held = Set(snapshot.queue.lazy.filter(\.holdsOrphanCost).map(\.id))
        return snapshot.attachments.filter { $0.status == .pending && !held.contains($0.ownerOperationId) }
    }

    public static func dueAttachment(_ snapshot: EnterprisePartitionSnapshot, nowMillis: Int64) -> EnterpriseAttachmentItem? {
        return eligibleReceipts(snapshot).first { $0.nextAttemptAtMillis <= nowMillis }
    }

    public static func applyAttachment(id: String, storage: EnterpriseAttachmentStorage?, refusedCode: String?, failureCode: String?,
                                       to snapshot: inout EnterprisePartitionSnapshot, nowMillis: Int64, retryAfterMillis: Int64?) {
        guard let index = snapshot.attachments.firstIndex(where: { $0.id == id }) else { return }
        var item = snapshot.attachments[index]
        if let refusedCode {
            item.status = .refused
            item.lastCode = refusedCode
        } else if let storage, storage.holdsContent {
            item.status = .delivered
            item.lastCode = nil
        } else if let storage, storage != .uploading {
            item.status = .refused
            item.lastCode = storage.rawValue
        } else {
            item.attempts += 1
            item.lastCode = failureCode
            if item.attempts >= maxAttempts {
                item.status = .exhausted
            } else {
                item.nextAttemptAtMillis = nowMillis + backoffMillis(attempts: item.attempts, retryAfterMillis: retryAfterMillis)
            }
        }
        snapshot.attachments[index] = item
    }

    /// The next time any held work becomes due, if any.
    public static func nextWakeMillis(_ snapshot: EnterprisePartitionSnapshot) -> Int64? {
        let commands = commandSchedule(snapshot).map(\.at)
        let receipts = eligibleReceipts(snapshot).map { $0.nextAttemptAtMillis }
        return (commands + receipts).min()
    }
}

/// Backup-excluded, per-partition JSON files under Application Support, file-protected on iOS.
///
/// File names are opaque hashes of the partition. Personal data never enters
/// these files, and a file is only read back for its exact partition. Logout and
/// account deletion purge the whole directory; another account's files are erased
/// when a different account opens company mode.
public final class EnterprisePartitionStore: @unchecked Sendable {
    private let directory: URL
    // Coordinators and background requests can open different handles to the same protected directory.
    private static let processLock = NSLock()
    private var lock: NSLock { Self.processLock }

    public init(directory: URL? = nil) {
        self.directory = directory ?? Self.defaultDirectory()
    }

    public static func defaultDirectory() -> URL {
        let base = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask).first
            ?? FileManager.default.temporaryDirectory
        return base.appendingPathComponent("enterprise-v1", isDirectory: true)
    }

    private func fileUrl(_ partition: EnterprisePartition) -> URL {
        return directory.appendingPathComponent(partition.storageKey + ".json")
    }

    private func receiptDirectory(_ partition: EnterprisePartition) -> URL {
        return directory.appendingPathComponent(partition.storageKey + "-receipts", isDirectory: true)
    }

    private func receiptUrl(_ partition: EnterprisePartition, documentId: String) -> URL {
        let name = EnterpriseCanonicalJson.sha256Hex(Data(documentId.utf8))
        return receiptDirectory(partition).appendingPathComponent(name + ".jpg")
    }

    public func load(_ partition: EnterprisePartition) -> EnterprisePartitionSnapshot? {
        lock.lock()
        defer { lock.unlock() }
        return loadLocked(partition)
    }

    /// Every company this account holds on this device, in a stable order. Files of another account or server are not its own.
    /// Nil when the directory itself cannot be read.
    public func heldPartitions(accountId: String, origin: String) -> (snapshots: [EnterprisePartitionSnapshot], unchecked: Bool)? {
        lock.lock()
        defer { lock.unlock() }
        guard FileManager.default.fileExists(atPath: directory.path) else { return ([], false) }
        guard let names = try? FileManager.default.contentsOfDirectory(atPath: directory.path) else { return nil }
        var held: [EnterprisePartitionSnapshot] = []
        var unchecked = false
        for name in names.sorted() where name.hasSuffix(".json") {
            guard let data = try? Data(contentsOf: directory.appendingPathComponent(name)),
                  let snapshot = try? JSONDecoder().decode(EnterprisePartitionSnapshot.self, from: data),
                  snapshot.schemaVersion == EnterprisePartitionSnapshot.currentVersion,
                  name == snapshot.partition.storageKey + ".json" else {
                unchecked = true
                continue
            }
            if snapshot.partition.accountId == accountId && snapshot.partition.origin == origin { held.append(snapshot) }
        }
        return (held, unchecked)
    }

    private func loadLocked(_ partition: EnterprisePartition) -> EnterprisePartitionSnapshot? {
        guard let data = try? Data(contentsOf: fileUrl(partition)),
              let snapshot = try? JSONDecoder().decode(EnterprisePartitionSnapshot.self, from: data),
              snapshot.schemaVersion == EnterprisePartitionSnapshot.currentVersion,
              snapshot.partition == partition else {
            return nil
        }
        return snapshot
    }

    @discardableResult
    public func save(_ snapshot: EnterprisePartitionSnapshot) -> Bool {
        lock.lock()
        defer { lock.unlock() }
        return saveLocked(snapshot)
    }

    /// Only one change based on a given snapshot can win. A revoked or erased partition stays absent.
    @discardableResult
    public func save(_ snapshot: EnterprisePartitionSnapshot, replacing expected: EnterprisePartitionSnapshot) -> Bool {
        lock.lock()
        defer { lock.unlock() }
        guard expected.partition == snapshot.partition, snapshot.membershipId == expected.membershipId,
              snapshot.enrollment == expected.enrollment, loadLocked(expected.partition) == expected else { return false }
        return saveLocked(snapshot)
    }

    private func saveLocked(_ snapshot: EnterprisePartitionSnapshot) -> Bool {
        guard let data = try? JSONEncoder().encode(snapshot) else { return false }
        ensureDirectory(directory)
        return write(data, to: fileUrl(snapshot.partition))
    }

    public func saveReceipt(_ content: Data, partition: EnterprisePartition, documentId: String) -> Bool {
        lock.lock()
        defer { lock.unlock() }
        ensureDirectory(directory)
        ensureDirectory(receiptDirectory(partition))
        return write(content, to: receiptUrl(partition, documentId: documentId))
    }

    public func loadReceipt(partition: EnterprisePartition, documentId: String) -> Data? {
        lock.lock()
        defer { lock.unlock() }
        return try? Data(contentsOf: receiptUrl(partition, documentId: documentId))
    }

    public func deleteReceipt(partition: EnterprisePartition, documentId: String) {
        lock.lock()
        defer { lock.unlock() }
        try? FileManager.default.removeItem(at: receiptUrl(partition, documentId: documentId))
    }

    /// LOST_OR_COMPROMISED: this partition alone, records and receipts.
    public func erase(_ partition: EnterprisePartition) {
        lock.lock()
        defer { lock.unlock() }
        try? FileManager.default.removeItem(at: fileUrl(partition))
        try? FileManager.default.removeItem(at: receiptDirectory(partition))
    }

    /// Logout and account deletion: every company partition on this device.
    public func purgeAll() {
        lock.lock()
        defer { lock.unlock() }
        try? FileManager.default.removeItem(at: directory)
    }

    /// Opening company mode with another account erases what earlier accounts left on this device.
    public func purgeAccounts(except accountId: String) {
        lock.lock()
        defer { lock.unlock() }
        guard let names = try? FileManager.default.contentsOfDirectory(atPath: directory.path) else { return }
        for name in names where name.hasSuffix(".json") {
            let url = directory.appendingPathComponent(name)
            let decoded = (try? Data(contentsOf: url)).flatMap { try? JSONDecoder().decode(EnterprisePartitionSnapshot.self, from: $0) }
            if let decoded, decoded.partition.accountId == accountId {
                continue
            }
            try? FileManager.default.removeItem(at: url)
            let stem = String(name.dropLast(5))
            try? FileManager.default.removeItem(at: directory.appendingPathComponent(stem + "-receipts", isDirectory: true))
        }
    }

    private func ensureDirectory(_ url: URL) {
        try? FileManager.default.createDirectory(at: url, withIntermediateDirectories: true)
        markBackupExcluded(url)
    }

    @discardableResult
    private func write(_ data: Data, to url: URL) -> Bool {
        do {
            #if os(iOS)
            try data.write(to: url, options: [.atomic, .completeFileProtectionUntilFirstUserAuthentication])
            #else
            try data.write(to: url, options: .atomic)
            #endif
        } catch {
            return false
        }
        markBackupExcluded(url)
        return true
    }

    private func markBackupExcluded(_ url: URL) {
        var mutableUrl = url
        var values = URLResourceValues()
        values.isExcludedFromBackup = true
        try? mutableUrl.setResourceValues(values)
    }
}
