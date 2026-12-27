import AnpFuelCore
import SwiftUI

/// A checklist outside a trip: the vehicle, the moment and then the company's current questions.
@MainActor
struct EnterpriseChecklistsView: View {
    private static let contexts = ["DEPARTURE", "RETURN", "AD_HOC"]

    @ObservedObject var enterprise: EnterpriseCoordinator
    let partition: EnterprisePartition
    let membershipId: String
    @State private var assetId: String?

    var body: some View {
        CardPage {
            if let held = enterprise.heldSnapshot(partition, membershipId: membershipId), !held.locked, let active = enterprise.active {
                EnterpriseCompanyHeader(summary: active.summary)
                if let asset = assetId.flatMap({ enterprise.findAsset($0) }) {
                    moment(asset)
                } else {
                    EnterpriseAssetPicker(enterprise: enterprise, onChoose: { id, _ in assetId = id })
                }
            } else {
                EnterpriseRetryCard(message: String(localized: "android.enterprise_checklists_unavailable"),
                                    retryTitle: String(localized: "android.enterprise_checklists_retry")) { enterprise.reopen() }
            }
        }
        .pageTitle(String(localized: "android.enterprise_checklists_title"))
    }

    @ViewBuilder
    private func moment(_ asset: EnterpriseReferenceAsset) -> some View {
        Text(String(localized: "android.enterprise_checklists_choose_context"))
            .font(.headlineSmall)
            .accessibilityAddTraits(.isHeader)
        let label = EnterpriseCoordinator.assetLabel(asset)
        Text(String(localized: "android.enterprise_checklists_vehicle", defaultValue: "Vehicle: \(label)"))
        ForEach(Self.contexts, id: \.self) { context in
            NavigationLink(EnterpriseLabels.checklistContext(context)) {
                EnterpriseChecklistRunView(enterprise: enterprise, partition: partition, membershipId: membershipId,
                                           assetId: asset.id, vehicle: label, context: context)
            }
            .buttonStyle(.abastevoWideFilled)
            .accessibilityIdentifier("enterprise-checklist-moment-\(context)")
        }
        Button(String(localized: "android.enterprise_checklists_change_vehicle")) { assetId = nil }
            .buttonStyle(.abastevoWideText)
    }
}

/// One vehicle and moment, from the company's questions to its result (Android `ChecklistRunPanel`). The questions are asked
/// for each time; a started checklist keeps its own, with every answer, until it ends or expires.
@MainActor
struct EnterpriseChecklistRunView: View {
    @ObservedObject var enterprise: EnterpriseCoordinator
    let partition: EnterprisePartition
    let membershipId: String
    let assetId: String
    let vehicle: String
    let context: String
    /// What the company asks of this vehicle now, for the page that opened this one.
    var onRead: (EnterpriseChecklistApplicable) -> Void = { _ in }
    @State private var applicable: EnterpriseChecklistApplicable?
    @State private var message: String?
    @State private var loading = false
    @State private var saved = false

    var body: some View {
        let held = enterprise.heldSnapshot(partition, membershipId: membershipId).flatMap { $0.locked ? nil : $0 }
        let book = held?.currentChecklistRuns
        let open = book?.open(assetId: assetId, context: context)
        let latest = book?.latest(assetId: assetId, context: context)
        EnterpriseStepScroll(step: [open?.id, latest?.operationId]) {
            CardPage {
                if let held {
                    notices
                    template
                    if let open {
                        EnterpriseOpenChecklist(enterprise: enterprise, run: open, restart: start, onChange: present) {
                            message = nil
                            saved = true
                        }
                        .id(open.id)
                    } else {
                        if let latest { EnterpriseChecklistResult(enterprise: enterprise, run: latest, held: held) }
                        startButton
                    }
                } else {
                    EnterpriseRetryCard(message: String(localized: "android.enterprise_checklists_unavailable"),
                                        retryTitle: String(localized: "android.enterprise_checklists_retry")) { enterprise.reopen() }
                }
            }
        }
        .pageTitle(EnterpriseLabels.checklistTitle(context))
        .task { await load() }
        // The company's own result exists only after it received the run.
        .task(id: held?.readableChecklistRuns(assetId: assetId).map(\.id)) { await enterprise.readChecklistResults(assetId: assetId) }
    }

    @ViewBuilder
    private var notices: some View {
        Text(String(localized: "android.enterprise_checklists_vehicle", defaultValue: "Vehicle: \(vehicle)")).id(EnterpriseStepTop.id)
        if enterprise.isOffline {
            EnterpriseLiveText(String(localized: "android.enterprise_checklists_send_offline"))
        }
        if let message {
            EnterpriseLiveText(message).accessibilityIdentifier("enterprise-checklist-feedback")
        } else if enterprise.report.delivery != nil {
            EnterpriseLiveText(String(localized: "android.enterprise_checklists_send_failed"))
        } else if saved {
            EnterpriseLiveText(String(localized: "android.enterprise_checklists_saved")).accessibilityIdentifier("enterprise-checklist-saved")
        }
    }

    private var template: some View {
        FormCard(spacing: 8) {
            if loading {
                ProgressView(String(localized: "enterprise.checklist.loading"))
            } else if let applicable {
                if applicable.required {
                    Text(applicable.name ?? "").font(.titleMedium)
                    let time = EnterpriseLabels.dateTime(millis: applicable.evaluatedAtMillis)
                    Text(String(localized: "android.enterprise_checklists_confirmed_at", defaultValue: "Checklist confirmed by the company: \(time)"))
                } else {
                    Text(String(localized: "android.enterprise_checklists_none_required")).font(.titleMedium)
                }
            } else {
                Text(String(localized: "android.enterprise_checklists_not_downloaded"))
            }
            Button(String(localized: "android.enterprise_checklists_refresh")) {
                Task {
                    await load()
                    await enterprise.readChecklistResults(assetId: assetId)
                }
            }
            .disabled(loading || enterprise.isOffline)
        }
    }

    @ViewBuilder
    private var startButton: some View {
        if enterprise.offersNewWork, applicable?.required == true {
            Button(String(localized: "android.enterprise_checklists_start"), action: start)
                .buttonStyle(.abastevoWideFilled)
                .accessibilityIdentifier("enterprise-checklist-start")
        }
    }

    private func start() {
        // An expired run names the questions it had; a new one needs the company's current ones.
        guard let applicable else {
            message = String(localized: "android.enterprise_checklists_refusal_no_checklist")
            return
        }
        saved = false
        present(enterprise.startChecklistRun(applicable))
    }

    private func present(_ result: Result<Void, AppValidationError>) {
        if case .failure(let failure) = result { message = failure.message } else { message = nil }
    }

    private func load() async {
        guard !loading else { return }
        loading = true
        let result = await enterprise.loadChecklist(assetId: assetId, context: context)
        loading = false
        guard !Task.isCancelled, let held = enterprise.heldSnapshot(partition, membershipId: membershipId),
              !held.locked else { return }
        let continuing = held.currentChecklistRuns?.canResume(
            assetId: assetId, context: context, nowMillis: EnterpriseCoordinator.nowMillis()
        ) == true
        switch result {
        case .success(let value):
            applicable = value
            message = continuing ? String(localized: "android.enterprise_checklists_refusal_in_progress") : nil
            onRead(value)
        case .failure(let failure):
            message = continuing ? String(localized: "android.enterprise_checklists_refresh_failed") : failure.message
        }
    }
}

/// The unfinished checklist. Each answer is saved when it is chosen, so leaving the page loses none.
@MainActor
private struct EnterpriseOpenChecklist: View {
    @ObservedObject var enterprise: EnterpriseCoordinator
    let run: EnterpriseChecklistRun
    let restart: () -> Void
    let onChange: (Result<Void, AppValidationError>) -> Void
    let onDone: () -> Void
    /// Notes typed and not saved yet, by question.
    @State private var noteEdits: [Int: String] = [:]
    @State private var acknowledged = false

    var body: some View {
        // The company's validity ends by the clock, also while the page stays open.
        TimelineView(.periodic(from: .now, by: 10)) { context in
            let expired = run.isExpired(nowMillis: Int64(context.date.timeIntervalSince1970 * 1_000))
            VStack(alignment: .leading, spacing: 12) {
                Text(String(format: String(localized: "android.enterprise_checklists_progress"), locale: Locale.current,
                            run.answered, run.answers.count))
                    .font(.titleMedium)
                    .accessibilityIdentifier("enterprise-checklist-progress")
                if expired { expiredCard }
                ForEach(run.applicable.items) { item in
                    if run.answers.indices.contains(item.position - 1), run.notes.indices.contains(item.position - 1) {
                        question(item).disabled(expired)
                    }
                }
                end(expired: expired)
            }
        }
    }

    private var expiredCard: some View {
        FormCard(spacing: 8) {
            EnterpriseLiveText(String(localized: "android.enterprise_checklists_expired"))
            if enterprise.offersNewWork {
                Button(String(localized: "android.enterprise_checklists_start_again"), action: restart)
                    .buttonStyle(.abastevoWideFilled)
            }
        }
    }

    private func question(_ item: EnterpriseChecklistItem) -> some View {
        let answer = run.answers[item.position - 1]
        let note = run.notes[item.position - 1]
        let typed = noteEdits[item.position] ?? note
        return EnterpriseChecklistQuestion(
            item: item, answer: answer,
            note: Binding(get: { noteEdits[item.position] ?? note }, set: { value in
                if value.unicodeScalars.count <= EnterpriseChecklistQuestion.maxNoteScalars {
                    noteEdits[item.position] = value == note ? nil : value
                }
            }),
            choose: { value in onChange(save(item.position, answer: value, note: typed)) },
            saveNote: noteSaver(item.position, answer: answer)
        )
    }

    /// Nil when there is nothing new to save for this question.
    private func noteSaver(_ position: Int, answer: EnterpriseChecklistAnswer?) -> (() -> Void)? {
        guard let answer, let edited = noteEdits[position] else { return nil }
        return { onChange(save(position, answer: answer, note: edited)) }
    }

    private func save(_ position: Int, answer: EnterpriseChecklistAnswer, note: String) -> Result<Void, AppValidationError> {
        let result = enterprise.answerChecklistRun(run.id, position: position, answer: answer, note: note)
        if case .success = result { noteEdits[position] = nil }
        return result
    }

    @ViewBuilder
    private func end(expired: Bool) -> some View {
        let warned = run.needsAcknowledgement
        if run.needsPhoto {
            EnterpriseLiveText(String(localized: "android.enterprise_checklists_refusal_photo")).enterpriseError()
        }
        if warned {
            Text(String(localized: "android.enterprise_checklists_acknowledge_copy"))
            EnterpriseCheckRow(title: String(localized: "android.enterprise_checklists_acknowledge"), isOn: acknowledged) { acknowledged = $0 }
        }
        Button(String(localized: "android.enterprise_checklists_complete"), action: complete)
            .buttonStyle(.abastevoWideFilled)
            .disabled(expired || run.answered < run.answers.count || (warned && !acknowledged))
            .accessibilityIdentifier("enterprise-checklist-complete")
        Text(String(localized: "android.enterprise_checklists_company_rechecks")).font(.bodySmall)
    }

    private func complete() {
        // A note still being written belongs to the answer above it.
        for (position, note) in noteEdits {
            guard run.answers.indices.contains(position - 1), let answer = run.answers[position - 1] else { continue }
            let result = save(position, answer: answer, note: note)
            if case .failure = result { return onChange(result) }
        }
        let result = enterprise.completeChecklistRun(run, acknowledged: acknowledged)
        onChange(result)
        if case .success = result { onDone() }
    }
}

/// The last finished checklist: the result of this device, what blocks, and the company's own result once it is read.
@MainActor
private struct EnterpriseChecklistResult: View {
    @ObservedObject var enterprise: EnterpriseCoordinator
    let run: EnterpriseChecklistRun
    let held: EnterprisePartitionSnapshot

    private var item: EnterpriseQueueItem? { held.queue.first { $0.id == run.operationId } }

    var body: some View {
        if let outcome = run.deviceOutcome {
            FormCard(spacing: 8) {
                Text(String(localized: "android.enterprise_checklists_outcome_title")).font(.titleMedium).accessibilityAddTraits(.isHeader)
                EnterpriseOutcomeLine(outcome: outcome)
                if !run.blockingItems.isEmpty {
                    let names = run.blockingItems.joined(separator: ", ")
                    Text(String(localized: "android.enterprise_checklists_blocking_items", defaultValue: "Items that block: \(names)"))
                        .accessibilityIdentifier("enterprise-checklist-blocking-items")
                }
                Text(String(localized: "android.enterprise_checklists_company_rechecks"))
                if let item { EnterpriseSyncLines(item: item) }
                company(device: outcome)
                if let item, !item.status.isFinal {
                    Button(String(localized: "android.enterprise_checklists_send_now")) {
                        enterprise.sendRecordsNow([item.id], partition: held.partition, membershipId: held.membershipId)
                    }
                    .disabled(enterprise.isOffline || enterprise.isDelivering)
                }
            }
            .accessibilityElement(children: .contain)
            .accessibilityIdentifier("enterprise-checklist-outcome")
        }
    }

    @ViewBuilder
    private func company(device: EnterpriseChecklistOutcome) -> some View {
        if let result = run.serverRun {
            Text(String(localized: "android.enterprise_checklists_server_title")).font(.titleSmall)
            EnterpriseOutcomeLine(outcome: result.outcome)
            if result.outcomeDiffers {
                Text(String(localized: "android.enterprise_checklists_recalculated")).font(.titleSmall)
                let own = EnterpriseLabels.checklistOutcome(device)
                let company = EnterpriseLabels.checklistOutcome(result.recheckOutcome)
                Text(String(localized: "android.enterprise_checklists_both_outcomes", defaultValue: "On this device: \(own). Company: \(company)."))
            }
            if result.isReleased { Text(String(localized: "android.enterprise_checklists_released")) }
        } else {
            Text(String(localized: "android.enterprise_checklists_server_waiting"))
        }
    }
}
