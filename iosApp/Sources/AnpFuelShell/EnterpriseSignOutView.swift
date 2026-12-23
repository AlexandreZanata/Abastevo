import AnpFuelCore
import SwiftUI

extension View {
    /// B-BR-EMP-783, 784: asks before the account leaves while this iPhone still holds company work. Without any the account
    /// leaves at once. On iOS signing out erases the company data of the device, and the question says so.
    func companySignOut(isRequested: Binding<Bool>, enterprise: EnterpriseCoordinator, leave: @escaping () -> Void) -> some View {
        modifier(EnterpriseSignOut(enterprise: enterprise, isRequested: isRequested, leave: leave))
    }
}

private struct EnterpriseSignOut: ViewModifier {
    @ObservedObject var enterprise: EnterpriseCoordinator
    @Binding var isRequested: Bool
    let leave: () -> Void
    @StateObject private var connection = EnterpriseConnection()
    @State private var flow = EnterpriseSignOutFlow()

    private var isOnline: Bool { connection.isConnected && !enterprise.isOfflineProbe() }

    func body(content: Content) -> some View {
        content
            .onAppear { connection.watch() }
            .onDisappear { connection.stop() }
            .onChange(of: isRequested) { _, asked in
                guard asked else { return }
                isRequested = false
                if flow.ask(enterprise.deviceWork(), isOnline: isOnline) { leave() }
            }
            .onChange(of: connection.isConnected) { _, _ in flow.connection(isOnline: isOnline) }
            // A session that ended by itself has nothing left to ask.
            .onChange(of: enterprise.accountId) { _, _ in flow.cancel() }
            .sheet(isPresented: Binding(get: { flow.question != nil }, set: { if !$0 { flow.cancel() } })) {
                if let question = flow.question {
                    EnterpriseSignOutView(question: question, send: send, leave: { if flow.leave() { leave() } }, cancel: { flow.cancel() })
                        .abastevoDefaults()
                        .presentationDetents([.medium, .large])
                        .presentationDragIndicator(.visible)
                }
            }
    }

    private func send() {
        guard let turn = flow.send() else { return }
        Task {
            await enterprise.deliverEveryCompany()
            // A cancelled question ignores this answer, so nobody leaves by a late delivery.
            if flow.sent(turn, left: enterprise.deviceWork(), isOnline: isOnline) { leave() }
        }
    }
}

/// Each action follows the text that explains it, so the loss warning always comes before any of them.
private struct EnterpriseSignOutView: View {
    let question: EnterpriseSignOutQuestion
    let send: () -> Void
    let leave: () -> Void
    let cancel: () -> Void

    var body: some View {
        CardPage {
            Text(title)
                .font(.titleLarge)
                .accessibilityAddTraits(.isHeader)
                .padding(.top, 12)
            if question.stage == .trip { trip } else { work }
        }
    }

    private var title: String {
        if question.stage == .trip { return String(localized: "android.sign_out_trip_title") }
        return question.isUnsent ? String(localized: "android.sign_out_work_title") : String(localized: "android.sign_out_unchecked_title")
    }

    @ViewBuilder
    private var trip: some View {
        Text(String(localized: "enterprise.sign_out.trip"))
        Button(String(localized: "android.action_back"), action: cancel)
            .buttonStyle(.abastevoWideFilled)
            .accessibilityIdentifier("sign-out-cancel")
        Button(String(localized: "android.sign_out_leave_anyway"), action: leave)
            .buttonStyle(.abastevoWideText)
            .accessibilityIdentifier("sign-out-leave")
    }

    @ViewBuilder
    private var work: some View {
        if question.isUnsent {
            count
            if question.isIncomplete {
                EnterpriseLiveText(String(localized: "android.sign_out_incomplete")).foregroundStyle(AbastevoTheme.errorRed)
            }
            if !question.isOnline { EnterpriseLiveText(String(localized: "android.sign_out_offline")) }
            Button(question.isSending ? String(localized: "android.sign_out_sending") : String(localized: "android.sign_out_send"), action: send)
                .buttonStyle(.abastevoWideFilled)
                .disabled(!question.canSend)
                .accessibilityIdentifier("sign-out-send")
            Text(String(localized: "enterprise.sign_out.loss"))
        }
        if question.unchecked { Text(String(localized: "enterprise.sign_out.unchecked")) }
        Button(question.isUnsent ? String(localized: "enterprise.sign_out.leave") : String(localized: "android.sign_out_leave_anyway"),
               role: .destructive, action: leave)
            .buttonStyle(.abastevoWideOutlined)
            .disabled(question.isSending)
            .accessibilityIdentifier("sign-out-leave")
        Button(String(localized: "android.action_cancel"), action: cancel)
            .buttonStyle(.abastevoWideText)
            .accessibilityIdentifier("sign-out-cancel")
    }

    private var count: some View {
        VStack(alignment: .leading, spacing: 4) {
            if question.records > 0 {
                Text(String(format: String(localized: "android.sign_out_records"), locale: Locale.current, question.records)).font(.titleMedium)
            }
            if question.photos > 0 {
                Text(String(format: String(localized: "android.sign_out_photos"), locale: Locale.current, question.photos)).font(.titleMedium)
            }
            Text(String(format: String(localized: "android.sign_out_size"), locale: Locale.current, question.bytes.formatted(.byteCount(style: .file))))
        }
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("sign-out-count")
    }
}
