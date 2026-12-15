import SwiftUI
import AnpFuelCore
#if canImport(AuthenticationServices)
import AuthenticationServices
#endif

/// Localized copy for account refusals; shared by every sign-in and profile screen.
enum AccountAccessCopy {
    static func message(for error: AccountAccessError) -> String {
        switch error {
        case .invalidInput: return String(localized: "android.auth_error_input")
        case .wrongCode: return String(localized: "android.auth_error_code")
        case .wrongKey: return String(localized: "android.auth_error_key")
        case .expiredCode: return String(localized: "android.auth_error_expired")
        case .lockedCode: return String(localized: "android.auth_error_locked")
        case .sessionExpired: return String(localized: "android.auth_error_session")
        case .suspended: return String(localized: "android.auth_error_suspended")
        case .deleted: return String(localized: "android.auth_error_deleted")
        case .offline: return String(localized: "android.auth_error_offline")
        case .providerDenied: return String(localized: "android.auth_error_provider")
        case .providerUnavailable: return String(localized: "auth.apple.serverUnavailable")
        case .secureStorage: return String(localized: "android.auth_error_secure_storage")
        case .invalidName: return String(localized: "android.auth_error_public_name")
        case .addressLinked: return String(localized: "android.auth_error_address_linked")
        case .recoveryNoAccount: return String(localized: "android.auth_error_recovery_no_account")
        case .reauthenticationRequired: return String(localized: "android.auth_error_fresh_login")
        case .emailLoginRetired: return String(localized: "auth.error.email_login_retired")
        case .throttled: return String(localized: "auth.error.throttled")
        case .unknown: return String(localized: "android.auth_error_unknown")
        }
    }
}

/// Shows a refusal below a form, in the error color.
struct AccountAccessErrorSection: View {
    let error: AccountAccessError?

    var body: some View {
        if let error {
            PageNotice(text: AccountAccessCopy.message(for: error), isError: true)
        }
    }
}

/// A key shown once after sign-up or recovery, or a retained key that still needs its first sign-in.
struct IssuedKeySection: View {
    let issued: AccountAccessModel.IssuedKey
    let isWorking: Bool
    let onContinue: () -> Void

    var body: some View {
        PageSection {
            Text(warning)
                .font(.bodyMedium)
            if issued.recoverable {
                LabeledContent(String(localized: "android.auth_public_name"), value: issued.backup.username)
            } else {
                Text(String(localized: "android.profile_backup_username", defaultValue: "Username: \(issued.backup.username)"))
                    .font(.titleSmall)
            }
            Text(issued.backup.accountKey)
                .font(.body.monospaced())
                .textSelection(.enabled)
                .privacySensitive()
                .accessibilityLabel(String(localized: "android.auth_key_label"))
            Button {
                onContinue()
            } label: {
                Text(String(localized: "android.auth_saved_enter"))
                    .frame(maxWidth: .infinity)
            }
            .buttonStyle(.abastevoWideFilled)
            .disabled(isWorking)
        } header: {
            Text(issued.recovered ? String(localized: "android.auth_new_key_title") : String(localized: "android.auth_key_issued_title"))
        }
    }

    private var warning: String {
        if issued.recovered {
            return String(localized: "android.auth_new_key_copy")
        }
        return issued.recoverable
            ? String(localized: "android.auth_key_issued_warning")
            : String(localized: "android.auth_legacy_key_issued_warning")
    }
}

/// Sign-up, key recovery or a recovery e-mail change: one address proven with a six-digit code.
struct AccountCodeJourneyView: View {
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var access: AccountAccessModel
    let journey: AccountAccessModel.Journey
    @State private var started = false

    var body: some View {
        ScrollView {
            FormCard {
                if journey == .recoveryEmail && !access.freshProofAccepted {
                    AccountReauthenticationSection(viewModel: viewModel, access: access)
                } else {
                    if journey == .signUp && !access.codeSent {
                        GoogleSignInControl(viewModel: viewModel, access: access, mode: .registration)
                        RowDivider()
                    }
                    addressSection
                    if access.codeSent {
                        RowDivider()
                        codeSection
                    }
                }
                AccountAccessErrorSection(error: access.error)
                if viewModel.isAuthWorking { ProgressView().frame(maxWidth: .infinity) }
            }
            .frame(maxWidth: 520)
            .frame(maxWidth: .infinity)
            .padding(16)
        }
        .pageTitle(title)
        .onAppear {
            // Only the first appearance starts the journey; returning from the Apple sheet keeps it.
            if !started {
                started = true
                access.begin(journey)
            }
        }
    }

    private var title: String {
        switch journey {
        case .signUp: return String(localized: "android.auth_create_account")
        case .recovery: return String(localized: "android.auth_lost_key")
        case .recoveryEmail: return String(localized: "android.auth_recovery_email_title")
        }
    }

    private var addressSection: some View {
        Group {
            if journey == .recovery {
                Text(String(localized: "android.auth_recovery_address_hint")).font(.bodyMedium).foregroundStyle(.secondary)
            }
            if journey == .signUp {
                FormField(String(localized: "android.auth_public_name"), text: $access.form.name)
                    .textContentType(.name)
                    .autocorrectionDisabled()
                Text(String(localized: "android.auth_name_helper"))
                    .font(.bodySmall)
                    .foregroundStyle(.secondary)
            }
            FormField(String(localized: "android.auth_email_label"), text: $access.form.email)
                .keyboardType(.emailAddress)
                .textContentType(.emailAddress)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
            if journey != .recovery {
                Text(String(localized: "android.auth_email_helper"))
                    .font(.bodySmall)
                    .foregroundStyle(.secondary)
            }
            if !access.codeSent {
                Button { access.requestCode(for: journey) } label: {
                    Text(String(localized: "auth.send_code")).frame(maxWidth: .infinity)
                }
                .buttonStyle(.abastevoFilled)
                .disabled(viewModel.isAuthWorking || !access.canRequestCode(for: journey))
            }
        }
    }

    private var codeSection: some View {
        Group {
            Text(String(localized: "android.auth_email_verification_title"))
                .font(.headlineSmall)
                .accessibilityAddTraits(.isHeader)
            Text(String(localized: "android.auth_email_check_inbox"))
                .font(.bodyMedium)
            if journey == .recovery {
                Text(String(localized: "android.auth_recovery_warning")).font(.bodyMedium).foregroundStyle(.secondary)
            }
            FormField(String(localized: "android.auth_code_label"), text: codeBinding)
                .keyboardType(.numberPad)
                .textContentType(.oneTimeCode)
            Button { access.verifyCode(for: journey) { dismiss() } } label: {
                Text(String(localized: "android.auth_verify_code")).frame(maxWidth: .infinity)
            }
            .buttonStyle(.abastevoFilled)
            .disabled(viewModel.isAuthWorking || !access.canVerifyCode)
            Button { access.requestCode(for: journey) } label: { Text(resendLabel).frame(maxWidth: .infinity) }
                .buttonStyle(.abastevoOutlined)
                .disabled(viewModel.isAuthWorking || access.form.resendSeconds > 0)
        }
    }

    private var resendLabel: String {
        let seconds = access.form.resendSeconds
        if seconds == 0 {
            return String(localized: "android.auth_resend_code")
        }
        return String(localized: "android.auth_resend_after", defaultValue: "Resend in \(seconds) s")
    }

    private var codeBinding: Binding<String> {
        Binding(
            get: { access.form.code },
            set: { access.form.code = AccountAccessModel.sanitizeCode($0) }
        )
    }
}

/// A login family at most 600 seconds old: the account key, or Sign in with Apple for a linked account.
struct AccountReauthenticationSection: View {
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var access: AccountAccessModel

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text(String(localized: "android.auth_reauthenticate_title"))
                .font(.titleMedium)
                .accessibilityAddTraits(.isHeader)
            Text(String(localized: "android.auth_error_fresh_login"))
                .font(.bodyMedium)
                .foregroundStyle(.secondary)
            if access.profile?.hasAccountKey != false {
                FormField(String(localized: "android.auth_key_label"), text: $access.keyEntry, isSecure: true)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                Button { access.reauthenticateWithKey() } label: {
                    Text(String(localized: "android.auth_key_login")).frame(maxWidth: .infinity)
                }
                .buttonStyle(.abastevoWideFilled)
                .disabled(viewModel.isAuthWorking || access.keyEntry.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
            }
            if access.profile?.providers.contains(PortableAuth.providerGoogle) == true {
                GoogleSignInControl(viewModel: viewModel, access: access, mode: .reauthenticate)
            }
            if access.profile?.providers.contains(PortableAuth.providerApple) == true {
                AppleReauthenticationButton(viewModel: viewModel, access: access)
            }
        }
    }
}

/// Sign in with Apple that only renews the session of the account already on the device.
struct AppleReauthenticationButton: View {
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var access: AccountAccessModel
    @Environment(\.colorScheme) private var colorScheme

    var body: some View {
        #if canImport(AuthenticationServices)
        SignInWithAppleButton(.continue) { request in
            request.requestedScopes = []
            request.nonce = viewModel.prepareAppleSignInNonce()
        } onCompletion: { result in
            switch result {
            case .success(let authorization):
                if let credential = authorization.credential as? ASAuthorizationAppleIDCredential {
                    access.reauthenticateWithApple(
                        identityToken: credential.identityToken,
                        authorizationCode: credential.authorizationCode
                    )
                } else {
                    access.failAppleReauthentication(cancelled: false)
                }
            case .failure(let error):
                access.failAppleReauthentication(cancelled: (error as? ASAuthorizationError)?.code == .canceled)
            }
        }
        .signInWithAppleButtonStyle(colorScheme == .dark ? .white : .black)
        .frame(height: 44)
        .disabled(viewModel.isAuthWorking || viewModel.isOfflineSimulation)
        #else
        Text(String(localized: "identity.platform_unavailable"))
            .foregroundStyle(.secondary)
        #endif
    }
}

/// Public name and recovery e-mail of the signed-in account.
struct AccountProfileSection: View {
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var access: AccountAccessModel

    var body: some View {
        PageSection {
            if let profile = access.profile {
                if !profile.profileComplete && profile.providers.contains(PortableAuth.providerGoogle) {
                    Text(String(localized: "auth.google.confirm_name")).font(.titleMedium)
                }
                Text(String(localized: "android.auth_public_name")).font(.titleMedium)
                Text(profile.publicName)
                NavigationLink {
                    PublicNameEditView(viewModel: viewModel, access: access, initialName: profile.name ?? access.pendingGoogleName)
                } label: {
                    Text(String(localized: "android.auth_edit_name"))
                }
                .buttonStyle(.abastevoText)
                RowDivider()
                Text(String(localized: "android.auth_recovery_email_title")).font(.titleMedium)
                if let hint = profile.recoveryEmailHint { Text(hint) }
                NavigationLink {
                    AccountCodeJourneyView(viewModel: viewModel, access: access, journey: .recoveryEmail)
                } label: {
                    Text(profile.recoveryEmailHint == nil
                         ? String(localized: "android.auth_add_recovery_email")
                         : String(localized: "android.auth_change_email"))
                }
                .buttonStyle(.abastevoText)
                if profile.providers.contains(PortableAuth.providerGoogle) {
                    RowDivider()
                    Text(String(localized: "android.auth_google_linked"))
                } else if !needsLinkProof {
                    RowDivider()
                    GoogleSignInControl(viewModel: viewModel, access: access, mode: .link)
                }
            } else if access.isLoadingProfile {
                ProgressView()
            } else if let error = access.profileError {
                Text(AccountAccessCopy.message(for: error))
                    .foregroundStyle(.secondary)
                Button(String(localized: "android.action_retry")) {
                    access.loadProfile()
                }
                .disabled(viewModel.isAuthWorking)
            }
        } header: {
            Text(String(localized: "android.profile_account_section"))
        } footer: {
            if let profile = access.profile, profile.hasAccountKey,
               profile.name == nil || profile.recoveryEmailHint == nil {
                Text(String(localized: "android.auth_protect_copy"))
            }
        }
        if let profile = access.profile, !profile.providers.contains(PortableAuth.providerGoogle), needsLinkProof {
            FormCard { AccountReauthenticationSection(viewModel: viewModel, access: access) }
            AccountAccessErrorSection(error: access.error)
        }
    }

    private var needsLinkProof: Bool {
        if case .needsRefresh = viewModel.authFlowState { return true }
        return access.googleLinkNeedsProof
    }
}

/// Edits the public name shown on comments and as the default forum author name.
struct PublicNameEditView: View {
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var access: AccountAccessModel
    @State private var name: String

    init(viewModel: AppStateViewModel, access: AccountAccessModel, initialName: String) {
        self.viewModel = viewModel
        self.access = access
        _name = State(initialValue: initialName)
    }

    var body: some View {
        CardPage {
            PageSection {
                FormField(String(localized: "android.auth_public_name"), text: $name)
                    .textContentType(.name)
                    .autocorrectionDisabled()
            } footer: {
                Text(String(localized: "android.auth_name_helper"))
            }
            Button(String(localized: "android.auth_save_name")) {
                access.saveName(name) { dismiss() }
            }
            .buttonStyle(.abastevoWideFilled)
            .disabled(viewModel.isAuthWorking || name.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
            AccountAccessErrorSection(error: access.error)
        }
        .pageTitle(String(localized: "android.auth_edit_name"))
        .onAppear { access.clearError() }
    }
}

#if os(iOS) && canImport(AuthenticationServices) && canImport(UIKit)
import UIKit

/// Present from this row's scene even if a second app window is foregrounded.
@MainActor
private final class GooglePresentationAnchor: NSObject, ASWebAuthenticationPresentationContextProviding {
    let window: UIWindow
    init(_ window: UIWindow) { self.window = window }

    func presentationAnchor(for session: ASWebAuthenticationSession) -> ASPresentationAnchor { window }
}

private struct GoogleWindowReference: UIViewRepresentable {
    let browser: GoogleAuthenticationBrowser

    func makeUIView(context: Context) -> UIView {
        let view = UIView()
        browser.source = view
        return view
    }

    func updateUIView(_ uiView: UIView, context: Context) { browser.source = uiView }
}

@MainActor
private final class GoogleAuthenticationBrowser: ObservableObject {
    weak var source: UIView?
    @Published private(set) var working = false
    @Published var message: String?
    private var ticket: UUID?
    private var anchor: GooglePresentationAnchor?
    private var session: ASWebAuthenticationSession?
    private var exchange: Task<Void, Never>?

    func start(_ configuration: GoogleClientConfiguration, context: GoogleLoginContext, access: AccountAccessModel) {
        guard !working else { return }
        guard let window = source?.window, let attempt = GoogleAuthorizationAttempt(configuration: configuration),
              let url = attempt.authorizationURL else {
            message = String(localized: "auth.google.unavailable")
            return
        }
        let id = UUID()
        ticket = id
        working = true
        message = nil
        anchor = GooglePresentationAnchor(window)
        let browser = ASWebAuthenticationSession(url: url, callbackURLScheme: attempt.callbackScheme) {
            [weak self, weak access] callback, error in
            let cancelled = (error as? ASWebAuthenticationSessionError)?.code == .canceledLogin
            let returnedURL = error == nil ? callback : nil
            Task { @MainActor [weak self, weak access] in
                guard let self, self.ticket == id, self.session != nil else { return }
                self.session = nil
                self.anchor = nil
                guard let callback = returnedURL, let access else {
                    self.stop()
                    if !cancelled { self.message = String(localized: "auth.google.unavailable") }
                    return
                }
                self.exchange = Task { @MainActor [weak self, weak access] in
                    do {
                        let token = try await attempt.identityToken(callback: callback)
                        guard !Task.isCancelled, let self, self.ticket == id, let access else { return }
                        self.finish()
                        access.submitGoogle(context, idToken: token, rawNonce: attempt.rawNonce) { [weak self] reason in
                            self?.message = reason
                        }
                    } catch {
                        guard !Task.isCancelled, let self, self.ticket == id else { return }
                        self.finish()
                        if case GoogleAuthorizationFailure.cancelled = error { return }
                        self.message = String(localized: "auth.google.unavailable")
                    }
                }
            }
        }
        browser.presentationContextProvider = anchor
        browser.prefersEphemeralWebBrowserSession = true
        session = browser
        if !browser.start() {
            stop()
            message = String(localized: "auth.google.unavailable")
        }
    }

    func stop() {
        ticket = nil
        session?.cancel()
        session = nil
        anchor = nil
        exchange?.cancel()
        finish()
    }

    private func finish() {
        ticket = nil
        working = false
        exchange = nil
    }
}
#endif

@MainActor
struct GoogleSignInControl: View {
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var access: AccountAccessModel
    let mode: GoogleLoginMode
    #if os(iOS) && canImport(AuthenticationServices) && canImport(UIKit)
    @StateObject private var browser = GoogleAuthenticationBrowser()
    @AccessibilityFocusState private var messageFocused: Bool

    private var configuration: GoogleClientConfiguration? {
        guard let ios = Bundle.main.object(forInfoDictionaryKey: "AbastevoGoogleIOSClientID") as? String,
              let server = Bundle.main.object(forInfoDictionaryKey: "AbastevoGoogleServerClientID") as? String else {
            return nil
        }
        return GoogleClientConfiguration(ios: ios, server: server)
    }
    #endif

    var body: some View {
        #if os(iOS) && canImport(AuthenticationServices) && canImport(UIKit)
        let context = access.googleContext(for: mode)
        VStack(alignment: .leading, spacing: 8) {
            Button {
                guard let configuration, let context else { return }
                browser.start(configuration, context: context, access: access)
            } label: {
                HStack(spacing: 10) {
                    Image("GoogleSignIn")
                        .renderingMode(.original)
                        .resizable()
                        .scaledToFit()
                        .frame(width: 20, height: 20)
                        .accessibilityHidden(true)
                    Text(mode == .link ? String(localized: "auth.google.link") : String(localized: "auth.google.continue"))
                        .font(.titleSmall)
                        .multilineTextAlignment(.leading)
                        .fixedSize(horizontal: false, vertical: true)
                }
                .foregroundStyle(Color(red: 0.12, green: 0.12, blue: 0.12))
                .padding(.horizontal, 16)
                .padding(.vertical, 6)
                .frame(maxWidth: .infinity, minHeight: 44)
                .background(.white, in: RoundedRectangle(cornerRadius: 20))
                .overlay(RoundedRectangle(cornerRadius: 20).stroke(Color(white: 0.45), lineWidth: 1))
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .disabled(configuration == nil || context == nil || browser.working)
            .background(GoogleWindowReference(browser: browser).allowsHitTesting(false))
            if browser.working {
                ProgressView()
                Button(String(localized: "android.action_cancel")) { browser.stop() }
                    .buttonStyle(.borderless)
            }
            if configuration == nil {
                Text(String(localized: "auth.google.unconfigured")).font(.bodySmall).foregroundStyle(.secondary)
            } else if viewModel.isOfflineSimulation || viewModel.snapshot.apiEnvironment != .staging {
                Text(AccountAccessCopy.message(for: .offline)).font(.bodySmall).foregroundStyle(.secondary)
            } else if let message = browser.message {
                Text(message).foregroundStyle(.red)
                    .accessibilityFocused($messageFocused)
                    .onAppear { messageFocused = true }
                Button(String(localized: "android.feed_close")) { browser.message = nil }
                    .buttonStyle(.borderless)
            } else if mode == .login || mode == .registration {
                Text(String(localized: "auth.google.existing_key")).font(.bodySmall).foregroundStyle(.secondary)
            }
        }
        .onDisappear { browser.stop() }
        .onChange(of: context) { _, _ in browser.stop() }
        #else
        EmptyView()
        #endif
    }
}
