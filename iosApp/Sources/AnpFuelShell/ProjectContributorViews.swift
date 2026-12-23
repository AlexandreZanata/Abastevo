import AnpFuelCore
import Combine
import Foundation
import SwiftUI
#if os(iOS)
import UIKit
#endif

@MainActor
private final class ContributorOwnerModel: ObservableObject {
    @Published private(set) var scope: AccountDataExportScope?
    @Published private(set) var claims: [ProjectClaim] = []
    @Published private(set) var issued: ProjectIssuedCode?
    @Published private(set) var profile: ProjectOwnerProfile?
    @Published var draft = ProjectProfileDraft()
    @Published var login = ""
    @Published var gist = ""
    @Published var notice: String?
    @Published private(set) var busy = false
    @Published private(set) var loaded = false
    @Published private(set) var requiresRead = false
    /// The last save was accepted and nothing changed since.
    @Published private(set) var saved = false
    private var operation: (login: String, id: String)?
    private var generation = UUID()
    private var task: Task<Void, Never>?

    func clear() {
        generation = UUID()
        task?.cancel()
        task = nil
        scope = nil
        login = ""
        gist = ""
        notice = nil
        profile = nil
        draft = ProjectProfileDraft()
        operation = nil
        claims = []
        issued = nil
        busy = false
        loaded = false
        requiresRead = false
        saved = false
    }

    func start(on app: AppStateViewModel, editing: Bool) {
        clear()
        guard let owner = app.accountDataExportScope else { return }
        scope = owner
        run(editing ? .profile : .claims, on: app)
    }

    func requestCode(on app: AppStateViewModel) {
        let name = login.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        guard ProjectContributorWire.validLogin(name) else {
            notice = String(localized: "android.claim_invalid")
            return
        }
        let id = operation?.login == name ? operation?.id : nil
        let key = id ?? UUID().uuidString.lowercased()
        operation = (name, key)
        run(.open(login: name, operationID: key), on: app)
    }

    func dismissCode() { issued = nil }

    /// The person types again after an answer.
    func edited() {
        guard !requiresRead else { return }
        notice = nil
        saved = false
    }

    func run(_ action: ProjectContributorAction, on app: AppStateViewModel) {
        guard !busy, let owner = scope, owner == app.accountDataExportScope,
              !action.isMutation || (loaded && !requiresRead) else { return }
        let token = UUID()
        generation = token
        let gateway = app.communityGateway
        busy = true
        notice = nil
        saved = false
        requiresRead = false
        task = Task { [weak self, weak app] in
            guard let self, let app else { return }
            defer { if self.generation == token { self.busy = false } }
            @MainActor func current() -> Bool {
                !Task.isCancelled && self.generation == token && self.scope == owner && app.accountDataExportScope == owner
            }
            guard current() else { return }
            var rereading = false
            do {
                let result = try await gateway.projectContributors(action, owner: owner)
                guard current() else { return }
                switch result {
                case .claims(let rows):
                    self.accept(rows)
                case .profile(let profile):
                    self.profile = profile
                    self.draft = profile.draft
                    if case .save = action { self.saved = true }
                case .issued(let issued):
                    self.issued = issued
                    self.operation = nil
                    self.login = ""
                case .changed:
                    self.issued = nil
                    self.gist = ""
                }
                switch result {
                case .issued, .changed:
                    rereading = true
                    guard case .claims(let rows) = try await gateway.projectContributors(.claims, owner: owner),
                          current() else { return }
                    self.accept(rows)
                default: break
                }
                self.loaded = true
            } catch {
                guard current() else { return }
                self.failure(error, action: action, rereading: rereading)
            }
        }
    }

    private func accept(_ rows: [ProjectClaim]) {
        claims = rows
        if let issued, !rows.contains(where: { $0.id == issued.claimId && $0.isPending }) {
            self.issued = nil
        }
        if rows.contains(where: \.isPending) { operation = nil }
        gist = ""
    }

    private func failure(_ error: Error, action: ProjectContributorAction, rereading: Bool) {
        let editing: Bool
        switch action {
        case .profile, .save: editing = true
        default: editing = false
        }
        if rereading {
            requiresRead = true
            notice = String(localized: "contributors.private.reload")
            return
        }
        if let transport = error as? SignedTransportError {
            switch transport {
            case .offline:
                notice = String(localized: "android.contributors_offline")
                return
            case .sessionRequired:
                notice = String(localized: "android.claim_signed_out")
                return
            case .refused(let status, let code, _):
                switch status {
                case 400: notice = editing ? String(localized: "android.contributors_error") : String(localized: "android.claim_invalid")
                case 401: notice = String(localized: "android.claim_signed_out")
                case 403: notice = editing ? String(localized: "android.profile_forbidden") : String(localized: "android.contributors_denied")
                case 404, 409:
                    requiresRead = true
                    if editing {
                        notice = String(localized: "android.profile_conflict")
                    } else if code == "contributor.conflict", case .open = action {
                        notice = String(localized: "android.claim_conflict")
                    } else {
                        notice = String(localized: "contributors.private.reload")
                    }
                case 429: notice = editing ? String(localized: "android.profile_quota") : String(localized: "android.claim_quota")
                default:
                    requiresRead = action.isMutation
                    notice = String(localized: "android.contributors_error")
                }
                return
            default: break
            }
        }
        requiresRead = action.isMutation
        notice = requiresRead ? String(localized: "contributors.private.reload") : String(localized: "android.contributors_error")
    }
}

/// Claims of a GitHub login, or with `editing` the public profile that a claim opens.
@MainActor
struct ContributorSelfView: View {
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var app: AppStateViewModel
    let editing: Bool
    @StateObject private var model = ContributorOwnerModel()
    @Environment(\.scenePhase) private var phase
    @State private var withdrawal: ProjectClaim?
    @State private var attemptedSave = false
    @State private var visible = false

    var body: some View {
        CardPage(spacing: 16) {
            if phase == .background {
                EmptyView()
            } else if app.isOfflineSimulation {
                message(String(localized: "android.contributors_offline"))
            } else if app.accountDataExportScope == nil {
                message(String(localized: "android.claim_signed_out"), actionLabel: String(localized: "android.profile_action_sign_in")) {
                    app.activeSheet = .auth
                }
            } else if model.scope == app.accountDataExportScope {
                if !model.loaded && model.busy {
                    SkeletonGroup {
                        SkeletonCard(height: 96)
                        SkeletonCard(height: 64)
                    }
                } else if let notice = model.notice, !model.loaded || model.requiresRead {
                    message(notice, actionLabel: String(localized: "android.contributors_retry")) {
                        model.run(editing ? .profile : .claims, on: app)
                    }
                } else if model.loaded {
                    if let notice = model.notice { problem(notice) }
                    if editing { profileFields.disabled(model.busy) } else { claims.disabled(model.busy) }
                }
            }
        }
        .refreshable {
            guard model.scope != nil, !model.busy else { return }
            model.run(editing ? .profile : .claims, on: app)
        }
        .privacySensitive()
        .pageTitle(editing ? String(localized: "android.contributor_profile_screen_title") : String(localized: "android.claim_screen_title"))
        .onAppear {
            visible = true
            restart()
        }
        .onDisappear {
            visible = false
            clear()
        }
        .onChange(of: app.accountDataExportScope) { _, _ in restart() }
        .onChange(of: model.draft) { _, next in
            if model.profile?.draft != next { model.edited() }
        }
        .onChange(of: phase) { _, next in
            if next == .background { clear() }
            if next == .active && model.scope == nil { restart() }
        }
        .confirmationDialog(
            String(localized: "android.claim_withdraw_button"),
            isPresented: Binding(get: { withdrawal != nil }, set: { if !$0 { withdrawal = nil } }),
            presenting: withdrawal
        ) { claim in
            Button(String(localized: "android.claim_withdraw_button"), role: .destructive) { model.run(.withdraw(claim), on: app) }
            Button(String(localized: "android.action_cancel"), role: .cancel) {}
        }
    }

    private func clear() {
        withdrawal = nil
        attemptedSave = false
        model.clear()
    }

    private func restart() {
        clear()
        if visible, phase != .background { model.start(on: app, editing: editing) }
    }

    /// Takes the place of the page, as on Android: what happened and the way on.
    private func message(_ text: String, actionLabel: String? = nil, action: @escaping () -> Void = {}) -> some View {
        VStack(spacing: 8) {
            Text(text).font(.bodyLarge).multilineTextAlignment(.center)
            if let actionLabel { Button(actionLabel, action: action).buttonStyle(.abastevoFilled) }
        }
        .frame(maxWidth: .infinity)
    }

    /// A refusal that keeps the page, so nothing typed is lost.
    private func problem(_ text: String) -> some View {
        Text(text).font(.bodyMedium).foregroundStyle(AbastevoTheme.error(scheme))
    }

    // MARK: - Claims

    @ViewBuilder
    private var claims: some View {
        if let issued = model.issued { issuedCode(issued.code) }
        VStack(alignment: .leading, spacing: 8) {
            FormField(String(localized: "android.claim_login_label"), text: $model.login)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
            Button(String(localized: "android.claim_open_button")) { model.requestCode(on: app) }
                .buttonStyle(.abastevoFilled)
        }
        if model.claims.isEmpty {
            Text(String(localized: "android.claim_empty")).font(.bodyMedium).foregroundStyle(AbastevoTheme.muted(scheme))
        }
        ForEach(model.claims) { claim in card(claim) }
        NavigationLink(String(localized: "android.claim_edit_profile_button")) {
            ContributorSelfView(app: app, editing: true)
        }
    }

    private func issuedCode(_ code: String) -> some View {
        FormCard(spacing: 8) {
            Text(String(localized: "android.claim_code_title")).font(.titleMedium).accessibilityAddTraits(.isHeader)
            Text(code).font(.bodyLarge).textSelection(.enabled)
            Text(String(localized: "android.claim_code_instructions")).font(.bodySmall)
            FlowRow {
                Button(String(localized: "android.claim_copy_button")) { copy(code) }.buttonStyle(.abastevoFilled)
                Button(String(localized: "android.claim_dismiss_button")) { model.dismissCode() }.buttonStyle(.abastevoText)
            }
        }
    }

    private func card(_ claim: ProjectClaim) -> some View {
        FormCard(spacing: 8) {
            Text(claim.githubLogin).font(.titleMedium)
            Text(stateLabel(claim.state)).font(.bodySmall).foregroundStyle(AbastevoTheme.muted(scheme))
            if let expiry = claim.expiry {
                Text(String(localized: "contributors.claim.expires") + " " + expiry.formatted(date: .abbreviated, time: .shortened))
                    .font(.bodySmall)
                    .foregroundStyle(AbastevoTheme.muted(scheme))
            }
            if let gist = claim.gistId {
                Text(String(localized: "android.claim_gist_label") + " · " + gist).font(.bodySmall)
                Text(claim.isProofVerified
                     ? String(localized: "contributors.claim.verified") : String(localized: "contributors.claim.unverified"))
                    .font(.bodySmall)
            }
            if claim.isPending { pendingActions(claim) }
        }
    }

    @ViewBuilder
    private func pendingActions(_ claim: ProjectClaim) -> some View {
        if model.issued?.claimId != claim.id, let code = claim.code {
            Text(code).font(.bodyLarge).textSelection(.enabled)
            Text(String(localized: "android.claim_code_instructions")).font(.bodySmall)
            Button(String(localized: "android.claim_copy_button")) { copy(code) }.buttonStyle(.abastevoText)
        }
        FormField(String(localized: "android.claim_gist_label"), text: $model.gist)
            .textInputAutocapitalization(.never)
            .autocorrectionDisabled()
        FlowRow {
            Button(String(localized: "android.claim_prove_button")) { prove(claim) }.buttonStyle(.abastevoFilled)
            Button(String(localized: "android.claim_withdraw_button")) { withdrawal = claim }.buttonStyle(.abastevoOutlined)
        }
    }

    private func prove(_ claim: ProjectClaim) {
        let gist = model.gist.trimmingCharacters(in: .whitespacesAndNewlines)
        if ProjectContributorWire.validGist(gist) {
            model.run(.proof(claim, gist: gist), on: app)
        } else {
            model.notice = String(localized: "android.claim_invalid")
        }
    }

    /// The code stays on this device and leaves the clipboard after two minutes.
    private func copy(_ code: String) {
        #if os(iOS)
        UIPasteboard.general.setItems(
            [["public.utf8-plain-text": code]], options: [.localOnly: true, .expirationDate: Date().addingTimeInterval(120)]
        )
        #endif
    }

    private func stateLabel(_ state: String) -> String {
        switch state {
        case "PENDING": return String(localized: "android.claim_state_pending")
        case "APPROVED": return String(localized: "android.claim_state_approved")
        case "REJECTED": return String(localized: "android.claim_state_rejected")
        case "WITHDRAWN": return String(localized: "android.claim_state_withdrawn")
        case "EXPIRED": return String(localized: "android.claim_state_expired")
        default: return String(localized: "android.contributors_error")
        }
    }

    // MARK: - Public profile

    @ViewBuilder
    private var profileFields: some View {
        if model.profile?.exists == false {
            Text(String(localized: "android.profile_empty")).font(.bodyMedium).foregroundStyle(AbastevoTheme.muted(scheme))
        }
        FormField(String(localized: "android.profile_name_label"), text: $model.draft.displayName)
        handleFields($model.draft.first)
        handleFields($model.draft.second)
        Toggle(String(localized: "android.profile_visibility_label"), isOn: Binding(
            get: { model.draft.isPublic },
            set: {
                model.draft.isPublic = $0
                model.draft.consent = false
            }
        ))
        consent
        Toggle(String(localized: "android.profile_roles_label"), isOn: $model.draft.showRoles)
        if let roles = model.profile?.roles, !roles.isEmpty {
            VStack(alignment: .leading, spacing: 4) {
                ForEach(roles, id: \.self) { Text($0).font(.bodyMedium) }
            }
        }
        if attemptedSave, let issue = model.draft.issue {
            Text(label(issue)).font(.bodySmall).foregroundStyle(AbastevoTheme.error(scheme))
        }
        if model.saved { Text(String(localized: "android.profile_saved")).font(.bodySmall) }
        Button(String(localized: "android.profile_save_button")) {
            attemptedSave = true
            guard model.draft.issue == nil else { return }
            model.run(.save(model.draft), on: app)
        }
        .buttonStyle(.abastevoWideFilled)
    }

    /// Its own tick: turning the profile public never carries an earlier consent along.
    private var consent: some View {
        Button { model.draft.consent.toggle() } label: {
            HStack(spacing: 8) {
                AbIcon(model.draft.consent ? "check_box" : "check_box_outline_blank")
                Text(String(localized: "android.profile_consent_text"))
                    .font(.bodySmall)
                    .multilineTextAlignment(.leading)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            .foregroundStyle(AbastevoTheme.primary(scheme))
            .frame(minHeight: 48)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(model.draft.consent ? [.isToggle, .isSelected] : .isToggle)
    }

    private func label(_ issue: ProjectProfileDraft.Issue) -> String {
        switch issue {
        case .name: return String(localized: "android.profile_name_error")
        case .links: return String(localized: "android.profile_links_error")
        case .consent: return String(localized: "android.profile_consent_error")
        }
    }

    private func handleFields(_ binding: Binding<ProjectHandle>) -> some View {
        VStack(spacing: 8) {
            CardPicker(String(localized: "android.profile_platform_label"), selection: binding.platform) {
                ForEach(ProjectHandle.platforms, id: \.self) { platform in Text(platform).tag(platform) }
            }
            FormField(String(localized: "android.profile_handle_label"), text: binding.handle)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
        }
    }
}
