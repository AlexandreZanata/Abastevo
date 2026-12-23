import SwiftUI
import AnpFuelCore

struct EnterpriseReturnChecklistBinding: Equatable {
    let partition: EnterprisePartition
    let membershipId: String
    let enrollmentId: String
    let tripId: String
    let assetId: String
    let generation: UUID
}

@MainActor
struct EnterpriseReturnChecklistView: View {
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var enterprise: EnterpriseCoordinator
    let trip: EnterpriseTripRecord
    let onDone: (EnterpriseReturnChecklistCompletion?) -> Void
    @State private var loadedBinding: EnterpriseReturnChecklistBinding?
    @State private var loading = false
    @State private var readingRun = false
    @State private var message: String?
    @State private var runMessage: String?
    @State private var noteEdits: [Int: String] = [:]

    private var binding: EnterpriseReturnChecklistBinding? { enterprise.returnChecklistBinding(tripId: trip.id) }
    private var book: EnterpriseReturnChecklistBook? {
        guard let binding, loadedBinding == binding else { return nil }
        return enterprise.returnChecklistBook(binding)
    }
    private var draft: EnterpriseReturnChecklistDraft? {
        (book?.draft).flatMap { $0.matches(trip) ? $0 : nil }
    }
    private var queueItem: EnterpriseQueueItem? {
        guard let completion = draft?.completion else { return nil }
        return enterprise.snapshot?.queue.first { $0.id == completion.operationId }
    }
    private var acceptedRunID: String? { queueItem?.status == .accepted ? draft?.completion?.runId : nil }

    var body: some View {
        CardPage {
            if let binding, loadedBinding == binding {
                let vehicle = trip.assetLabel
                Text(String(localized: "android.enterprise_checklists_vehicle", defaultValue: "Vehicle: \(vehicle)"))
                if enterprise.isOfflineProbe() {
                    EnterpriseLiveText(String(localized: "android.enterprise_checklists_send_offline"))
                }
                FormCard(spacing: 8) {
                    if let template = draft?.applicable ?? book?.cached(assetId: trip.assetId) {
                        if template.required {
                            if let name = template.name { Text(name).font(.titleMedium) }
                            let time = EnterpriseLabels.dateTime(millis: template.evaluatedAtMillis)
                            Text(String(localized: "android.enterprise_checklists_confirmed_at", defaultValue: "Checklist confirmed by the company: \(time)"))
                        } else {
                            Text(String(localized: "android.enterprise_checklists_none_required")).font(.titleMedium)
                        }
                    } else {
                        Text(String(localized: "android.enterprise_checklists_not_downloaded"))
                    }
                    if loading { ProgressView(String(localized: "enterprise.checklist.loading")) }
                    if let message { EnterpriseLiveText(message) }
                    Button(String(localized: "android.enterprise_checklists_refresh")) { Task { await refresh(binding) } }
                        .disabled(loading || enterprise.isOfflineProbe())
                }
                if let draft, let completed = draft.completion {
                    completionSection(completed, binding: binding)
                } else if let draft {
                    TimelineView(.periodic(from: .now, by: 10)) { context in
                        if draft.isExpired(nowMillis: Int64(context.date.timeIntervalSince1970 * 1_000)) {
                            FormCard(spacing: 8) {
                                EnterpriseLiveText(String(localized: "android.enterprise_checklists_expired"))
                                Button(String(localized: "android.enterprise_checklists_start_again")) { start(binding) }
                                    .buttonStyle(.abastevoWideFilled)
                            }
                        } else {
                            answerSections(draft, binding: binding)
                        }
                    }
                } else {
                    availability(binding: binding)
                }
            } else {
                Text(String(localized: "enterprise.context.choose_before_recording")).foregroundStyle(.secondary)
            }
        }
        .privacySensitive()
        .rootPageTitle(String(localized: "enterprise.checklist.return_title"))
        .toolbar {
            ToolbarItem(placement: .cancellationAction) {
                PageBackButton { dismiss() }
            }
        }
        .task(id: binding) {
            loadedBinding = binding
            message = nil
            runMessage = nil
            loading = false
            readingRun = false
            noteEdits = [:]
            guard let binding else { return }
            await refresh(binding)
        }
        .task(id: acceptedRunID) {
            guard acceptedRunID != nil, let binding, let completion = draft?.completion else { return }
            await refreshRun(completion, binding: binding)
        }

    }

    private func availability(binding: EnterpriseReturnChecklistBinding) -> some View {
        Group {
            if let applicable = book?.cached(assetId: trip.assetId) {
                if applicable.required {
                    Button(String(localized: "android.enterprise_checklists_start")) { start(binding) }
                        .buttonStyle(.abastevoWideFilled)
                } else {
                    Button(String(localized: "enterprise.checklist.continue_finish")) {
                        guard self.binding == binding else { return }
                        onDone(nil)
                    }
                    .buttonStyle(.abastevoWideFilled)
                }
            }
        }
    }

    @ViewBuilder
    private func answerSections(_ draft: EnterpriseReturnChecklistDraft, binding: EnterpriseReturnChecklistBinding) -> some View {
        Text(String(format: String(localized: "android.enterprise_checklists_progress"), locale: Locale.current,
                    draft.answers.filter { $0 != nil }.count, draft.answers.count))
            .font(.titleMedium)
        ForEach(draft.applicable.items) { item in
            if draft.answers.indices.contains(item.position - 1), draft.notes.indices.contains(item.position - 1) {
                answerSection(item, draft: draft, binding: binding)
            }
        }
        Group {
            if draft.applicable.policyMode == "WARN" && hasCriticalIssue(draft) {
                Text(String(localized: "android.enterprise_checklists_acknowledge_copy"))
                EnterpriseCheckRow(title: String(localized: "android.enterprise_checklists_acknowledge"), isOn: draft.acknowledged) { value in
                    present(enterprise.acknowledgeReturnChecklist(binding, draftId: draft.id, acknowledged: value))
                }
            }
            Button(String(localized: "android.enterprise_checklists_complete")) {
                present(enterprise.completeReturnChecklist(binding, draftId: draft.id))
            }
            .buttonStyle(.abastevoWideFilled)
            .disabled(!noteEdits.isEmpty || draft.answers.contains { $0 == nil })
            Text(String(localized: "android.enterprise_checklists_company_rechecks")).font(.bodySmall)
        }
    }

    private func answerSection(_ item: EnterpriseChecklistItem, draft: EnterpriseReturnChecklistDraft,
                               binding: EnterpriseReturnChecklistBinding) -> some View {
        let offset = item.position - 1
        let answer = draft.answers[offset]
        let note = draft.notes[offset]
        return EnterpriseChecklistQuestion(
            item: item, answer: answer,
            note: Binding(
                get: { noteEdits[item.position] ?? note }, set: { value in
                    if value.unicodeScalars.count <= EnterpriseChecklistQuestion.maxNoteScalars {
                        noteEdits[item.position] = value == note ? nil : value
                    }
                }
            ),
            choose: { value in
                present(enterprise.updateReturnChecklist(binding, draftId: draft.id, position: item.position, answer: value, note: note))
            },
            saveNote: noteSaver(item.position, answer: answer, draftId: draft.id, binding: binding)
        )
    }

    /// Nil when there is nothing new to save for this question.
    private func noteSaver(
        _ position: Int, answer: EnterpriseChecklistAnswer?, draftId: String, binding: EnterpriseReturnChecklistBinding
    ) -> (() -> Void)? {
        guard let edited = noteEdits[position] else { return nil }
        return {
            let normalized = edited.trimmingCharacters(in: .whitespacesAndNewlines)
            let result = enterprise.updateReturnChecklist(binding, draftId: draftId, position: position, answer: answer, note: normalized)
            if case .success = result { noteEdits[position] = nil }
            present(result)
        }
    }

    private func completionSection(_ completion: EnterpriseReturnChecklistCompletion, binding: EnterpriseReturnChecklistBinding) -> some View {
        FormCard(spacing: 8) {
            Text(String(localized: "android.enterprise_checklists_outcome_title")).font(.titleMedium).accessibilityAddTraits(.isHeader)
            EnterpriseOutcomeLine(outcome: completion.outcome)
            Text(String(localized: "android.enterprise_checklists_company_rechecks"))
            if let item = queueItem { EnterpriseSyncLines(item: item) }
            if let result = book?.serverRun {
                Text(String(localized: "android.enterprise_checklists_server_title")).font(.titleSmall)
                EnterpriseOutcomeLine(outcome: result.outcome)
                if result.outcomeDiffers {
                    Text(String(localized: "android.enterprise_checklists_recalculated")).font(.titleSmall)
                    let device = EnterpriseLabels.checklistOutcome(completion.outcome)
                    let company = EnterpriseLabels.checklistOutcome(result.outcome)
                    Text(String(localized: "android.enterprise_checklists_both_outcomes", defaultValue: "On this device: \(device). Company: \(company)."))
                }
            } else {
                Text(String(localized: "android.enterprise_checklists_server_waiting"))
            }
            if readingRun { ProgressView() }
            if let runMessage { Text(runMessage).foregroundStyle(.secondary) }
            if queueItem?.status == .rejected {
                Button(String(localized: "android.enterprise_checklists_start_again")) { start(binding) }
            }
            if queueItem?.status == .accepted {
                Button(String(localized: "android.action_retry")) { Task { await refreshRun(completion, binding: binding) } }
                    .disabled(readingRun || enterprise.isOfflineProbe())
            }
            Button(String(localized: "enterprise.checklist.continue_finish")) {
                guard self.binding == binding,
                      enterprise.returnChecklistCompletion(tripId: trip.id, runId: completion.runId) == completion else { return }
                onDone(completion)
            }
            .buttonStyle(.abastevoWideFilled)
            .disabled(queueItem == nil || queueItem?.status == .rejected)
        }
    }

    private func refresh(_ binding: EnterpriseReturnChecklistBinding) async {
        guard loadedBinding == binding, !loading else { return }
        loading = true
        let result = await enterprise.refreshReturnChecklist(binding)
        guard loadedBinding == binding, self.binding == binding, !Task.isCancelled else { return }
        present(result)
        loading = false
    }

    private func refreshRun(_ completion: EnterpriseReturnChecklistCompletion, binding: EnterpriseReturnChecklistBinding) async {
        guard loadedBinding == binding, !readingRun else { return }
        readingRun = true
        let result = await enterprise.refreshReturnChecklistRun(binding, completion: completion)
        guard loadedBinding == binding, self.binding == binding, !Task.isCancelled else { return }
        if case .failure(let failure) = result { runMessage = failure.message } else { runMessage = nil }
        readingRun = false
    }

    private func start(_ binding: EnterpriseReturnChecklistBinding) {
        let result = enterprise.startReturnChecklist(binding)
        if case .success = result { noteEdits = [:] }
        present(result)
    }

    private func present(_ result: Result<Void, AppValidationError>) {
        if case .failure(let failure) = result { message = failure.message } else { message = nil }
    }

    private func hasCriticalIssue(_ draft: EnterpriseReturnChecklistDraft) -> Bool {
        zip(draft.applicable.items, draft.answers).contains { $0.0.critical && $0.1 == .notOk }
    }
}
