import AnpFuelCore
import SwiftUI

/// SCR-ORG-02: one card per step, as on Android: the code, what it offers, and the answer.
struct EnterpriseInvitationView: View {
    /// Long enough for the whole invitation link.
    static let maxCodeLength = 2_048

    @ObservedObject var enterprise: EnterpriseCoordinator
    var openSignIn: () -> Void = {}
    @Environment(\.dismiss) private var dismiss
    @Environment(\.scenePhase) private var phase
    @StateObject private var connection = EnterpriseConnection()
    @State private var code = ""
    @State private var consented = false
    @State private var isIncomplete = false

    private var isConnected: Bool { connection.isConnected && !enterprise.isOfflineProbe() }
    private var isSignedIn: Bool { enterprise.accountId != nil }
    private var isBusy: Bool { enterprise.invitationBusy }
    private var isEntry: Bool { enterprise.invitationResult == nil && enterprise.invitationPreview == nil }

    var body: some View {
        CardPage(spacing: 16) {
            if let mode = enterprise.invitationPreview?.dataMode ?? enterprise.invitationResult?.dataMode {
                EnterpriseModeNotice(mode: mode)
            }
            if !isConnected { EnterpriseLiveText(String(localized: "android.enterprise_invitation_offline")) }
            FormCard(spacing: 16) {
                if let result = enterprise.invitationResult {
                    outcome(result)
                } else if let preview = enterprise.invitationPreview {
                    offer(preview)
                } else {
                    entry
                }
                progress
            }
            if isEntry && code.isEmpty && !isBusy {
                EnterprisePanelCard(enterprise: enterprise, link: .application, generation: enterprise.panelGeneration, code: $code)
            }
        }
        .pageTitle(String(localized: "android.enterprise_invitation_title"))
        .onAppear { connection.watch() }
        .onDisappear {
            connection.stop()
            // An offer or an answer belongs to this visit; the next one starts with an empty code.
            enterprise.restartInvitation()
        }
        // A lost connection keeps the masked field. A successful preview has its own visit-bound copy.
        .onChange(of: enterprise.invitationPreview != nil) { _, shown in
            if shown { code = "" }
        }
        .onChange(of: enterprise.accountId) { _, _ in restart() }
        .onChange(of: enterprise.origin) { _, _ in restart() }
        .onChange(of: phase) { _, value in
            if value == .background {
                code = ""
                consented = false
            }
        }
    }

    // MARK: - Steps

    @ViewBuilder
    private var entry: some View {
        if code.isEmpty && !isBusy && isSignedIn {
            Button(String(localized: "android.enterprise_context_my_companies")) {
                guard code.isEmpty, canCheckCompanies else { return }
                checkCompanies()
            }
            .accessibilityIdentifier("company.pilot.lookup")
            .disabled(!canCheckCompanies)
        }
        Text(String(localized: "android.enterprise_invitation_intro"))
        if !isSignedIn { Text(String(localized: "android.enterprise_invitation_account_required")) }
        // The code opens a company, so it stays masked and out of suggestions.
        FormField(String(localized: "android.enterprise_invitation_code_label"), text: $code, isSecure: true)
            .textContentType(.oneTimeCode)
            .textInputAutocapitalization(.never)
            .autocorrectionDisabled(true)
            .disabled(isBusy || !isSignedIn)
            .onChange(of: code) { _, typed in
                isIncomplete = false
                if typed.count > Self.maxCodeLength { code = String(typed.prefix(Self.maxCodeLength)) }
            }
        if isIncomplete { EnterpriseLiveText(String(localized: "android.enterprise_invitation_code_incomplete")).enterpriseError() }
        Button(String(localized: "android.enterprise_invitation_preview")) {
            isIncomplete = !EnterpriseCompanyWire.isInvitationCodeComplete(code)
            if !isIncomplete { enterprise.previewInvitation(code: code) }
        }
            .buttonStyle(.abastevoWideFilled)
            .disabled(!isConnected || !isSignedIn || isBusy || code.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
    }

    @ViewBuilder
    private func offer(_ preview: EnterpriseInvitationPreview) -> some View {
        Text(preview.organizationName).font(.titleLarge).accessibilityAddTraits(.isHeader)
        Text(preview.legalEntityVerified ? String(localized: "android.enterprise_invitation_verified")
                                         : String(localized: "android.enterprise_invitation_unverified"))
        Text(String(localized: "android.enterprise_invitation_roles")).font(.titleSmall)
        ForEach(preview.grants, id: \.self) { grant in
            let role = EnterpriseCoordinator.roleLabel(grant.role)
            let scope = grant.scope == "ORG" ? String(localized: "android.enterprise_scope_organization")
                                             : String(localized: "android.enterprise_scope_self")
            Text(String(localized: "android.enterprise_invitation_role_scope", defaultValue: "\(role) · \(scope)"))
        }
        Text(String(localized: "android.enterprise_invitation_privacy"))
        if preview.confirmationRequired { Text(String(localized: "android.enterprise_invitation_confirmation_required")) }
        EnterpriseCheckRow(title: String(localized: "android.enterprise_invitation_consent"), isOn: consented) { consented = $0 }
            .disabled(!isConnected || isBusy || enterprise.invitationRetryAccept != nil)
        answers
    }

    /// A decision without an answer is repeated as it was; the other one waits.
    @ViewBuilder
    private var answers: some View {
        let retry = enterprise.invitationRetryAccept
        Button(retry == true ? String(localized: "android.enterprise_invitation_retry") : String(localized: "android.enterprise_invitation_accept")) {
            enterprise.decideInvitation(accept: true)
        }
        .buttonStyle(.abastevoWideFilled)
        .disabled(!isConnected || isBusy || !(consented || retry == true) || retry == false)
        Button(retry == false ? String(localized: "android.enterprise_invitation_retry") : String(localized: "android.enterprise_invitation_decline")) {
            enterprise.decideInvitation(accept: false)
        }
        .buttonStyle(.abastevoWideText)
        .disabled(!isConnected || isBusy || retry == true)
    }

    @ViewBuilder
    private func outcome(_ result: EnterpriseInvitationAcknowledgement) -> some View {
        EnterpriseLiveText(result.isActive ? String(localized: "android.enterprise_invitation_active")
                           : result.awaitsConfirmation ? String(localized: "android.enterprise_invitation_pending")
                           : String(localized: "android.enterprise_invitation_declined"))
            .font(.titleMedium)
        Button(String(localized: "android.enterprise_context_my_companies"), action: checkCompanies)
            .buttonStyle(.abastevoWideFilled)
            .disabled(!canCheckCompanies)
        Button(String(localized: "android.enterprise_invitation_done")) {
            enterprise.restartInvitation()
            dismiss()
        }
    }

    @ViewBuilder
    private var progress: some View {
        if isBusy {
            ProgressView().frame(minHeight: 44)
            EnterpriseLiveText(String(localized: "android.enterprise_invitation_busy"))
        }
        let error = enterprise.invitationError
        if let error { EnterpriseLiveText(message(error)).enterpriseError() }
        if !isSignedIn || error == .signInRequired || error == .freshAuthRequired {
            Button(String(localized: "android.enterprise_invitation_sign_in")) {
                restart()
                openSignIn()
            }
            .buttonStyle(.abastevoWideFilled)
            .disabled(isBusy)
        }
        if enterprise.invitationPreview != nil && enterprise.invitationResult == nil || (isEntry && (!code.isEmpty || error != nil)) {
            Button(String(localized: "android.enterprise_invitation_restart"), action: restart)
                .buttonStyle(.abastevoWideText)
                .disabled(isBusy || enterprise.invitationRetryAccept != nil)
        }
    }

    /// An invitation explains some refusals in its own words.
    private func message(_ error: EnterpriseAccessError) -> String {
        switch error {
        case .conflict: return String(localized: "android.enterprise_invitation_conflict")
        case .managedRestricted: return String(localized: "android.enterprise_invitation_managed")
        case .stale: return String(localized: "android.enterprise_invitation_stale")
        default: return EnterpriseCoordinator.accessMessage(error)
        }
    }

    // MARK: - Actions

    private var canCheckCompanies: Bool { isConnected && isSignedIn && !isBusy && !enterprise.isBusy }

    private func checkCompanies() {
        enterprise.restartInvitation()
        enterprise.refreshContexts()
        dismiss()
    }

    private func restart() {
        code = ""
        consented = false
        enterprise.restartInvitation()
    }
}
