import SwiftUI
import AnpFuelCore

@MainActor
public struct SuggestStationSheetView: View {
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var viewModel: AppStateViewModel
    @State private var isChargingSite: Bool
    @State private var displayName = ""
    @State private var cnpj = ""
    @State private var address = ""
    @State private var openingCityPicker = false
    @State private var proposalQueued = false
    @State private var formWarning: String?
    @State private var requestNotice: String?
    @State private var items: [StationIntakeReceipt] = []
    @State private var selecting: StationIntakeReceipt?
    @State private var cancellation: StationIntakeReceipt?
    @State private var requestGeneration = UUID()
    @State private var isLoading = false
    @State private var isCancelling = false
    @State private var formScope: Scope?
    @State private var cancelIntent: (id: String, operationId: String)?

    private struct Scope: Equatable {
        let accountId: String?
        let origin: String
        let offline: Bool
    }

    public init(viewModel: AppStateViewModel, chargingSite: Bool = false) {
        self.viewModel = viewModel
        self._isChargingSite = State(initialValue: chargingSite)
    }

    private var scope: Scope {
        Scope(accountId: viewModel.currentAccountIdOrNil,
              origin: viewModel.snapshot.apiEnvironment.origin, offline: viewModel.isOfflineSimulation)
    }

    private var queued: [CommunityOutboxItem] { viewModel.identity.stationSuggestionItems }
    private var completed: Set<String> { Set(queued.compactMap(\.receiptId)) }

    private var duplicate: StationRecord? {
        guard !isChargingSite, let clean = BrazilianCNPJ.normalized(cnpj) else { return nil }
        return viewModel.stations.first { BrazilianCNPJ.normalized($0.cnpj) == clean }
    }

    public var body: some View {
        NavigationStack {
            CardPage {
                if scope.accountId == nil {
                    EmptyStateCard(
                        icon: "person_outlined", message: String(localized: "android.suggest_signin"),
                        actionLabel: String(localized: "android.auth_title")
                    ) { viewModel.activeSheet = .auth }
                } else if formScope?.accountId == scope.accountId && formScope?.origin == scope.origin {
                    proposalForm
                    requests
                }
            }
            .rootPageTitle(isChargingSite ? String(localized: "android.charging_add_site") : String(localized: "android.suggest_title"))
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    PageBackButton { dismiss() }
                }
            }
            .task(id: scope) {
                if formScope?.accountId != scope.accountId || formScope?.origin != scope.origin {
                    resetForm()
                    cancelIntent = nil
                }
                formScope = scope
                items = []
                selecting = nil
                cancellation = nil
                formWarning = nil
                requestNotice = nil
                await refresh()
            }
            .onChange(of: completed) { _, _ in Task { await refresh() } }
            .refreshable { await refresh() }
            .pageCover(isPresented: $openingCityPicker) {
                LocationPickerSheetView(viewModel: viewModel)
            }
            .confirmationDialog(
                String(localized: "android.suggest_cancel"), isPresented: cancellationPresented, presenting: cancellation
            ) { item in
                Button(String(localized: "android.suggest_cancel"), role: .destructive) {
                    Task { await cancel(item) }
                }
            }
        }
    }

    private var proposalForm: some View {
        Group {
            if proposalQueued {
                Button(String(localized: "android.suggest_new_form")) { resetForm() }
            } else {
                Toggle(String(localized: "station.suggestion.charging"), isOn: $isChargingSite)
                FormField(
                    isChargingSite ? String(localized: "android.charging_suggestion_name_optional") : String(localized: "android.suggest_display"),
                    text: $displayName
                )
                Button { openingCityPicker = true } label: {
                    SelectorCard(title: viewModel.municipalityLabel) { AbIcon("location_on_outlined") }
                }
                .buttonStyle(.plain)
                if isChargingSite {
                    FormField(String(localized: "android.charging_suggestion_address"), text: $address)
                    Text(String(localized: "android.charging_suggestion_help"))
                        .font(.bodySmall)
                        .foregroundStyle(.secondary)
                } else {
                    FormField(String(localized: "android.suggest_cnpj"), text: $cnpj)
                        #if os(iOS)
                        .textInputAutocapitalization(.characters)
                        #endif
                        .autocorrectionDisabled()
                }
                if let duplicate {
                    Text(String(localized: "android.suggest_duplicate_hint", defaultValue: "Already listed as \(duplicate.name) — review will link duplicates."))
                        .font(.bodyMedium)
                        .foregroundStyle(AbastevoTheme.errorRed)
                }
                if let formWarning {
                    Text(formWarning).foregroundStyle(AbastevoTheme.errorRed)
                }
                Button(String(localized: "android.suggest_submit")) { enqueue() }
                    .buttonStyle(.abastevoWideFilled)
                    .disabled(viewModel.isAuthWorking)
            }
        }
    }

    private var requests: some View {
        Group {
            GroupTitle(text: String(localized: "android.suggest_mine_title"))
            if let requestNotice { PageNotice(text: requestNotice) }
            if isLoading { ProgressView() }
            if scope.offline {
                Text(String(localized: "station.suggestion.status_offline"))
                    .font(.bodySmall)
                    .foregroundStyle(.secondary)
            } else {
                Button(String(localized: "android.suggest_refresh_status")) { Task { await refresh() } }
                    .disabled(isLoading || isCancelling)
            }
            if let selecting { FormCard { statusRow(selecting, showsActions: true) } }
            ForEach(items) { item in
                if item.id != selecting?.id {
                    Button { Task { await load(item.id) } } label: {
                        FormCard { statusRow(item, showsActions: false) }
                    }
                    .buttonStyle(.plain)
                        .disabled(isCancelling || scope.offline)
                }
            }
            ForEach(queued.filter { item in
                item.receiptId.map { receiptId in !items.contains { $0.id == receiptId } } ?? true
            }) { item in
                FormCard {
                    CommunityOutboxRow(viewModel: viewModel, item: item)
                    if item.status == .accepted {
                        Text(String(localized: "android.suggest_sent")).font(.bodySmall).foregroundStyle(.secondary)
                    }
                }
            }
            if items.isEmpty && queued.isEmpty && !isLoading && requestNotice == nil && !scope.offline {
                EmptyStateCard(message: String(localized: "station.suggestion.empty"))
            }
        }
    }

    private var cancellationPresented: Binding<Bool> {
        Binding(get: { cancellation != nil }, set: { if !$0 { cancellation = nil } })
    }

    private func statusRow(_ item: StationIntakeReceipt, showsActions: Bool) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            let title = queued.first(where: { $0.receiptId == item.id })?.stationProposal?.label
            Text(title ?? String(localized: "station.suggestion.reference", defaultValue: "Suggestion \(String(item.id.prefix(8)))"))
                .font(.titleSmall)
            HStack {
                Text(stateLabel(item.state))
                if let date = item.createdDate { Text(date.formatted(date: .abbreviated, time: .shortened)) }
            }
            .font(.bodySmall)
            .foregroundStyle(.secondary)
            if showsActions && item.state == .pending {
                Button(String(localized: "android.suggest_cancel"), role: .destructive) { cancellation = item }
                    .disabled(isCancelling || scope.offline)
            }
        }
    }

    private func enqueue() {
        guard !proposalQueued, let municipality = viewModel.selectedMunicipality else {
            formWarning = String(localized: "android.feed_choose_city")
            return
        }
        do {
            let proposal = try StationIntakeProposal(
                displayName: displayName, municipalityCode: municipality.ibgeCode, state: municipality.state,
                cnpj: isChargingSite ? "" : cnpj, publicAddress: isChargingSite ? address : "",
                chargingSite: isChargingSite
            )
            guard viewModel.identity.enqueueStationSuggestion(proposal) != nil else {
                formWarning = String(localized: "android.suggest_signin")
                return
            }
            proposalQueued = true
            formWarning = nil
        } catch {
            formWarning = String(localized: "android.suggest_invalid")
        }
    }

    private func resetForm() {
        proposalQueued = false
        displayName = ""
        cnpj = ""
        address = ""
        formWarning = nil
    }

    private func refresh() async {
        guard !scope.offline, scope.accountId != nil else { return }
        let original = scope
        let client = viewModel.communityGateway
        guard let owner = client.transport.ownerScope() else { return }
        let token = UUID()
        requestGeneration = token
        isLoading = true
        requestNotice = nil
        defer { if requestGeneration == token { isLoading = false } }
        do {
            let rows = try await client.ownedStationSuggestions(expectedScope: owner)
            guard original == scope, requestGeneration == token, !Task.isCancelled else { return }
            items = rows
            if let selected = selecting { selecting = rows.first { $0.id == selected.id } }
        } catch {
            guard original == scope, requestGeneration == token, !Task.isCancelled else { return }
            requestNotice = Self.describe(error)
        }
    }

    private func load(_ id: String) async {
        guard !scope.offline, scope.accountId != nil else { return }
        let original = scope
        let client = viewModel.communityGateway
        guard let owner = client.transport.ownerScope() else { return }
        let token = UUID()
        requestGeneration = token
        isLoading = true
        requestNotice = nil
        defer { if requestGeneration == token { isLoading = false } }
        do {
            let row = try await client.stationSuggestionStatus(id: id, expectedScope: owner)
            guard original == scope, requestGeneration == token, !Task.isCancelled else { return }
            selecting = row
        } catch {
            guard original == scope, requestGeneration == token, !Task.isCancelled else { return }
            selecting = nil
            requestNotice = Self.describe(error)
        }
    }

    private func cancel(_ item: StationIntakeReceipt) async {
        guard !isCancelling, item.state == .pending, !scope.offline, scope.accountId != nil else { return }
        let original = scope
        let client = viewModel.communityGateway
        guard let owner = client.transport.ownerScope() else { return }
        let operation = cancelIntent.flatMap { $0.id == item.id ? $0.operationId : nil }
            ?? UUID().uuidString.lowercased()
        cancelIntent = (item.id, operation)
        isCancelling = true
        defer { isCancelling = false }
        do {
            try await client.cancelStationSuggestion(id: item.id, operationId: operation, expectedScope: owner)
            guard original == scope, !Task.isCancelled else { return }
            cancelIntent = nil
            selecting = nil
            await refresh()
            guard original == scope, !Task.isCancelled else { return }
            requestNotice = String(localized: "station.suggestion.cancelled")
        } catch {
            guard original == scope, !Task.isCancelled else { return }
            if let refusal = error as? SignedTransportError, case .refused(let status, _, _) = refusal,
               status == 404 || status == 409 {
                selecting = nil
                if status == 409,
                   let latest = try? await client.stationSuggestionStatus(id: item.id, expectedScope: owner),
                   latest.state == .cancelled, original == scope, !Task.isCancelled {
                    cancelIntent = nil
                    await refresh()
                    guard original == scope, !Task.isCancelled else { return }
                    requestNotice = String(localized: "station.suggestion.cancelled")
                    return
                }
                cancelIntent = nil
                await refresh()
            }
            guard original == scope, !Task.isCancelled else { return }
            requestNotice = Self.describe(error)
        }
    }

    private func stateLabel(_ state: StationIntakeReceipt.State) -> String {
        switch state {
        case .pending: return String(localized: "station.suggestion.pending")
        case .cancelled: return String(localized: "station.suggestion.cancelled")
        case .approved: return String(localized: "station.suggestion.approved")
        case .rejected: return String(localized: "station.suggestion.rejected")
        }
    }

    static func describe(_ error: Error) -> String {
        if let transport = error as? SignedTransportError {
            switch transport {
            case .sessionRequired, .refused(401, _, _):
                return String(localized: "android.suggest_signin")
            case .refused(403, _, _):
                return String(localized: "station.suggestion.author_forbidden")
            case .refused(404, _, _):
                return String(localized: "station.suggestion.not_found")
            case .refused(409, .some("intake.closed"), _):
                return String(localized: "station.suggestion.closed")
            case .refused(409, _, _):
                return String(localized: "android.suggest_conflict")
            case .refused(429, _, _):
                return String(localized: "android.suggest_quota")
            case .refused(400, _, _):
                return String(localized: "android.suggest_invalid")
            default: break
            }
        }
        if let failure = error as? CommunityWriteError, failure == .signInRequired {
            return String(localized: "android.suggest_signin")
        }
        return String(localized: "station.suggestion.read_failed")
    }
}

@MainActor
struct StationCorrectionEntry: View {
    @ObservedObject var app: AppStateViewModel
    let dossier: StationDossier
    @State private var opened: Context?

    private struct Context: Identifiable {
        let id = UUID()
        let scope: AccountDataExportScope
    }

    var body: some View {
        Button {
            if let scope = app.privateAccountScope {
                opened = Context(scope: scope)
            } else {
                app.activeSheet = .auth
            }
        } label: {
            Text(String(localized: "android.station_correction_title"))
        }
        .buttonStyle(.abastevoWideOutlined)
        .disabled(app.isAuthWorking)
        .sheet(item: $opened) { context in
            StationCorrectionForm(app: app, dossier: dossier, scope: context.scope)
        }
    }
}

@MainActor
private struct StationCorrectionForm: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var app: AppStateViewModel
    let dossier: StationDossier
    let scope: AccountDataExportScope

    private enum Action {
        case history
        case submit(StationCorrection.Submission)
        case status(StationCorrection)
        case cancel(StationCorrection)
    }

    private struct Request {
        let id = UUID()
        let action: Action
        init(_ action: Action) { self.action = action }
    }

    @State private var field = StationCorrection.Field.displayName
    @State private var text = ""
    @State private var operationId = UUID().uuidString.lowercased()
    @State private var items: [StationCorrection] = []
    @State private var loaded = false
    @State private var request: Request? = Request(.history)
    @State private var confirm: StationCorrection?
    @State private var failure: String?
    @State private var sent = false
    @State private var needsSignIn = false
    @State private var forbidden = false

    private var current: Bool { app.privateAccountScope == scope && app.hasAcceptedTerms }
    private var online: Bool { current && !app.isOfflineSimulation }
    private var station: StationRecord { dossier.station }
    private var openField: Bool { items.contains { $0.field == field && $0.status.isOpen } }
    private var draft: StationCorrection.Submission? {
        StationCorrection.Submission(
            stationId: station.id, field: field, input: text, municipalityCode: station.municipalityCode,
            state: dossier.state, operationId: operationId, scope: scope
        )
    }

    var body: some View {
        NavigationStack {
            CardPage {
                if current {
                    Text(station.name).font(.titleMedium)
                    if !online { Text(String(localized: "correction.offline")).font(.bodySmall) }
                    if let failure { Text(failure).foregroundStyle(AbastevoTheme.error(scheme)) }
                    if needsSignIn {
                        Button(String(localized: "android.notifications_sign_in_action")) {
                            dismiss()
                            app.activeSheet = .auth
                        }
                    }
                    if !needsSignIn && !forbidden {
                        if sent { receipt } else { editor }
                        if request != nil { ProgressView().frame(maxWidth: .infinity) }
                        history
                    }
                }
            }
            .privacySensitive()
            .rootPageTitle(String(localized: "android.station_correction_title"))
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    PageBackButton { dismiss() }
                }
            }
            .task(id: request?.id) {
                if let request { await perform(request) }
            }
            .onChange(of: current, initial: true) { _, valid in
                if !valid {
                    clearPrivateState()
                    dismiss()
                }
            }
            .onChange(of: online) { _, connected in
                confirm = nil
                request = connected && !needsSignIn && !forbidden ? Request(.history) : nil
            }
            .onDisappear { clearPrivateState() }
            .confirmationDialog(
                String(localized: "android.suggest_cancel"),
                isPresented: Binding(get: { confirm != nil }, set: { if !$0 { confirm = nil } }),
                titleVisibility: .visible, presenting: confirm
            ) { item in
                Button(String(localized: "android.suggest_cancel"), role: .destructive) {
                    if online && request == nil && items.contains(item) { request = Request(.cancel(item)) }
                }
                Button(String(localized: "android.action_cancel"), role: .cancel) {}
            } message: { item in
                Text(Self.label(item.field))
            }
        }
    }

    private var fields: [StationCorrection.Field] {
        StationCorrection.Submission.allowsAddress(station.municipalityCode, dossier.state)
            ? [.displayName, .address, .operatingStatus] : [.displayName, .operatingStatus]
    }

    /// Android closes its dialog with this answer. Here the list below already shows the new request.
    @ViewBuilder
    private var receipt: some View {
        Text(String(localized: "android.station_correction_sent"))
        Button(String(localized: "android.feed_close")) { dismiss() }.buttonStyle(.abastevoText)
    }

    @ViewBuilder
    private var editor: some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(String(localized: "android.station_correction_review"))
            ForEach(fields, id: \.self) { option in
                PillButton(
                    title: option == .operatingStatus ? String(localized: "android.station_correction_closed") : Self.label(option),
                    selected: option == field
                ) { choose(option) }
            }
            if field != .operatingStatus {
                FormField(Self.label(field), text: Binding(get: { text }, set: { value in
                    guard value != text else { return }
                    text = value
                    edited()
                }))
                Text(String(localized: "correction.privacy")).font(.bodySmall).foregroundStyle(.secondary)
                if !text.isEmpty && draft == nil {
                    Text(String(localized: "android.suggest_invalid")).foregroundStyle(AbastevoTheme.error(scheme))
                }
            }
            if openField { Text(String(localized: "correction.open")) }
        }
        .disabled(request != nil)
        VStack(spacing: 4) {
            Button(String(localized: "android.suggest_submit")) {
                if let draft, online, request == nil { request = Request(.submit(draft)) }
            }
            .buttonStyle(.abastevoWideFilled)
            .disabled(draft == nil || !online || openField || request != nil)
            Button(String(localized: "android.action_cancel")) { dismiss() }.buttonStyle(.abastevoWideText)
        }
    }

    private func choose(_ option: StationCorrection.Field) {
        guard option != field else { return }
        field = option
        text = ""
        edited()
    }

    @ViewBuilder
    private var history: some View {
        PageSection(String(localized: "correction.history")) {
            Text(String(localized: "correction.window")).font(.bodySmall)
            Button(String(localized: "android.suggest_refresh_status")) { request = Request(.history) }
                .disabled(!online || request != nil)
            if loaded && items.isEmpty { Text(String(localized: "correction.empty")) }
        }
        ForEach(items) { item in
            PageSection(Self.label(item.field)) {
                Text(Self.label(item.status)).font(.titleMedium)
                Text(item.createdAt.formatted(date: .abbreviated, time: .shortened))
                if let decision = item.decidedAt {
                    Text(String(localized: "correction.decision", defaultValue: "Decision on \(decision.formatted(date: .abbreviated, time: .shortened))"))
                }
                Button(String(localized: "android.suggest_refresh_status")) { request = Request(.status(item)) }
                if item.canCancel {
                    Button(String(localized: "android.suggest_cancel"), role: .destructive) { confirm = item }
                }
            }
            .disabled(!online || request != nil)
        }
    }

    private func clearPrivateState() {
        request = nil
        items = []
        confirm = nil
        text = ""
        failure = nil
        loaded = false
        sent = false
    }

    private func edited() {
        operationId = UUID().uuidString.lowercased()
        sent = false
        failure = nil
    }

    private func perform(_ command: Request) async {
        defer { if request?.id == command.id { request = nil } }
        guard online, request?.id == command.id, !Task.isCancelled else { return }
        let client = app.communityGateway
        failure = nil
        do {
            let rows: [StationCorrection]
            switch command.action {
            case .history:
                rows = try await client.stationCorrections(stationId: station.id, scope: scope)
            case .submit(let draft):
                let row = try await client.submitStationCorrection(draft)
                rows = [row] + items.filter { $0.id != row.id }
            case .status(let item):
                let row = try await client.stationCorrectionStatus(item, scope: scope)
                rows = items.map { $0.id == row.id ? row : $0 }
            case .cancel(let item):
                let row = try await client.cancelStationCorrection(item, scope: scope)
                rows = items.map { $0.id == row.id ? row : $0 }
            }
            guard online, request?.id == command.id, !Task.isCancelled else { return }
            items = Array(rows.prefix(20))
            if case .history = command.action { loaded = true }
            if case .submit = command.action {
                text = ""
                operationId = UUID().uuidString.lowercased()
                sent = rows.first?.status == .pending
            } else {
                sent = false
            }
        } catch {
            guard online, request?.id == command.id, !Task.isCancelled else { return }
            sent = false
            if let refusal = error as? SignedTransportError {
                switch refusal {
                case .sessionRequired, .refused(401, _, _):
                    clearPrivateState()
                    needsSignIn = true
                    return
                case .refused(403, _, _):
                    clearPrivateState()
                    forbidden = true
                    failure = String(localized: "station.suggestion.author_forbidden")
                    return
                case .refused(400, _, _): failure = String(localized: "android.suggest_invalid")
                case .refused(404, _, _): failure = String(localized: "station.suggestion.not_found")
                case .refused(409, .some("correction.open"), _): failure = String(localized: "correction.open")
                case .refused(409, .some("correction.closed"), _): failure = String(localized: "station.suggestion.closed")
                case .refused(409, .some("correction.idempotency-conflict"), _): failure = String(localized: "android.suggest_conflict")
                case .refused(429, .some("correction.quota-exceeded"), _): failure = String(localized: "correction.quota")
                default: break
                }
            } else if error as? CommunityWriteError == .signInRequired {
                clearPrivateState()
                needsSignIn = true
                return
            }
            if failure == nil {
                if case .submit = command.action {
                    failure = String(localized: "android.station_correction_failed")
                } else {
                    failure = String(localized: "station.suggestion.read_failed")
                }
            }
        }
    }

    private static func label(_ field: StationCorrection.Field) -> String {
        switch field {
        case .displayName: return String(localized: "android.suggest_display")
        case .address: return String(localized: "android.station_correction_address")
        case .operatingStatus: return String(localized: "correction.operating")
        case .brand: return String(localized: "correction.brand")
        case .location: return String(localized: "correction.location")
        }
    }

    private static func label(_ status: StationCorrection.Status) -> String {
        switch status {
        case .pending: return String(localized: "station.suggestion.pending")
        case .autoVerified: return String(localized: "correction.auto_verified")
        case .accepted: return String(localized: "station.suggestion.approved")
        case .rejected: return String(localized: "station.suggestion.rejected")
        case .expired: return String(localized: "correction.expired")
        case .cancelled: return String(localized: "station.suggestion.cancelled")
        case .superseded: return String(localized: "correction.superseded")
        case .frozen: return String(localized: "correction.frozen")
        case .unknown: return String(localized: "android.station_claim_unknown")
        }
    }
}
