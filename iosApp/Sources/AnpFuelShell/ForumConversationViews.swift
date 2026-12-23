import SwiftUI
import AnpFuelCore

/// The replies of a post: order, composer and one thread per comment. Its parts are rows of the page's lazy stack.
struct ForumConversation: View {
    static let anchor = "replies"

    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var safety: CommunitySafetyViewModel
    @ObservedObject var discussion: ForumDiscussionModel
    let post: ForumPublicPost
    let isOpen: Bool
    let requests: Int
    @Binding var editing: ForumPublicComment?
    @Binding var removing: ForumPublicComment?

    var body: some View {
        ForumRepliesHeader(sort: $discussion.sort, isLive: discussion.isLive, isLoading: discussion.comments.isLoading)
            .id(Self.anchor)
        if isOpen {
            ForumCommentComposer(
                viewModel: viewModel, postId: post.id, replyingTo: $discussion.replyingTo, requests: requests,
                onPublished: { Task { await discussion.loadComments(viewModel, reset: true) } }
            )
            comments
        } else {
            FormCard {
                Text(String(localized: "android.forum_comments_disabled"))
                    .font(.bodyMedium)
                    .foregroundStyle(AbastevoTheme.muted(scheme))
            }
        }
    }

    @ViewBuilder
    private var comments: some View {
        let page = discussion.comments
        let visible = page.content.items.filter { discussion.shows($0, safety: safety) }
        if visible.isEmpty, page.isLoading {
            SkeletonGroup {
                SkeletonCard(height: 80).padding(.bottom, 8)
                SkeletonCard(height: 80)
            }
        } else if visible.isEmpty, page.issue == nil, page.content.nextCursor == nil {
            empty
        }
        ForEach(visible) { comment in
            VStack(alignment: .leading, spacing: 0) {
                ForumThread(
                    viewModel: viewModel, safety: safety, discussion: discussion, comment: comment,
                    editing: $editing, removing: $removing
                )
                RowDivider().padding(.top, 8)
            }
        }
        if let issue = page.issue {
            ForumNoticeCard(text: issue, style: .error, retry: {
                Task { await discussion.loadComments(viewModel, reset: true) }
            })
        } else if page.isLoading, !visible.isEmpty {
            ProgressView().frame(maxWidth: .infinity)
        } else if !page.isLoading, page.content.nextCursor != nil {
            Button(String(localized: "android.forum_show_more_replies")) {
                Task { await discussion.loadComments(viewModel, reset: false) }
            }
            .buttonStyle(.abastevoText)
            .frame(maxWidth: .infinity)
        }
    }

    private var empty: some View {
        VStack(spacing: 4) {
            Text(String(localized: "android.forum_comments_empty_title")).font(.titleMediumBold)
            Text(String(localized: "android.forum_comments_empty_subtitle"))
                .font(.bodyMedium)
                .foregroundStyle(AbastevoTheme.muted(scheme))
        }
        .multilineTextAlignment(.center)
        .frame(maxWidth: .infinity)
        .padding(.vertical, 24)
        .padding(.horizontal, 16)
        .accessibilityElement(children: .combine)
    }
}

private struct ForumRepliesHeader: View {
    @Environment(\.colorScheme) private var scheme
    @Binding var sort: ForumReplySort
    let isLive: Bool
    let isLoading: Bool

    var body: some View {
        HStack(spacing: 8) {
            Text(String(localized: "android.forum_comments_title"))
                .font(.titleMediumBold)
                .accessibilityAddTraits(.isHeader)
            if isLive {
                Circle().fill(ForumReactions.likeColor(scheme)).frame(width: 8, height: 8).accessibilityHidden(true)
                Text(String(localized: "android.forum_live"))
                    .font(.labelMedium)
                    .foregroundStyle(AbastevoTheme.muted(scheme))
            }
            Spacer(minLength: 0)
            menu
        }
    }

    private var menu: some View {
        Menu {
            Picker(String(localized: "android.forum_sort_label"), selection: $sort) {
                Text(String(localized: "android.forum_sort_relevant")).tag(ForumReplySort.relevant)
                Text(String(localized: "android.forum_sort_recent")).tag(ForumReplySort.recent)
                Text(String(localized: "android.forum_sort_liked")).tag(ForumReplySort.liked)
            }
        } label: {
            HStack(spacing: 4) {
                Text(title).font(.titleSmall).fontWeight(.semibold)
                AbIcon("arrow_drop_down", size: 20)
            }
            .foregroundStyle(AbastevoTheme.primary(scheme))
            .frame(minHeight: 44)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(String(localized: "android.forum_sort_label"))
        .accessibilityValue(title)
        .disabled(isLoading)
    }

    private var title: String {
        switch sort {
        case .relevant: return String(localized: "android.forum_sort_relevant")
        case .recent: return String(localized: "android.forum_sort_recent")
        case .liked: return String(localized: "android.forum_sort_liked")
        }
    }
}

/// A comment with its best reply, or with all of them once the reader opens the thread.
private struct ForumThread: View {
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var safety: CommunitySafetyViewModel
    @ObservedObject var discussion: ForumDiscussionModel
    let comment: ForumPublicComment
    @Binding var editing: ForumPublicComment?
    @Binding var removing: ForumPublicComment?

    private var isExpanded: Bool { discussion.expanded.contains(comment.id) }

    private var preview: ForumPublicComment? {
        guard !isExpanded, let reply = comment.topReply?.comment, discussion.shows(reply, safety: safety) else { return nil }
        return reply
    }

    private var replies: [ForumPublicComment] {
        guard isExpanded else { return [] }
        return discussion.replies[comment.id]?.content.items.filter { discussion.shows($0, safety: safety) } ?? []
    }

    var body: some View {
        let preview = self.preview
        let replies = self.replies
        let isLoading = isExpanded && discussion.replies[comment.id]?.isLoading == true
        VStack(alignment: .leading, spacing: 0) {
            row(comment, continues: preview != nil || !replies.isEmpty || isLoading)
            if let preview { row(preview, continues: false) }
            ForEach(replies) { reply in
                row(reply, continues: reply.id != replies.last?.id)
            }
            if isExpanded { pageEnd(isLoading: isLoading) }
            // The button only promises replies that are not on screen yet.
            if isExpanded || comment.replyCount > (preview == nil ? 0 : 1) {
                Button(isExpanded
                       ? String(localized: "android.forum_hide_replies")
                       : String(localized: "android.forum_replies_count", defaultValue: "Replies (\(comment.replyCount))")) {
                    Task { await discussion.toggleReplies(for: comment, host: viewModel) }
                }
                .buttonStyle(.abastevoText)
                .padding(.leading, 44)
            }
        }
    }

    @ViewBuilder
    private func pageEnd(isLoading: Bool) -> some View {
        let page = discussion.replies[comment.id]
        if isLoading {
            ProgressView().padding(.leading, 52).padding(.top, 8)
        } else if let issue = page?.issue {
            ForumNoticeCard(text: issue, style: .error, retry: { load(first: true) }).padding(.leading, 52).padding(.top, 8)
        } else if page?.content.nextCursor != nil {
            Button(String(localized: "android.forum_show_more_replies")) { load(first: false) }
                .buttonStyle(.abastevoText)
                .padding(.leading, 44)
        }
    }

    private func load(first: Bool) {
        Task { await discussion.loadReplies(for: comment, host: viewModel, first: first) }
    }

    private func row(_ entry: ForumPublicComment, continues: Bool) -> some View {
        ForumCommentRow(
            viewModel: viewModel, safety: safety, discussion: discussion, comment: entry, continues: continues,
            editing: $editing, removing: $removing
        )
    }
}

/// `continues` draws Android's line from the avatar to the next reply of the conversation.
private struct ForumCommentRow: View {
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var safety: CommunitySafetyViewModel
    @ObservedObject var discussion: ForumDiscussionModel
    let comment: ForumPublicComment
    let continues: Bool
    @Binding var editing: ForumPublicComment?
    @Binding var removing: ForumPublicComment?

    private var isReply: Bool { comment.depth > 0 }

    var body: some View {
        let author = ForumAuthor(alias: comment.publicAlias)
        let portrait: CGFloat = isReply ? 32 : 40
        HStack(alignment: .top, spacing: 12) {
            // Replies keep the comment's column, so the line between them stays straight.
            ForumAvatar(author: author, size: portrait).frame(width: 40).padding(.top, isReply ? 8 : 0)
            VStack(alignment: .leading, spacing: isReply ? 2 : 4) {
                ForumAuthorLine(author: author, publishedAt: comment.createdAt)
                Text(comment.bodyText).font(.bodyMedium)
                actions
            }
        }
        .foregroundStyle(AbastevoTheme.primary(scheme))
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(alignment: .topLeading) { line(under: portrait) }
        .padding(.top, isReply ? 4 : 0)
    }

    private func line(under portrait: CGFloat) -> some View {
        let color = AbastevoTheme.divider(scheme)
        return VStack(spacing: 0) {
            if isReply {
                Rectangle().fill(color).frame(width: 2, height: 8)
                Color.clear.frame(width: 2, height: portrait)
            } else {
                Color.clear.frame(width: 2, height: portrait)
            }
            if continues { Capsule().fill(color).frame(width: 2).frame(maxHeight: .infinity).padding(.top, 4) }
        }
        .padding(.leading, 19)
        .accessibilityHidden(true)
    }

    private var actions: some View {
        HStack(spacing: 0) {
            if !isReply {
                Button { reply() } label: { ForumActionIcon(name: "chat_bubble_outline", count: Int64(comment.replyCount)) }
                    .accessibilityLabel(String(localized: "android.forum_reply_button"))
            }
            ForumReactions(
                viewModel: viewModel, discussion: discussion, target: .comment(comment.id), base: comment.reactionCounts
            )
            Spacer(minLength: 0)
            if discussion.owns(comment) {
                Button { editing = comment } label: { ForumActionIcon(name: "edit_outlined") }
                    .disabled(discussion.isWriting)
                    .accessibilityLabel(String(localized: "android.forum_edit_comment"))
                Button { removing = comment } label: { ForumActionIcon(name: "delete_outline") }
                    .disabled(discussion.isWriting)
                    .accessibilityLabel(String(localized: "android.forum_delete_comment"))
            } else {
                CommunitySafetyActions(
                    model: safety, reference: ForumDiscussionModel.commentReference(comment.id),
                    onSignIn: { viewModel.activeSheet = .auth }
                )
                .foregroundStyle(AbastevoTheme.muted(scheme))
            }
        }
        .buttonStyle(.borderless)
        // The first glyph lines up with the text, not with its touch area.
        .padding(.leading, -12.5)
    }

    private func reply() {
        if viewModel.currentAccountIdOrNil == nil {
            viewModel.activeSheet = .auth
        } else {
            discussion.replyingTo = comment
        }
    }
}
