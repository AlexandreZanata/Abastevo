import AnpFuelCore
import Combine
import Foundation
import SwiftUI
#if os(iOS)
import UIKit
#endif

/// The anonymous credits list never uses the private owner client.
@MainActor
public struct ContributorsSheetView: View {
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var viewModel: AppStateViewModel
    @State private var items: [PublicContributor] = []
    @State private var cursor: String?
    @State private var consumed = Set<String>()
    @State private var loading = false
    @State private var failure: String?
    @State private var generation = UUID()
    @State private var task: Task<Void, Never>?

    private struct Context: Equatable {
        let origin: String
        let offline: Bool
    }

    private var context: Context {
        Context(origin: viewModel.snapshot.apiEnvironment.origin, offline: viewModel.isOfflineSimulation)
    }

    public var body: some View {
        NavigationStack {
            CardPage {
                if !items.isEmpty {
                    claimLink
                    ForEach(items.indices, id: \.self) { index in
                        publicRow(items[index])
                    }
                }
                if loading {
                    ProgressView().frame(maxWidth: .infinity)
                } else if let failure {
                    VStack(spacing: 8) {
                        Text(failure).font(.bodyLarge).multilineTextAlignment(.center)
                        Button(String(localized: "android.contributors_retry")) { read(reset: true) }.buttonStyle(.abastevoFilled)
                    }
                    .frame(maxWidth: .infinity)
                } else if items.isEmpty && cursor == nil {
                    emptyState
                } else if cursor != nil {
                    Button(String(localized: "android.contributors_load_more")) { read(reset: false) }
                        .buttonStyle(.abastevoWideOutlined)
                }
            }
            .rootPageTitle(String(localized: "android.contributors_screen_title"))
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    PageBackButton { dismiss() }
                }
            }
            .onAppear { read(reset: true) }
            .onChange(of: context) { _, _ in read(reset: true) }
            .onDisappear {
                generation = UUID()
                task?.cancel()
            }
            .refreshable {
                read(reset: true)
                await task?.value
            }
        }
    }

    private var claimLink: some View {
        NavigationLink(String(localized: "android.claim_entry_button")) {
            ContributorSelfView(app: viewModel, editing: false)
        }
        .buttonStyle(.abastevoWideOutlined)
    }

    /// The first contributor must be able to claim while the list is empty.
    private var emptyState: some View {
        VStack(spacing: 8) {
            Text(String(localized: "android.contributors_empty_title"))
                .font(.titleMedium)
                .accessibilityAddTraits(.isHeader)
            Text(String(localized: "android.contributors_empty_message"))
                .font(.bodyMedium)
                .foregroundStyle(.secondary)
            claimLink
        }
        .multilineTextAlignment(.center)
        .frame(maxWidth: .infinity)
    }

    private func publicRow(_ item: PublicContributor) -> some View {
        FormCard(spacing: 8) {
            HStack(spacing: 8) {
                Text(item.displayName).font(.titleMedium).frame(maxWidth: .infinity, alignment: .leading)
                if let login = item.githubLogin {
                    AbIcon("check")
                        .foregroundStyle(AbastevoTheme.accentLight)
                        .accessibilityElement()
                        .accessibilityLabel(String(localized: "android.contributors_verified_badge") + " · " + login)
                }
            }
            if !item.contributorSince.isEmpty {
                Text(String(format: String(localized: "android.contributors_since"), item.contributorSince))
                    .font(.bodySmall).foregroundStyle(.secondary)
            }
            if let roles = item.roles, !roles.isEmpty {
                Text(roles.joined(separator: " · ")).font(.bodyMedium)
            }
            let links = item.links ?? []
            ForEach(links.indices, id: \.self) { index in
                let link = links[index]
                if let url = link.safeURL {
                    Link(destination: url) { Text(link.platform + " · " + link.handle) }
                        .buttonStyle(.abastevoOutlined)
                }
            }
        }
    }

    private func read(reset: Bool) {
        if !reset, loading || cursor == nil { return }
        task?.cancel()
        let token = UUID()
        generation = token
        let start = context
        if reset {
            items = []
            consumed = []
            cursor = nil
        }
        let continuation = cursor
        failure = nil
        loading = true
        task = Task {
            defer { if generation == token { loading = false } }
            do {
                let page = try await viewModel.socialReadClient().projectContributors(cursor: continuation)
                guard !Task.isCancelled, generation == token, context == start else { return }
                if let next = page.nextCursor, next == continuation || consumed.contains(next) {
                    throw HttpClientError.invalidJson
                }
                if let continuation { consumed.insert(continuation) }
                items.append(contentsOf: page.items)
                cursor = page.nextCursor
            } catch {
                guard !Task.isCancelled, generation == token, context == start else { return }
                if let http = error as? HttpClientError, case .httpStatus(let code, _) = http,
                   [400, 401, 403, 404].contains(code) {
                    failure = String(localized: "android.contributors_denied")
                } else if start.offline || error as? HttpClientError == .unavailable {
                    failure = String(localized: "android.contributors_offline")
                } else {
                    failure = String(localized: "android.contributors_error")
                }
            }
        }
    }
}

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

    func run(_ action: ProjectContributorAction, on app: AppStateViewModel) {
        guard !busy, let owner = scope, owner == app.accountDataExportScope,
              !action.isMutation || (loaded && !requiresRead) else { return }
        let token = UUID()
        generation = token
        let gateway = app.communityGateway
        busy = true
        notice = nil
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
                    if case .save = action { self.notice = String(localized: "android.profile_saved") }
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

@MainActor
private struct ContributorSelfView: View {
    @ObservedObject var app: AppStateViewModel
    let editing: Bool
    @StateObject private var model = ContributorOwnerModel()
    @Environment(\.scenePhase) private var phase
    @State private var withdrawal: ProjectClaim?
    @State private var attemptedSave = false
    @State private var visible = false

    var body: some View {
        CardPage {
            if phase == .background {
                EmptyView()
            } else if app.isOfflineSimulation {
                EmptyStateCard(icon: "cloud_off_outlined", message: String(localized: "android.contributors_offline"))
            } else if app.accountDataExportScope == nil {
                EmptyStateCard(
                    icon: "account_circle_outlined", message: String(localized: "android.claim_signed_out"),
                    actionLabel: String(localized: "android.profile_action_sign_in")
                ) { app.activeSheet = .auth }
            } else if model.scope == app.accountDataExportScope {
                if model.busy { ProgressView() }
                if let notice = model.notice { PageNotice(text: notice) }
                if model.loaded {
                    if editing {
                        profileFields.disabled(model.busy || model.requiresRead)
                    } else {
                        claims.disabled(model.busy || model.requiresRead)
                    }
                }
                if !model.busy {
                    if !model.loaded || model.requiresRead || !editing {
                        Button(String(localized: "contributors.private.refresh")) {
                            model.run(editing ? .profile : .claims, on: app)
                        }
                    }
                }
            }
            if !editing, app.accountDataExportScope != nil {
                NavigationLink(String(localized: "android.claim_edit_profile_button")) {
                    ContributorSelfView(app: app, editing: true)
                }
                .disabled(model.busy)
            }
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
            if model.profile?.draft != next, !model.requiresRead { model.notice = nil }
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

    @ViewBuilder
    private var claims: some View {
        if let issued = model.issued {
            PageSection { verificationCode(issued.code) }
        }
        if !model.claims.contains(where: \.isPending) {
            PageSection {
                FormField(String(localized: "android.claim_login_label"), text: $model.login)
                    .autocorrectionDisabled()
                Button(String(localized: "android.claim_open_button")) { model.requestCode(on: app) }
                    .buttonStyle(.abastevoWideFilled)
            }
        }
        if model.claims.isEmpty { EmptyStateCard(message: String(localized: "android.claim_empty")) }
        ForEach(model.claims) { claim in
            PageSection {
                Text(claim.githubLogin).font(.titleMedium)
                Text(stateLabel(claim.state))
                if let expiry = claim.expiry {
                    LabeledContent(String(localized: "contributors.claim.expires"), value: expiry.formatted(date: .abbreviated, time: .shortened))
                }
                if let gist = claim.gistId {
                    LabeledContent(String(localized: "android.claim_gist_label"), value: gist)
                    Text(claim.isProofVerified
                         ? String(localized: "contributors.claim.verified") : String(localized: "contributors.claim.unverified"))
                }
                if claim.isPending {
                    if model.issued?.claimId != claim.id, let code = claim.code { verificationCode(code) }
                    FormField(String(localized: "android.claim_gist_label"), text: $model.gist).autocorrectionDisabled()
                    Button(String(localized: "android.claim_prove_button")) {
                        let gist = model.gist.trimmingCharacters(in: .whitespacesAndNewlines)
                        if ProjectContributorWire.validGist(gist) {
                            model.run(.proof(claim, gist: gist), on: app)
                        } else {
                            model.notice = String(localized: "android.claim_invalid")
                        }
                    }
                    Button(String(localized: "android.claim_withdraw_button"), role: .destructive) { withdrawal = claim }
                }
            }
        }
    }

    @ViewBuilder
    private func verificationCode(_ code: String) -> some View {
        Text(String(localized: "android.claim_code_title")).font(.titleMedium)
        Text(String(localized: "android.claim_code_instructions"))
        #if os(iOS)
        Text(code).font(.body.monospaced()).fixedSize(horizontal: false, vertical: true)
        Button(String(localized: "android.claim_copy_button")) {
            UIPasteboard.general.setItems(
                [["public.utf8-plain-text": code]], options: [.localOnly: true, .expirationDate: Date().addingTimeInterval(120)]
            )
        }
        #else
        Text(code).textSelection(.enabled)
        #endif
        if model.issued != nil {
            Button(String(localized: "android.claim_dismiss_button")) { model.dismissCode() }
        }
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

    @ViewBuilder
    private var profileFields: some View {
        if model.profile?.exists == false { Text(String(localized: "android.profile_empty")) }
        PageSection {
            FormField(String(localized: "android.profile_name_label"), text: $model.draft.displayName)
            if attemptedSave, model.draft.issue == .name {
                Text(String(localized: "android.profile_name_error")).foregroundStyle(AbastevoTheme.errorRed)
            }
        }
        PageSection {
            handleFields($model.draft.first)
            handleFields($model.draft.second)
            if attemptedSave, model.draft.issue == .links {
                Text(String(localized: "android.profile_links_error")).foregroundStyle(AbastevoTheme.errorRed)
            }
        }
        PageSection {
            Toggle(String(localized: "android.profile_visibility_label"), isOn: Binding(
                get: { model.draft.isPublic },
                set: {
                    model.draft.isPublic = $0
                    model.draft.consent = false
                }
            ))
            if model.draft.isPublic {
                Toggle(String(localized: "android.profile_consent_text"), isOn: $model.draft.consent)
            }
            if attemptedSave, model.draft.issue == .consent {
                Text(String(localized: "android.profile_consent_error")).foregroundStyle(AbastevoTheme.errorRed)
            }
            Toggle(String(localized: "android.profile_roles_label"), isOn: $model.draft.showRoles)
            if let roles = model.profile?.roles, !roles.isEmpty {
                Text(roles.joined(separator: " · ")).font(.bodySmall)
            }
        }
        Button(String(localized: "android.profile_save_button")) {
            attemptedSave = true
            guard model.draft.issue == nil else { return }
            model.run(.save(model.draft), on: app)
        }
    }

    @ViewBuilder
    private func handleFields(_ binding: Binding<ProjectHandle>) -> some View {
        CardPicker(String(localized: "android.profile_platform_label"), selection: binding.platform) {
            ForEach(ProjectHandle.platforms, id: \.self) { platform in Text(platform).tag(platform) }
        }
        FormField(String(localized: "android.profile_handle_label"), text: binding.handle).autocorrectionDisabled()
    }
}
