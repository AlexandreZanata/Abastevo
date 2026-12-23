import SwiftUI
import AnpFuelCore

/// Writes a comment on one post (account session plus signed device proof). It enters moderation.
public struct ForumCommentComposer: View {
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel
    let postId: String
    @Binding var replyingTo: ForumPublicComment?
    /// Grows each time the reader asks to comment.
    let requests: Int
    /// A comment of this device went public.
    let onPublished: () -> Void
    @FocusState private var isFocused: Bool
    @State private var text = ""
    @State private var problem: String?

    public init(
        viewModel: AppStateViewModel, postId: String, replyingTo: Binding<ForumPublicComment?> = .constant(nil),
        requests: Int = 0, onPublished: @escaping () -> Void = {}
    ) {
        self.viewModel = viewModel
        self.requests = requests
        self.postId = postId
        self.onPublished = onPublished
        _replyingTo = replyingTo
    }

    private var mine: [CommunityOutboxItem] {
        viewModel.identity.items(of: .forumComment).filter { $0.text?.postId == postId }
    }

    private var publishedIds: [String] {
        mine.filter { $0.status == .accepted && $0.serverState == "PUBLISHED" }.map(\.id)
    }

    private var isSending: Bool { mine.contains { $0.status == .pending && $0.attempts == 0 } }

    public var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            if viewModel.currentAccountIdOrNil == nil {
                FormCard {
                    Button(String(localized: "android.forum_sign_in_to_participate")) { viewModel.activeSheet = .auth }
                        .buttonStyle(.abastevoWideFilled)
                }
            } else {
                if let parent = replyingTo { replyLine(parent) }
                box
            }
            if let problem { ForumNoticeCard(text: problem, style: .error, close: { self.problem = nil }) }
            ForEach(mine) { outcome($0) }
        }
        .onChange(of: publishedIds) { _, ids in
            guard !ids.isEmpty else { return }
            // The comment is in the public list now, so its waiting row would only repeat it.
            ids.forEach { viewModel.identity.discard($0) }
            onPublished()
        }
        .onChange(of: viewModel.forumScreenScope) { _, _ in
            text = ""
            problem = nil
            replyingTo = nil
            isFocused = false
        }
    }

    private func replyLine(_ parent: ForumPublicComment) -> some View {
        HStack(spacing: 8) {
            Text(String(localized: "android.forum_replying_to", defaultValue: "Replying to \(ForumAuthor(alias: parent.publicAlias).name)"))
                .font(.labelMedium)
                .foregroundStyle(AbastevoTheme.primary(scheme))
                .frame(maxWidth: .infinity, alignment: .leading)
            Button { replyingTo = nil } label: {
                AbIcon("close", size: 16).frame(width: 48, height: 48).contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel(String(localized: "android.forum_cancel_reply"))
        }
    }

    private var box: some View {
        let shape = RoundedRectangle(cornerRadius: 14, style: .continuous)
        let hint = String(localized: "android.forum_comment_composer_hint")
        return VStack(alignment: .leading, spacing: 12) {
            TextField(hint, text: $text, prompt: Text(hint).foregroundStyle(AbastevoTheme.muted(scheme)), axis: .vertical)
                .textFieldStyle(.plain)
                .font(.bodyLarge)
                .lineLimit(2...5)
                .focused($isFocused)
                .frame(minHeight: 52, alignment: .top)
                .onChange(of: replyingTo?.id) { _, id in if id != nil { isFocused = true } }
                .onChange(of: requests) { _, _ in isFocused = true }
            HStack(spacing: 8) {
                ForumCommentCounter(text: text)
                Spacer(minLength: 0)
                publishButton
            }
        }
        .padding(.leading, 14)
        .padding(.trailing, 12)
        .padding(.top, 12)
        .padding(.bottom, 10)
        .background(AbastevoTheme.cardBackground(scheme), in: shape)
        .overlay {
            shape.strokeBorder(
                isFocused ? AbastevoTheme.primary(scheme) : AbastevoTheme.divider(scheme), lineWidth: isFocused ? 1.5 : 1
            )
            .allowsHitTesting(false)
        }
        .contentShape(shape)
        .onTapGesture { isFocused = true }
    }

    private var publishButton: some View {
        let isReady = PortableText.isValidComment(text) && !isSending
        let fill = isReady ? AbastevoTheme.primary(scheme) : (scheme == .dark ? Color(hex: 0x2B2E30) : Color(hex: 0xE7E7E7))
        let ink = isReady ? AbastevoTheme.onPrimary(scheme) : (scheme == .dark ? Color(hex: 0xA0A4A2) : Color(hex: 0x6B6E6D))
        return Button(action: publish) {
            Group {
                if isSending {
                    ProgressView().controlSize(.small)
                } else {
                    Text(String(localized: "android.forum_comment_publish")).font(.labelLarge).fontWeight(.semibold)
                }
            }
            .foregroundStyle(ink)
            .padding(.horizontal, 20)
            .padding(.vertical, 8)
            .frame(minHeight: 38)
            .background(fill, in: RoundedRectangle(cornerRadius: 10, style: .continuous))
            .frame(minHeight: 44)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .disabled(!isReady)
        .accessibilityLabel(String(localized: "android.forum_comment_publish"))
    }

    /// What became of a comment sent from this device: Android's receipt, or the row with its way out.
    @ViewBuilder
    private func outcome(_ item: CommunityOutboxItem) -> some View {
        if item.status == .accepted {
            if item.serverState != "PUBLISHED" {
                ForumNoticeCard(text: String(localized: "android.forum_comment_pending_receipt"), style: .plain, close: {
                    viewModel.identity.discard(item.id)
                })
            }
        } else {
            FormCard { CommunityOutboxRow(viewModel: viewModel, item: item) }
        }
    }

    private func publish() {
        switch viewModel.publishForumComment(postId: postId, text: text, parentId: replyingTo?.id) {
        case .success:
            text = ""
            replyingTo = nil
            problem = nil
            isFocused = false
        case .failure(let error):
            problem = error.localizedDescription
        }
    }
}

/// "12/280", red from the limit on.
struct ForumCommentCounter: View {
    @Environment(\.colorScheme) private var scheme
    let text: String

    var body: some View {
        let used = PortableText.countScalars(PortableText.normalize(text))
        Text(String(localized: "android.forum_comment_char_counter", defaultValue: "\(used)/280"))
            .font(.labelSmall)
            .foregroundStyle(used >= PortableText.maxCommentScalars ? AbastevoTheme.error(scheme) : AbastevoTheme.muted(scheme))
    }
}

/// Changes a comment of the person at the revision they last read.
@MainActor
struct ForumEditCommentSheet: View {
    @Environment(\.colorScheme) private var scheme
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var discussion: ForumDiscussionModel
    let comment: ForumPublicComment
    @State private var text: String
    @State private var refreshed = false
    @State private var refreshedTarget: ForumPublicComment?

    init(viewModel: AppStateViewModel, discussion: ForumDiscussionModel, comment: ForumPublicComment) {
        self.viewModel = viewModel
        self.discussion = discussion
        self.comment = comment
        _text = State(initialValue: comment.bodyText)
    }

    private var target: ForumPublicComment? { refreshed ? refreshedTarget : comment }

    var body: some View {
        NavigationStack {
            CardPage {
                VStack(alignment: .leading, spacing: 8) {
                    FormField(String(localized: "android.forum_comment_composer_hint"), text: $text, axis: .vertical)
                        .lineLimit(3...6)
                    ForumCommentCounter(text: text)
                }
                if let notice = discussion.actionNotice { problem(notice) }
                if refreshed { latest }
                Button(action: save) {
                    if discussion.isWriting { ProgressView() } else { Text(String(localized: "android.forum_edit_save")) }
                }
                .buttonStyle(.abastevoWideFilled)
                .disabled(
                    target == nil || discussion.isWriting || discussion.pendingNeedsReview || !PortableText.isValidComment(text)
                )
            }
            .rootPageTitle(String(localized: "android.forum_edit_dialog_title"))
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button(String(localized: "android.action_cancel")) { dismiss() }
                }
            }
        }
        .presentationDetents([.medium, .large])
    }

    @ViewBuilder
    private func problem(_ notice: String) -> some View {
        if discussion.pendingNeedsReview {
            ForumNoticeCard(text: notice, style: .error, retry: {
                Task {
                    await discussion.refreshAfterConflict(viewModel)
                    refreshedTarget = discussion.freshEditTarget(comment)
                    refreshed = true
                }
            })
            .disabled(discussion.isLoadingDetail)
        } else {
            ForumNoticeCard(text: notice, style: .error, close: { discussion.dismissNotice() })
        }
    }

    /// The text as it is on the server after a conflict.
    @ViewBuilder
    private var latest: some View {
        if let refreshedTarget {
            PageSection(String(localized: "android.forum_updated_label")) { Text(refreshedTarget.bodyText) }
        } else {
            Text(String(localized: "android.forum_post_not_found_hint")).foregroundStyle(AbastevoTheme.muted(scheme))
        }
    }

    private func save() {
        guard let target else { return }
        Task {
            if await discussion.edit(target, text: text, host: viewModel) { dismiss() }
        }
    }
}
