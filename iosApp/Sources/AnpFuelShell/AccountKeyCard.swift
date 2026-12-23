import LocalAuthentication
import SwiftUI
import UIKit
import UniformTypeIdentifiers
import AnpFuelCore

/// The retained account key (Android `AccountKeyCard`, B-BR-IOS-ID). It stays covered until the device owner
/// confirms with the screen lock, and it is covered again after a minute or when the app leaves the screen.
struct AccountKeyCard: View {
    private enum Action {
        case reveal
        case copy
        case save
        case share
    }

    private static let visibleSeconds = 60

    @Environment(\.colorScheme) private var scheme
    @Environment(\.scenePhase) private var scenePhase
    @ObservedObject var access: AccountAccessModel
    let backup: AuthKeyBackup
    @State private var isRevealed = false
    @State private var isUnlocking = false
    @State private var confirming: Action?
    @State private var needsDeviceLock = false
    @State private var isExporting = false
    @State private var isSharing = false
    @State private var notice: String?

    var body: some View {
        FormCard(padding: 20) {
            HStack(spacing: 12) {
                AbIcon("lock")
                Text(String(localized: "android.profile_backup_title"))
                    .font(.titleMedium)
                    .accessibilityAddTraits(.isHeader)
            }
            if !backup.username.isEmpty {
                Text(String(format: String(localized: "android.profile_backup_username"), backup.username)).font(.labelLarge)
            }
            Text(String(localized: "android.profile_backup_subtitle"))
                .font(.bodyMedium)
                .foregroundStyle(AbastevoTheme.muted(scheme))
            keyRow
            HStack(spacing: 8) {
                Button(String(localized: "android.auth_copy_key")) { confirming = .copy }
                    .buttonStyle(.abastevoWideOutlined)
                Button(String(localized: "android.account_key_save_file")) { confirming = .save }
                    .buttonStyle(.abastevoWideFilled)
            }
            Button(String(localized: "android.account_key_share_title")) { confirming = .share }
                .buttonStyle(.abastevoWideText)
            if let notice { Text(notice).font(.bodySmall) }
        }
        .disabled(isUnlocking)
        .task(id: isRevealed) {
            guard isRevealed else { return }
            try? await Task.sleep(for: .seconds(Self.visibleSeconds))
            if !Task.isCancelled { isRevealed = false }
        }
        .onChange(of: scenePhase) { _, phase in
            if phase != .active { isRevealed = false }
            if phase == .background { access.lockKey() }
        }
        .alert(
            String(localized: "android.account_key_export_title"),
            isPresented: Binding(get: { confirming != nil }, set: { if !$0 { confirming = nil } }), presenting: confirming
        ) { action in
            Button(String(localized: "android.auth_continue")) { authorize(action) }
            Button(String(localized: "android.action_cancel"), role: .cancel) {}
        } message: { _ in
            Text(String(localized: "android.account_key_export_warning"))
        }
        .background {
            // A second alert on the same view would replace the first.
            Color.clear
                .alert(String(localized: "android.account_key_unlock_title"), isPresented: $needsDeviceLock) {
                    Button(String(localized: "android.auth_continue"), role: .cancel) {}
                } message: {
                    Text(String(localized: "android.account_key_device_lock_required"))
                }
                .fileExporter(
                    isPresented: $isExporting, document: AccountKeyFile(key: backup.accountKey), contentType: .plainText,
                    defaultFilename: "abastevo-account-key"
                ) { result in
                    switch result {
                    case .success: notice = String(localized: "android.account_key_saved")
                    case .failure: notice = String(localized: "android.account_key_export_failed")
                    }
                }
                .sheet(isPresented: $isSharing) {
                    AccountKeyShareSheet(key: backup.accountKey).presentationDetents([.medium, .large])
                }
        }
    }

    private var keyRow: some View {
        HStack(spacing: 8) {
            Text(isRevealed ? grouped : "•••• •••• •••• ••••")
                .font(.titleMedium.monospaced())
                .frame(maxWidth: .infinity, alignment: .leading)
                .privacySensitive()
                .accessibilityLabel(isRevealed ? backup.accountKey : String(localized: "android.auth_key_label"))
            Button {
                if isRevealed { isRevealed = false } else { authorize(.reveal) }
            } label: {
                AbIcon(isRevealed ? "visibility_off" : "visibility").frame(minWidth: 48, minHeight: 48).contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel(isRevealed ? String(localized: "android.profile_backup_hide") : String(localized: "android.profile_backup_show"))
        }
        .padding(.leading, 16)
        .overlay { RoundedRectangle(cornerRadius: 12, style: .continuous).strokeBorder(AbastevoTheme.outline(scheme)) }
    }

    private var grouped: String {
        let key = Array(backup.accountKey)
        return stride(from: 0, to: key.count, by: 4).map { String(key[$0..<min($0 + 4, key.count)]) }.joined(separator: " ")
    }

    private func authorize(_ action: Action) {
        guard !isUnlocking else { return }
        if access.isKeyUnlocked(backup) {
            perform(action)
            return
        }
        isUnlocking = true
        Task {
            let outcome = await DeviceOwnerCheck.run(reason: String(localized: "account.key.unlock_reason"))
            isUnlocking = false
            switch outcome {
            case .confirmed:
                access.unlockKey(backup)
                perform(action)
            case .cancelled:
                break
            case .noDeviceLock:
                needsDeviceLock = true
            case .failed:
                notice = String(localized: "android.account_key_export_failed")
            }
        }
    }

    private func perform(_ action: Action) {
        switch action {
        case .reveal:
            isRevealed = true
        case .copy:
            UIPasteboard.general.setItems(
                [[UTType.utf8PlainText.identifier: backup.accountKey]],
                options: [.localOnly: true, .expirationDate: Date().addingTimeInterval(TimeInterval(Self.visibleSeconds))]
            )
            notice = String(localized: "android.account_key_copied")
        case .save:
            isExporting = true
        case .share:
            isSharing = true
        }
    }
}

/// Asks for Face ID, Touch ID or the passcode before something private is shown.
enum DeviceOwnerCheck {
    enum Outcome {
        case confirmed
        case cancelled
        case noDeviceLock
        case failed
    }

    static func run(reason: String) async -> Outcome {
        let context = LAContext()
        var problem: NSError?
        guard context.canEvaluatePolicy(.deviceOwnerAuthentication, error: &problem) else {
            return problem?.code == LAError.Code.passcodeNotSet.rawValue ? .noDeviceLock : .failed
        }
        do {
            let confirmed = try await context.evaluatePolicy(.deviceOwnerAuthentication, localizedReason: reason)
            return confirmed ? .confirmed : .cancelled
        } catch {
            let cancelled: [LAError.Code] = [.userCancel, .systemCancel, .appCancel, .authenticationFailed]
            return (error as? LAError).map { cancelled.contains($0.code) } == true ? .cancelled : .failed
        }
    }
}

private struct AccountKeyFile: FileDocument {
    static var readableContentTypes: [UTType] { [.plainText] }

    let key: String

    init(key: String) { self.key = key }

    init(configuration: ReadConfiguration) throws { throw CocoaError(.fileReadUnsupportedScheme) }

    func fileWrapper(configuration: WriteConfiguration) throws -> FileWrapper {
        FileWrapper(regularFileWithContents: Data(key.utf8))
    }
}

private struct AccountKeyShareSheet: UIViewControllerRepresentable {
    let key: String

    func makeUIViewController(context: Context) -> UIActivityViewController {
        UIActivityViewController(activityItems: [key], applicationActivities: nil)
    }

    func updateUIViewController(_ controller: UIActivityViewController, context: Context) {}
}
