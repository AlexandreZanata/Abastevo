import Foundation

/// One held record the author asks about: its exact operation and the review item its receipt named.
public struct EnterpriseReviewExpectation: Equatable, Sendable {
    public let operationId: String
    public let payloadDigest: String
    public let reviewItemId: String

    public init(operationId: String, payloadDigest: String, reviewItemId: String) {
        self.operationId = operationId
        self.payloadDigest = payloadDigest
        self.reviewItemId = reviewItemId
    }
}

public enum EnterpriseReviewOutcome: String, Codable, Sendable {
    case accepted = "ACCEPTED"
    case refused = "REFUSED"
}

/// The company's decision on a held record. The original receipt is kept beside it, unchanged (B-BR-EMP-166).
public struct EnterpriseReviewResolution: Codable, Equatable, Sendable {
    public let operationId: String
    public let payloadDigest: String
    public let reviewItemId: String
    public let resolutionId: String
    public let outcome: EnterpriseReviewOutcome
    public let reason: String
    public let resolvedAt: String
    public let entityRevision: Int64?

    public init(operationId: String, payloadDigest: String, reviewItemId: String, resolutionId: String,
                outcome: EnterpriseReviewOutcome, reason: String, resolvedAt: String, entityRevision: Int64?) {
        self.operationId = operationId
        self.payloadDigest = payloadDigest
        self.reviewItemId = reviewItemId
        self.resolutionId = resolutionId
        self.outcome = outcome
        self.reason = reason
        self.resolvedAt = resolvedAt
        self.entityRevision = entityRevision
    }
}

/// `POST /v1/orgs/{org_id}/sync/review-results` (Android `ReviewResults`, shared vectors review-v1).
/// Zero postfix unwrap operators anywhere in this file.
public enum EnterpriseReviewWire {
    public static let maxSelectors = 50
    public static let maxRequestBytes = 65_536
    public static let maxResponseBytes = 131_072
    public static let maxResolutionBytes = 4_096

    public static func requestBody(requestId: String, familyId: String, accessToken: String, enrollment: EnterpriseEnrollment,
                                   expected: [EnterpriseReviewExpectation]) throws -> Data {
        guard EnterpriseValues.isId(requestId), EnterpriseValues.isId(familyId), EnterpriseSyncWire.isAccessToken(accessToken),
              EnterpriseValues.isId(enrollment.membershipId), EnterpriseValues.isId(enrollment.enrollmentId) else {
            throw EnterpriseProtocolFailure.invalid
        }
        if expected.count > maxSelectors { throw EnterpriseProtocolFailure.limit }
        guard Set(expected.map(\.operationId)).count == expected.count,
              expected.allSatisfy({ EnterpriseValues.isId($0.operationId) && EnterpriseSyncWire.isDigest($0.payloadDigest) }) else {
            throw EnterpriseProtocolFailure.invalid
        }
        let selectors = expected.map { target -> EnterpriseJson in
            .object(["operation_id": .text(target.operationId), "payload_digest": .text(target.payloadDigest)])
        }
        let body = try EnterpriseCanonicalJson.encode(.object([
            "schema_version": .int(1),
            "request_id": .text(requestId),
            "family_id": .text(familyId),
            "access_token": .text(accessToken),
            "membership_id": .text(enrollment.membershipId),
            "enrollment_id": .text(enrollment.enrollmentId),
            "selectors": .array(selectors),
        ]))
        if body.count > maxRequestBytes { throw EnterpriseProtocolFailure.limit }
        return body
    }

    /// The whole answer or nothing: one ordered slot per question, each bound to its record and review item.
    /// An empty slot means the company has not decided yet.
    public static func parseResponse(_ data: Data, requestId: String, partition: EnterprisePartition, enrollment: EnterpriseEnrollment,
                                     expected: [EnterpriseReviewExpectation]) throws -> [EnterpriseReviewResolution?] {
        let root = try EnterpriseCanonicalJson.parse(data, maxBytes: maxResponseBytes)
        let keys: Set<String> = ["schema_version", "request_id", "owner_account_id", "api_origin", "org_id", "membership_id",
                                 "enrollment_id", "results"]
        guard let fields = root.objectValue, Set(fields.keys) == keys, fields["schema_version"] == EnterpriseJson.int(1) else {
            throw EnterpriseProtocolFailure.invalid
        }
        let source = [
            ("request_id", requestId), ("owner_account_id", partition.accountId), ("api_origin", partition.origin),
            ("org_id", partition.organizationId), ("membership_id", enrollment.membershipId), ("enrollment_id", enrollment.enrollmentId),
        ]
        let found = try source.map { key, _ in try EnterpriseReferenceWire.text(fields, key) }
        guard found == source.map({ $0.1 }) else { throw EnterpriseProtocolFailure.binding }
        guard let slots = fields["results"]?.arrayValue else { throw EnterpriseProtocolFailure.invalid }
        guard slots.count == expected.count else { throw EnterpriseProtocolFailure.binding }
        return try zip(slots, expected).map { slot, target -> EnterpriseReviewResolution? in
            guard let item = slot.objectValue, Set(item.keys) == ["operation_id", "payload_digest", "resolution"],
                  let decision = item["resolution"] else { throw EnterpriseProtocolFailure.invalid }
            let operation = try EnterpriseReferenceWire.text(item, "operation_id")
            let digest = try EnterpriseReferenceWire.text(item, "payload_digest")
            guard EnterpriseValues.isId(operation), EnterpriseSyncWire.isDigest(digest) else { throw EnterpriseProtocolFailure.invalid }
            try match(operation, digest, target)
            if decision.isNull { return nil }
            let resolution = try self.resolution(decision)
            try match(resolution.operationId, resolution.payloadDigest, target)
            if resolution.reviewItemId != target.reviewItemId { throw EnterpriseProtocolFailure.binding }
            return resolution
        }
    }

    private static func match(_ operation: String, _ digest: String, _ target: EnterpriseReviewExpectation) throws {
        if operation != target.operationId { throw EnterpriseProtocolFailure.binding }
        if digest != target.payloadDigest { throw EnterpriseProtocolFailure.digest }
    }

    public static func parseResolution(_ data: Data) throws -> EnterpriseReviewResolution {
        try resolution(try EnterpriseCanonicalJson.parse(data, maxBytes: maxResolutionBytes))
    }

    /// Acceptance names the record's new revision. A refusal names none and always says why.
    static func resolution(_ value: EnterpriseJson) throws -> EnterpriseReviewResolution {
        let keys: Set<String> = ["schema_version", "operation_id", "payload_digest", "review_item_id", "resolution_id", "review_revision",
                                 "outcome", "reason", "resolved_at", "entity_revision"]
        guard let fields = value.objectValue, Set(fields.keys) == keys, fields["schema_version"] == EnterpriseJson.int(1),
              fields["review_revision"] == EnterpriseJson.int(2) else {
            throw EnterpriseProtocolFailure.invalid
        }
        let resolution = EnterpriseReviewResolution(
            operationId: try EnterpriseReferenceWire.text(fields, "operation_id"),
            payloadDigest: try EnterpriseReferenceWire.text(fields, "payload_digest"),
            reviewItemId: try EnterpriseReferenceWire.text(fields, "review_item_id"),
            resolutionId: try EnterpriseReferenceWire.text(fields, "resolution_id"),
            outcome: try outcome(fields["outcome"]),
            reason: try EnterpriseReferenceWire.text(fields, "reason"),
            resolvedAt: try EnterpriseReferenceWire.instant(try EnterpriseReferenceWire.text(fields, "resolved_at")),
            entityRevision: try EnterpriseSyncWire.optionalPositive(fields["entity_revision"])
        )
        let reason = resolution.reason.unicodeScalars
        guard EnterpriseValues.isId(resolution.operationId), EnterpriseSyncWire.isDigest(resolution.payloadDigest),
              EnterpriseValues.isId(resolution.reviewItemId), EnterpriseValues.isId(resolution.resolutionId),
              reason.count <= EnterpriseValues.maxReasonScalars,
              reason.allSatisfy({ $0.value >= 0x20 && !(0x7F...0x9F).contains($0.value) }),
              (resolution.outcome == .accepted) == (resolution.entityRevision != nil) else {
            throw EnterpriseProtocolFailure.invalid
        }
        let isBlank = reason.allSatisfy { $0.properties.isWhitespace }
        if isBlank && !(reason.isEmpty && resolution.outcome == .accepted) { throw EnterpriseProtocolFailure.invalid }
        return resolution
    }

    private static func outcome(_ value: EnterpriseJson?) throws -> EnterpriseReviewOutcome {
        guard let raw = value?.textValue, let outcome = EnterpriseReviewOutcome(rawValue: raw) else { throw EnterpriseProtocolFailure.invalid }
        return outcome
    }

    /// The decision in the shared canonical bytes.
    public static func canonical(_ value: EnterpriseReviewResolution) throws -> Data {
        let revision = value.entityRevision.map { EnterpriseJson.int($0) } ?? EnterpriseJson.null
        return try EnterpriseCanonicalJson.encode(.object([
            "schema_version": .int(1),
            "operation_id": .text(value.operationId),
            "payload_digest": .text(value.payloadDigest),
            "review_item_id": .text(value.reviewItemId),
            "resolution_id": .text(value.resolutionId),
            "review_revision": .int(2),
            "outcome": .text(value.outcome.rawValue),
            "reason": .text(value.reason),
            "resolved_at": .text(value.resolvedAt),
            "entity_revision": revision,
        ]))
    }
}

// MARK: - Held records on this device

public extension EnterpriseQueueItem {
    /// Only a final refusal can be hidden, by the server's receipt or by the company's decision (B-BR-EMP-167).
    var isRefused: Bool { status == .rejected }

    /// Held by the company without a decision yet. It is never delivered again; only its result is asked for.
    var awaitsDecision: Bool { status == .inReview && resolution == nil }

    internal func reviewExpectation(_ enrollment: EnterpriseEnrollment) -> EnterpriseReviewExpectation? {
        guard awaitsDecision, let reviewItemId, operation.belongs(to: enrollment) else { return nil }
        return EnterpriseReviewExpectation(operationId: id, payloadDigest: operation.payloadDigest, reviewItemId: reviewItemId)
    }
}

extension EnterpriseSealedOperation {
    /// The server answers only the exact device that signed the record.
    func belongs(to enrollment: EnterpriseEnrollment) -> Bool {
        guard let fields = (try? EnterpriseCanonicalJson.parse(
            canonical, maxBytes: EnterpriseCanonicalJson.maxOperationBytes, maxDepth: EnterpriseCanonicalJson.maxOperationDepth
        ))?.objectValue else { return false }
        return fields["membership_id"]?.textValue == enrollment.membershipId && fields["enrollment_id"]?.textValue == enrollment.enrollmentId
    }
}

public extension EnterpriseQueue {
    /// Android's worker asks about undecided records every 15 minutes.
    static let reviewPaceMillis: Int64 = 900_000

    /// The undecided records whose result may be asked for now, oldest first.
    static func dueReviews(_ snapshot: EnterprisePartitionSnapshot, nowMillis: Int64) -> [EnterpriseReviewExpectation] {
        guard let enrollment = snapshot.enrollment, !snapshot.locked else { return [] }
        let due = snapshot.queue.lazy.filter { $0.awaitsDecision && ($0.nextReviewAtMillis ?? 0) <= nowMillis }
        return Array(due.compactMap { $0.reviewExpectation(enrollment) }.prefix(EnterpriseReviewWire.maxSelectors))
    }

    static func nextReviewMillis(_ snapshot: EnterprisePartitionSnapshot) -> Int64? {
        guard let enrollment = snapshot.enrollment, !snapshot.locked else { return nil }
        return snapshot.queue.lazy.filter { $0.reviewExpectation(enrollment) != nil }.map { $0.nextReviewAtMillis ?? 0 }.min()
    }

    /// The person asks now. Only the regular pace is skipped; a wait after a failure stays.
    static func askReviewsNow(in snapshot: inout EnterprisePartitionSnapshot) {
        for index in snapshot.queue.indices where snapshot.queue[index].awaitsDecision && (snapshot.queue[index].reviewAttempts ?? 0) == 0 {
            snapshot.queue[index].nextReviewAtMillis = nil
        }
    }

    /// Applies one whole correlated answer. The receipt keeps its code, time and review item; the decision sets
    /// the effective state. An undecided record waits for the next turn without counting a failure.
    static func applyReviews(_ answers: [EnterpriseReviewResolution?], for expected: [EnterpriseReviewExpectation],
                             to snapshot: inout EnterprisePartitionSnapshot, nowMillis: Int64) {
        guard answers.count == expected.count else { return }
        for (answer, target) in zip(answers, expected) {
            guard let index = held(target, in: snapshot) else { continue }
            guard let answer else {
                snapshot.queue[index].reviewAttempts = nil
                snapshot.queue[index].nextReviewAtMillis = nowMillis + reviewPaceMillis
                continue
            }
            // A decision older than the receipt it answers is not this record's decision.
            guard let resolved = EnterpriseValues.parseInstantMillis(answer.resolvedAt),
                  let received = snapshot.queue[index].receivedAt.flatMap(EnterpriseValues.parseInstantMillis), resolved >= received else {
                postpone(index, in: &snapshot, nowMillis: nowMillis, retryAfterMillis: nil)
                continue
            }
            snapshot.queue[index].resolution = answer
            snapshot.queue[index].status = answer.outcome == .accepted ? .accepted : .rejected
            snapshot.queue[index].entityRevision = answer.entityRevision
            snapshot.queue[index].reviewAttempts = nil
            snapshot.queue[index].nextReviewAtMillis = nil
        }
        refuseCommandsOfRejectedStarts(in: &snapshot)
        releaseAttachments(in: &snapshot)
    }

    /// A failed or uncorrelated answer decides nothing and backs off on its own, apart from delivery.
    /// Without a connection or a session no question was asked, so it only waits.
    static func applyReviewFailure(_ expected: [EnterpriseReviewExpectation], countsAttempt: Bool,
                                   to snapshot: inout EnterprisePartitionSnapshot, nowMillis: Int64, retryAfterMillis: Int64?) {
        for target in expected {
            guard let index = held(target, in: snapshot) else { continue }
            if !countsAttempt {
                snapshot.queue[index].nextReviewAtMillis = nowMillis + baseBackoffMillis
                continue
            }
            postpone(index, in: &snapshot, nowMillis: nowMillis, retryAfterMillis: retryAfterMillis)
        }
    }

    private static func held(_ target: EnterpriseReviewExpectation, in snapshot: EnterprisePartitionSnapshot) -> Int? {
        snapshot.queue.firstIndex {
            $0.awaitsDecision && $0.id == target.operationId && $0.operation.payloadDigest == target.payloadDigest &&
                $0.reviewItemId == target.reviewItemId
        }
    }

    private static func postpone(_ index: Int, in snapshot: inout EnterprisePartitionSnapshot, nowMillis: Int64, retryAfterMillis: Int64?) {
        let attempts = (snapshot.queue[index].reviewAttempts ?? 0) + 1
        snapshot.queue[index].reviewAttempts = attempts
        snapshot.queue[index].nextReviewAtMillis = nowMillis + backoffMillis(attempts: attempts, retryAfterMillis: retryAfterMillis)
    }
}

// MARK: - Local synchronization list

public enum EnterpriseSyncMode: Sendable {
    case pending
    case history
}

/// What the synchronization page lists and counts (Android `EnterpriseSyncProjection`). An empty list says
/// nothing about delivery elsewhere.
public struct EnterpriseSyncOverview: Equatable, Sendable {
    public let pending: [EnterpriseQueueItem]
    public let history: [EnterpriseQueueItem]
    /// Photos the server has not confirmed, except those of hidden records.
    public let unconfirmedPhotos: Int

    public init(_ snapshot: EnterprisePartitionSnapshot) {
        let unconfirmed = snapshot.attachments.filter { $0.status != .delivered && $0.status != .refused }
        let owners = Set(unconfirmed.map(\.ownerOperationId))
        history = snapshot.queue.reversed()
        pending = history.filter { $0.dismissedFromQueue != true && ($0.status != .accepted || owners.contains($0.id)) }
        let hidden = Set(history.lazy.filter { $0.dismissedFromQueue == true }.map(\.id))
        unconfirmedPhotos = unconfirmed.filter { !hidden.contains($0.ownerOperationId) }.count
    }

    public func items(_ mode: EnterpriseSyncMode) -> [EnterpriseQueueItem] {
        mode == .pending ? pending : history
    }

    public var saved: Int { history.filter { !$0.status.isFinal }.count }
    public var review: Int { history.filter { $0.status == .inReview }.count }
    public var accepted: Int { history.filter { $0.status == .accepted }.count }

    public func refused(_ mode: EnterpriseSyncMode) -> Int {
        history.filter { $0.isRefused && (mode == .history || $0.dismissedFromQueue != true) }.count
    }

    public var oldestPendingMillis: Int64? { pending.map(\.createdAtMillis).min() }
    public var latestReceiptMillis: Int64? { history.compactMap { $0.receivedAt.flatMap(EnterpriseValues.parseInstantMillis) }.max() }
}
