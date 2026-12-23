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
    @State private var route: EnterpriseNavigationRequest?

    public var body: some View {
        NavigationStack {
            EnterpriseHubContent(
                enterprise: viewModel.enterprise,
                signedIn: viewModel.currentAccountIdOrNil != nil,
                openSignIn: { viewModel.activeSheet = .auth },
                usePersonal: { dismiss() }
            )
            .rootPageTitle(String(localized: "enterprise.title"))
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    PageBackButton { dismiss() }
                }
            }
        }
        .id(familyId)
        .environment(\.enterpriseNavigator, { route = $0 })
        .fullScreenCover(item: $route) { EnterpriseNavigationCover(viewModel: viewModel, request: $0) }
        .onChange(of: familyId) { _, _ in route = nil }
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
    @StateObject private var connection = EnterpriseConnection()

    var body: some View {
        CardPage(spacing: 16) {
            if signedIn && !enterprise.isOriginSupported {
                EmptyStateCard(icon: "business", message: String(localized: "enterprise.context.origin_unavailable"))
            } else if signedIn, let active = enterprise.active {
                EnterpriseCompanySections(enterprise: enterprise, connection: connection, active: active, openSignIn: openSignIn, usePersonal: usePersonal)
            } else {
                EnterpriseContextSections(enterprise: enterprise, connection: connection, signedIn: signedIn, openSignIn: openSignIn, usePersonal: usePersonal)
            }
            if let notice = enterprise.notice { PageNotice(text: notice) }
        }
        .onAppear {
            connection.watch()
            enterprise.revalidate()
            if signedIn && enterprise.active == nil && !enterprise.contextsLoaded {
                enterprise.refreshContexts()
            }
        }
        .onDisappear { connection.stop() }
    }
}

// MARK: - Active company

/// One action of the company home, as Android's `EnterpriseShortcut`: icon, whole label and arrow.
struct EnterpriseShortcut<Destination: View>: View {
    let title: String
    let icon: String
    var isPrimary = false
    @ViewBuilder let destination: () -> Destination

    var body: some View {
        NavigationLink(destination: destination) {
            HStack(spacing: 12) {
                AbIcon(icon)
                Text(title).multilineTextAlignment(.leading).frame(maxWidth: .infinity, alignment: .leading)
                AbIcon("chevron_right")
            }
        }
        .buttonStyle(AbastevoButtonStyle(kind: isPrimary ? .filled : .outlined, wide: true))
    }
}

struct EnterpriseCompanySections: View {
    @ObservedObject var enterprise: EnterpriseCoordinator
    @ObservedObject var connection: EnterpriseConnection
    let active: EnterpriseActiveCompany
    let openSignIn: () -> Void
    let usePersonal: () -> Void
    @State private var isChoosing = false

    var body: some View {
        Text(String(localized: "android.enterprise_context_current", defaultValue: "You are in \(active.summary.name)"))
            .font(.headlineSmall)
            .accessibilityAddTraits(.isHeader)
        status
        if let status = active.summary.status, !active.summary.offersNewWork {
            FormCard(spacing: 12) {
                EnterpriseStatusNotice(status: status, observedAtMillis: active.statusObservedAtMillis)
            }
        }
        EnterpriseModeNotice(mode: active.summary.dataMode)
        Button(String(localized: "android.enterprise_context_switch")) {
            isChoosing = true
            enterprise.refreshContexts()
        }
        .accessibilityIdentifier("enterprise-context-switch")
        .sheet(isPresented: $isChoosing) { chooser }
        // Another company, or none, ends the choice; the page behind already shows it.
        .onChange(of: active.confirmedAtMillis) { _, _ in isChoosing = false }
        if let guide = enterprise.currentPanelGuide {
            EnterprisePanelCard(enterprise: enterprise, link: .management(guide),
                                generation: enterprise.panelGeneration, code: .constant(""))
        }
        EnterpriseSyncHomeCard(enterprise: enterprise)
        Text(String(localized: "android.enterprise_context_ownership")).font(.bodyMedium)
        if !active.locked { areas }
    }

    @ViewBuilder
    private var status: some View {
        if !connection.isConnected { EnterpriseLiveText(String(localized: "android.enterprise_context_offline")) }
        if active.locked {
            Text(String(localized: "enterprise.context.locked")).foregroundStyle(AbastevoTheme.errorRed)
        } else {
            Text(String(localized: "android.enterprise_context_confirmed"))
        }
    }

    /// Android's bottom sheet over the company: closing it changes nothing.
    private var chooser: some View {
        NavigationStack {
            CardPage(spacing: 16) {
                EnterpriseContextSections(
                    enterprise: enterprise, connection: connection, signedIn: true, openSignIn: {
                        isChoosing = false
                        openSignIn()
                    }, usePersonal: {
                        isChoosing = false
                        enterprise.leaveCompany()
                        usePersonal()
                    }
                )
                Button(String(localized: "android.enterprise_context_close")) { isChoosing = false }
                    .buttonStyle(.abastevoWideText)
                    .accessibilityIdentifier("enterprise-context-close")
            }
            .toolbar(.hidden, for: .navigationBar)
        }
        .abastevoDefaults()
        .presentationDragIndicator(.visible)
    }

    /// Android's order. Tracking appears only where the pilot allows it.
    @ViewBuilder
    private var areas: some View {
        let partition = active.partition
        let membership = active.summary.membershipId
        EnterpriseShortcut(title: String(localized: "android.enterprise_trips_open"), icon: "route", isPrimary: true) {
            EnterpriseTripsView(enterprise: enterprise, partition: partition, membershipId: membership)
        }
        EnterpriseShortcut(title: String(localized: "android.enterprise_checklists_open"), icon: "assignment_turned_in") {
            EnterpriseChecklistsView(enterprise: enterprise, partition: partition, membershipId: membership)
        }
        EnterpriseShortcut(title: String(localized: "android.enterprise_fuelings_open_list"), icon: "local_gas_station") {
            EnterpriseFuelingsView(enterprise: enterprise, partition: partition, membershipId: membership)
        }
        EnterpriseShortcut(title: String(localized: "android.enterprise_expenses_open_list"), icon: "receipt_long") {
            EnterpriseExpensesView(enterprise: enterprise, company: active)
        }
        EnterpriseShortcut(title: String(localized: "android.enterprise_reimbursements_open"), icon: "payments") {
            EnterpriseReimbursementsView(enterprise: enterprise, company: active)
        }
        EnterpriseShortcut(title: String(localized: "android.enterprise_notices_open"), icon: "notifications") {
            EnterpriseNoticesView(enterprise: enterprise, company: active)
        }
        if enterprise.canShowTrackingPolicy(for: active) {
            EnterpriseShortcut(title: String(localized: "android.enterprise_tracking_indicator_open"), icon: "my_location") {
                EnterpriseTrackingView(enterprise: enterprise, company: active)
            }
            // Android can record where the pilot allows it; the iPhone never does, so the page says it here too.
            Text(String(localized: "enterprise.tracking_off")).font(.bodySmall)
        }
        EnterpriseShortcut(title: String(localized: "android.enterprise_assets_open"), icon: "directions_car") {
            EnterpriseAssetsView(enterprise: enterprise, partition: partition, membershipId: membership)
        }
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
        .rootPageTitle(EnterpriseLabels.checklistTitle(applicable.context))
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
