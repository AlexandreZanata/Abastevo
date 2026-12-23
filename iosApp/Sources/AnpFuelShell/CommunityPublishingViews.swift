import SwiftUI
import AnpFuelCore
#if canImport(AuthenticationServices)
import AuthenticationServices
#endif

/// Sign in with Apple for the free account. No name or e-mail scope is requested; the request nonce is the
/// SHA-256 of a raw nonce the app sends to `POST /v1/accounts/providers/login`.
public struct AppleSignInSection: View {
    @ObservedObject var viewModel: AppStateViewModel
    @Environment(\.colorScheme) private var colorScheme

    public init(viewModel: AppStateViewModel) {
        self.viewModel = viewModel
    }

    public var body: some View {
        Group {
            #if canImport(AuthenticationServices)
            SignInWithAppleButton(.signIn) { request in
                request.requestedScopes = []
                request.nonce = viewModel.prepareAppleSignInNonce()
            } onCompletion: { result in
                switch result {
                case .success(let authorization):
                    if let credential = authorization.credential as? ASAuthorizationAppleIDCredential {
                        viewModel.completeAppleSignIn(
                            identityToken: credential.identityToken,
                            authorizationCode: credential.authorizationCode
                        )
                    } else {
                        viewModel.failAppleSignIn(cancelled: false)
                    }
                case .failure(let error):
                    let cancelled = (error as? ASAuthorizationError)?.code == .canceled
                    viewModel.failAppleSignIn(cancelled: cancelled)
                }
            }
            .signInWithAppleButtonStyle(colorScheme == .dark ? .white : .black)
            .frame(height: 48)
            .clipShape(RoundedRectangle(cornerRadius: 12, style: .continuous))
            .disabled(viewModel.isAuthWorking || viewModel.isOfflineSimulation)
            Text(String(localized: "identity.apple_privacy"))
                .font(.bodySmall)
                .foregroundStyle(.secondary)
            #else
            Text(String(localized: "identity.platform_unavailable"))
                .foregroundStyle(.secondary)
            #endif
        }
    }
}

/// One queued community write with its honest state and the actions that state allows.
public struct CommunityOutboxRow: View {
    @ObservedObject var viewModel: AppStateViewModel
    let item: CommunityOutboxItem

    public init(viewModel: AppStateViewModel, item: CommunityOutboxItem) {
        self.viewModel = viewModel
        self.item = item
    }

    public var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(title)
                .font(.titleSmall)
                .lineLimit(3)
            Text(IdentityCoordinator.statusLabel(for: item))
                .font(.bodySmall)
                .foregroundStyle(statusColor)
            HStack(spacing: 16) {
                if item.status == .pending {
                    Button(String(localized: "android.action_retry")) {
                        viewModel.identity.retryNow(item.id)
                    }
                }
                if item.status == .unconfirmed {
                    Button(String(localized: "identity.outbox_send_again", defaultValue: "Send again")) {
                        viewModel.identity.retryNow(item.id)
                    }
                }
                if item.status == .draft && viewModel.currentAccountIdOrNil == nil {
                    Button(String(localized: "community.sign_in_publish")) {
                        viewModel.activeSheet = .auth
                    }
                }
                if item.status.isTerminal {
                    Button(String(localized: "community.remove_from_list"), role: .destructive) {
                        viewModel.identity.discard(item.id)
                    }
                } else {
                    Button(String(localized: "android.forum_topic_discard_confirm"), role: .destructive) {
                        viewModel.identity.discard(item.id)
                    }
                }
            }
            .font(.bodySmall)
            .buttonStyle(.borderless)
        }
        .padding(.vertical, 2)
    }

    private var title: String {
        switch item.kind {
        case .priceObservation:
            guard let price = item.price else { return "" }
            var parts = [price.stationName, price.product.localizedName, AbastevoTheme.formatBrlMilli(price.amountMilli)]
            if price.photo != nil {
                parts.append(String(localized: "community.with_photo"))
            }
            return parts.joined(separator: " · ")
        case .stationComment, .forumComment:
            return item.text?.text ?? ""
        case .forumTopic:
            return item.text?.title ?? ""
        case .stationSuggestion:
            return item.stationProposal?.label ?? ""
        }
    }

    private var statusColor: Color {
        switch item.status {
        case .accepted:
            return AbastevoTheme.accentLight
        case .refused, .expired:
            return AbastevoTheme.errorRed
        case .draft, .pending, .unconfirmed, .cancelled:
            return Color.secondary
        }
    }
}

/// The comment field at the end of the experience card: publishes through the queue with the account session (280 Unicode
/// scalars). Without an account the text waits on this device as a draft.
struct StationCommentComposer: View {
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel
    let station: StationRecord
    @State private var text = ""
    @State private var notice: String?

    private var remaining: Int { PortableText.maxCommentScalars - PortableText.countScalars(PortableText.normalize(text)) }

    var body: some View {
        let queued = viewModel.identity.items(of: .stationComment).filter { $0.text?.stationId == station.id }
        let legacy = viewModel.snapshot.stationComments.filter { $0.isOwn && $0.stationId == station.id }
        VStack(alignment: .leading, spacing: 4) {
            FormField(String(localized: "android.station_feedback_comment_hint"), text: $text, axis: .vertical).lineLimit(2...5)
            Text(verbatim: "\(remaining.formatted()) / \(PortableText.maxCommentScalars.formatted())")
                .font(.bodySmall)
                .foregroundStyle(remaining < 0 ? AbastevoTheme.error(scheme) : AbastevoTheme.muted(scheme))
                .padding(.horizontal, 16)
        }
        Button(String(localized: "android.station_feedback_submit"), action: publish)
            .buttonStyle(.abastevoWideFilled)
            .disabled(!PortableText.isValidComment(text))
        if viewModel.currentAccountIdOrNil == nil, !text.isEmpty { small(String(localized: "community.comment_draft")) }
        if let notice { small(notice) }
        ForEach(queued) { item in CommunityOutboxRow(viewModel: viewModel, item: item) }
        if !legacy.isEmpty {
            Text(String(localized: "community.old_drafts")).font(.labelMedium)
            ForEach(legacy) { comment in Text(comment.text).font(.bodyMedium) }
        }
    }

    private func small(_ message: String) -> some View {
        Text(message).font(.bodySmall).foregroundStyle(AbastevoTheme.muted(scheme))
    }

    private func publish() {
        switch viewModel.publishStationComment(stationId: station.id, product: viewModel.snapshot.selectedFuel, text: text) {
        case .success(let item):
            text = ""
            notice = IdentityCoordinator.statusLabel(for: item)
            IosHaptics.success()
        case .failure(let error):
            notice = error.localizedDescription
            IosHaptics.warning()
        }
    }
}

/// Valid/invalid vote on a published station comment (`POST /v1/feedback/comments/{id}/votes`), as Android's two text
/// buttons. The counts show once the server answered a vote.
struct StationCommentVoteBar: View {
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel
    let commentId: String
    @State private var tally: StationCommentTally?
    @State private var notice: String?
    @State private var isVoting = false

    var body: some View {
        Group {
            Button(validLabel) { vote(valid: true) }
            Button(invalidLabel) { vote(valid: false) }
            if let notice { Text(notice).font(.bodySmall).foregroundStyle(AbastevoTheme.muted(scheme)) }
        }
        .buttonStyle(.abastevoText)
        .disabled(isVoting)
    }

    private var validLabel: String {
        guard let tally else { return String(localized: "android.station_feedback_vote_valid") }
        let count = tally.valid.formatted()
        return String(localized: "community.vote_valid_count", defaultValue: "Helpful (\(count))")
    }

    private var invalidLabel: String {
        guard let tally else { return String(localized: "android.station_feedback_vote_invalid") }
        let count = tally.invalid.formatted()
        return String(localized: "community.vote_invalid_count", defaultValue: "Not helpful (\(count))")
    }

    private func vote(valid: Bool) {
        isVoting = true
        Task {
            let result = await viewModel.identity.voteStationComment(commentId: commentId, valid: valid)
            isVoting = false
            switch result {
            case .success(let updated):
                tally = updated
                notice = nil
            case .failure(let error):
                notice = error.localizedDescription
            }
        }
    }
}

/// Private owner history read with this device's signed proof.
public struct OwnObservationHistorySection: View {
    @ObservedObject var viewModel: AppStateViewModel

    public init(viewModel: AppStateViewModel) {
        self.viewModel = viewModel
    }

    public var body: some View {
        PageSection(String(localized: "community.owner_history")) {
            switch viewModel.identity.ownHistoryState {
            case .loading:
                ProgressView()
            case .unavailable:
                Text(String(localized: "community.owner_history_prompt"))
                    .font(.bodySmall)
                    .foregroundStyle(.secondary)
            case .loaded:
                if viewModel.identity.ownObservations.isEmpty {
                    Text(String(localized: "community.owner_history_empty"))
                        .foregroundStyle(.secondary)
                }
                ForEach(viewModel.identity.ownObservations) { observation in
                    VStack(alignment: .leading, spacing: 3) {
                        let fuel = observation.product?.localizedName
                            ?? String(localized: "community.unknown_fuel")
                        Text("\(fuel) · \(AbastevoTheme.formatBrlMilli(observation.amountMilli))")
                            .font(.titleSmall)
                        Text(IdentityCoordinator.serverStateLabel(observation.validationState))
                            .font(.bodySmall)
                            .foregroundStyle(.secondary)
                        Text(observation.receivedAt)
                            .font(.bodySmall)
                            .foregroundStyle(.secondary)
                    }
                }
            }
            if let notice = viewModel.identity.identityNotice {
                Text(notice)
                    .font(.bodySmall)
                    .foregroundStyle(.secondary)
            }
            Button(String(localized: "community.owner_history_load")) {
                Task {
                    await viewModel.identity.refreshOwnHistory()
                }
            }
            .disabled(viewModel.isOfflineSimulation || viewModel.identity.ownHistoryState == .loading)
        }
    }
}
