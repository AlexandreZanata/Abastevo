import StoreKit
import SwiftUI
import AnpFuelCore

/// Premium for someone without an account: the price comes before the account step.
struct PremiumGuestOverview: View {
    @ObservedObject var host: AppStateViewModel
    @Environment(\.dismiss) private var dismiss
    @Environment(\.scenePhase) private var scenePhase
    @Environment(\.colorScheme) private var scheme
    @State private var offers: [PremiumOffer]?
    let signIn: () -> Void

    private struct Request: Equatable {
        let origin: String
        let active: Bool
    }

    var body: some View {
        let request = Request(
            origin: host.snapshot.apiEnvironment.origin,
            active: scenePhase == .active && !host.isOfflineSimulation && !host.isAuthWorking
        )
        NavigationStack {
            CardPage(spacing: 16) {
                if let offers, !offers.isEmpty {
                    PremiumOfferCards(offers: offers, guest: true) { _ in signIn() }
                    Text(String(localized: "android.premium_guest_note"))
                        .font(.bodyMedium)
                        .foregroundStyle(AbastevoTheme.muted(scheme))
                    PremiumLegalLinks()
                } else if offers == nil, request.active {
                    SkeletonGroup { SkeletonCard(height: 340) }
                } else {
                    PremiumSignedOutCard(signIn: signIn)
                }
            }
            .rootPageTitle(String(localized: "android.premium_section_title"))
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    PageBackButton { dismiss() }
                }
            }
        }
        .task(id: request) {
            guard request.active else { return }
            let loaded = await PlanPreview.offers(host)
            if !Task.isCancelled { offers = loaded }
        }
    }
}

/// Premium of the signed-in account: status, plans, ad reward, benefits and subscription.
public struct PremiumStoreSheetView: View {
    @ObservedObject var model: PremiumStoreModel
    @Environment(\.dismiss) private var dismiss
    @Environment(\.scenePhase) private var scenePhase
    @State private var rewardSheet = UUID()
    @State private var confirmingApproval: PremiumApprovalRequest?
    @State private var opened = false
    private let signIn: (() -> Void)?

    public init(model: PremiumStoreModel, signIn: (() -> Void)? = nil) {
        self.model = model
        self.signIn = signIn
    }

    public var body: some View {
        NavigationStack {
            CardPage(spacing: 16) {
                if model.status == nil, !opened || model.phase == .loading {
                    loading
                } else {
                    content
                }
                Text(String(localized: "premium.cancel_and_delete")).font(.bodySmall).foregroundStyle(.secondary)
                PremiumLegalLinks()
            }
            .rootPageTitle(String(localized: "android.premium_section_title"))
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    PageBackButton { dismiss() }
                }
            }
            .refreshable { await model.refresh() }
        }
        .manageSubscriptionsSheet(isPresented: $model.showManageSheet)
        .confirmationDialog(
            String(localized: "premium.recheck_title"),
            isPresented: Binding(get: { confirmingApproval != nil }, set: { if !$0 { confirmingApproval = nil } }),
            titleVisibility: .visible, presenting: confirmingApproval
        ) { request in
            Button(String(localized: "premium.recheck_confirm")) {
                Task { await model.recheckApproval(confirmed: request) }
            }
            Button(String(localized: "android.action_cancel"), role: .cancel) {}
        } message: { _ in
            Text(String(localized: "premium.recheck_detail"))
        }
        .onChange(of: model.approval?.id) { _, _ in confirmingApproval = nil }
        .task {
            model.openRewards(rewardSheet)
            if !model.watching { await model.refresh() }
            opened = true
        }
        .onDisappear { model.closeRewards(rewardSheet) }
        .onChange(of: model.showManageSheet) { _, shown in
            if !shown { Task { await model.refresh() } }
        }
        .onChange(of: scenePhase) { _, phase in
            if phase == .active && !model.isWorking && !model.showManageSheet {
                Task { await model.refresh() }
            }
        }
    }

    @ViewBuilder
    private var loading: some View {
        PremiumLoadingNote()
        GroupTitle(text: String(localized: "android.premium_status_section_title"))
        PremiumStatusSkeleton()
        GroupTitle(text: String(localized: "android.premium_capabilities_title"))
        PremiumBenefitsSkeleton()
        PremiumActions(model: model, signIn: signIn)
    }

    @ViewBuilder
    private var content: some View {
        PremiumProgress(phase: model.phase)
        PremiumStatusCard(status: model.status)
        PremiumMessage(model: model, signIn: signIn)
        PremiumStoreSection(model: model) { confirmingApproval = $0 }
        RewardOfferCard(model: model)
        if let benefits = model.status?.listedBenefits, model.status?.isPremiumActive == true, !benefits.isEmpty {
            GroupTitle(text: String(localized: "android.premium_capabilities_title"))
            PremiumBenefitsCard(benefits: benefits)
        }
        PremiumActions(model: model, signIn: signIn)
    }
}

/// Cancel, renew and restore. The App Store concludes every change.
struct PremiumManagementView: View {
    @ObservedObject var model: PremiumStoreModel
    let signIn: (() -> Void)?

    var body: some View {
        CardPage(spacing: 16) {
            if model.status == nil, model.phase == .loading {
                PremiumLoadingNote()
                GroupTitle(text: String(localized: "android.premium_status_section_title"))
                PremiumStatusSkeleton()
            } else {
                PremiumProgress(phase: model.phase)
                GroupTitle(text: String(localized: "android.premium_status_section_title"))
                PremiumStatusCard(status: model.status)
                PremiumMessage(model: model, signIn: signIn)
            }
            guidance
            actions
            Text(String(localized: "premium.cancel_and_delete")).font(.bodySmall).foregroundStyle(.secondary)
        }
        .refreshable { await model.refresh() }
        .pageTitle(String(localized: "android.premium_manage"))
    }

    private var guidance: some View {
        FormCard(spacing: 8) {
            Text(String(localized: "android.premium_management_guidance")).font(.bodyMedium)
            Text(String(localized: "android.premium_management_refresh_hint")).font(.bodySmall).foregroundStyle(.secondary)
        }
    }

    private var actions: some View {
        RowsCard {
            PremiumActionRow(icon: "storefront", title: String(localized: "premium.manage_app_store"), trailing: "open_in_new") {
                model.showManageSheet = true
            }
            RowDivider()
            PremiumActionRow(
                icon: "restore", title: String(localized: "android.premium_restore"),
                subtitle: String(localized: "premium.restore_note")
            ) { Task { await model.restore() } }
            RowDivider()
            PremiumActionRow(icon: "refresh", title: String(localized: "android.premium_refresh_status")) {
                Task { await model.refresh() }
            }
        }
        .disabled(model.isWorking)
    }
}

// MARK: - Parts

private struct PremiumLegalLinks: View {
    var body: some View {
        FlowRow {
            if let terms = PublicWebLinks.terms { Link(String(localized: "premium.terms_eula"), destination: terms) }
            if let privacy = PublicWebLinks.privacy { Link(String(localized: "premium.privacy_policy"), destination: privacy) }
        }
        .buttonStyle(.abastevoText)
    }
}

private struct PremiumLoadingNote: View {
    var body: some View {
        Text(String(localized: "android.premium_loading")).font(.bodySmall).foregroundStyle(.secondary)
    }
}

/// A store or server step that is running, above the status.
private struct PremiumProgress: View {
    let phase: PremiumStoreModel.Phase

    private var label: String? {
        switch phase {
        case .purchasing: return String(localized: "premium.purchase_launching")
        case .verifying: return String(localized: "android.premium_purchase_verifying")
        case .restoring: return String(localized: "premium.restoring")
        case .idle, .loading, .message: return nil
        }
    }

    var body: some View {
        if let label {
            VStack(alignment: .leading, spacing: 4) {
                WorkingLine()
                Text(label).font(.bodySmall).foregroundStyle(.secondary)
            }
            .accessibilityElement(children: .combine)
            .accessibilityAddTraits(.updatesFrequently)
        } else if phase == .loading {
            WorkingLine().accessibilityLabel(String(localized: "android.premium_loading"))
        }
    }
}

/// Thin bar that moves while something runs. The system shows a spinner when no share is known.
struct WorkingLine: View {
    @Environment(\.colorScheme) private var scheme
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var moved = false

    var body: some View {
        Capsule()
            .fill(AbastevoTheme.placeholder(scheme))
            .overlay {
                GeometryReader { box in
                    Capsule()
                        .fill(AbastevoTheme.primary(scheme))
                        .frame(width: box.size.width * 0.35)
                        .offset(x: moved ? box.size.width : -box.size.width * 0.35)
                }
            }
            .clipShape(Capsule())
            .frame(height: 4)
            .frame(maxWidth: .infinity)
            .accessibilityElement()
            .onAppear {
                guard !reduceMotion else { return }
                withAnimation(.linear(duration: 1.2).repeatForever(autoreverses: false)) { moved = true }
            }
    }
}

/// What just happened, the step that solves it, and a way to put it away.
private struct PremiumMessage: View {
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var model: PremiumStoreModel
    let signIn: (() -> Void)?

    var body: some View {
        if case .message(let text, let next) = model.phase {
            FormCard {
                Text(text)
                    .font(.bodyMedium)
                    .foregroundStyle(next == .refused ? AbastevoTheme.error(scheme) : AbastevoTheme.primary(scheme))
                    .accessibilityAddTraits(.updatesFrequently)
                if let step = step(next) {
                    Button(step.label, action: step.run)
                        .buttonStyle(.abastevoWideFilled)
                        .disabled(model.isWorking)
                }
                Button(String(localized: "android.action_dismiss")) { model.dismissMessage() }
                    .buttonStyle(.abastevoWideOutlined)
            }
        } else if model.needsVerification, model.phase == .idle {
            NoticeRow(text: String(localized: "premium.verify_retry"), actionLabel: String(localized: "android.action_retry")) {
                Task { await model.retryVerification() }
            }
            .disabled(model.isWorking)
        }
    }

    private func step(_ next: PremiumStoreModel.Next) -> (label: String, run: () -> Void)? {
        if model.needsVerification {
            return (String(localized: "android.action_retry"), { Task { await model.retryVerification() } })
        }
        switch next {
        case .reload: return (String(localized: "android.action_retry"), { Task { await model.refresh() } })
        case .restore: return (String(localized: "android.premium_restore"), { Task { await model.restore() } })
        case .signIn:
            guard let signIn else { return nil }
            return (String(localized: "android.profile_action_sign_in"), signIn)
        case .none, .refused: return nil
        }
    }
}

/// Plans of the App Store, or the reason why there is nothing to buy.
private struct PremiumStoreSection: View {
    @ObservedObject var model: PremiumStoreModel
    let recheck: (PremiumApprovalRequest) -> Void

    var body: some View {
        switch model.availability {
        case .active:
            if model.status?.isActiveElsewhere == true {
                GroupTitle(text: String(localized: "android.premium_store_section_title"))
                note(String(localized: "premium.active_platforms"))
            }
        case .pending: pending
        case .managed: EmptyView()
        case .unavailable:
            if model.status != nil { note(String(localized: "premium.iphone_subscription_unavailable")) }
        case .unknown: retry
        case .available: plans
        }
    }

    private func note(_ text: String) -> some View {
        FormCard { Text(text).font(.bodyMedium) }
    }

    private var retry: some View {
        Button(String(localized: "android.action_retry")) { Task { await model.refresh() } }
            .buttonStyle(.abastevoWideOutlined)
            .disabled(model.isWorking)
    }

    private var pending: some View {
        FormCard {
            if let request = model.approval, let status = model.status, status.state != "PENDING" {
                Text(String(localized: "premium.approval_pending")).font(.bodyMedium)
                if request.matches(status), AppStore.canMakePayments {
                    Button(String(localized: "premium.recheck_action")) { recheck(request) }
                        .buttonStyle(.abastevoWideOutlined)
                        .disabled(model.isWorking || model.needsVerification)
                } else {
                    Text(String(localized: "premium.recheck_blocked")).font(.bodyMedium)
                }
            } else {
                Text(String(localized: "premium.purchase_pending")).font(.bodyMedium)
            }
        }
    }

    @ViewBuilder
    private var plans: some View {
        if !AppStore.canMakePayments {
            note(String(localized: "premium.restricted"))
        } else if !model.plans.isEmpty {
            PremiumOfferCards(offers: model.plans.map(\.offer)) { offer in
                guard let plan = model.plans.first(where: { $0.id == offer.id }) else { return }
                Task { await model.purchase(plan) }
            }
            .disabled(model.isWorking || model.needsVerification)
        } else if model.phase == .loading {
            GroupTitle(text: String(localized: "android.premium_store_section_title"))
            FormCard {
                WorkingLine()
                Text(String(localized: "premium.plans_loading")).font(.bodyMedium).foregroundStyle(.secondary)
            }
            .accessibilityElement(children: .combine)
        } else if !model.isWorking, !model.needsVerification {
            EmptyStateCard(
                icon: "cloud_off_outlined", message: String(localized: "android.premium_store_plans_unavailable"),
                hint: String(localized: "premium.plans_retry_hint"), actionLabel: String(localized: "android.action_retry")
            ) { Task { await model.refresh() } }
        }
    }
}

private struct PremiumActions: View {
    @ObservedObject var model: PremiumStoreModel
    let signIn: (() -> Void)?

    var body: some View {
        GroupTitle(text: String(localized: "android.premium_actions_section_title"))
        RowsCard {
            ToolRow(icon: "refresh", title: String(localized: "android.premium_refresh_status")) {
                Task { await model.refresh() }
            }
            .disabled(model.isWorking)
            RowDivider()
            NavigationLink { PremiumManagementView(model: model, signIn: signIn) } label: {
                ToolRowLabel(icon: "credit_card", title: String(localized: "android.premium_manage"))
            }
            .buttonStyle(.plain)
            RowDivider()
            ToolRow(icon: "restore", title: String(localized: "android.premium_restore")) {
                Task { await model.restore() }
            }
            .disabled(model.isWorking)
        }
    }
}

/// Row of the management page: gold icon, title, an optional note and where it leads.
private struct PremiumActionRow: View {
    @Environment(\.colorScheme) private var scheme
    @Environment(\.isEnabled) private var isEnabled
    let icon: String
    let title: String
    var subtitle: String?
    var trailing = "chevron_right"
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            HStack(spacing: 16) {
                AbIcon(icon).foregroundStyle(AbastevoTheme.goldAccent(scheme))
                VStack(alignment: .leading, spacing: 2) {
                    Text(title).font(.bodyLarge)
                    if let subtitle { Text(subtitle).font(.bodySmall).foregroundStyle(AbastevoTheme.muted(scheme)) }
                }
                .multilineTextAlignment(.leading)
                .frame(maxWidth: .infinity, alignment: .leading)
                AbIcon(trailing).foregroundStyle(AbastevoTheme.outline(scheme))
            }
            .foregroundStyle(AbastevoTheme.primary(scheme))
            .padding(.horizontal, 16)
            .padding(.vertical, 12)
            .frame(minHeight: 48)
            .opacity(isEnabled ? 1 : 0.38)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }
}
