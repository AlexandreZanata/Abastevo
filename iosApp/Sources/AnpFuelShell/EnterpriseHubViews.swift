import SwiftUI
import PhotosUI
import AnpFuelCore
#if canImport(UIKit)
import UIKit
#endif

/// Abastevo Empresas: invitations, company selection and the driver's company operations.
public struct EnterpriseHubSheetView: View {
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var viewModel: AppStateViewModel

    public var body: some View {
        NavigationStack {
            EnterpriseHubContent(
                enterprise: viewModel.enterprise,
                signedIn: viewModel.currentAccountIdOrNil != nil,
                openSignIn: { viewModel.activeSheet = .auth },
                usePersonal: { dismiss() }
            )
            .pageTitle(String(localized: "enterprise.title"))
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    PageBackButton { dismiss() }
                }
            }
        }
        .id(familyId)
    }

    /// Discard a pushed private review immediately when the account is reauthenticated.
    private var familyId: String? {
        switch viewModel.authFlowState {
        case .active(let session), .needsRefresh(let session): return session.familyId
        case .loggedOut, .pendingKeyAccount: return nil
        }
    }
}

struct EnterpriseHubContent: View {
    @ObservedObject var enterprise: EnterpriseCoordinator
    let signedIn: Bool
    let openSignIn: () -> Void
    let usePersonal: () -> Void

    var body: some View {
        CardPage {
            Text(String(localized: "android.enterprise_test_environment")).font(.labelLarge)
            if !signedIn {
                EmptyStateCard(
                    icon: "business", message: String(localized: "enterprise.context.sign_in"),
                    actionLabel: String(localized: "android.enterprise_invitation_sign_in"), action: openSignIn
                )
            } else if !enterprise.isOriginSupported {
                EmptyStateCard(icon: "business", message: String(localized: "enterprise.context.origin_unavailable"))
            } else if let active = enterprise.active {
                EnterpriseCompanySections(enterprise: enterprise, active: active)
            } else {
                EnterpriseContextSections(enterprise: enterprise, usePersonal: usePersonal)
            }
            if let notice = enterprise.notice {
                PageSection(String(localized: "enterprise.notice")) {
                    Text(notice).font(.bodySmall)
                }
            }
        }
        .onAppear {
            enterprise.revalidate()
            if signedIn && enterprise.active == nil && !enterprise.contextsLoaded {
                enterprise.refreshContexts()
            }
        }
    }
}

// MARK: - Context selection

struct EnterpriseContextSections: View {
    @ObservedObject var enterprise: EnterpriseCoordinator
    let usePersonal: () -> Void

    var body: some View {
        let offline = enterprise.isOfflineProbe() || enterprise.accessError == .offline
        Text(String(localized: "android.enterprise_context_title"))
            .font(.titleLarge)
            .accessibilityAddTraits(.isHeader)
        Text(String(localized: "android.enterprise_context_intro"))
        Button(String(localized: "android.enterprise_context_personal"), action: usePersonal)
            .buttonStyle(.abastevoWideFilled)
            .accessibilityIdentifier("enterprise-context-personal")
        if offline { reconnect }
        if enterprise.isBusy {
            ProgressView(String(localized: "android.enterprise_context_busy"))
        }
        if let error = enterprise.accessError, error != .offline {
            Text(EnterpriseCoordinator.accessMessage(error)).foregroundStyle(AbastevoTheme.errorRed)
        }
        if !offline && enterprise.contextsLoaded && enterprise.contexts.isEmpty && enterprise.suspendedCompanies.isEmpty && !enterprise.isBusy {
            Text(String(localized: "android.enterprise_context_empty"))
        }
        ForEach(enterprise.contexts) { context in
            option(context)
        }
        ForEach(Array(enterprise.suspendedCompanies.enumerated()), id: \.offset) { entry in
            EnterpriseSuspendedAccessCard(name: entry.element)
        }
        Button(String(localized: "android.enterprise_context_refresh")) { enterprise.refreshContexts() }
            .buttonStyle(.abastevoWideFilled)
            .disabled(enterprise.isBusy || enterprise.isOfflineProbe())
        NavigationLink(String(localized: "android.enterprise_context_invitation")) {
            EnterpriseInvitationView(enterprise: enterprise)
        }
        .buttonStyle(.abastevoWideText)
        .disabled(enterprise.isBusy)
    }

    private var reconnect: some View {
        let guidance = String(localized: "android.enterprise_context_reconnect")
        return Text(guidance)
            .accessibilityIdentifier("enterprise-context-reconnect")
            .onAppear {
                #if canImport(UIKit)
                if UIAccessibility.isVoiceOverRunning {
                    UIAccessibility.post(notification: .announcement, argument: guidance)
                }
                #endif
            }
    }

    private func option(_ context: EnterpriseContextSummary) -> some View {
        FormCard {
            Text(context.name).font(.titleMedium)
            if let status = context.status, !context.offersNewWork {
                Text(EnterpriseStatusLabels.title(status)).font(.labelLarge)
                EnterpriseStatusNotice(status: status, observedAtMillis: enterprise.contextsObservedAtMillis)
            }
            Button(String(localized: "android.enterprise_context_select", defaultValue: "Enter \(context.name)")) {
                enterprise.select(context)
            }
            .buttonStyle(.abastevoWideFilled)
            .disabled(enterprise.isBusy || enterprise.isOfflineProbe())
        }
    }
}

// MARK: - Active company

struct EnterpriseCompanySections: View {
    @ObservedObject var enterprise: EnterpriseCoordinator
    let active: EnterpriseActiveCompany

    var body: some View {
        Text(String(localized: "android.enterprise_context_current", defaultValue: "You are in \(active.summary.name)"))
            .font(.headlineSmall)
            .accessibilityAddTraits(.isHeader)
        if active.locked {
            Text(String(localized: "enterprise.context.locked")).foregroundStyle(AbastevoTheme.errorRed)
        } else {
            Text(String(localized: "android.enterprise_context_confirmed"))
        }
        if let status = active.summary.status, !active.summary.offersNewWork {
            FormCard {
                Text(EnterpriseStatusLabels.title(status)).font(.labelLarge)
                EnterpriseStatusNotice(status: status, observedAtMillis: active.statusObservedAtMillis)
            }
        }
        Text(String(localized: "android.enterprise_context_ownership")).font(.bodyMedium)
        if !active.locked {
            areas
        }
        FormCard {
            let unsent = enterprise.snapshot?.unsentCount ?? 0
            Text(String(localized: "android.enterprise_sync_title")).font(.titleMedium).accessibilityAddTraits(.isHeader)
            Text(String(localized: "android.enterprise_sync_local_scope"))
            if enterprise.isDelivering {
                ProgressView(String(localized: "enterprise.queue.sending"))
            }
            Text(String(localized: "android.enterprise_sync_pending_count", defaultValue: "Pending records on this device: \(unsent)"))
            NavigationLink(String(localized: "android.enterprise_sync_open")) {
                EnterpriseQueueView(enterprise: enterprise)
            }
            .buttonStyle(.abastevoWideFilled)
        }
        Button(String(localized: "android.enterprise_context_switch")) {
            enterprise.leaveCompany()
            enterprise.refreshContexts()
        }
        .buttonStyle(.abastevoWideText)
    }

    @ViewBuilder
    private var areas: some View {
        let partition = active.partition
        let membership = active.summary.membershipId
        homeCard(
            String(localized: "android.enterprise_trips_title"), copy: String(localized: "android.enterprise_trips_home_copy"),
            open: String(localized: "android.enterprise_trips_open")
        ) {
            EnterpriseTripsView(enterprise: enterprise, partition: partition, membershipId: membership)
        }
        homeCard(
            String(localized: "android.enterprise_checklists_title"), copy: String(localized: "android.enterprise_checklists_home_copy"),
            open: String(localized: "android.enterprise_checklists_open")
        ) {
            EnterpriseChecklistsView(enterprise: enterprise, partition: partition, membershipId: membership)
        }
        homeCard(
            String(localized: "android.enterprise_fuelings_title"), copy: String(localized: "android.enterprise_fuelings_home_copy"),
            open: String(localized: "android.enterprise_fuelings_open_list")
        ) {
            EnterpriseFuelingsView(enterprise: enterprise, partition: partition, membershipId: membership)
        }
        homeCard(
            String(localized: "android.enterprise_expenses_title"), copy: String(localized: "android.enterprise_expenses_home_copy"),
            open: String(localized: "android.enterprise_expenses_open_list")
        ) {
            EnterpriseExpensesView(enterprise: enterprise, company: active)
        }
        homeCard(
            String(localized: "android.enterprise_assets_title"), copy: String(localized: "android.enterprise_assets_home_copy"),
            open: String(localized: "android.enterprise_assets_open")
        ) {
            EnterpriseAssetsView(enterprise: enterprise, partition: partition, membershipId: membership)
        }
        // Android has "My tracking" here. iOS records no route, so the page says so instead.
        Text(String(localized: "enterprise.tracking_off")).font(.bodySmall)
    }

    /// One area of the company: what it is for and the button that opens it, as on Android's company home.
    private func homeCard<Destination: View>(
        _ title: String, copy: String, open: String, @ViewBuilder destination: @escaping () -> Destination
    ) -> some View {
        FormCard {
            Text(title).font(.titleMedium).accessibilityAddTraits(.isHeader)
            Text(copy)
            NavigationLink(open, destination: destination).buttonStyle(.abastevoWideFilled)
        }
    }
}

// MARK: - Invitation

struct EnterpriseInvitationView: View {
    @ObservedObject var enterprise: EnterpriseCoordinator
    @Environment(\.dismiss) private var dismiss
    @State private var code = ""
    @State private var consented = false

    var body: some View {
        CardPage {
            if let result = enterprise.invitationResult {
                PageSection {
                    if result.isActive {
                        Text(String(localized: "android.enterprise_invitation_active"))
                    } else if result.awaitsConfirmation {
                        Text(String(localized: "android.enterprise_invitation_pending"))
                    } else {
                        Text(String(localized: "android.enterprise_invitation_declined"))
                    }
                    Button(String(localized: "android.enterprise_context_my_companies")) {
                        enterprise.restartInvitation()
                        enterprise.refreshContexts()
                        dismiss()
                    }
                    Button(String(localized: "android.enterprise_invitation_restart")) {
                        enterprise.restartInvitation()
                        code = ""
                        consented = false
                    }
                }
            } else if let preview = enterprise.invitationPreview {
                PageSection {
                    Text(preview.organizationName).font(.titleLarge)
                    Text(preview.legalEntityVerified ? String(localized: "android.enterprise_invitation_verified") : String(localized: "android.enterprise_invitation_unverified"))
                        .foregroundStyle(.secondary)
                } header: {
                    Text(String(localized: "android.enterprise_invitation_title"))
                }
                PageSection(String(localized: "android.enterprise_invitation_roles")) {
                    ForEach(preview.grants, id: \.self) { grant in
                        let role = EnterpriseCoordinator.roleLabel(grant.role)
                        let scope = grant.scope == "ORG"
                            ? String(localized: "android.enterprise_scope_organization")
                            : String(localized: "android.enterprise_scope_self")
                        Text(String(localized: "android.enterprise_invitation_role_scope", defaultValue: "\(role) · \(scope)"))
                    }
                }
                PageSection {
                    Text(String(localized: "android.enterprise_invitation_privacy"))
                        .font(.bodySmall)
                    if preview.confirmationRequired {
                        Text(String(localized: "android.enterprise_invitation_confirmation_required"))
                            .font(.bodySmall)
                    }
                    Toggle(String(localized: "android.enterprise_invitation_consent"), isOn: $consented)
                    Button(enterprise.invitationRetryAccept == true ? String(localized: "android.enterprise_invitation_retry") : String(localized: "android.enterprise_invitation_accept")) {
                        enterprise.decideInvitation(accept: true)
                    }
                    .buttonStyle(.abastevoWideFilled)
                    .disabled(!consented || enterprise.invitationBusy || enterprise.invitationRetryAccept == false)
                    Button(enterprise.invitationRetryAccept == false ? String(localized: "android.enterprise_invitation_retry") : String(localized: "android.enterprise_invitation_decline")) {
                        enterprise.decideInvitation(accept: false)
                    }
                    .disabled(enterprise.invitationBusy || enterprise.invitationRetryAccept == true)
                    Button(String(localized: "android.enterprise_invitation_restart")) {
                        enterprise.restartInvitation()
                        consented = false
                    }
                    .disabled(enterprise.invitationBusy)
                }
            } else {
                PageSection {
                    Text(String(localized: "android.enterprise_invitation_intro"))
                    FormField(String(localized: "android.enterprise_invitation_code_label"), text: $code)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled(true)
                    Button(String(localized: "android.enterprise_invitation_preview")) {
                        enterprise.previewInvitation(code: code)
                    }
                    .buttonStyle(.abastevoWideFilled)
                    .disabled(code.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty || enterprise.invitationBusy)
                } footer: {
                    Text(String(localized: "android.enterprise_invitation_offline"))
                }
            }
            if enterprise.invitationBusy {
                ProgressView(String(localized: "android.enterprise_invitation_busy")).frame(maxWidth: .infinity)
            }
            if let error = enterprise.invitationError {
                PageNotice(text: EnterpriseCoordinator.accessMessage(error), isError: true)
            }
        }
        .pageTitle(String(localized: "android.enterprise_invitation_title"))
    }
}

// MARK: - Checklist
/// One check and its answers, shared by departure, return and spot inspections.
struct EnterpriseChecklistQuestion: View {
    static let maxNoteScalars = 140

    let item: EnterpriseChecklistItem
    let answer: EnterpriseChecklistAnswer?
    @Binding var note: String
    let choose: (EnterpriseChecklistAnswer) -> Void
    /// Present while a typed note is not saved yet.
    var saveNote: (() -> Void)?

    var body: some View {
        FormCard {
            Text(String(format: String(localized: "android.enterprise_checklists_item"), locale: Locale.current, item.position, item.label))
                .font(.titleMedium)
            if item.critical {
                HStack(spacing: 8) {
                    AbIcon("warning_amber_outlined", size: 20)
                    Text(String(localized: "android.enterprise_checklists_critical"))
                }
                .foregroundStyle(AbastevoTheme.errorRed)
                .accessibilityElement(children: .combine)
            }
            if item.optional {
                Text(String(localized: "android.enterprise_checklists_optional"))
            }
            VStack(spacing: 8) {
                choice(.ok, title: String(localized: "android.enterprise_checklists_answer_ok"))
                choice(.notOk, title: String(localized: "android.enterprise_checklists_answer_not_ok"))
                if item.optional {
                    choice(.notApplicable, title: String(localized: "android.enterprise_checklists_answer_na"))
                }
            }
            if item.photoOnNotOk && answer == .notOk {
                Text(String(localized: "android.enterprise_checklists_photo_required"))
            }
            if answer != nil {
                FormField(String(localized: "android.enterprise_checklists_note"), text: $note)
                TextCounter(text: note, limit: Self.maxNoteScalars)
                if let saveNote {
                    Button(String(localized: "android.enterprise_checklists_save_note"), action: saveNote)
                        .buttonStyle(.abastevoWideText)
                }
            }
        }
    }

    @ViewBuilder
    private func choice(_ value: EnterpriseChecklistAnswer, title: String) -> some View {
        let button = Button(title) { choose(value) }
            .accessibilityAddTraits(answer == value ? .isSelected : [])
        if answer == value {
            button.buttonStyle(.abastevoWideFilled)
        } else {
            button.buttonStyle(.abastevoWideOutlined)
        }
    }
}

/// The result this device computed or the company returned, in text and icon.
struct EnterpriseOutcomeLine: View {
    let outcome: EnterpriseChecklistOutcome

    var body: some View {
        HStack(spacing: 8) {
            switch outcome {
            case .blocking: AbIcon("block", size: 28).foregroundStyle(AbastevoTheme.errorRed)
            case .completedWithIssues: AbIcon("warning_amber_outlined", size: 28)
            case .completedOk: AbIcon("check_circle", size: 28)
            }
            Text(EnterpriseLabels.checklistOutcome(outcome)).font(.titleLarge)
        }
        .accessibilityElement(children: .combine)
    }
}

struct EnterpriseChecklistView: View {
    @ObservedObject var enterprise: EnterpriseCoordinator
    let applicable: EnterpriseChecklistApplicable
    let startedAt: String
    let onDone: (String, EnterpriseChecklistOutcome) -> Void
    @Environment(\.dismiss) private var dismiss
    @State private var answers: [EnterpriseChecklistAnswer?]
    @State private var notes: [String]
    @State private var acknowledged = false
    @State private var error: String?

    init(enterprise: EnterpriseCoordinator, applicable: EnterpriseChecklistApplicable, startedAt: String,
         onDone: @escaping (String, EnterpriseChecklistOutcome) -> Void) {
        self.enterprise = enterprise
        self.applicable = applicable
        self.startedAt = startedAt
        self.onDone = onDone
        _answers = State(initialValue: Array(repeating: nil, count: applicable.items.count))
        _notes = State(initialValue: Array(repeating: "", count: applicable.items.count))
    }

    private var hasCriticalIssue: Bool {
        applicable.items.indices.contains { index in
            applicable.items[index].critical && answers[index] == EnterpriseChecklistAnswer.notOk
        }
    }

    private var answered: Int { answers.filter { $0 != nil }.count }

    var body: some View {
        CardPage {
            FormCard {
                Text(applicable.name ?? "").font(.titleMedium)
                let time = EnterpriseLabels.dateTime(millis: applicable.evaluatedAtMillis)
                Text(String(localized: "android.enterprise_checklists_confirmed_at", defaultValue: "Checklist confirmed by the company: \(time)"))
            }
            Text(String(format: String(localized: "android.enterprise_checklists_progress"), locale: Locale.current, answered, answers.count))
                .font(.titleMedium)
            ForEach(applicable.items) { item in
                let index = item.position - 1
                EnterpriseChecklistQuestion(
                    item: item, answer: answers.indices.contains(index) ? answers[index] : nil, note: noteBinding(index),
                    choose: { value in
                        if answers.indices.contains(index) { answers[index] = value }
                    }
                )
            }
            let warned = hasCriticalIssue && applicable.policyMode == "WARN"
            if warned {
                Text(String(localized: "android.enterprise_checklists_acknowledge_copy"))
                Toggle(String(localized: "android.enterprise_checklists_acknowledge"), isOn: $acknowledged)
            }
            if let error { Text(error).foregroundStyle(AbastevoTheme.errorRed) }
            Button(String(localized: "android.enterprise_checklists_complete"), action: submit)
                .buttonStyle(.abastevoWideFilled)
                .disabled(answered < answers.count || (warned && !acknowledged))
            Text(String(localized: "android.enterprise_checklists_company_rechecks")).font(.bodySmall)
        }
        .pageTitle(EnterpriseLabels.checklistTitle(applicable.context))
        .toolbar {
            ToolbarItem(placement: .cancellationAction) {
                PageBackButton { dismiss() }
            }
        }
    }

    private func noteBinding(_ index: Int) -> Binding<String> {
        Binding(
            get: { index < notes.count ? notes[index] : "" },
            set: { value in
                if index < notes.count { notes[index] = value }
            }
        )
    }

    private func submit() {
        switch enterprise.completeChecklist(applicable, answers: answers, notes: notes, acknowledged: acknowledged, startedAt: startedAt) {
        case .success(let value):
            onDone(value.runId, value.outcome)
        case .failure(let failure):
            error = failure.message
        }
    }
}

// MARK: - Expenses

/// Only the driver links a cost to a trip. The open trip is one tap away; finished trips of the same vehicle stay
/// behind one action, for a cost remembered later. A stale selection stays visible until the driver clears it.
struct EnterpriseCostTripPicker: View {
    let trips: [EnterpriseTripRecord]
    @Binding var selected: String?
    @State private var expanded = false

    var body: some View {
        if let selected, !trips.contains(where: { $0.id == selected }) {
            Toggle(isOn: Binding(get: { true }, set: { if !$0 { self.selected = nil } })) {
                Text(String(localized: "android.enterprise_cost_trip_changed")).foregroundStyle(AbastevoTheme.errorRed)
            }
            .accessibilityIdentifier("enterprise-cost-trip-changed")
        } else {
            let finished = trips.filter { $0.finishedAtMillis != nil }
            ForEach(trips.filter { $0.finishedAtMillis == nil }) { trip in
                choice(trip, title: String(format: String(localized: "android.enterprise_cost_trip_choice"),
                                           locale: Locale.current, EnterpriseLabels.dateTime(millis: trip.startedAtMillis)))
                    .accessibilityIdentifier("enterprise-cost-trip")
            }
            ForEach(expanded ? finished : finished.filter { $0.id == selected }) { trip in
                choice(trip, title: String(format: String(localized: "android.enterprise_cost_trip_finished"), locale: Locale.current,
                                           EnterpriseLabels.dateTime(millis: trip.startedAtMillis),
                                           EnterpriseLabels.dateTime(millis: trip.finishedAtMillis ?? trip.startedAtMillis)))
            }
            if !finished.isEmpty && !expanded {
                Button(String(localized: "android.enterprise_cost_trip_earlier")) { expanded = true }
                    .buttonStyle(.abastevoWideText)
                    .accessibilityIdentifier("enterprise-cost-trip-earlier")
            }
        }
    }

    private func choice(_ trip: EnterpriseTripRecord, title: String) -> some View {
        Toggle(title, isOn: Binding(get: { selected == trip.id }, set: { selected = $0 ? trip.id : nil }))
    }
}

/// Re-encodes a receipt as a metadata-free JPEG (no EXIF or GPS) within the 5 MiB enterprise bound.
enum EnterpriseReceiptEncoder {
    static func prepare(_ data: Data) async -> Data? {
        return await Task.detached(priority: .userInitiated) { () -> Data? in
            let codec = IosImageIoPhotoCodec()
            guard let dims = codec.probeDims(bytes: data) else { return nil }
            let sample = PortablePhoto.sampleSizeForBounds(width: dims.width, height: dims.height)
            for attempt in 1...PortablePhoto.maxAttempts {
                if let encoded = codec.encode(source: data, request: PhotoEncodeRequest(sampleSize: sample, attempt: attempt)),
                   !encoded.isEmpty, encoded.count <= EnterpriseAttachmentWire.maxBytes {
                    return encoded
                }
            }
            return nil
        }.value
    }
}

// MARK: - Queue

struct EnterpriseQueueView: View {
    @ObservedObject var enterprise: EnterpriseCoordinator

    var body: some View {
        let snapshot = enterprise.snapshot
        CardPage {
            Text(String(localized: "enterprise.queue.offline_notice")).font(.bodySmall)
            PageSection(String(localized: "enterprise.queue.records")) {
                let items = (snapshot?.queue ?? []).reversed().filter { $0.dismissedFromQueue != true }
                if items.isEmpty {
                    Text(String(localized: "enterprise.queue.empty")).foregroundStyle(.secondary)
                }
                ForEach(Array(items)) { item in
                    VStack(alignment: .leading, spacing: 4) {
                        Text(item.summary).font(.titleSmall)
                        Text(EnterpriseCoordinator.statusLabel(item)).font(.bodySmall)
                        if item.requestedCostTrip {
                            Text(String(localized: "android.enterprise_cost_trip_requested")).font(.bodySmall)
                        }
                        Text(EnterpriseLabels.dateTime(millis: item.createdAtMillis)).font(.bodySmall).foregroundStyle(.secondary)
                        if item.status == .exhausted || (item.status == .pending && item.attempts > 0) {
                            Button(String(localized: "enterprise.queue.retry_now")) { enterprise.retryNow(item.id) }
                                .font(.bodySmall)
                        }
                        if let snapshot, EnterpriseQueue.canDismiss(item, in: snapshot) {
                            Button(String(localized: "enterprise.queue.dismiss")) { enterprise.dismiss(item.id) }
                                .font(.bodySmall)
                        }
                    }
                }
            }
            let attachments = snapshot?.attachments ?? []
            if !attachments.isEmpty {
                PageSection(String(localized: "enterprise.queue.receipts")) {
                    ForEach(attachments) { item in
                        let orphan = snapshot?.queue.first(where: { $0.id == item.ownerOperationId })?.holdsOrphanCost == true
                        VStack(alignment: .leading, spacing: 4) {
                            Text(EnterpriseCoordinator.attachmentLabel(item, orphan: orphan)).font(.bodyMedium)
                            if item.status == .exhausted && !orphan {
                                Button(String(localized: "enterprise.queue.retry_now")) { enterprise.retryNow(item.id) }.font(.bodySmall)
                            }
                            if item.status == .delivered || item.status == .refused {
                                Button(String(localized: "enterprise.queue.dismiss")) { enterprise.dismiss(item.id) }.font(.bodySmall)
                            }
                        }
                    }
                }
            }
            let refusedTrips = (snapshot?.trips ?? []).filter { trip in
                snapshot?.queue.first(where: { $0.id == trip.startOperationId })?.status == .rejected
            }
            if !refusedTrips.isEmpty {
                PageSection(String(localized: "enterprise.queue.rejected_trips")) {
                    ForEach(refusedTrips) { trip in
                        HStack {
                            Text(trip.assetLabel)
                            Spacer()
                            Button(String(localized: "enterprise.queue.remove")) { enterprise.dismissRefusedTrip(trip.id) }
                        }
                    }
                }
            }
        }
        .pageTitle(String(localized: "enterprise.queue.title"))
        .refreshable {
            enterprise.deliverNow()
        }
    }
}

// MARK: - Labels

enum EnterpriseLabels {
    static func nowMillis() -> Int64 {
        Int64(Date().timeIntervalSince1970 * 1000)
    }

    static func dateTime(millis: Int64) -> String {
        let date = Date(timeIntervalSince1970: TimeInterval(millis) / 1000)
        return date.formatted(date: .abbreviated, time: .shortened)
    }
}
