import Foundation

/// What the protected store of one company still holds for the server (B-BR-EMP-783, 785). Counts and a size, never content.
public struct EnterprisePartitionWork: Equatable, Sendable, CustomStringConvertible {
    public let partition: EnterprisePartition
    public let records: Int
    public let photos: Int
    public let bytes: Int64
    /// An open trip that the driver can still finish on this device (B-BR-EMP-784).
    public let tripInProgress: Bool
    public var items: Int { records + photos }
    public var description: String { "EnterprisePartitionWork(redacted)" }

    public init(partition: EnterprisePartition, records: Int, photos: Int, bytes: Int64, tripInProgress: Bool = false) {
        self.partition = partition
        self.records = records
        self.photos = photos
        self.bytes = bytes
        self.tripInProgress = tripInProgress
    }

    public init(_ snapshot: EnterprisePartitionSnapshot) {
        let pending = snapshot.queue.filter { !$0.status.isFinal }
        let photos = snapshot.attachments.filter { $0.status != .delivered && $0.status != .refused }
        self.init(
            partition: snapshot.partition, records: pending.count, photos: photos.count,
            bytes: pending.reduce(0) { $0 + Int64($1.operation.canonical.count) } + photos.reduce(0) { $0 + $1.bytes },
            // An ended access opens no trip again, so its driver is not asked to finish one.
            tripInProgress: !snapshot.locked && snapshot.openTrip != nil
        )
    }
}

/// The unsent work of every company of the signed-in account on this device.
public struct EnterpriseDeviceWork: Equatable, Sendable, CustomStringConvertible {
    public static let none = EnterpriseDeviceWork(companies: [])
    public static let unknown = EnterpriseDeviceWork(companies: [], unchecked: true)

    public let companies: [EnterprisePartitionWork]
    /// Company data that could not be read now. It is announced and never counted as zero.
    public let unchecked: Bool

    public init(companies: [EnterprisePartitionWork], unchecked: Bool = false) {
        self.companies = companies
        self.unchecked = unchecked
    }

    public var records: Int { companies.reduce(0) { $0 + $1.records } }
    public var photos: Int { companies.reduce(0) { $0 + $1.photos } }
    public var bytes: Int64 { companies.reduce(0) { $0 + $1.bytes } }
    public var isUnsent: Bool { records > 0 || photos > 0 }
    public var tripInProgress: Bool { companies.contains(where: \.tripInProgress) }
    public var description: String { "EnterpriseDeviceWork(redacted)" }

    public func waiting(_ partition: EnterprisePartition) -> Int {
        companies.first { $0.partition == partition }?.items ?? 0
    }
}

/// What the person decides before the account leaves this device (Android `SignOutQuestion`). On iOS leaving the account
/// erases the company data of this device, so the texts of the page say that instead of offering to keep it.
public struct EnterpriseSignOutQuestion: Equatable, Sendable {
    public enum Stage: Equatable, Sendable { case trip, work }

    public internal(set) var stage: Stage
    public let records: Int
    public let photos: Int
    public let bytes: Int64
    public let unchecked: Bool
    public internal(set) var isOnline: Bool
    public internal(set) var isSending = false
    /// "Send now" ran and something is still here.
    public internal(set) var isIncomplete = false

    public var isUnsent: Bool { records > 0 || photos > 0 }
    public var canSend: Bool { stage == .work && isUnsent && isOnline && !isSending }

    /// Nil when nothing has to be asked, as for a person without company data.
    init?(_ work: EnterpriseDeviceWork, isOnline: Bool, tripAnswered: Bool = false, isIncomplete: Bool = false) {
        if work.tripInProgress && !tripAnswered {
            stage = .trip
        } else if work.isUnsent || work.unchecked {
            stage = .work
        } else {
            return nil
        }
        records = work.records
        photos = work.photos
        bytes = work.bytes
        unchecked = work.unchecked
        self.isOnline = isOnline
        self.isIncomplete = isIncomplete
    }
}

/// The steps of leaving the account while company work is on this device. Every step that returns true means "leave now".
public struct EnterpriseSignOutFlow: Equatable, Sendable {
    public private(set) var question: EnterpriseSignOutQuestion?
    private var turn = 0

    public init() {}

    /// The first tap. An open question stays as it is.
    public mutating func ask(_ work: EnterpriseDeviceWork, isOnline: Bool) -> Bool {
        guard question == nil else { return false }
        question = EnterpriseSignOutQuestion(work, isOnline: isOnline)
        return question == nil
    }

    /// Nil when nothing can be sent now. The turn ties the answer of the delivery to this exact question.
    public mutating func send() -> Int? {
        guard question?.canSend == true else { return nil }
        turn += 1
        question?.isSending = true
        question?.isIncomplete = false
        return turn
    }

    /// What is left after the delivery. The trip was already answered, so it is not asked about again.
    public mutating func sent(_ asked: Int, left: EnterpriseDeviceWork, isOnline: Bool) -> Bool {
        guard asked == turn, question?.isSending == true else { return false }
        question = EnterpriseSignOutQuestion(left, isOnline: isOnline, tripAnswered: true, isIncomplete: left.isUnsent)
        return question == nil
    }

    public mutating func leave() -> Bool {
        guard let asked = question, !asked.isSending else { return false }
        if asked.stage == .trip, asked.isUnsent || asked.unchecked {
            question?.stage = .work
            return false
        }
        cancel()
        return true
    }

    /// The person stays, also when a delivery that already runs ends later.
    public mutating func cancel() {
        turn += 1
        question = nil
    }

    public mutating func connection(isOnline: Bool) { question?.isOnline = isOnline }
}

public extension EnterprisePartitionStore {
    /// Counts through the same files the delivery reads and changes nothing in them. What cannot be read is announced.
    func deviceWork(accountId: String, origin: String) -> EnterpriseDeviceWork {
        guard let held = heldPartitions(accountId: accountId, origin: origin) else { return .unknown }
        return EnterpriseDeviceWork(companies: held.snapshots.map(EnterprisePartitionWork.init), unchecked: held.unchecked)
    }
}
