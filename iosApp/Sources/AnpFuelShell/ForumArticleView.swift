import SwiftUI
import AnpFuelCore

/// A post opened from the forum: the article first, then its live conversation.
@MainActor
public struct ForumPostDetailView: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.colorScheme) private var scheme
    @Environment(\.scenePhase) private var scenePhase
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject private var safety: CommunitySafetyViewModel
    @StateObject private var discussion: ForumDiscussionModel
    @State private var editing: ForumPublicComment?
    @State private var removing: ForumPublicComment?
    @State private var editingTopic: ForumOwnerTopic?
    @State private var commentRequests = 0
    let post: ForumPublicPost

    public init(viewModel: AppStateViewModel, post: ForumPublicPost) {
        self.viewModel = viewModel
        self.post = post
        self.safety = viewModel.communitySafety
        _discussion = StateObject(wrappedValue: ForumDiscussionModel(post: post))
    }

    private var hidePost: Bool {
        if discussion.hidePost { return true }
        return post.kind == .topic && safety.isLocallyHidden(ForumDiscussionModel.postReference(post.id))
    }

    /// Live updates only while the conversation is on screen (B-BR-FOR-18).
    private struct LiveConversation: Equatable {
        let scope: ForumScreenScope
        let isOnScreen: Bool
    }

    private var live: LiveConversation {
        LiveConversation(
            scope: viewModel.forumScreenScope,
            isOnScreen: discussion.detail != nil && !hidePost && scenePhase != .background
        )
    }

    public var body: some View {
        ScrollViewReader { scroll in
            page.overlay(alignment: .top) {
                ForumNewRepliesPill(count: discussion.newReplies.filter { isVisible($0) }.count) {
                    discussion.showNewReplies()
                    withAnimation { scroll.scrollTo(ForumConversation.anchor, anchor: .top) }
                }
            }
        }
        .pageTitle(String(localized: "android.forum_detail_title"))
        .lightsTab(.community)
        .toolbar { barItems }
        .onFirstAppear { safety.dismissNotice() }
        .modifier(ForumArticleReads(viewModel: viewModel, safety: safety, discussion: discussion))
        .task(id: viewModel.forumScreenScope) {
            editing = nil
            removing = nil
            editingTopic = nil
            await discussion.open(viewModel, reset: true)
        }
        .task(id: live) {
            if live.isOnScreen { await discussion.follow(viewModel) }
        }
        .onChange(of: discussion.topicRemoved) { _, removed in
            if removed { dismiss() }
        }
        .onDisappear {
            discussion.closeScreen()
            safety.dismissNotice()
        }
        .sheet(item: $editing) { comment in
            ForumEditCommentSheet(viewModel: viewModel, discussion: discussion, comment: comment)
        }
        .pageCover(item: $editingTopic) { topic in
            ForumTopicEditSheet(viewModel: viewModel, discussion: discussion, topic: topic)
        }
        .alert(String(localized: "android.forum_delete_dialog_title"), isPresented: asksRemoval, presenting: removing) { comment in
            Button(String(localized: "android.forum_delete_confirm"), role: .destructive) {
                Task { await discussion.remove(comment, host: viewModel) }
            }
            Button(String(localized: "android.action_cancel"), role: .cancel) {}
        } message: { _ in
            Text(String(localized: "android.forum_delete_dialog_message"))
        }
    }

    private var asksRemoval: Binding<Bool> {
        Binding(get: { removing != nil }, set: { if !$0 { removing = nil } })
    }

    @ToolbarContentBuilder
    private var barItems: some ToolbarContent {
        ToolbarItemGroup(placement: .primaryAction) {
            if post.kind == .topic, let owned = discussion.ownTopic {
                Button { editingTopic = owned } label: { AbIcon("edit") }
                    .disabled(discussion.isWriting || discussion.pendingNeedsReview)
                    .accessibilityLabel(String(localized: "android.forum_edit_topic"))
            }
            Button { Task { await discussion.open(viewModel, reset: false) } } label: { AbIcon("refresh") }
                .disabled(discussion.isLoadingDetail)
                .accessibilityLabel(String(localized: "android.forum_retry"))
            if post.kind == .topic, discussion.detail != nil, !discussion.ownsTopic, !hidePost {
                CommunitySafetyActions(
                    model: safety, reference: ForumDiscussionModel.postReference(post.id),
                    onSignIn: { viewModel.activeSheet = .auth }
                )
            }
        }
    }

    // MARK: - Page

    private var page: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 16) {
                ForumArticleNotices(viewModel: viewModel, safety: safety, discussion: discussion, postId: post.id)
                content
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(16)
        }
        .scrollDismissesKeyboard(.interactively)
        .background(AbastevoTheme.cardBackground(scheme))
        .refreshable { await discussion.open(viewModel, reset: false) }
    }

    @ViewBuilder
    private var content: some View {
        if discussion.isGone {
            ForumMessageCard(
                title: String(localized: "android.forum_post_not_found_title"),
                message: String(localized: "android.forum_post_not_found_hint"),
                actionLabel: String(localized: "android.action_back")
            ) { dismiss() }
        } else if hidePost {
            ForumMessageCard(
                title: String(localized: "android.safety_topic_hidden_title"),
                message: String(localized: "android.safety_topic_hidden_message"),
                actionLabel: String(localized: "android.action_back")
            ) { dismiss() }
        } else if let detail = discussion.detail {
            ForumArticle(viewModel: viewModel, discussion: discussion, post: post, detail: detail, onComment: comment)
            ForumConversation(
                viewModel: viewModel, safety: safety, discussion: discussion, post: post,
                isOpen: detail.commentsEnabled != false, requests: commentRequests, editing: $editing, removing: $removing
            )
        } else if let issue = discussion.detailIssue {
            ForumMessageCard(
                title: String(localized: "android.forum_unavailable_title"), message: issue,
                actionLabel: String(localized: "android.forum_retry")
            ) { Task { await discussion.open(viewModel, reset: false) } }
        } else {
            SkeletonGroup { SkeletonCard(height: 240) }
        }
    }

    private func comment() {
        if viewModel.currentAccountIdOrNil == nil {
            viewModel.activeSheet = .auth
        } else {
            commentRequests += 1
        }
    }

    private func isVisible(_ comment: ForumPublicComment) -> Bool {
        discussion.shows(comment, safety: safety)
    }
}

/// Reads that follow the filters and the order of the conversation.
private struct ForumArticleReads: ViewModifier {
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var safety: CommunitySafetyViewModel
    @ObservedObject var discussion: ForumDiscussionModel

    func body(content: Content) -> some View {
        content
            .task(id: safety.revision) { await discussion.refilter(viewModel) }
            .task(id: discussion.sort) {
                if discussion.detail != nil && !discussion.isLoadingDetail {
                    await discussion.loadComments(viewModel, reset: true)
                }
            }
    }
}

/// What happened to the last action, above the article. Each card closes on its own.
private struct ForumArticleNotices: View {
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var safety: CommunitySafetyViewModel
    @ObservedObject var discussion: ForumDiscussionModel
    let postId: String

    /// The article stays on the screen while a newer read of it failed.
    private var readNotice: String? {
        if viewModel.isOfflineSimulation || (discussion.detail != nil && discussion.detailIsOffline) {
            return String(localized: "android.forum_offline_notice")
        }
        return discussion.detail == nil ? nil : discussion.detailIssue
    }

    private var commentsInModeration: [CommunityOutboxItem] {
        CommunityOutbox.commentsInModeration(viewModel.identity.items(of: .forumComment), postId: postId)
    }

    var body: some View {
        if let readNotice { ForumNoticeCard(text: readNotice, style: .plain) }
        if let notice = discussion.actionNotice {
            if discussion.pendingNeedsReview {
                ForumNoticeCard(text: notice, style: .error, retry: {
                    Task { await discussion.refreshAfterConflict(viewModel) }
                })
            } else if discussion.pending != nil {
                ForumNoticeCard(text: notice, style: .error, retry: { Task { await discussion.retry(viewModel) } })
                    .disabled(discussion.isWriting)
            } else {
                ForumNoticeCard(text: notice, style: .error, close: { discussion.dismissNotice() })
            }
        }
        if let receipt = discussion.receipt {
            ForumNoticeCard(text: receipt, style: .plain, close: { discussion.dismissNotice() })
        }
        ForEach(commentsInModeration) { item in
            ForumNoticeCard(text: String(localized: "android.forum_comment_pending_receipt"), style: .plain, close: {
                viewModel.identity.discard(item.id)
            })
        }
        if let notice = safety.notice {
            ForumNoticeCard(text: notice.label, style: .success, close: { safety.dismissNotice() })
        }
    }
}

/// Author, title, text, source and the row of actions of the opened post.
private struct ForumArticle: View {
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var discussion: ForumDiscussionModel
    let post: ForumPublicPost
    let detail: ForumPublicDetail
    let onComment: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            header
            Text(post.title).font(.headlineSmall).fontWeight(.bold).accessibilityAddTraits(.isHeader)
            if let excerpt = post.excerpt, !excerpt.isEmpty {
                Text(excerpt).font(.bodyLarge).fontWeight(.semibold)
            }
            if let body = detail.bodyText, !body.isEmpty { ForumBodyText(text: body) }
            if let bulletin = detail.bulletin {
                ForumBulletinCard(bulletin: bulletin, isCorrection: detail.supersedesPostId != nil)
            }
            if let source = detail.source { ForumSourceButton(source: source) }
            RowDivider()
            actions
            RowDivider()
        }
        .foregroundStyle(AbastevoTheme.primary(scheme))
    }

    private var header: some View {
        let author = ForumAuthor(post: post)
        let isUpdated = detail.updatedAt.map { $0 != post.firstPublishedAt } ?? false
        let kind = isUpdated ? post.kind.label + " · " + String(localized: "android.forum_updated_label") : post.kind.label
        return HStack(spacing: 12) {
            ForumAvatar(author: author, size: 48)
            VStack(alignment: .leading, spacing: 2) {
                ForumAuthorLine(author: author, publishedAt: post.firstPublishedAt)
                Text(kind).font(.labelMedium).foregroundStyle(AbastevoTheme.muted(scheme))
            }
        }
        .accessibilityElement(children: .combine)
    }

    private var actions: some View {
        HStack(spacing: 0) {
            Button(action: onComment) {
                ForumActionIcon(name: "chat_bubble_outline", count: Int64(discussion.comments.content.items.count))
            }
            .buttonStyle(.borderless)
            .frame(maxWidth: .infinity)
            .accessibilityLabel(String(localized: "android.forum_action_comment"))
            ForumReactions(viewModel: viewModel, discussion: discussion, target: .post(post.id), base: detail.reactionCounts, spread: true)
            ForumPublicShare(post: post).frame(maxWidth: .infinity)
        }
    }
}

/// Like and dislike of a post or comment. `spread` gives each the same share of the row.
struct ForumReactions: View {
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var discussion: ForumDiscussionModel
    let target: ForumReactionTarget
    let base: ForumReactionCounts?
    var spread = false

    var body: some View {
        let counts = discussion.counts(for: target, base: base)
        Group {
            toggle(.like, String(localized: "android.forum_like"), icon: "favorite", outline: "favorite_border", count: counts?.likes)
            toggle(
                .dislike, String(localized: "android.forum_dislike"), icon: "thumb_down", outline: "thumb_down_outlined",
                count: counts?.dislikes
            )
        }
        .disabled(discussion.isWriting || discussion.isLoadingDetail)
    }

    private func toggle(_ reaction: ForumReaction, _ title: String, icon: String, outline: String, count: Int64?) -> some View {
        ReactionToggle(
            title: title, icon: icon, outline: outline, isOn: discussion.reaction(to: target) == reaction,
            isKnown: discussion.ownReactionsKnown, count: count ?? 0,
            activeColor: reaction == .like ? Self.likeColor(scheme) : nil
        ) {
            Task { await discussion.react(reaction, target: target, base: base, host: viewModel) }
        }
        .frame(maxWidth: spread ? .infinity : nil)
    }

    static func likeColor(_ scheme: ColorScheme) -> Color {
        scheme == .dark ? Color(hex: 0xF91880) : Color(hex: 0xC8105F)
    }
}

// MARK: - Cards

/// A short message in a card. With `close` it can be put away; with `retry` it offers the way out.
struct ForumNoticeCard: View {
    enum Style { case plain, success, error }

    @Environment(\.colorScheme) private var scheme
    let text: String
    var style = Style.success
    var retry: (() -> Void)?
    var close: (() -> Void)?

    var body: some View {
        HStack(spacing: 8) {
            Text(text)
                .font(style == .plain && close == nil ? .bodySmall : .bodyMedium)
                .frame(maxWidth: .infinity, alignment: .leading)
            if let retry {
                Button(String(localized: "android.forum_retry"), action: retry)
                    .font(.labelLarge)
                    .frame(minHeight: 44)
            }
            if let close {
                Button(action: close) { AbIcon("close").frame(width: 48, height: 48).contentShape(Rectangle()) }
                    .accessibilityLabel(String(localized: "android.action_cancel"))
            }
        }
        .buttonStyle(.plain)
        .foregroundStyle(ink)
        .padding(12)
        .background(fill)
        .abastevoCardOutline(style == .plain ? AbastevoTheme.cardBorder(scheme) : fill)
    }

    private var fill: Color {
        switch style {
        case .plain: return AbastevoTheme.cardBackground(scheme)
        case .success: return AbastevoTheme.accentContainer(scheme)
        case .error: return AbastevoTheme.errorContainer(scheme)
        }
    }

    private var ink: Color {
        switch style {
        case .plain: return close == nil ? AbastevoTheme.muted(scheme) : AbastevoTheme.primary(scheme)
        case .success: return AbastevoTheme.onAccentContainer(scheme)
        case .error: return AbastevoTheme.onErrorContainer(scheme)
        }
    }
}

/// Takes the place of an article that cannot be shown.
private struct ForumMessageCard: View {
    @Environment(\.colorScheme) private var scheme
    let title: String
    let message: String
    let actionLabel: String
    let action: () -> Void

    var body: some View {
        FormCard(spacing: 8) {
            Text(title).font(.titleSmallBold).accessibilityAddTraits(.isHeader)
            Text(message).font(.bodyMedium).foregroundStyle(AbastevoTheme.muted(scheme))
            Button(actionLabel, action: action).buttonStyle(.abastevoText)
        }
    }
}

/// New replies wait behind this button instead of moving the list.
private struct ForumNewRepliesPill: View {
    @Environment(\.colorScheme) private var scheme
    let count: Int
    let action: () -> Void

    var body: some View {
        Group {
            if count > 0 {
                Button(action: action) {
                    HStack(spacing: 6) {
                        AbIcon("arrow_upward", size: 16)
                        Text(String(localized: "android.forum_new_replies", defaultValue: "\(count) new replies"))
                            .font(.labelLarge)
                            .fontWeight(.bold)
                    }
                    .foregroundStyle(AbastevoTheme.onPrimary(scheme))
                    .padding(.horizontal, 16)
                    .padding(.vertical, 8)
                    .background(AbastevoTheme.primary(scheme), in: Capsule())
                    .shadow(color: .black.opacity(0.25), radius: 6, y: 3)
                    .frame(minHeight: 44)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .padding(.top, 12)
                .transition(.move(edge: .top).combined(with: .opacity))
            }
        }
        .animation(.snappy, value: count > 0)
    }
}
