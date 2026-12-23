import SwiftUI
import AnpFuelCore

/// "My contributions": what this device sent or still keeps, one card for each price. Nothing here is public.
@MainActor
public struct MyContributionsSheetView: View {
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var viewModel: AppStateViewModel

    public var body: some View {
        NavigationStack {
            MyContributionsPage(viewModel: viewModel, identity: viewModel.identity)
                .rootPageTitle(String(localized: "android.profile_contributions_section"))
                .toolbar {
                    ToolbarItem(placement: .cancellationAction) { PageBackButton { dismiss() } }
                }
        }
    }
}

@MainActor
private struct MyContributionsPage: View {
    private static let pageSize = 20

    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var identity: IdentityCoordinator
    @State private var shown = Self.pageSize

    var body: some View {
        let items = identity.items(of: .priceObservation)
        CardPage(spacing: 16) {
            ContributionsHero(items: items) { viewModel.activeSheet = .capturePrice }
            if items.isEmpty {
                VStack(alignment: .leading, spacing: 8) {
                    Text(String(localized: "android.profile_contributions_empty"))
                        .font(.bodyLarge)
                        .foregroundStyle(AbastevoTheme.primary(scheme))
                    Button(String(localized: "android.community_action_contribute")) { viewModel.activeSheet = .capturePrice }
                        .buttonStyle(.abastevoWideOutlined)
                }
            }
            ForEach(items.prefix(shown)) { item in
                ContributionLedgerRow(viewModel: viewModel, identity: identity, item: item)
            }
            if items.count > shown {
                Button(String(localized: "android.feed_load_more")) { shown += Self.pageSize }.buttonStyle(.abastevoWideOutlined)
            }
            OwnObservationHistorySection(viewModel: viewModel)
            if !viewModel.snapshot.myContributions.isEmpty { oldDrafts }
        }
        .task {
            identity.dispatchPending()
            await identity.refreshAcceptedStatuses()
        }
    }

    /// Notes that older versions kept on this device and never sent.
    private var oldDrafts: some View {
        PageSection(String(localized: "community.old_drafts")) {
            ForEach(viewModel.snapshot.myContributions) { entry in
                VStack(alignment: .leading, spacing: 4) {
                    Text(StationText.display(entry.stationName)).font(.titleMedium)
                    Text(entry.product.localizedName + " · " + AbastevoTheme.formatBrlMilli(entry.amountMilli))
                        .font(.bodySmall)
                        .foregroundStyle(AbastevoTheme.muted(scheme))
                }
            }
        }
    }
}

private struct ContributionsHero: View {
    @Environment(\.colorScheme) private var scheme
    let items: [CommunityOutboxItem]
    let contribute: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack(spacing: 12) {
                AbIcon("assignment_turned_in", size: 32)
                VStack(alignment: .leading, spacing: 0) {
                    Text(String(localized: "android.profile_contributions_section"))
                        .font(.display(22, .bold))
                        .accessibilityAddTraits(.isHeader)
                    Text(String(localized: "android.contributions_screen_subtitle")).font(.bodySmall)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            if !items.isEmpty { summary }
            Button(action: contribute) {
                IconLabel(title: String(localized: "android.community_action_contribute"), icon: "add")
            }
            .buttonStyle(.abastevoWideFilled)
        }
        .foregroundStyle(AbastevoTheme.primary(scheme))
        .padding(20)
        .background(AbastevoTheme.cardBackground(scheme))
        .abastevoCardOutline(AbastevoTheme.cardBorder(scheme))
    }

    private var summary: some View {
        let states = items.map { ContributionState($0) }
        let queued = states.filter { $0 == .queued || $0 == .retrying }.count
        let cancelled = states.filter { $0 == .cancelled }.count
        return FlowRow(spacing: 8, lineSpacing: 8) {
            chip(String(format: String(localized: "android.contributions_summary_total"), items.count), icon: "history")
            chip(String(format: String(localized: "android.contributions_summary_queued"), queued), icon: "cloud_upload")
            if cancelled > 0 { chip(String(format: String(localized: "android.contributions_summary_cancelled"), cancelled), icon: nil) }
        }
    }

    private func chip(_ text: String, icon: String?) -> some View {
        HStack(spacing: 8) {
            if let icon { AbIcon(icon, size: 16) }
            Text(text).font(.labelLarge).fixedSize()
        }
        .padding(.horizontal, icon == nil ? 16 : 10)
        .frame(minHeight: 32)
        .overlay { RoundedRectangle(cornerRadius: 8, style: .continuous).strokeBorder(AbastevoTheme.outline(scheme)) }
    }
}

/// One price: the fuel, where and how much, what happened to it, and what the driver can still do.
@MainActor
private struct ContributionLedgerRow: View {
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var identity: IdentityCoordinator
    let item: CommunityOutboxItem

    private var state: ContributionState { ContributionState(item) }

    var body: some View {
        FormCard(spacing: 8) {
            HStack(spacing: 12) {
                if let price = item.price {
                    FuelIcon(price.product, size: 40)
                    VStack(alignment: .leading, spacing: 2) {
                        Text(price.product.localizedName).font(.titleSmallBold).foregroundStyle(AbastevoTheme.primary(scheme))
                        Text(detail(price)).font(.bodySmall).foregroundStyle(AbastevoTheme.muted(scheme))
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                }
                if CommunityOutbox.isCancellable(item) { cancel }
            }
            HStack(spacing: 6) {
                AbIcon(state.icon, size: 16)
                Text(state.label).font(.labelMedium)
            }
            .foregroundStyle(AbastevoTheme.muted(scheme))
            .accessibilityElement(children: .combine)
            if state == .rejected {
                Text(ContributionRefusalAdvice(code: item.lastCode).text).font(.bodySmall).foregroundStyle(AbastevoTheme.muted(scheme))
            }
            actions
        }
    }

    private func detail(_ price: CommunityPriceDraft) -> String {
        var parts = [StationText.display(price.stationName), AbastevoTheme.formatBrlMilli(price.amountMilli)]
        if price.photo != nil { parts.append(String(localized: "community.with_photo")) }
        return parts.joined(separator: " · ")
    }

    private var cancel: some View {
        Button { identity.cancelContribution(item.id) } label: {
            AbIcon("close", size: 20)
                .foregroundStyle(AbastevoTheme.muted(scheme))
                .frame(width: 44, height: 44)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(String(localized: "android.profile_contributions_cancel"))
    }

    /// What iOS offers besides Android's automatic retry.
    @ViewBuilder
    private var actions: some View {
        if item.status == .pending && item.attempts > 0 {
            Button(String(localized: "android.action_retry")) { identity.retryNow(item.id) }.buttonStyle(.abastevoText)
        } else if item.status == .unconfirmed {
            Button(String(localized: "identity.outbox_send_again", defaultValue: "Send again")) { identity.retryNow(item.id) }
                .buttonStyle(.abastevoText)
        } else if item.status == .draft && viewModel.currentAccountIdOrNil == nil {
            Button(String(localized: "community.sign_in_publish")) { viewModel.activeSheet = .auth }.buttonStyle(.abastevoText)
        } else if item.status.isTerminal {
            Button(String(localized: "community.remove_from_list"), role: .destructive) { identity.discard(item.id) }
                .buttonStyle(.abastevoText)
        }
    }
}

private extension ContributionState {
    var icon: String {
        switch self {
        case .cancelled: return "block"
        case .retrying: return "sync"
        case .queued: return "schedule"
        default: return "info_outlined"
        }
    }

    var label: String {
        switch self {
        case .cancelled: return String(localized: "android.profile_contributions_state_cancelled")
        case .retrying: return String(localized: "android.profile_contributions_state_retrying")
        case .queued: return String(localized: "android.profile_contributions_state_queued")
        case .pending: return String(localized: "android.profile_contributions_state_pending")
        case .accepted: return String(localized: "android.profile_contributions_state_accepted")
        case .disputed: return String(localized: "android.profile_contributions_state_disputed")
        case .rejected: return String(localized: "android.profile_contributions_state_rejected")
        }
    }
}
