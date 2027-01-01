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
    @State private var isGuiding = false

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
        // Pushed pages show the same connection, so it is watched for as long as the company is open.
        .onAppear { viewModel.enterprise.watchConnection() }
        .onDisappear { viewModel.enterprise.stopWatchingConnection() }
        .environment(\.enterpriseNavigator, { route = $0 })
        .environment(\.enterpriseGuiding, isGuiding)
        .onReceive(viewModel.navigation.$hasSession) { isGuiding = $0 }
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

    private var connection: EnterpriseConnection { enterprise.connection }

    var body: some View {
        CardPage(spacing: 16) {
            if signedIn && !enterprise.isOriginSupported {
                EmptyStateCard(icon: "business", message: String(localized: "enterprise.context.origin_unavailable"))
            } else if signedIn, let active = enterprise.active {
                EnterpriseCompanySections(enterprise: enterprise, connection: connection, active: active, openSignIn: openSignIn, usePersonal: usePersonal)
            } else {
                EnterpriseContextSections(enterprise: enterprise, connection: connection, signedIn: signedIn, openSignIn: openSignIn, usePersonal: usePersonal)
            }
            EnterpriseReportNotices(report: enterprise.report)
        }
        .onAppear {
            enterprise.revalidate()
            if signedIn && enterprise.active == nil && !enterprise.contextsLoaded {
                enterprise.refreshContexts()
            }
        }
    }
}

/// What the server decided about this device, and why the last read or delivery stopped.
private struct EnterpriseReportNotices: View {
    let report: EnterpriseCompanyReport

    var body: some View {
        if let custody = report.custody { PageNotice(text: words(custody)) }
        if report.delivery?.needsSignIn == true {
            PageNotice(text: String(localized: "enterprise.queue.sign_in"), isError: true)
        } else if let failure = report.failure {
            PageNotice(text: EnterpriseCoordinator.accessMessage(failure), isError: true)
        }
    }

    private func words(_ custody: EnterpriseCompanyReport.Custody) -> String {
        switch custody {
        case .erased: return String(localized: "enterprise.custody.erased")
        case .lockedForDelivery: return String(localized: "enterprise.custody.locked_delivery")
        case .lockedRetained: return String(localized: "enterprise.custody.locked_retained")
        }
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
        if !enterprise.selectionConfirmed {
            Button(String(localized: "android.enterprise_context_reconfirm")) { enterprise.reconfirm() }
                .buttonStyle(.abastevoWideFilled)
                .disabled(enterprise.isOffline || enterprise.isBusy)
                .accessibilityIdentifier("enterprise-context-reconfirm")
        }
        Button(String(localized: "android.enterprise_context_switch")) {
            isChoosing = true
            enterprise.refreshContexts()
        }
        .accessibilityIdentifier("enterprise-context-switch")
        .sheet(isPresented: $isChoosing) { chooser }
        // Another company, or none, ends the choice; the page behind already shows it.
        .onChange(of: active.confirmedAtMillis) { _, _ in isChoosing = false }
        if enterprise.report.needsSignIn || enterprise.accessError?.needsSignIn == true {
            Button(String(localized: "android.enterprise_invitation_sign_in"), action: openSignIn)
                .buttonStyle(.abastevoWideFilled)
                .disabled(enterprise.isBusy)
                .accessibilityIdentifier("enterprise-context-sign-in")
        }
        if let guide = enterprise.currentPanelGuide {
            EnterprisePanelCard(enterprise: enterprise, link: .management(guide),
                                generation: enterprise.panelGeneration, code: .constant(""))
        }
        // A page opened while the company is being read could belong to the one that is leaving.
        EnterpriseSyncHomeCard(enterprise: enterprise).disabled(enterprise.isBusy)
        Text(String(localized: "android.enterprise_context_ownership")).font(.bodyMedium)
        if !active.locked { Group { areas }.disabled(enterprise.isBusy) }
    }

    @ViewBuilder
    private var status: some View {
        if enterprise.isOffline { EnterpriseLiveText(String(localized: "android.enterprise_context_offline")) }
        if active.locked {
            Text(String(localized: "enterprise.context.locked")).enterpriseError()
        } else if enterprise.selectionConfirmed {
            Text(String(localized: "android.enterprise_context_confirmed"))
        } else {
            EnterpriseLiveText(String(localized: "android.enterprise_context_unconfirmed"))
                .accessibilityIdentifier("enterprise-context-unconfirmed")
        }
        if enterprise.isBusy {
            ProgressView().frame(minHeight: 44)
            EnterpriseLiveText(String(localized: "android.enterprise_context_busy"))
        }
        // The lines above already say that the connection is missing or the answer outdated.
        if let error = enterprise.accessError, error != .offline, error != .stale {
            EnterpriseLiveText(EnterpriseContextSections.message(error)).enterpriseError()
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
        FormCard(spacing: 8) {
            Text(String(format: String(localized: "android.enterprise_checklists_item"), locale: Locale.current, item.position, item.label))
                .font(.titleMedium)
            if item.critical {
                HStack(spacing: 8) {
                    AbIcon("warning_amber_outlined", size: 20)
                    Text(String(localized: "android.enterprise_checklists_critical"))
                }
                .enterpriseError()
                .accessibilityElement(children: .combine)
            }
            if item.optional {
                Text(String(localized: "android.enterprise_checklists_optional"))
            }
            if answer == nil {
                Text(String(localized: "android.enterprise_checklists_unanswered")).font(.bodySmall)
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
            case .blocking: AbIcon("block", size: 28).enterpriseError()
            case .completedWithIssues: AbIcon("warning_amber_outlined", size: 28)
            case .completedOk: AbIcon("check_circle", size: 28)
            }
            Text(EnterpriseLabels.checklistOutcome(outcome)).font(.titleLarge)
        }
        .accessibilityElement(children: .combine)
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
            EnterpriseCheckRow(title: String(localized: "android.enterprise_cost_trip_changed"), isOn: true) { _ in self.selected = nil }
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
        EnterpriseCheckRow(title: title, isOn: selected == trip.id) { selected = $0 ? trip.id : nil }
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
