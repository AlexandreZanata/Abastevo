import AnpFuelCore
import SwiftUI

/// The choice between the personal use and each company of this account (Android `ContextChooser`). The company home shows
/// the same content in a sheet, without leaving the company.
struct EnterpriseContextSections: View {
    @ObservedObject var enterprise: EnterpriseCoordinator
    @ObservedObject var connection: EnterpriseConnection
    let signedIn: Bool
    let openSignIn: () -> Void
    let usePersonal: () -> Void

    private var isConnected: Bool { connection.isConnected && !enterprise.isOfflineProbe() && enterprise.accessError != .offline }

    /// An earlier failed attempt never blocks a new one: only the network path of this moment does.
    private var canAsk: Bool { connection.isConnected && !enterprise.isOfflineProbe() && signedIn && !enterprise.isBusy }

    private var needsSignIn: Bool {
        !signedIn || enterprise.accessError == .signInRequired || enterprise.accessError == .freshAuthRequired
    }

    var body: some View {
        Text(String(localized: "android.enterprise_context_title"))
            .font(.titleLarge)
            .accessibilityAddTraits(.isHeader)
            .onAppear { enterprise.countWaitingWork() }
            .onChange(of: enterprise.contexts) { _, _ in enterprise.countWaitingWork() }
        Text(String(localized: "android.enterprise_context_intro"))
        Button(String(localized: "android.enterprise_context_personal"), action: usePersonal)
            .buttonStyle(.abastevoWideFilled)
            .accessibilityIdentifier("enterprise-context-personal")
        status
        companies
        Button(String(localized: "android.enterprise_context_refresh")) { enterprise.refreshContexts() }
            .buttonStyle(.abastevoWideFilled)
            .disabled(!canAsk)
        if needsSignIn {
            Button(String(localized: "android.enterprise_invitation_sign_in"), action: openSignIn)
                .buttonStyle(.abastevoWideFilled)
                .disabled(enterprise.isBusy)
        }
        NavigationLink(String(localized: "android.enterprise_context_invitation")) {
            EnterpriseInvitationView(enterprise: enterprise, openSignIn: openSignIn)
        }
        .buttonStyle(.abastevoWideText)
        .disabled(enterprise.isBusy)
    }

    @ViewBuilder
    private var status: some View {
        if !isConnected {
            EnterpriseLiveText(signedIn ? String(localized: "android.enterprise_context_reconnect") : String(localized: "android.enterprise_context_offline"))
                .accessibilityIdentifier("enterprise-context-reconnect")
        }
        if enterprise.isBusy {
            ProgressView().frame(minHeight: 44)
            EnterpriseLiveText(String(localized: "android.enterprise_context_busy"))
        }
        if let error = enterprise.accessError, error != .offline {
            EnterpriseLiveText(message(error)).foregroundStyle(AbastevoTheme.errorRed)
        }
        if !signedIn {
            Text(String(localized: "android.enterprise_context_sign_in"))
        } else if enterprise.contextsLoaded && enterprise.contexts.isEmpty && enterprise.suspendedCompanies.isEmpty && !enterprise.isBusy {
            Text(String(localized: "android.enterprise_context_empty"))
        }
    }

    @ViewBuilder
    private var companies: some View {
        ForEach(enterprise.contexts) { context in
            option(context)
        }
        if signedIn && enterprise.waitingWork.unchecked {
            EnterpriseLiveText(String(localized: "android.enterprise_context_waiting_unchecked"))
        }
        ForEach(Array(enterprise.suspendedCompanies.enumerated()), id: \.offset) { entry in
            EnterpriseSuspendedAccessCard(name: entry.element)
        }
    }

    private func option(_ context: EnterpriseContextSummary) -> some View {
        FormCard(spacing: 12) {
            Text(context.name).font(.titleMedium)
            // Read from this company's own store; a switch never moves or sends it.
            let waiting = waitingItems(context)
            if waiting > 0 {
                Text(String(localized: "android.enterprise_context_waiting", defaultValue: "Waiting on this device: \(waiting)"))
                    .font(.labelLarge)
                    .accessibilityIdentifier("enterprise-context-waiting")
            }
            EnterpriseModeNotice(mode: context.dataMode)
            if let status = context.status, !context.offersNewWork {
                Text(EnterpriseStatusLabels.title(status)).font(.labelLarge)
                EnterpriseStatusNotice(status: status, observedAtMillis: enterprise.contextsObservedAtMillis)
            }
            Button(String(localized: "android.enterprise_context_select", defaultValue: "Enter \(context.name)")) {
                enterprise.select(context)
            }
            .buttonStyle(.abastevoWideFilled)
            .disabled(!canAsk)
        }
    }

    private func waitingItems(_ context: EnterpriseContextSummary) -> Int {
        guard let account = enterprise.accountId,
              let partition = EnterprisePartition(accountId: account, origin: enterprise.origin, organizationId: context.organizationId) else { return 0 }
        return enterprise.waitingWork.waiting(partition)
    }

    private func message(_ error: EnterpriseAccessError) -> String {
        switch error {
        case .signInRequired: return String(localized: "android.enterprise_invitation_fresh_required")
        case .stale: return String(localized: "android.enterprise_context_unconfirmed")
        case .unavailable: return String(localized: "android.enterprise_context_unavailable")
        default: return EnterpriseCoordinator.accessMessage(error)
        }
    }
}
