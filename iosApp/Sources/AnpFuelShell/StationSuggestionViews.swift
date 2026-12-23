import SwiftUI
import AnpFuelCore

@MainActor
public struct SuggestStationSheetView: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel
    private let isChargingSite: Bool
    /// The city of the proposal only. It starts as the city of the app and never changes it.
    @State private var municipality: Municipality?
    @State private var displayName = ""
    @State private var cnpj = ""
    @State private var address = ""
    @State private var openingCityPicker = false
    /// The proposal now in the queue; the form stays readable but closed until a new one is started.
    @State private var queuedProposal: String?
    @State private var formWarning: String?
    @State private var needsAccount = false
    @State private var requestNotice: String?
    @State private var items: [StationIntakeReceipt] = []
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
        isChargingSite = chargingSite
        _municipality = State(initialValue: viewModel.selectedMunicipality)
    }

    private var scope: Scope {
        Scope(accountId: viewModel.currentAccountIdOrNil,
              origin: viewModel.snapshot.apiEnvironment.origin, offline: viewModel.isOfflineSimulation)
    }

    private var queued: [CommunityOutboxItem] { viewModel.identity.stationSuggestionItems }
    private var completed: Set<String> { Set(queued.compactMap(\.receiptId)) }
    private var sent: CommunityOutboxItem? { queued.first { $0.id == queuedProposal } }

    private var duplicate: StationRecord? {
        guard !isChargingSite, let clean = BrazilianCNPJ.normalized(cnpj) else { return nil }
        return viewModel.stations.first { BrazilianCNPJ.normalized($0.cnpj) == clean }
    }

    public var body: some View {
        NavigationStack {
            CardPage {
                if formScope?.accountId == scope.accountId && formScope?.origin == scope.origin {
                    proposalForm
                    if scope.accountId != nil { requests }
                }
            }
            .rootPageTitle(isChargingSite ? String(localized: "android.charging_add_site") : String(localized: "android.suggest_title"))
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    PageBackButton { dismiss() }
                }
            }
            .task(id: scope) {
                if let before = formScope, before.accountId != scope.accountId || before.origin != scope.origin {
                    // What a person typed before signing in is still theirs. Another account never sees it.
                    if before.accountId != nil || before.origin != scope.origin { resetForm() }
                    cancelIntent = nil
                }
                formScope = scope
                items = []
                cancellation = nil
                formWarning = nil
                needsAccount = false
                requestNotice = nil
                await refresh()
            }
            .onChange(of: completed) { _, _ in Task { await refresh() } }
            .onChange(of: sent?.status) { _, _ in reopenAfterRefusal() }
            .refreshable { await refresh() }
            .pageCover(isPresented: $openingCityPicker) {
                LocationPickerSheetView(viewModel: viewModel, form: FormCityChoice(current: municipality) { municipality = $0 })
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

    @ViewBuilder
    private var proposalForm: some View {
        Group {
            FormField(
                isChargingSite ? String(localized: "android.charging_suggestion_name_optional") : String(localized: "android.suggest_display"),
                text: $displayName
            )
            // Choosing the city fills Android's two fields, its IBGE code and its state.
            Button { openingCityPicker = true } label: {
                SelectorCard(title: municipality?.displayTitle ?? String(localized: "android.feed_choose_city")) {
                    AbIcon("location_on_outlined")
                }
            }
            .buttonStyle(.plain)
            if isChargingSite {
                FormField(String(localized: "android.charging_suggestion_address"), text: $address)
                Text(String(localized: "android.charging_suggestion_help"))
                    .font(.bodySmall)
                    .foregroundStyle(.secondary)
                    .padding(.horizontal, 16)
            } else {
                FormField(String(localized: "android.suggest_cnpj"), text: $cnpj)
                    #if os(iOS)
                    .textInputAutocapitalization(.characters)
                    #endif
                    .autocorrectionDisabled()
            }
        }
        .disabled(queuedProposal != nil)
        outcome
        Button(String(localized: "android.suggest_submit")) { enqueue() }
            .buttonStyle(.abastevoWideFilled)
            .disabled(viewModel.isAuthWorking || queuedProposal != nil)
        Button(String(localized: "android.suggest_new_form")) { resetForm() }
    }

    /// Why the proposal cannot go, or that it arrived.
    @ViewBuilder
    private var outcome: some View {
        if let duplicate {
            warning(String(localized: "android.suggest_duplicate_hint", defaultValue: "Already listed as \(duplicate.name) — review will link duplicates."))
        }
        if let formWarning { warning(formWarning) }
        if sent?.status == .accepted {
            Text(String(localized: "android.suggest_sent")).font(.bodyMedium)
        }
        if needsAccount {
            warning(String(localized: "android.suggest_signin"))
            Button(String(localized: "android.auth_title")) { viewModel.activeSheet = .auth }
        }
    }

    private func warning(_ text: String) -> some View {
        Text(text).font(.bodyMedium).foregroundStyle(AbastevoTheme.error(scheme))
    }

    @ViewBuilder
    private var requests: some View {
        let waiting = queued.filter { item in
            item.receiptId.map { receiptId in !items.contains { $0.id == receiptId } } ?? true
        }
        if !items.isEmpty || !waiting.isEmpty || isLoading || requestNotice != nil {
            Text(String(localized: "android.suggest_mine_title")).font(.titleMedium).accessibilityAddTraits(.isHeader)
        }
        if let requestNotice { PageNotice(text: requestNotice) }
        if isLoading, items.isEmpty { ProgressView().frame(maxWidth: .infinity) }
        ForEach(waiting) { item in
            FormCard { CommunityOutboxRow(viewModel: viewModel, item: item) }
        }
        ForEach(items) { requestCard($0) }
        if scope.offline {
            Text(String(localized: "station.suggestion.status_offline")).font(.bodySmall).foregroundStyle(.secondary)
        }
    }

    private var cancellationPresented: Binding<Bool> {
        Binding(get: { cancellation != nil }, set: { if !$0 { cancellation = nil } })
    }

    private func requestCard(_ item: StationIntakeReceipt) -> some View {
        let title = queued.first(where: { $0.receiptId == item.id })?.stationProposal?.label
            ?? String(localized: "station.suggestion.reference", defaultValue: "Suggestion \(String(item.id.prefix(8)))")
        return FormCard(spacing: 4) {
            Text(title + " · " + stateLabel(item.state)).font(.bodyMedium)
            if let date = item.createdDate {
                Text(date.formatted(date: .abbreviated, time: .shortened)).font(.bodySmall).foregroundStyle(.secondary)
            }
            Button(String(localized: "android.suggest_refresh_status")) { Task { await load(item.id) } }
                .buttonStyle(.abastevoText)
            if item.state == .pending {
                Button(String(localized: "android.suggest_cancel")) { cancellation = item }.buttonStyle(.abastevoText)
            }
        }
        .disabled(isLoading || isCancelling || scope.offline)
    }

    private func enqueue() {
        needsAccount = false
        guard queuedProposal == nil, let municipality else {
            formWarning = String(localized: "android.feed_choose_city")
            return
        }
        do {
            let proposal = try StationIntakeProposal(
                displayName: displayName, municipalityCode: municipality.ibgeCode, state: municipality.state,
                cnpj: isChargingSite ? "" : cnpj, publicAddress: isChargingSite ? address : "",
                chargingSite: isChargingSite
            )
            formWarning = nil
            guard let item = viewModel.identity.enqueueStationSuggestion(proposal) else {
                needsAccount = true
                return
            }
            queuedProposal = item.id
        } catch {
            formWarning = String(localized: "android.suggest_invalid")
        }
    }

    /// A refused proposal keeps what was typed, so the person corrects it and sends it again.
    private func reopenAfterRefusal() {
        guard queuedProposal != nil else { return }
        guard let sent else {
            queuedProposal = nil
            return
        }
        guard sent.status.reopensForm else { return }
        formWarning = IdentityCoordinator.statusLabel(for: sent)
        queuedProposal = nil
    }

    private func resetForm() {
        queuedProposal = nil
        needsAccount = false
        municipality = viewModel.selectedMunicipality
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
            items = items.map { $0.id == row.id ? row : $0 }
        } catch {
            guard original == scope, requestGeneration == token, !Task.isCancelled else { return }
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
            await refresh()
            guard original == scope, !Task.isCancelled else { return }
            requestNotice = String(localized: "station.suggestion.cancelled")
        } catch {
            guard original == scope, !Task.isCancelled else { return }
            if let refusal = error as? SignedTransportError, case .refused(let status, _, _) = refusal,
               status == 404 || status == 409 {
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
    @State private var isOpen = false

    var body: some View {
        Button { isOpen = true } label: { Text(String(localized: "android.station_correction_title")) }
            .buttonStyle(.abastevoWideOutlined)
            .disabled(app.isAuthWorking)
            .sheet(isPresented: $isOpen) { StationCorrectionForm(app: app, dossier: dossier) }
    }
}

/// Anybody may fill the form, as on Android. Sending asks for the account, and only its own requests are listed.
@MainActor
private struct StationCorrectionForm: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var app: AppStateViewModel
    let dossier: StationDossier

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
    @State private var showSignIn = false
    @State private var forbidden = false

    private var scope: AccountDataExportScope? { app.privateAccountScope }
    private var online: Bool { !app.isOfflineSimulation }
    private var station: StationRecord { dossier.station }
    private var openField: Bool { items.contains { $0.field == field && $0.status.isOpen } }
    private var isComplete: Bool {
        StationCorrection.Submission.isComplete(
            stationId: station.id, field: field, input: text, municipalityCode: station.municipalityCode, state: dossier.state
        )
    }

    var body: some View {
        NavigationStack {
            CardPage {
                if app.hasAcceptedTerms {
                    Text(station.name).font(.titleMedium)
                    if !online { Text(String(localized: "correction.offline")).font(.bodySmall) }
                    if let failure { Text(failure).foregroundStyle(AbastevoTheme.error(scheme)) }
                    if needsSignIn {
                        Button(String(localized: "android.notifications_sign_in_action")) { showSignIn = true }
                    }
                    if !needsSignIn && !forbidden {
                        if sent { receipt } else { editor }
                        if scope != nil {
                            if request != nil { ProgressView().frame(maxWidth: .infinity) }
                            history
                        }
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
            .onChange(of: scope) { before, _ in
                // A guest who signed in keeps the text. What an account wrote never meets another one.
                if before == nil {
                    request = Request(.history)
                } else {
                    clearPrivateState()
                    dismiss()
                }
            }
            .onChange(of: online) { _, connected in
                confirm = nil
                request = connected && !needsSignIn && !forbidden ? Request(.history) : nil
            }
            .onDisappear { if !showSignIn { clearPrivateState() } }
            .pageCover(isPresented: $showSignIn, onDismiss: signInClosed) { AuthSheetView(viewModel: app) }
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
                if !text.isEmpty && !isComplete {
                    Text(String(localized: "android.suggest_invalid")).foregroundStyle(AbastevoTheme.error(scheme))
                }
            }
            if openField { Text(String(localized: "correction.open")) }
        }
        .disabled(request != nil)
        VStack(spacing: 4) {
            Button(String(localized: "android.suggest_submit"), action: send)
                .buttonStyle(.abastevoWideFilled)
                .disabled(!isComplete || !online || openField || request != nil || app.isAuthWorking)
            Button(String(localized: "android.action_cancel")) { dismiss() }.buttonStyle(.abastevoWideText)
        }
    }

    private func send() {
        guard online, request == nil else { return }
        guard let scope else {
            showSignIn = true
            return
        }
        guard let draft = StationCorrection.Submission(
            stationId: station.id, field: field, input: text, municipalityCode: station.municipalityCode,
            state: dossier.state, operationId: operationId, scope: scope
        ) else { return }
        request = Request(.submit(draft))
    }

    /// The same account proved itself again: its form and its requests come back.
    private func signInClosed() {
        guard needsSignIn, scope != nil else { return }
        needsSignIn = false
        request = Request(.history)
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
        guard online, let owner = scope, request?.id == command.id, !Task.isCancelled else { return }
        let client = app.communityGateway
        failure = nil
        do {
            let rows: [StationCorrection]
            switch command.action {
            case .history:
                rows = try await client.stationCorrections(stationId: station.id, scope: owner)
            case .submit(let draft):
                let row = try await client.submitStationCorrection(draft)
                rows = [row] + items.filter { $0.id != row.id }
            case .status(let item):
                let row = try await client.stationCorrectionStatus(item, scope: owner)
                rows = items.map { $0.id == row.id ? row : $0 }
            case .cancel(let item):
                let row = try await client.cancelStationCorrection(item, scope: owner)
                rows = items.map { $0.id == row.id ? row : $0 }
            }
            guard online, scope == owner, request?.id == command.id, !Task.isCancelled else { return }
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
            guard online, scope == owner, request?.id == command.id, !Task.isCancelled else { return }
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
