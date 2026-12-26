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
        case .invalidEmail: return String(localized: "android.auth_error_email")
        case .invalidKeyFormat: return String(localized: "android.auth_error_key_format")
        case .wrongCode: return String(localized: "android.auth_error_code")
        case .usedCode: return String(localized: "android.auth_error_code_used")
        case .wrongKey: return String(localized: "android.auth_error_key")
        case .expiredCode: return String(localized: "android.auth_error_expired")
        case .lockedCode: return String(localized: "android.auth_error_locked")
        case .sessionExpired: return String(localized: "android.auth_error_session")
        case .suspended: return String(localized: "android.auth_error_suspended")
        case .deleted: return String(localized: "android.auth_error_deleted")
        case .offline: return String(localized: "android.auth_error_offline")
        case .serviceUnavailable: return String(localized: "android.auth_error_server")
        case .otherAccount: return String(localized: "android.auth_error_other_account")
        case .retryAfter(let minutes):
            return String(format: String(localized: "android.auth_error_too_many_minutes"), Int64(minutes))
        case .providerDenied: return String(localized: "android.auth_error_provider")
        case .providerUnavailable: return String(localized: "auth.apple.serverUnavailable")
        case .secureStorage: return String(localized: "android.auth_error_secure_storage")
        case .invalidName: return String(localized: "android.auth_error_public_name")
        case .addressLinked: return String(localized: "android.auth_error_address_linked")
        case .recoveryNoAccount: return String(localized: "android.auth_error_recovery_no_account")
        case .reauthenticationRequired: return String(localized: "android.auth_error_fresh_login")
        case .emailLoginRetired: return String(localized: "auth.error.email_login_retired")
        case .throttled: return String(localized: "android.auth_error_too_many")
        case .signUpsFull: return String(localized: "android.auth_error_signups_full")
        case .deviceLimit: return String(localized: "android.auth_error_device_limit")
        case .lastOwner: return String(localized: "android.auth_error_last_owner")
        case .mailDelivery: return String(localized: "android.auth_error_mail_delivery")
        case .codeCooldown: return String(localized: "android.auth_error_code_cooldown")
        case .providerEmailInUse: return String(localized: "android.auth_error_provider_email_in_use")
        case .revendasRenewal: return String(localized: "android.auth_error_revendas_renewal")
        case .pautaRenewal: return String(localized: "android.auth_error_pauta_renewal")
        case .appleNotStarted: return String(localized: "auth.apple.startFailed")
        case .appleWithoutToken: return String(localized: "auth.apple.tokenMissing")
        case .appleUnavailable: return String(localized: "auth.apple.deviceUnavailable")
        case .keyAccountActive: return String(localized: "auth.apple.keyAccountActive")
        case .unknown: return String(localized: "android.auth_error_unknown")
        }
    }
}

/// Shows a refusal below a form, in the error color, with a way to put it away.
struct AccountAccessErrorSection: View {
    let error: AccountAccessError?
    let dismiss: () -> Void

    var body: some View {
        if let error { AccountAccessProblem(text: AccountAccessCopy.message(for: error), dismiss: dismiss) }
    }
}

/// VoiceOver goes to the text when it shows, as Android's live region reads it.
struct AccountAccessProblem: View {
    @Environment(\.colorScheme) private var scheme
    @AccessibilityFocusState private var focused: Bool
    let text: String
    let dismiss: () -> Void

    var body: some View {
        Text(text)
            .font(.bodyMedium)
            .foregroundStyle(AbastevoTheme.error(scheme))
            .frame(maxWidth: .infinity, alignment: .leading)
            .accessibilityFocused($focused)
            .onAppear { focused = true }
        Button(String(localized: "android.action_dismiss"), action: dismiss).buttonStyle(.abastevoWideOutlined)
    }
}

/// Mark and wordmark over the sign-in choices.
struct AccountAccessHeading: View {
    @Environment(\.colorScheme) private var scheme
    var signUp = false

    var body: some View {
        VStack(spacing: 8) {
            HStack(spacing: 8) {
                AbastevoMark(size: 40)
                Image("abastevo_wordmark")
                    .renderingMode(scheme == .dark ? .template : .original)
                    .resizable()
                    .scaledToFit()
                    .foregroundStyle(.white)
                    .frame(width: 148)
                    .accessibilityLabel(String(localized: "android.auth_brand_wordmark"))
            }
            Text(signUp ? String(localized: "android.auth_create_account") : String(localized: "android.auth_signup_heading"))
                .font(.headlineSmall)
                .accessibilityAddTraits(.isHeader)
            if !signUp {
                Text(String(localized: "android.auth_entry_benefits"))
                    .font(.bodyMedium)
                    .foregroundStyle(AbastevoTheme.muted(scheme))
            }
        }
        .multilineTextAlignment(.center)
        .frame(maxWidth: .infinity)
        .padding(.vertical, 8)
    }
}

/// A key shown once after sign-up or recovery, or a retained key that still needs its first sign-in.
struct IssuedKeySection: View {
    let access: AccountAccessModel
    let issued: AccountAccessModel.IssuedKey
    let isWorking: Bool
    let onContinue: () -> Void

    var body: some View {
        AccountStatusCard(
            title: issued.recovered
                ? String(localized: "android.auth_new_key_title") : String(localized: "android.auth_key_issued_title"),
            subtitle: warning
        )
        AccountKeyCard(access: access, backup: issued.backup)
        Button(String(localized: "android.auth_saved_enter"), action: onContinue)
            .buttonStyle(.abastevoWideFilled)
            .disabled(isWorking)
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
                } else if access.codeSent {
                    codeSection
                } else {
                    addressSection
                }
                if viewModel.isAuthWorking {
                    DownloadBar(fraction: nil)
                    Text(String(localized: "android.auth_working")).font(.bodySmall)
                } else {
                    Button(String(localized: "android.action_back")) { dismiss() }.buttonStyle(.abastevoWideOutlined)
                }
            }
            .frame(maxWidth: 520)
            .frame(maxWidth: .infinity)
            .padding(.horizontal, 16)
            .padding(.vertical, 12)
        }
        .scrollDismissesKeyboard(.interactively)
        .pageTitle(String(localized: "android.auth_title"))
        .onAppear {
            // Only the first appearance starts the journey; returning from the Apple sheet keeps it.
            if !started {
                started = true
                access.begin(journey)
            }
        }
        // Google answered from this page and its name is confirmed on the first one.
        .onChange(of: access.asksName(on: viewModel)) { _, asks in if asks { dismiss() } }
    }

    @ViewBuilder
    private var addressSection: some View {
        switch journey {
        case .signUp:
            AccountAccessHeading(signUp: true)
            if GoogleSignInControl.isConfigured {
                GoogleSignInControl(viewModel: viewModel, access: access, mode: .registration)
                RowDivider()
                Text(String(localized: "android.auth_signup_with_email")).font(.titleMedium).accessibilityAddTraits(.isHeader)
            }
            nameField
            if access.error == .invalidName {
                AccountAccessErrorSection(error: access.error) { access.clearError() }
            }
        case .recovery:
            heading(String(localized: "android.auth_lost_key"))
            hint(String(localized: "android.auth_recovery_address_hint"))
        case .recoveryEmail:
            heading(String(localized: "android.auth_recovery_email_title"))
        }
        emailField
        if journey != .signUp || access.error != .invalidName {
            AccountAccessErrorSection(error: access.error) { access.clearError() }
        }
        Button(String(localized: "auth.send_code")) { access.requestCode(for: journey) }
            .buttonStyle(.abastevoWideFilled)
            .disabled(viewModel.isAuthWorking || !access.canRequestCode(for: journey))
    }

    private var nameField: some View {
        VStack(alignment: .leading, spacing: 4) {
            FormField(String(localized: "android.auth_public_name"), text: $access.form.name)
                .textContentType(.name)
                .autocorrectionDisabled()
                .submitLabel(.next)
            Text(String(localized: "android.auth_name_helper")).font(.bodySmall).foregroundStyle(.secondary)
        }
    }

    private var emailField: some View {
        VStack(alignment: .leading, spacing: 4) {
            FormField(String(localized: "android.auth_email_label"), text: $access.form.email)
                .keyboardType(.emailAddress)
                .textContentType(.emailAddress)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
                .submitLabel(.send)
                .onSubmit { access.requestCode(for: journey) }
            if journey != .recovery {
                Text(String(localized: "android.auth_email_helper")).font(.bodySmall).foregroundStyle(.secondary)
            }
        }
    }

    private func heading(_ text: String) -> some View {
        Text(text).font(.headlineSmall).accessibilityAddTraits(.isHeader)
    }

    private func hint(_ text: String) -> some View {
        Text(text).font(.bodyMedium).foregroundStyle(.secondary)
    }

    @ViewBuilder
    private var codeSection: some View {
        heading(String(localized: "android.auth_email_verification_title"))
        hint(String(format: String(localized: "android.auth_code_destination"), access.form.codeSentTo ?? ""))
        if journey == .recovery { hint(String(localized: "android.auth_recovery_warning")) }
        FormField(String(localized: "android.auth_code_label"), text: codeBinding)
            .keyboardType(.numberPad)
            .textContentType(.oneTimeCode)
        AccountAccessErrorSection(error: access.error) { access.clearError() }
        Button(String(localized: "android.auth_verify_code")) { access.verifyCode(for: journey) { dismiss() } }
            .buttonStyle(.abastevoWideFilled)
            .disabled(viewModel.isAuthWorking || !access.canVerifyCode)
        Text(String(localized: "android.auth_code_help")).font(.bodySmall).foregroundStyle(.secondary)
        Button(resendLabel) { access.requestCode(for: journey) }
            .buttonStyle(.abastevoWideOutlined)
            .disabled(viewModel.isAuthWorking || access.form.resendSeconds > 0)
        Button(String(localized: "android.auth_change_email")) { access.changeCodeAddress() }
            .buttonStyle(.abastevoWideOutlined)
            .disabled(viewModel.isAuthWorking)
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

    private var providers: Set<String> { access.profile?.providers ?? [] }

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text(String(localized: "android.auth_reauthenticate_title"))
                .font(.headlineSmall)
                .accessibilityAddTraits(.isHeader)
            if access.profile?.hasAccountKey != false {
                FormField(String(localized: "android.auth_key_label"), text: $access.keyEntry, isSecure: true)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                    .onDisappear { access.keyEntry = "" }
                AccountAccessErrorSection(error: access.error) { access.clearError() }
                Button { access.reauthenticateWithKey() } label: {
                    Text(String(localized: "android.auth_key_login")).frame(maxWidth: .infinity)
                }
                .buttonStyle(.abastevoWideFilled)
                .disabled(viewModel.isAuthWorking || access.keyEntry.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
            } else {
                AccountAccessErrorSection(error: access.error) { access.clearError() }
            }
            if providers.contains(PortableAuth.providerGoogle) {
                if GoogleSignInControl.isConfigured {
                    GoogleSignInControl(viewModel: viewModel, access: access, mode: .reauthenticate)
                } else if access.profile?.hasAccountKey == false, !providers.contains(PortableAuth.providerApple) {
                    Text(String(localized: "android.auth_google_proof_unavailable")).font(.bodyMedium).foregroundStyle(.secondary)
                }
            }
            if providers.contains(PortableAuth.providerApple) {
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

/// Edits the public name shown on comments and as the default forum author name.
struct PublicNameEditView: View {
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var access: AccountAccessModel
    let initialName: String

    var body: some View {
        CardPage {
            PublicNameForm(viewModel: viewModel, access: access, initialName: initialName, leave: { dismiss() }, onSaved: { dismiss() })
        }
        .pageTitle(String(localized: "android.account_screen_title"))
    }
}

/// The name of an account. Without a way to leave it confirms the name of a new Google account, as Android's last step.
struct PublicNameForm: View {
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var access: AccountAccessModel
    let leave: (() -> Void)?
    let onSaved: () -> Void
    @State private var name: String

    init(
        viewModel: AppStateViewModel, access: AccountAccessModel, initialName: String,
        leave: (() -> Void)? = nil, onSaved: @escaping () -> Void
    ) {
        self.viewModel = viewModel
        self.access = access
        self.leave = leave
        self.onSaved = onSaved
        _name = State(initialValue: initialName)
    }

    var body: some View {
        FormCard {
            Text(leave == nil ? String(localized: "android.auth_confirm_public_name") : String(localized: "android.auth_edit_name"))
                .font(.headlineSmall)
                .accessibilityAddTraits(.isHeader)
            VStack(alignment: .leading, spacing: 4) {
                FormField(String(localized: "android.auth_public_name"), text: $name)
                    .textContentType(.name)
                    .autocorrectionDisabled()
                Text(String(localized: "android.auth_name_helper")).font(.bodySmall).foregroundStyle(.secondary)
            }
            Button(String(localized: "android.auth_save_name")) { access.saveName(name, onSaved: onSaved) }
                .buttonStyle(.abastevoWideFilled)
                .disabled(viewModel.isAuthWorking || name.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
            AccountAccessErrorSection(error: access.error) { access.clearError() }
            if viewModel.isAuthWorking {
                DownloadBar(fraction: nil)
            } else if let leave {
                Button(String(localized: "android.action_back"), action: leave).buttonStyle(.abastevoWideOutlined)
            }
        }
        .onAppear { access.clearError() }
        .onChange(of: name) { _, _ in access.clearError() }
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

    private static let configuration: GoogleClientConfiguration? = {
        guard let ios = Bundle.main.object(forInfoDictionaryKey: "AbastevoGoogleIOSClientID") as? String,
              let server = Bundle.main.object(forInfoDictionaryKey: "AbastevoGoogleServerClientID") as? String else {
            return nil
        }
        return GoogleClientConfiguration(ios: ios, server: server)
    }()

    /// A build without its client IDs shows nothing of Google, as on Android.
    static var isConfigured: Bool { configuration != nil }
    #else
    static let isConfigured = false
    #endif

    var body: some View {
        #if os(iOS) && canImport(AuthenticationServices) && canImport(UIKit)
        let context = access.googleContext(for: mode)
        VStack(alignment: .leading, spacing: 8) {
            Button {
                guard let configuration = Self.configuration, let context else { return }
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
                .frame(maxWidth: .infinity, minHeight: 48)
                .background(.white, in: RoundedRectangle(cornerRadius: 12, style: .continuous))
                .overlay(RoundedRectangle(cornerRadius: 12, style: .continuous).stroke(Color(hex: 0x747775), lineWidth: 1))
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .disabled(context == nil || browser.working)
            .background(GoogleWindowReference(browser: browser).allowsHitTesting(false))
            if browser.working {
                ProgressView()
                Button(String(localized: "android.action_cancel")) { browser.stop() }
                    .buttonStyle(.borderless)
            }
            if viewModel.isOfflineSimulation || viewModel.snapshot.apiEnvironment != .staging {
                Text(AccountAccessCopy.message(for: .offline)).font(.bodySmall).foregroundStyle(.secondary)
            } else if let message = browser.message {
                AccountAccessProblem(text: message) { browser.message = nil }
            } else if mode == .registration {
                Text(String(localized: "android.auth_google_existing_key_hint")).font(.bodyMedium).foregroundStyle(.secondary)
            }
        }
        .onDisappear { browser.stop() }
        .onChange(of: context) { _, _ in browser.stop() }
        #else
        EmptyView()
        #endif
    }
}
