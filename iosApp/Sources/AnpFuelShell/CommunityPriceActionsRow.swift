import SwiftUI
import AnpFuelCore

/// Reads and sends the votes, the confirmation and the report of one community price. Its screen state is in
/// `CommunityPriceActions`; this keeps the answers of another account, server or price out of it.
@MainActor
final class CommunityPriceActionsModel: ObservableObject {
    struct Target: Equatable {
        let accountId: String?
        let origin: String
        let offline: Bool
        let reference: CommunityContributionReference
    }

    @Published private(set) var state = CommunityPriceActions()
    @Published private(set) var problem: String?
    /// The service asked to wait until this moment.
    @Published private(set) var notBefore: Date?
    private var target: Target?
    /// Sent again with the same operation id, so a lost answer never counts twice.
    private var retryIntent: CommunityObservationIntent?
    private var ticket = UUID()
    private var isWriting = false

    func load(_ next: Target, host: AppStateViewModel) async {
        if target != next {
            target = next
            state = CommunityPriceActions()
            problem = nil
            notBefore = nil
            retryIntent = nil
            isWriting = false
        }
        guard next.accountId != nil, !isWriting else { return }
        if case .own = state.display { return }
        let turn = renewTicket()
        state.began()
        problem = nil
        do {
            let access = try Self.access(next, host: host)
            let tally = try await access.client.ownerHelpfulness(for: next.reference, ownerScope: access.owner)
            guard !Task.isCancelled, ticket == turn else { return }
            state.loaded(tally)
        } catch {
            guard !Task.isCancelled, ticket == turn else { return }
            fail(error)
        }
    }

    func send(_ action: CommunityObservationAction, host: AppStateViewModel) async {
        guard let target, case .votes(_, enabled: true) = state.display, !isWriting,
              notBefore.map({ $0 <= Date() }) ?? true else { return }
        let turn = renewTicket()
        isWriting = true
        state.began()
        problem = nil
        defer { if ticket == turn { isWriting = false } }
        var intent: CommunityObservationIntent?
        do {
            let access = try Self.access(target, host: host)
            let prepared = CommunityObservationIntent.prepare(
                reference: target.reference, ownerScope: access.owner, origin: target.origin, action: action, retrying: retryIntent
            )
            intent = prepared
            let receipt = try await access.client.submitObservationAction(prepared)
            guard ticket == turn else { return }
            retryIntent = nil
            notBefore = nil
            state.accepted(receipt)
        } catch {
            guard ticket == turn else { return }
            notBefore = CommunityObservationRetry.notBefore(error)
            retryIntent = notBefore == nil ? nil : intent
            fail(error)
        }
    }

    private func renewTicket() -> UUID {
        ticket = UUID()
        return ticket
    }

    private func fail(_ error: Error) {
        state.failed(error)
        problem = Self.message(for: error)
    }

    private static func access(_ target: Target, host: AppStateViewModel) throws -> (client: CommunityWriteClient, owner: String) {
        guard !target.offline else { throw SignedTransportError.offline }
        let client = host.communityGateway
        guard client.transport.origin == target.origin, let owner = client.transport.ownerScope(),
              owner.hasPrefix("account:") else { throw CommunityWriteError.signInRequired }
        return (client, owner)
    }

    private static func message(for error: Error) -> String {
        if let refusal = error as? SignedTransportError, case .refused(_, let code?, _) = refusal {
            switch code {
            case "community.stale-revision", "community.ineligible-target", "community.not-found":
                return String(localized: "android.community_action_unavailable")
            case "community.auth-required":
                return String(localized: "identity.sign_in_required")
            case "community.bad-body", "community.invalid", "community.invalid-vote", "community.bad-tally-filter":
                return String(localized: "observation.actions.invalid")
            case "community.conflict":
                return String(localized: "observation.actions.conflict")
            case "community.review-unavailable":
                return String(localized: "observation.actions.review_unavailable")
            default: break
            }
        }
        return IdentityCoordinator.describe(error)
    }
}

/// B-BR-C07. One row of icons at the end of a price card: helpful and not helpful with their counts, confirm and report.
/// Tapping the chosen thumb again removes the vote.
struct CommunityPriceActionsRow: View {
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel
    let reference: CommunityContributionReference
    @StateObject private var model = CommunityPriceActionsModel()
    @State private var showsReasons = false

    private var target: CommunityPriceActionsModel.Target {
        CommunityPriceActionsModel.Target(
            accountId: viewModel.currentAccountIdOrNil, origin: viewModel.snapshot.apiEnvironment.origin,
            offline: viewModel.isOfflineSimulation, reference: reference
        )
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            if target.accountId == nil {
                guest
            } else {
                signedIn
                if model.state.received {
                    Text(String(localized: "android.community_action_received"))
                        .font(.bodySmall)
                        .foregroundStyle(AbastevoTheme.muted(scheme))
                }
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .task(id: target) { await model.load(target, host: viewModel) }
        .confirmationDialog(
            String(localized: "android.community_helpful_report"), isPresented: $showsReasons, titleVisibility: .visible
        ) {
            ForEach(CommunityDisputeReason.allCases) { reason in
                Button(reason.label) { send(.dispute(reason)) }
            }
            Button(String(localized: "android.action_back"), role: .cancel) {}
        }
    }

    @ViewBuilder
    private var signedIn: some View {
        switch model.state.display {
        case .loading:
            ProgressView().padding(16)
        case .votes(let tally, let enabled):
            votes(tally, enabled: enabled)
        case .own(let tally):
            own(tally)
        case .rejected:
            rejected
        }
    }

    private func votes(_ tally: CommunityHelpfulnessTally, enabled: Bool) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            RowDivider().opacity(0.5)
            HStack(spacing: 0) {
                thumb(.helpful, icon: "thumb_up", count: tally.helpful, chosen: tally.myChoice)
                thumb(.notHelpful, icon: "thumb_down", count: tally.notHelpful, chosen: tally.myChoice)
                Button { send(.confirm) } label: {
                    ForumActionIcon(
                        name: model.state.confirmed ? "verified" : "verified_outlined",
                        tint: model.state.confirmed ? AbastevoTheme.primary(scheme) : nil
                    )
                }
                .disabled(model.state.confirmed)
                .accessibilityLabel(String(localized: "android.community_confirm_price"))
                Spacer(minLength: 0)
                Button { showsReasons = true } label: {
                    ForumActionIcon(
                        name: model.state.reported ? "flag" : "flag_outlined",
                        tint: model.state.reported ? AbastevoTheme.error(scheme) : nil
                    )
                }
                .disabled(model.state.reported)
                .accessibilityLabel(String(localized: "android.community_helpful_report"))
            }
            .buttonStyle(.plain)
            .padding(.top, 4)
            .disabled(!enabled)
            if tally.underReview {
                Text(String(localized: "android.community_helpful_under_review"))
                    .font(.bodySmall)
                    .foregroundStyle(AbastevoTheme.muted(scheme))
            }
        }
    }

    private func thumb(
        _ choice: CommunityHelpfulnessChoice, icon: String, count: Int64, chosen: CommunityHelpfulnessChoice?
    ) -> some View {
        ReactionToggle(title: choice.label, icon: icon, outline: icon + "_outlined", isOn: choice == chosen, count: count) {
            send(choice.tap(current: chosen))
        }
    }

    /// The author reads what others said about the price.
    private func own(_ tally: CommunityHelpfulnessTally?) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            RowDivider().opacity(0.5)
            HStack(spacing: 0) {
                if let tally {
                    HStack(spacing: 16) {
                        readOnly("thumb_up_outlined", tally.helpful)
                        readOnly("thumb_down_outlined", tally.notHelpful)
                    }
                    .padding(.horizontal, 8)
                    .accessibilityElement(children: .ignore)
                    .accessibilityLabel(String(
                        localized: "android.community_helpful_counts",
                        defaultValue: "\(tally.helpful) helpful · \(tally.notHelpful) not helpful"
                    ))
                }
                Spacer(minLength: 8)
                HStack(spacing: 6) {
                    AbIcon("person_outlined", size: 17)
                    Text(String(localized: "android.community_own_contribution")).font(.labelMedium)
                }
                .padding(.horizontal, 8)
            }
            .foregroundStyle(AbastevoTheme.muted(scheme))
            .frame(minHeight: 44)
            .padding(.top, 4)
        }
    }

    private func readOnly(_ icon: String, _ count: Int64) -> some View {
        HStack(spacing: 6) {
            AbIcon(icon, size: 19)
            if count > 0 { Text(count.formatted(.number.notation(.compactName))).font(.labelMedium) }
        }
    }

    private var guest: some View {
        notice(String(localized: "android.community_helpful_guest"), body: String(localized: "android.community_helpful_guest_body")) {
            Button(String(localized: "android.station_claim_login")) { viewModel.activeSheet = .auth }
        }
    }

    private var rejected: some View {
        notice(model.problem ?? String(localized: "android.community_action_unavailable")) {
            TimelineView(.periodic(from: .now, by: 1)) { timeline in
                let waits = model.notBefore.map { timeline.date < $0 } ?? false
                VStack(alignment: .leading, spacing: 8) {
                    if waits, let notBefore = model.notBefore {
                        let hour = notBefore.formatted(date: .omitted, time: .shortened)
                        Text(String(localized: "observation.actions.retry_at", defaultValue: "Retry at \(hour)."))
                            .font(.bodyMedium)
                            .foregroundStyle(AbastevoTheme.muted(scheme))
                    }
                    Button(String(localized: "android.action_retry")) { Task { await model.load(target, host: viewModel) } }
                        .disabled(waits)
                }
            }
        }
    }

    private func notice<Action: View>(_ title: String, body: String? = nil, @ViewBuilder action: () -> Action) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            Text(title).font(.titleMedium).accessibilityAddTraits(.isHeader)
            if let body {
                Text(body).font(.bodyMedium).foregroundStyle(AbastevoTheme.muted(scheme))
            }
            action().buttonStyle(.abastevoWideFilled)
        }
        .padding(16)
        .frame(maxWidth: .infinity, alignment: .leading)
        .abastevoCardOutline(AbastevoTheme.cardBorder(scheme))
    }

    private func send(_ action: CommunityObservationAction) {
        IosHaptics.lightTap()
        Task { await model.send(action, host: viewModel) }
    }
}

private extension CommunityHelpfulnessChoice {
    var label: String {
        switch self {
        case .helpful: return String(localized: "android.community_helpful_helpful")
        case .notHelpful: return String(localized: "android.community_helpful_not_helpful")
        }
    }
}

private extension CommunityDisputeReason {
    var label: String {
        switch self {
        case .priceChanged: return String(localized: "android.community_report_price_changed")
        case .wrongStation: return String(localized: "android.community_report_wrong_station")
        case .wrongProduct: return String(localized: "android.community_report_wrong_product")
        case .wrongCondition: return String(localized: "android.community_report_wrong_condition")
        case .evidenceMismatch: return String(localized: "android.community_report_evidence")
        case .other: return String(localized: "android.community_report_other")
        }
    }
}
