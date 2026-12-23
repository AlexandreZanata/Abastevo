import SwiftUI
import UniformTypeIdentifiers
import AnpFuelCore

/// What the business says about itself on the station page. Android shows the card only when something is there.
struct StationBusinessProfileCard: View {
    let business: [StationBusinessField: String]

    var body: some View {
        StationSectionCard(title: String(localized: "android.station_profile_title")) {
            StationBusinessFields(business: business, titleFont: .labelLarge)
        }
    }
}

#if DEBUG && targetEnvironment(simulator)
/// As on Android, no button of the app leads to the pages of the representation yet. The interface tests open them here.
@MainActor
struct InterfaceRepresentationDoor: View {
    @ObservedObject var viewModel: AppStateViewModel
    let stationId: String
    let fuel: FuelProduct
    @ObservedObject var model: StationBusinessProfileModel
    @State private var showProfile = false

    var body: some View {
        if InterfaceTestData.isActive, ProcessInfo.processInfo.arguments.contains("-AbastevoStationRepresentation") {
            Button(String(localized: "android.station_profile_claim")) { showProfile = true }
                .buttonStyle(.abastevoWideOutlined)
                .accessibilityIdentifier("station-representation")
                .pageCover(isPresented: $showProfile) {
                    StationProfilePage(viewModel: viewModel, stationId: stationId, fuel: fuel, model: model)
                }
        }
    }
}
#endif

private struct StationBusinessFields: View {
    let business: [StationBusinessField: String]
    let titleFont: Font

    var body: some View {
        ForEach(StationBusinessField.allCases) { field in
            if let value = business[field], !value.isEmpty {
                VStack(alignment: .leading, spacing: 4) {
                    Text(field.title).font(titleFont).accessibilityAddTraits(.isHeader)
                    Text(field == .services ? StationServiceText.list(value) : value).font(.bodyLarge).textSelection(.enabled)
                }
            }
        }
    }
}

@MainActor
final class StationBusinessProfileModel: ObservableObject {
    struct Key: Equatable {
        let stationId: String
        let origin: String
        let offline: Bool

        @MainActor
        init(_ stationId: String, on host: AppStateViewModel) {
            self.stationId = stationId
            origin = host.snapshot.apiEnvironment.origin
            offline = host.isOfflineSimulation
        }

        func sameStation(as other: Key?) -> Bool { stationId == other?.stationId && origin == other?.origin }
    }

    @Published private var profile: StationBusinessProfile?
    @Published private(set) var pending = true
    @Published private(set) var stale = false
    private var key: Key?

    func profile(for request: Key) -> StationBusinessProfile? { request.sameStation(as: key) ? profile : nil }

    /// The profile read before stays, marked as old, when a new read is refused.
    func load(_ request: Key, on host: AppStateViewModel) async {
        if !request.sameStation(as: key) { profile = nil }
        key = request
        pending = true
        do {
            let result = try await host.socialReadClient().fetchStationBusinessProfile(stationId: request.stationId)
            guard !Task.isCancelled, key == request else { return }
            profile = result
            stale = false
        } catch {
            guard !Task.isCancelled, key == request else { return }
            stale = profile != nil
        }
        pending = false
    }
}

/// Android's `StationProfileScreen`: the profile of the business, its badge and the way to claim it.
@MainActor
private struct StationProfilePage: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel
    let stationId: String
    let fuel: FuelProduct
    @ObservedObject var model: StationBusinessProfileModel

    private var key: StationBusinessProfileModel.Key { StationBusinessProfileModel.Key(stationId, on: viewModel) }

    var body: some View {
        NavigationStack {
            CardPage {
                if let profile = model.profile(for: key) {
                    content(profile)
                } else if model.pending {
                    SkeletonGroup {
                        SkeletonBlock(width: 240, height: 28)
                        SkeletonBlock()
                        SkeletonBlock()
                        SkeletonBlock(width: 180)
                    }
                } else {
                    Text(String(localized: "android.station_profile_unavailable"))
                    retry
                }
            }
            .rootPageTitle(String(localized: "android.station_profile_title"))
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    PageBackButton { dismiss() }
                }
            }
        }
    }

    private var retry: some View {
        Button(String(localized: "android.action_retry")) { Task { await model.load(key, on: viewModel) } }
            .buttonStyle(.abastevoOutlined)
            .disabled(model.pending || key.offline)
    }

    @ViewBuilder
    private func content(_ profile: StationBusinessProfile) -> some View {
        let isOld = model.stale || key.offline
        StationBrandBanner()
        Text(profile.displayName).font(.headlineSmall).accessibilityAddTraits(.isHeader)
        Text(isOld ? String(localized: "android.station_profile_stale")
             : profile.verifiedRepresentation ? String(localized: "android.station_profile_verified")
             : String(localized: "android.station_profile_unclaimed"))
        if !isOld, profile.verifiedRepresentation, let source = profile.operatorSource {
            Text(sourceLabel(source)).font(.bodySmall).foregroundStyle(AbastevoTheme.muted(scheme))
        }
        Text(String(localized: "android.station_profile_representation_note"))
        if profile.business.isEmpty { Text(String(localized: "android.station_profile_empty")) }
        StationBusinessFields(business: profile.business, titleFont: .titleSmall)
        if isOld { retry }
        NavigationLink {
            StationClaimView(viewModel: viewModel, stationId: stationId, fuel: fuel)
        } label: {
            Text(String(localized: "android.station_profile_claim"))
        }
        .buttonStyle(.abastevoWideOutlined)
        .disabled(isOld || model.pending)
        .accessibilityIdentifier("station-claim")
    }

    private func sourceLabel(_ source: String) -> String {
        switch source {
        case "registry": return String(localized: "station.owner.source_registry")
        case "dou": return String(localized: "station.owner.source_dou")
        default: return String(localized: "station.owner.source_review")
        }
    }
}

@MainActor
private final class StationRepresentationModel: ObservableObject {
    private struct Request {
        let client: CommunityWriteClient
        let scope: String
        let origin: String
        let generation: UUID
    }

    private struct PreparedProof {
        let claim: StationRepresentationClaim
        let bytes: Data
        let operationId: String
    }

    let viewModel: AppStateViewModel
    let stationId: String

    @Published private(set) var claims: [StationRepresentationClaim] = []
    @Published private(set) var selected: StationRepresentationClaim?
    @Published private(set) var ready = false
    @Published private(set) var busy = false
    @Published private(set) var signInRequired = false
    @Published private(set) var proofUnavailable = false
    @Published private(set) var notice: String?
    @Published private(set) var preparedBytes: Int?
    @Published private(set) var managementScopes: Set<String> = []
    @Published private(set) var revision: Int?
    @Published var role = StationClaimRole.manager {
        didSet { if role != oldValue { claimKey = Self.newId() } }
    }
    @Published var fields: [StationBusinessField: String] = [:]
    @Published var reply = ""
    @Published var fuel: FuelProduct

    private var original: [StationBusinessField: String] = [:]
    private var claimKey = StationRepresentationModel.newId()
    private var generation = UUID()
    private var prepared: PreparedProof?
    private var editAttempt: (revision: Int, fields: [StationBusinessField: String], id: String)?
    private var replyAttempt: (fuel: FuelProduct, text: String, id: String)?
    private var nextClaimOperation: (action: String, declaration: String, id: String)?
    private var refreshRequired = false

    init(viewModel: AppStateViewModel, stationId: String, fuel: FuelProduct) {
        self.viewModel = viewModel
        self.stationId = stationId
        self.fuel = fuel
    }

    var identityKey: String {
        [viewModel.currentAccountIdOrNil ?? "", viewModel.snapshot.apiEnvironment.origin,
         viewModel.isOfflineSimulation ? "offline" : "online"].joined(separator: "|")
    }

    var changed: [StationBusinessField: String] { fields.filter { original[$0.key] != $0.value } }
    var canEdit: Bool { !busy && (revision ?? 0) > 0 && managementScopes.contains("profile.edit") }
    var canReply: Bool { !busy && managementScopes.contains("reply.official") }

    func clearPrivateState() {
        generation = UUID()
        claims = []
        selected = nil
        ready = false
        busy = false
        signInRequired = false
        proofUnavailable = false
        notice = nil
        claimKey = Self.newId()
        nextClaimOperation = nil
        clearProof()
        clearManagement()
    }

    private func clearManagement() {
        managementScopes = []
        revision = nil
        fields = [:]
        original = [:]
        reply = ""
        editAttempt = nil
        replyAttempt = nil
        refreshRequired = false
    }

    private func clearProof() {
        prepared = nil
        preparedBytes = nil
    }

    private static func newId() -> String { UUID().uuidString.lowercased() }

    func select(_ claim: StationRepresentationClaim) {
        guard !busy, claims.contains(claim) else { return }
        clearProof()
        selected = claim
        notice = nil
    }

    func refresh() async {
        await perform { request in
            let records = try await request.client.stationClaims(stationId: stationId, expectedScope: request.scope)
            try check(request)
            let old = selected
            claims = records
            selected = records.first { $0.id == old?.id }
            if selected?.declarationId != old?.declarationId { clearProof() }
            ready = true
        }
    }

    func openClaim() async {
        // The list that failed is read again first; its answer says why nothing can be requested.
        if !ready { await refresh() }
        guard ready else { return }
        await perform { request in
            let record = try await request.client.openStationClaim(
                stationId: stationId, role: role, scopes: ["profile.edit", "reply.official"], clientKey: claimKey, expectedScope: request.scope
            )
            try check(request)
            clearProof()
            accept(record)
        }
    }

    func reissue() async {
        guard let selected, selected.canSupplyProof else { return }
        let operation = claimOperation("reissue", selected)
        await perform { request in
            let latest = try await request.client.stationClaim(id: selected.id, expectedScope: request.scope)
            try check(request)
            clearProof()
            if latest.declarationId != selected.declarationId {
                accept(latest)
                nextClaimOperation = nil
                return
            }
            guard latest.canSupplyProof else { throw StationRepresentationError.invalidInput }
            let record = try await request.client.reissueStationClaim(id: latest.id, operationId: operation, expectedScope: request.scope)
            try check(request)
            accept(record)
            nextClaimOperation = nil
        }
    }

    func cancel() async {
        guard let selected, selected.state?.mayCancel == true else { return }
        let operation = claimOperation("cancel", selected)
        await perform { request in
            try await request.client.cancelStationClaim(id: selected.id, operationId: operation, expectedScope: request.scope)
            try check(request)
            claims.removeAll { $0.id == selected.id }
            self.selected = nil
            clearProof()
            claimKey = Self.newId()
            nextClaimOperation = nil
            notice = String(localized: "android.station_claim_cancelled")
        }
    }

    func declarationFile() async -> StationDeclarationFile? {
        guard let selected else { return nil }
        var file: StationDeclarationFile?
        await perform { request in
            let confirmed = try await fresh(selected, request: request)
            file = StationDeclarationFile(bytes: try StationRepresentationRules.declarationData(confirmed.declaration))
        }
        return file
    }

    func importTarget() async -> StationRepresentationClaim? {
        guard !proofUnavailable, let selected else { return nil }
        var result: StationRepresentationClaim?
        await perform { request in
            result = try await fresh(selected, request: request)
        }
        return result
    }

    func readProof(_ url: URL, target: StationRepresentationClaim) async {
        guard !proofUnavailable else { return }
        clearProof()
        await perform { request in
            let confirmed = try await fresh(target, request: request)
            let bytes: Data
            do {
                bytes = try await Task.detached(priority: .userInitiated) {
                    let accessed = url.startAccessingSecurityScopedResource()
                    defer { if accessed { url.stopAccessingSecurityScopedResource() } }
                    guard try url.resourceValues(forKeys: [.contentTypeKey]).contentType?.conforms(to: .pdf) == true else {
                        throw StationRepresentationError.invalidInput
                    }
                    return try StationRepresentationRules.readPdf(from: url)
                }.value
            } catch {
                try check(request)
                notice = String(localized: "android.station_claim_file_unavailable")
                return
            }
            try check(request)
            prepared = PreparedProof(claim: confirmed, bytes: bytes, operationId: Self.newId())
            preparedBytes = bytes.count
            notice = String(localized: "android.station_claim_file_ready")
        }
    }

    func submitProof() async {
        guard !proofUnavailable, let prepared else { return }
        await perform { request in
            _ = try await request.client.submitStationClaimProof(
                claim: prepared.claim, pdf: prepared.bytes, operationId: prepared.operationId, expectedScope: request.scope
            )
            try check(request)
            clearProof()
            notice = String(localized: "android.station_claim_received")
        }
    }

    func documentExported(_ result: Result<URL, Error>) {
        guard ready, viewModel.currentAccountIdOrNil != nil else { return }
        switch result {
        case .success:
            notice = String(localized: "android.station_claim_file_saved")
        case .failure:
            notice = String(localized: "android.station_claim_file_unavailable")
        }
    }

    func refreshManagement() async {
        refreshRequired = false
        await perform(invalid: managementInvalid()) { request in
            let owned = try await request.client.stationClaims(stationId: stationId, expectedScope: request.scope)
            let profile = try await viewModel.socialReadClient().fetchStationBusinessProfile(stationId: stationId)
            try check(request)
            guard let profile else { throw StationRepresentationError.invalidResponse }
            managementScopes = Set(owned.filter { $0.state == .approved }.flatMap(\.scopes))
            updateBusinessProfile(profile)
        }
    }

    func save() async {
        guard canEdit, let revision, StationRepresentationRules.validateBusinessFields(changed) else { return }
        let updates = changed
        let previous = editAttempt
        let id = previous?.revision == revision && previous?.fields == updates ? previous?.id ?? Self.newId() : Self.newId()
        editAttempt = (revision, updates, id)
        await perform(invalid: managementInvalid()) { request in
            _ = try await request.client.editStationBusinessProfile(
                stationId: stationId, revision: revision, fields: updates, operationId: id, expectedScope: request.scope
            )
            let profile = try await viewModel.socialReadClient().fetchStationBusinessProfile(stationId: stationId)
            try check(request)
            if let profile {
                updateBusinessProfile(profile)
                notice = String(localized: "android.station_management_saved")
            } else {
                managementScopes = []
                notice = String(localized: "android.station_management_changed")
            }
            editAttempt = nil
        }
    }

    func sendReply() async {
        guard canReply, !refreshRequired, PortableText.isValidComment(reply) else { return }
        let draft = PortableText.normalize(reply)
        let previous = replyAttempt
        let id = previous?.fuel == fuel && previous?.text == draft ? previous?.id ?? Self.newId() : Self.newId()
        replyAttempt = (fuel, draft, id)
        await perform(invalid: managementInvalid()) { request in
            do {
                _ = try await request.client.replyAsStation(
                    stationId: stationId, product: fuel, text: draft, operationId: id, expectedScope: request.scope
                )
            } catch {
                let failure = StationRepresentationError.from(error)
                switch failure {
                case .offline, .unavailable, .invalidResponse, .refused(status: 503, code: _, retryAfterSeconds: _):
                    refreshRequired = true
                default: break
                }
                throw failure
            }
            try check(request)
            reply = ""
            replyAttempt = nil
            notice = String(localized: "android.station_management_reply_sent")
        }
    }

    private func managementInvalid() -> String { String(localized: "android.station_management_invalid") }

    private func updateBusinessProfile(_ profile: StationBusinessProfile) {
        fields = profile.business
        original = profile.business
        revision = profile.revision
    }

    private func accept(_ record: StationRepresentationClaim) {
        claims.removeAll { $0.id == record.id }
        claims.insert(record, at: 0)
        selected = record
    }

    private func claimOperation(_ action: String, _ record: StationRepresentationClaim) -> String {
        if let last = nextClaimOperation, last.action == action, last.declaration == record.declarationId { return last.id }
        let id = Self.newId()
        nextClaimOperation = (action, record.declarationId, id)
        return id
    }

    private func fresh(_ target: StationRepresentationClaim, request: Request) async throws -> StationRepresentationClaim {
        let record = try await request.client.stationClaim(id: target.id, expectedScope: request.scope)
        try check(request)
        guard selected?.id == target.id, record.stationId == stationId,
              record.declarationId == target.declarationId, record.canSupplyProof(at: Date()) else {
            clearProof()
            throw StationRepresentationError.invalidInput
        }
        return record
    }

    private func perform(
        invalid: String = String(localized: "android.station_claim_invalid"), _ action: (Request) async throws -> Void
    ) async {
        guard !busy else { return }
        let client = viewModel.communityGateway
        guard viewModel.currentAccountIdOrNil != nil, let scope = client.transport.ownerScope() else {
            clearPrivateState()
            signInRequired = true
            return
        }
        guard !viewModel.isOfflineSimulation else {
            clearPrivateState()
            notice = String(localized: "android.station_profile_unavailable")
            return
        }
        let request = Request(client: client, scope: scope, origin: client.transport.origin, generation: generation)
        busy = true
        notice = nil
        defer { if generation == request.generation { busy = false } }
        do {
            try await action(request)
        } catch {
            guard (try? check(request)) != nil else { return }
            let failure = StationRepresentationError.from(error)
            if failure.integrationPending {
                clearPrivateState()
                notice = String(localized: "station.owner.integration_pending")
                return
            }
            if failure.proofStorageUnavailable {
                clearProof()
                proofUnavailable = true
                notice = String(localized: "station.owner.proof_unavailable")
                return
            }
            switch failure {
            case .signInRequired, .refused(status: 401, code: _, retryAfterSeconds: _):
                clearPrivateState()
                signInRequired = true
                notice = String(localized: "android.station_claim_sign_in")
            case .refused(status: 403, code: _, retryAfterSeconds: _), .refused(status: 404, code: _, retryAfterSeconds: _):
                clearPrivateState()
                notice = String(localized: "android.station_claim_refused")
            case .refused(status: 409, code: "profile.stale", retryAfterSeconds: _):
                managementScopes = []
                notice = String(localized: "android.station_management_changed")
            case .refused(status: 409, code: "claim.busy-retry", retryAfterSeconds: _):
                notice = String(localized: "station.owner.claim_busy")
            case .refused(status: 429, code: _, retryAfterSeconds: _):
                notice = String(localized: "station.owner.claim_quota")
            case .invalidInput, .refused(status: 400, code: _, retryAfterSeconds: _),
                 .refused(status: 409, code: _, retryAfterSeconds: _):
                clearProof()
                notice = invalid
            default:
                managementScopes = []
                notice = String(localized: "android.station_management_unavailable")
            }
        }
    }

    private func check(_ request: Request) throws {
        guard !Task.isCancelled, generation == request.generation, !viewModel.isOfflineSimulation,
              viewModel.snapshot.apiEnvironment.origin == request.origin, viewModel.currentAccountIdOrNil != nil,
              viewModel.communityGateway.transport.ownerScope() == request.scope else {
            throw StationRepresentationError.ownerChanged
        }
    }
}

/// Android's `StationClaimScreen`: ask to represent the station, prove it with a signed PDF and follow the review.
private struct StationClaimView: View {
    @Environment(\.scenePhase) private var scenePhase
    @ObservedObject var viewModel: AppStateViewModel
    @StateObject private var model: StationRepresentationModel
    @State private var showSignIn = false
    @State private var showManagement = false
    @State private var importing = false
    @State private var exporting = false
    @State private var importClaim: StationRepresentationClaim?
    @State private var exportFile: StationDeclarationFile?
    @State private var confirmCancel = false
    @State private var leftApp = false

    init(viewModel: AppStateViewModel, stationId: String, fuel: FuelProduct) {
        self.viewModel = viewModel
        self._model = StateObject(wrappedValue: StationRepresentationModel(viewModel: viewModel, stationId: stationId, fuel: fuel))
    }

    var body: some View {
        CardPage {
            Text(String(localized: "android.station_claim_explanation"))
            Text(String(localized: "android.station_claim_privacy"))
            StationRepresentationStatus(model: model) { showSignIn = true }
            if !model.signInRequired { request }
            Button(String(localized: "android.station_claim_refresh")) { Task { await model.refresh() } }
                .disabled(model.busy)
            ForEach(model.claims) { claim in
                Button(claim.state.title) { model.select(claim) }
                    .accessibilityAddTraits(model.selected?.id == claim.id ? .isSelected : [])
                    .disabled(model.busy)
            }
            if let claim = model.selected {
                StationClaimDetails(claim: claim, model: model, exportDeclaration: exportDeclaration, pickProof: pickProof,
                                    manage: { showManagement = true }, cancel: { confirmCancel = true })
            }
        }
        .pageTitle(String(localized: "android.station_claim_title"))
        .navigationDestination(isPresented: $showManagement) { StationManagementView(viewModel: viewModel, model: model) }
        .task(id: model.identityKey) {
            model.clearPrivateState()
            importClaim = nil
            exportFile = nil
            importing = false
            exporting = false
            showManagement = false
            await model.refresh()
        }
        .onChange(of: scenePhase) { _, phase in returned(phase) }
        .pageCover(isPresented: $showSignIn) { AuthSheetView(viewModel: viewModel) }
        .fileImporter(isPresented: $importing, allowedContentTypes: [.pdf]) { result in
            guard let target = importClaim else { return }
            importClaim = nil
            if case .success(let url) = result { Task { await model.readProof(url, target: target) } }
        }
        .fileExporter(isPresented: $exporting, document: exportFile, contentType: .plainText, defaultFilename: "declaration.txt") { result in
            model.documentExported(result)
            exportFile = nil
        }
        .confirmationDialog(String(localized: "android.station_claim_cancel_question"), isPresented: $confirmCancel, titleVisibility: .visible) {
            Button(String(localized: "android.station_claim_cancel_confirm"), role: .destructive) { Task { await model.cancel() } }
            Button(String(localized: "android.action_back"), role: .cancel) {}
        }
    }

    @ViewBuilder
    private var request: some View {
        Text(String(localized: "android.station_claim_role")).accessibilityAddTraits(.isHeader)
        VStack(alignment: .leading, spacing: 4) {
            ForEach([StationClaimRole.manager, .administrator]) { role in
                PillButton(title: role.title, selected: model.role == role) { model.role = role }
            }
        }
        .disabled(model.busy)
        Text(String(localized: "android.station_claim_scopes"))
        Button(String(localized: "android.station_claim_open")) { Task { await model.openClaim() } }
            .buttonStyle(.abastevoWideFilled)
            .disabled(model.busy)
    }

    private func exportDeclaration() {
        Task {
            exportFile = await model.declarationFile()
            exporting = exportFile != nil
        }
    }

    private func pickProof() {
        Task {
            importClaim = await model.importTarget()
            importing = importClaim != nil
        }
    }

    /// The review can answer while the reader signs the file in another app.
    private func returned(_ phase: ScenePhase) {
        if phase == .background { leftApp = true }
        guard phase == .active, leftApp else { return }
        leftApp = false
        if !importing, !exporting, !showManagement { Task { await model.refresh() } }
    }
}

/// Progress, the last answer and the way to sign in, shared by the claim and the management page.
private struct StationRepresentationStatus: View {
    @ObservedObject var model: StationRepresentationModel
    let signIn: () -> Void

    var body: some View {
        if model.busy { ProgressView() }
        if let notice = model.notice { Text(notice) }
        if model.signInRequired {
            if model.notice == nil { Text(String(localized: "android.station_claim_sign_in")) }
            Button(String(localized: "android.station_claim_login"), action: signIn).buttonStyle(.abastevoFilled)
        }
    }
}

private struct StationClaimDetails: View {
    let claim: StationRepresentationClaim
    @ObservedObject var model: StationRepresentationModel
    let exportDeclaration: () -> Void
    let pickProof: () -> Void
    let manage: () -> Void
    let cancel: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text(claim.state.title).font(.titleMedium).accessibilityAddTraits(.isHeader)
            if let answer = claim.reviewMessage { Text(answer).textSelection(.enabled) }
            if claim.canSupplyProof(at: Date()) && !model.proofUnavailable { proof }
            if claim.canSupplyProof {
                Button(String(localized: "android.station_claim_reissue")) { Task { await model.reissue() } }
            }
            if claim.state == .approved {
                Button(String(localized: "android.station_profile_claim"), action: manage)
            }
            if claim.state?.mayCancel == true {
                Button(String(localized: "android.station_claim_cancel"), action: cancel).buttonStyle(.abastevoOutlined)
            }
        }
        .disabled(model.busy)
    }

    @ViewBuilder
    private var proof: some View {
        Text(String(localized: "android.station_claim_export_help"))
        Text(claim.declaration).font(.bodySmall).textSelection(.enabled)
        Button(String(localized: "android.station_claim_export"), action: exportDeclaration)
        Button(String(localized: "android.station_claim_pick"), action: pickProof)
        if let bytes = model.preparedBytes {
            Text(String(localized: "android.station_claim_ready_bytes", defaultValue: "Selected PDF: \(bytes) bytes. Confirm before sending."))
            Button(String(localized: "android.station_claim_send")) { Task { await model.submitProof() } }
                .buttonStyle(.abastevoWideFilled)
        }
    }
}

/// Android's `StationManagementScreen`: the approved representative edits the profile and answers in public.
private struct StationManagementView: View {
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var model: StationRepresentationModel
    @State private var showSignIn = false

    private static let written: [StationBusinessField] = [.openingHours, .phone, .website, .description]

    var body: some View {
        CardPage {
            Text(String(localized: "android.station_management_server"))
            Text(String(localized: "android.station_management_canonical"))
            StationRepresentationStatus(model: model) { showSignIn = true }
            Button(String(localized: "android.station_claim_refresh")) { Task { await model.refreshManagement() } }
                .buttonStyle(.abastevoOutlined)
                .disabled(model.busy)
            if !model.busy && model.managementScopes.isEmpty { Text(String(localized: "android.station_management_no_scope")) }
            if model.managementScopes.contains("profile.edit") { profile }
            if model.managementScopes.contains("reply.official") { reply }
            Text(String(localized: "android.station_management_other")).font(.titleMedium).accessibilityAddTraits(.isHeader)
            Text(String(localized: "android.station_management_other_unavailable"))
        }
        .pageTitle(String(localized: "android.station_management_title"))
        .task { await model.refreshManagement() }
        .pageCover(isPresented: $showSignIn) { AuthSheetView(viewModel: viewModel) }
    }

    private var profile: some View {
        VStack(alignment: .leading, spacing: 12) {
            ForEach(Self.written) { field in
                FormField(field.title, text: fieldBinding(field), axis: .vertical).lineLimit(1...5)
            }
            StationServiceChips(codes: fieldBinding(.services))
            if !model.changed.isEmpty && !StationRepresentationRules.validateBusinessFields(model.changed) {
                Text(String(localized: "android.station_management_invalid")).font(.bodySmall)
            }
            Button(String(localized: "android.station_management_save")) { Task { await model.save() } }
                .buttonStyle(.abastevoWideFilled)
                .disabled(!StationRepresentationRules.validateBusinessFields(model.changed))
        }
        .disabled(!model.canEdit)
    }

    private var reply: some View {
        let count = PortableText.countScalars(PortableText.normalize(model.reply))
        return VStack(alignment: .leading, spacing: 12) {
            Text(String(localized: "android.station_management_reply")).accessibilityAddTraits(.isHeader)
            FlowRow {
                ForEach(FuelProduct.allCases) { fuel in
                    PillButton(title: fuel.localizedName, selected: model.fuel == fuel) { model.fuel = fuel }
                }
            }
            FormField(String(localized: "android.station_management_reply_text"), text: $model.reply, axis: .vertical).lineLimit(1...5)
            Text(String(localized: "android.station_management_reply_count", defaultValue: "\(count) / 280 characters"))
            Button(String(localized: "android.station_management_publish")) { Task { await model.sendReply() } }
                .buttonStyle(.abastevoWideFilled)
                .disabled(!PortableText.isValidComment(model.reply))
        }
        .disabled(!model.canReply)
    }

    private func fieldBinding(_ field: StationBusinessField) -> Binding<String> {
        Binding(
            get: { model.fields[field] ?? "" },
            set: { if $0.utf16.count <= 1_024 { model.fields[field] = $0 } }
        )
    }
}

/// The services a station offers, sent as sorted codes separated by commas.
private struct StationServiceChips: View {
    @Binding var codes: String

    private var chosen: Set<String> {
        Set(codes.split(separator: ",").map { $0.trimmingCharacters(in: .whitespaces) }.filter { !$0.isEmpty })
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(String(localized: "android.station_profile_services"))
                .accessibilityAddTraits(.isHeader)
            FlowRow {
                ForEach(StationServiceText.order, id: \.self) { service in
                    PillButton(title: StationServiceText.label(service), selected: chosen.contains(service)) {
                        codes = chosen.symmetricDifference([service]).sorted().joined(separator: ",")
                    }
                }
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}

private enum StationServiceText {
    /// The order of Android's chips.
    static let order = [
        "fuel", "convenience", "carwash", "tire-service", "oil-change", "restaurant", "atm", "restroom", "wifi", "parking",
    ]

    /// The server keeps codes; the reader sees names.
    static func list(_ codes: String) -> String {
        codes.split(separator: ",").map { $0.trimmingCharacters(in: .whitespaces) }
            .map { order.contains($0) ? label($0) : $0 }
            .joined(separator: ", ")
    }

    static func label(_ service: String) -> String {
        switch service {
        case "fuel": return String(localized: "android.station_service_fuel")
        case "convenience": return String(localized: "android.station_service_convenience")
        case "carwash": return String(localized: "android.station_service_carwash")
        case "tire-service": return String(localized: "android.station_service_tires")
        case "oil-change": return String(localized: "android.station_service_oil")
        case "restaurant": return String(localized: "android.station_service_restaurant")
        case "atm": return String(localized: "android.station_service_atm")
        case "restroom": return String(localized: "android.station_service_restroom")
        case "wifi": return String(localized: "android.station_service_wifi")
        default: return String(localized: "android.station_service_parking")
        }
    }
}

private struct StationDeclarationFile: FileDocument {
    static var readableContentTypes: [UTType] { [.plainText] }
    let bytes: Data

    init(bytes: Data) {
        self.bytes = bytes
    }

    init(configuration: ReadConfiguration) throws {
        guard let bytes = configuration.file.regularFileContents, bytes.count <= 8_192 * 4 else {
            throw StationRepresentationError.invalidInput
        }
        self.bytes = bytes
    }

    func fileWrapper(configuration: WriteConfiguration) throws -> FileWrapper {
        FileWrapper(regularFileWithContents: bytes)
    }
}

private extension StationBusinessField {
    var title: String {
        switch self {
        case .openingHours: return String(localized: "android.station_profile_hours")
        case .services: return String(localized: "android.station_profile_services")
        case .phone: return String(localized: "android.station_profile_phone")
        case .website: return String(localized: "android.station_profile_website")
        case .description: return String(localized: "android.station_profile_description")
        }
    }
}

private extension StationClaimRole {
    var title: String {
        switch self {
        case .administrator: return String(localized: "android.station_claim_administrator")
        case .manager: return String(localized: "android.station_claim_manager")
        }
    }
}

private extension Optional where Wrapped == StationClaimState {
    var title: String {
        switch self {
        case .draft?, .awaitingProof?: return String(localized: "android.station_claim_draft")
        case .checking?, .inReview?: return String(localized: "android.station_claim_review")
        case .needsInformation?: return String(localized: "android.station_claim_needs_info")
        case .approved?: return String(localized: "android.station_claim_approved")
        case .denied?: return String(localized: "android.station_claim_denied")
        case .cancelled?: return String(localized: "android.station_claim_cancelled")
        case .expired?: return String(localized: "android.station_claim_expired")
        case nil: return String(localized: "android.station_claim_unknown")
        }
    }
}
