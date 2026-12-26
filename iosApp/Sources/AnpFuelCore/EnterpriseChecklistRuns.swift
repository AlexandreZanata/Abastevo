import Foundation

/// One departure, return or spot checklist filled outside the end of a trip (Android `LocalChecklistRun`). It keeps the
/// questions, the policy and the validity it started with, so a later change by the company never alters it.
public struct EnterpriseChecklistRun: Codable, Equatable, Sendable, Identifiable {
    public let id: String
    public let startedAtMillis: Int64
    public let applicable: EnterpriseChecklistApplicable
    public private(set) var answers: [EnterpriseChecklistAnswer?]
    public private(set) var notes: [String]
    public private(set) var operationId: String?
    public private(set) var completedAtMillis: Int64?
    public private(set) var deviceOutcome: EnterpriseChecklistOutcome?
    public private(set) var serverRun: EnterpriseChecklistRunResult?

    init(id: String, applicable: EnterpriseChecklistApplicable, nowMillis: Int64) throws {
        guard EnterpriseValues.isId(id), EnterpriseValues.isId(applicable.assetId) else { throw EnterpriseReturnChecklistError.binding }
        guard applicable.required else { throw EnterpriseReturnChecklistError.notRequired }
        guard applicable.validitySeconds != nil, !applicable.items.isEmpty else { throw EnterpriseReturnChecklistError.invalid }
        self.id = id
        self.startedAtMillis = nowMillis
        self.applicable = applicable
        self.answers = Array(repeating: nil, count: applicable.items.count)
        self.notes = Array(repeating: "", count: applicable.items.count)
    }

    public var isCompleted: Bool { operationId != nil }

    public var answered: Int { answers.filter { $0 != nil }.count }

    /// The company's result once it is read, else the one of this device.
    public var outcome: EnterpriseChecklistOutcome? { serverRun?.outcome ?? deviceOutcome }

    /// A departure with a blocking result stops the start of a trip.
    public var blocksStart: Bool { outcome == .blocking }

    /// Show the same requirement as the completion check while the member is still answering.
    public var needsPhoto: Bool {
        zip(applicable.items, answers).contains { $0.photoOnNotOk && $1 == .notOk }
    }

    /// A critical fault under a policy that only warns must be acknowledged before the end.
    public var needsAcknowledgement: Bool {
        applicable.policyMode == "WARN" && zip(applicable.items, answers).contains { $0.critical && $1 == .notOk }
    }

    /// The questions behind a blocking result of this device.
    public var blockingItems: [String] {
        guard deviceOutcome == .blocking, let evaluation = try? evaluate() else { return [] }
        return applicable.items.filter { evaluation.critical.contains($0.position) }.map(\.label)
    }

    /// Answers age from the start, and a finished run from its end.
    public func isExpired(nowMillis: Int64) -> Bool {
        guard let seconds = applicable.validitySeconds, (3_600...259_200).contains(seconds) else { return true }
        let end = (completedAtMillis ?? startedAtMillis).addingReportingOverflow(seconds * 1_000)
        return end.overflow || nowMillis > end.partialValue
    }

    func concerns(assetId: String, context: String) -> Bool {
        applicable.assetId == assetId && applicable.context == context
    }

    mutating func answer(position: Int, answer: EnterpriseChecklistAnswer, note: String, nowMillis: Int64) throws {
        try checkOpen(nowMillis: nowMillis)
        guard answers.indices.contains(position - 1), notes.count == answers.count,
              EnterpriseValues.isValidText(note, maxScalars: 140, required: false) else { throw EnterpriseReturnChecklistError.invalid }
        answers[position - 1] = answer
        notes[position - 1] = note
    }

    mutating func complete(envelope: EnterpriseEnvelope, acknowledged: Bool, nowMillis: Int64) throws -> EnterpriseSealedOperation {
        try checkOpen(nowMillis: nowMillis)
        let evaluation = try evaluate()
        if evaluation.acknowledgementRequired && !acknowledged { throw EnterpriseReturnChecklistError.acknowledgementRequired }
        guard let templateId = applicable.templateId, let version = applicable.version, let policy = applicable.policyRevision,
              notes.count == answers.count else { throw EnterpriseReturnChecklistError.invalid }
        let responses = try zip(answers, notes).map { answer, note -> EnterpriseOperationBuilder.ChecklistResponse in
            guard let answer else { throw EnterpriseChecklistFailure.incomplete }
            return EnterpriseOperationBuilder.ChecklistResponse(answer: answer, note: note)
        }
        let operation = try EnterpriseOperationBuilder.completeChecklist(
            envelope: envelope, runId: id, assetId: applicable.assetId, context: applicable.context, templateId: templateId,
            templateVersion: version, policyRevision: policy, startedAt: EnterpriseValues.formatInstant(epochMillis: startedAtMillis),
            responses: responses, outcome: evaluation.outcome, acknowledged: evaluation.acknowledgementRequired
        )
        operationId = operation.operationId
        completedAtMillis = nowMillis
        deviceOutcome = evaluation.outcome
        return operation
    }

    /// A read of another run, or of other questions, is refused and never merged.
    mutating func remember(_ result: EnterpriseChecklistRunResult) throws {
        guard isCompleted, result.runId == id, result.assetId == applicable.assetId, result.context == applicable.context,
              result.templateId == applicable.templateId, result.templateVersion == applicable.version,
              result.policyRevision == applicable.policyRevision, result.deviceOutcome == deviceOutcome else {
            throw EnterpriseReturnChecklistError.binding
        }
        if let previous = serverRun, previous.revision > result.revision { return }
        serverRun = result
    }

    private func evaluate() throws -> EnterpriseChecklistEvaluation {
        guard let mode = applicable.policyMode else { throw EnterpriseReturnChecklistError.invalid }
        return try EnterpriseChecklistRules.evaluate(items: applicable.items, policyMode: mode, answers: answers)
    }

    private func checkOpen(nowMillis: Int64) throws {
        guard !isCompleted else { throw EnterpriseReturnChecklistError.invalid }
        guard nowMillis >= startedAtMillis else { throw EnterpriseReturnChecklistError.beforeStart }
        guard !isExpired(nowMillis: nowMillis) else { throw EnterpriseReturnChecklistError.expired }
    }
}

/// The checklists of this device for one membership and enrollment, inside the company's protected snapshot.
public struct EnterpriseChecklistRunBook: Codable, Equatable, Sendable {
    public let membershipId: String
    public let enrollmentId: String
    public private(set) var runs: [EnterpriseChecklistRun] = []

    static let maxRuns = 100

    public init(membershipId: String, enrollmentId: String) {
        self.membershipId = membershipId
        self.enrollmentId = enrollmentId
    }

    public func matches(membershipId: String, enrollmentId: String) -> Bool {
        self.membershipId == membershipId && self.enrollmentId == enrollmentId
    }

    public func canResume(assetId: String, context: String, nowMillis: Int64) -> Bool {
        guard let run = open(assetId: assetId, context: context) else { return false }
        return !run.isExpired(nowMillis: nowMillis)
    }

    public func open(assetId: String, context: String) -> EnterpriseChecklistRun? {
        runs.first { !$0.isCompleted && $0.concerns(assetId: assetId, context: context) }
    }

    public func latest(assetId: String, context: String) -> EnterpriseChecklistRun? {
        Self.newestFirst(runs.filter { $0.isCompleted && $0.concerns(assetId: assetId, context: context) }).first
    }

    /// Finished runs whose company result is still missing, or may change because another member can release it.
    public func awaitingResult(assetId: String) -> [EnterpriseChecklistRun] {
        Self.newestFirst(runs.filter {
            $0.isCompleted && $0.applicable.assetId == assetId && ($0.serverRun == nil || $0.serverRun?.outcome == .blocking)
        })
    }

    func holds(operationId: String) -> Bool { runs.contains { $0.operationId == operationId } }

    /// The unfinished run of the same vehicle and moment goes on. Only an expired one gives way to a new run.
    @discardableResult
    public mutating func start(_ applicable: EnterpriseChecklistApplicable, id: String = EnterpriseValues.newId(),
                               nowMillis: Int64) throws -> EnterpriseChecklistRun {
        let current = open(assetId: applicable.assetId, context: applicable.context)
        if let current, !current.isExpired(nowMillis: nowMillis) { return current }
        let run = try EnterpriseChecklistRun(id: id, applicable: applicable, nowMillis: nowMillis)
        if let current { runs.removeAll { $0.id == current.id } } else { try makeRoom() }
        runs.append(run)
        return run
    }

    public mutating func answer(runId: String, position: Int, answer: EnterpriseChecklistAnswer, note: String, nowMillis: Int64) throws {
        try change(runId) { try $0.answer(position: position, answer: answer, note: note, nowMillis: nowMillis) }
    }

    /// The command and the finished run, for one protected write of both.
    public mutating func complete(runId: String, envelope: EnterpriseEnvelope, acknowledged: Bool,
                                  nowMillis: Int64) throws -> EnterpriseSealedOperation {
        try change(runId) { try $0.complete(envelope: envelope, acknowledged: acknowledged, nowMillis: nowMillis) }
    }

    public mutating func remember(_ result: EnterpriseChecklistRunResult) throws {
        try change(result.runId) { try $0.remember(result) }
    }

    private mutating func change<Value>(_ runId: String, _ body: (inout EnterpriseChecklistRun) throws -> Value) throws -> Value {
        guard let index = runs.firstIndex(where: { $0.id == runId }) else { throw EnterpriseReturnChecklistError.binding }
        var run = runs[index]
        let value = try body(&run)
        runs[index] = run
        return value
    }

    /// Past the bound the oldest finished runs leave, but never the last one of a vehicle and moment.
    private mutating func makeRoom() throws {
        guard runs.count >= Self.maxRuns else { return }
        let older = Self.newestFirst(runs.filter(\.isCompleted)).filter { run in
            latest(assetId: run.applicable.assetId, context: run.applicable.context)?.id != run.id
        }
        let leaving = Set(older.suffix(runs.count + 1 - Self.maxRuns).map(\.id))
        runs.removeAll { leaving.contains($0.id) }
        guard runs.count < Self.maxRuns else { throw EnterpriseReturnChecklistError.full }
    }

    static func newestFirst(_ runs: [EnterpriseChecklistRun]) -> [EnterpriseChecklistRun] {
        runs.sorted { left, right in
            let first = left.completedAtMillis ?? left.startedAtMillis
            let second = right.completedAtMillis ?? right.startedAtMillis
            return first == second ? left.id < right.id : first > second
        }
    }
}

public extension EnterprisePartitionSnapshot {
    /// The checklists of the membership and enrollment in use; those of another one are never read.
    var currentChecklistRuns: EnterpriseChecklistRunBook? {
        guard let enrollment, let book = checklistRuns,
              book.matches(membershipId: membershipId, enrollmentId: enrollment.enrollmentId) else { return nil }
        return book
    }

    /// The departure checklist that a new trip of this vehicle relies on (Android `latestDeparture`): the last finished one
    /// that the company did not refuse, while the policy still accepts its age.
    func latestDeparture(assetId: String, nowMillis: Int64) -> EnterpriseChecklistRun? {
        let refused = Set(queue.filter(\.isRefused).map(\.id))
        let finished = (currentChecklistRuns?.runs ?? []).filter { $0.isCompleted && $0.concerns(assetId: assetId, context: "DEPARTURE") }
        guard let run = EnterpriseChecklistRunBook.newestFirst(finished).first(where: { run in
            !(run.operationId.map(refused.contains) ?? true)
        }), !run.isExpired(nowMillis: nowMillis) else { return nil }
        return run
    }

    /// Runs the company already received and whose own result this device can ask for. A receipt that left the queue was final.
    func readableChecklistRuns(assetId: String) -> [EnterpriseChecklistRun] {
        let waiting = Set(queue.filter { $0.status != .accepted }.map(\.id))
        let runs = (currentChecklistRuns?.awaitingResult(assetId: assetId) ?? []).filter { run in
            !(run.operationId.map(waiting.contains) ?? true)
        }
        return Array(runs.prefix(5))
    }
}
