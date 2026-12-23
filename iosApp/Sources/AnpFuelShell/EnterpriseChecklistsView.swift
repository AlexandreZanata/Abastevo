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
                                    retryTitle: String(localized: "android.enterprise_checklists_retry")) { enterprise.revalidate() }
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

/// One vehicle and moment. iOS asks the company each time instead of keeping the questions on the device.
@MainActor
private struct EnterpriseChecklistRunView: View {
    @ObservedObject var enterprise: EnterpriseCoordinator
    let partition: EnterprisePartition
    let membershipId: String
    let assetId: String
    let vehicle: String
    let context: String
    @State private var applicable: EnterpriseChecklistApplicable?
    @State private var message: String?
    @State private var loading = false
    @State private var startedAt: String?
    @State private var completedRunId: String?
    @State private var outcome: EnterpriseChecklistOutcome?

    var body: some View {
        EnterpriseStepScroll(step: completedRunId) {
            CardPage {
                if let held = enterprise.heldSnapshot(partition, membershipId: membershipId), !held.locked {
                    Text(String(localized: "android.enterprise_checklists_vehicle", defaultValue: "Vehicle: \(vehicle)")).id(EnterpriseStepTop.id)
                    if enterprise.isOfflineProbe() {
                        EnterpriseLiveText(String(localized: "android.enterprise_checklists_send_offline"))
                    }
                    if outcome != nil { EnterpriseLiveText(String(localized: "android.enterprise_checklists_saved")) }
                    template
                    if let outcome {
                        result(outcome, item: held.queue.first { $0.kind == .checklist && $0.operation.entityId == completedRunId })
                    }
                    if enterprise.offersNewWork, applicable?.required == true {
                        Button(String(localized: "android.enterprise_checklists_start")) {
                            startedAt = EnterpriseValues.formatInstant(epochMillis: EnterpriseLabels.nowMillis())
                        }
                        .buttonStyle(.abastevoWideFilled)
                        .accessibilityIdentifier("enterprise-checklist-start")
                    }
                } else {
                    EnterpriseRetryCard(message: String(localized: "android.enterprise_checklists_unavailable"),
                                        retryTitle: String(localized: "android.enterprise_checklists_retry")) { enterprise.revalidate() }
                }
            }
        }
        .pageTitle(EnterpriseLabels.checklistTitle(context))
        .task { await load() }
        .sheet(isPresented: Binding(get: { startedAt != nil }, set: { if !$0 { startedAt = nil } })) {
            if let applicable, let startedAt {
                NavigationStack {
                    EnterpriseChecklistView(enterprise: enterprise, applicable: applicable, startedAt: startedAt) { runId, result in
                        completedRunId = runId
                        outcome = result
                        self.startedAt = nil
                    }
                }
            }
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
            if let message { EnterpriseLiveText(message) }
            Button(String(localized: "android.enterprise_checklists_refresh")) { Task { await load() } }
                .disabled(loading || enterprise.isOfflineProbe())
        }
    }

    private func result(_ outcome: EnterpriseChecklistOutcome, item: EnterpriseQueueItem?) -> some View {
        FormCard(spacing: 8) {
            Text(String(localized: "android.enterprise_checklists_outcome_title")).font(.titleMedium).accessibilityAddTraits(.isHeader)
            EnterpriseOutcomeLine(outcome: outcome)
            Text(String(localized: "android.enterprise_checklists_company_rechecks"))
            if let item {
                EnterpriseSyncLines(item: item)
                if !item.status.isFinal {
                    Button(String(localized: "android.enterprise_checklists_send_now")) {
                        enterprise.sendRecordsNow([item.id], partition: partition, membershipId: membershipId)
                    }
                    .disabled(enterprise.isOfflineProbe() || enterprise.isDelivering)
                }
            }
        }
    }

    private func load() async {
        guard !loading else { return }
        loading = true
        let result = await enterprise.loadChecklist(assetId: assetId, context: context)
        loading = false
        guard !Task.isCancelled else { return }
        switch result {
        case .success(let value):
            applicable = value
            message = nil
        case .failure(let failure):
            message = failure.message
        }
    }
}
