import SwiftUI
import AnpFuelCore

struct ForumScreenScope: Hashable {
    let origin: String
    let accountId: String?
    let ownerGeneration: UUID?
}

extension AppStateViewModel {
    var forumScreenScope: ForumScreenScope {
        ForumScreenScope(
            origin: snapshot.apiEnvironment.origin, accountId: currentAccountIdOrNil,
            ownerGeneration: communitySafety.ownerGeneration
        )
    }
}

struct ForumThreadPage {
    var content = ForumPageAccumulator<ForumPublicComment>()
    var isLoading = false
    var issue: String?
}

@MainActor
final class ForumDiscussionModel: ObservableObject {
    @Published private(set) var detail: ForumPublicDetail?
    @Published private(set) var isLoadingDetail = true
    @Published private(set) var detailIssue: String?
    /// The last read of the post had no connection.
    @Published private(set) var detailIsOffline = false
    @Published private(set) var hidePost = false
    /// The post left public reads.
    @Published private(set) var isGone = false
    @Published private(set) var comments = ForumThreadPage()
    @Published private(set) var replies: [String: ForumThreadPage] = [:]
    @Published private(set) var expanded: Set<String> = []
    @Published private(set) var hidden: Set<CommunitySafetyReference> = []
    @Published private(set) var submittedCommentIds: Set<String> = []
    @Published private(set) var ownCommentIds: Set<String> = []
    @Published private(set) var ownsTopic = false
    @Published private(set) var ownTopic: ForumOwnerTopic?
    @Published private(set) var topicRemoved = false
    @Published private(set) var ownReactionsKnown = false
    /// Why the last action failed.
    @Published private(set) var actionNotice: String?
    /// The last change waits for moderation.
    @Published private(set) var receipt: String?
    @Published private(set) var isWriting = false
    @Published private(set) var pending: ForumPendingCommand?
    @Published private(set) var pendingNeedsReview = false
    /// Replies published while the person reads wait behind "new replies" (B-BR-FOR-18).
    @Published private(set) var newReplies: [ForumPublicComment] = []
    @Published private(set) var isLive = false
    @Published var sort: ForumReplySort = .relevant
    @Published var replyingTo: ForumPublicComment?

    private let post: ForumPublicPost
    private var generation = UUID()
    private var commentsGeneration = UUID()
    private var visibilityGeneration = UUID()
    private var liveRun = UUID()
    private var liveWait = 1
    @Published private var selectedReactions: [ForumReactionTarget: ForumReaction] = [:]
    @Published private var savedCounts: [ForumReactionTarget: ForumReactionCounts] = [:]

    init(post: ForumPublicPost) {
        self.post = post
    }

    func owns(_ comment: ForumPublicComment) -> Bool {
        ownCommentIds.contains(comment.id.lowercased())
    }

    func reaction(to target: ForumReactionTarget) -> ForumReaction {
        selectedReactions[target] ?? .none
    }

    func counts(for target: ForumReactionTarget, base: ForumReactionCounts?) -> ForumReactionCounts? {
        savedCounts[target] ?? base
    }

    func open(_ host: AppStateViewModel, reset: Bool) async {
        guard reset || !isWriting else { return }
        let scope = host.forumScreenScope
        let token = UUID()
        generation = token
        commentsGeneration = UUID()
        visibilityGeneration = UUID()
        if reset {
            detail = nil
            comments = ForumThreadPage()
            replies = [:]
            expanded = []
            hidden = []
            newReplies = []
            submittedCommentIds = []
            ownCommentIds = []
            ownsTopic = false
            ownTopic = nil
            topicRemoved = false
            ownReactionsKnown = false
            actionNotice = nil
            receipt = nil
            isWriting = false
            pending = nil
            pendingNeedsReview = false
            replyingTo = nil
            selectedReactions = [:]
            savedCounts = [:]
            hidePost = false
        }
        isLoadingDetail = true
        detailIssue = nil
        detailIsOffline = false
        isGone = false
        defer {
            if generation == token { isLoadingDetail = false }
        }
        do {
            let client = try host.socialReadClient()
            let resolved = try await client.fetchForumPost(id: post.id)
            guard current(host, scope: scope, token: token) else { return }

            let references = post.kind == .topic ? [Self.postReference(post.id)] : []
            guard let checked = await host.communitySafety.filterHidden(references),
                  current(host, scope: scope, token: token) else { return }
            hidden = checked
            hidePost = references.contains(where: checked.contains)
            detail = resolved
            savedCounts.removeAll()
            guard !hidePost else { return }

            if resolved.commentsEnabled != false {
                await loadComments(host, reset: true)
            } else {
                comments = ForumThreadPage()
                replies = [:]
                expanded = []
            }
            guard current(host, scope: scope, token: token) else { return }
            await refreshOwner(host, scope: scope, token: token)
        } catch {
            guard current(host, scope: scope, token: token) else { return }
            if let read = error as? HttpClientError, case .httpStatus(404, _) = read { forgetPost() }
            detailIssue = ForumFeedback.describe(error)
            detailIsOffline = HttpClientError.isOffline(error)
        }
    }

    private func forgetPost() {
        isGone = true
        detail = nil
        comments = ForumThreadPage()
        replies = [:]
        expanded = []
        newReplies = []
        ownCommentIds = []
        ownsTopic = false
        ownTopic = nil
        ownReactionsKnown = false
        replyingTo = nil
        pending = nil
        pendingNeedsReview = false
        selectedReactions = [:]
        savedCounts = [:]
    }

    func loadComments(_ host: AppStateViewModel, reset: Bool) async {
        guard detail?.commentsEnabled != false, detail != nil, !hidePost else { return }
        let scope = host.forumScreenScope
        let token = generation
        let chosenSort = sort
        let cursor = reset ? nil : comments.content.nextCursor
        if reset {
            commentsGeneration = UUID()
            comments = ForumThreadPage()
            replies = [:]
            expanded = []
            if !isWriting {
                savedCounts = savedCounts.filter { target, _ in
                    if case .post = target { return true }
                    return false
                }
            }
        } else {
            guard cursor != nil, !comments.isLoading else { return }
        }
        let read = commentsGeneration
        comments.isLoading = true
        comments.issue = nil
        defer {
            if generation == token, commentsGeneration == read { comments.isLoading = false }
        }
        do {
            let page = try await host.socialReadClient().fetchForumCommentsPage(
                postId: post.id, sort: chosenSort, cursor: cursor
            )
            guard current(host, scope: scope, token: token), commentsGeneration == read else { return }
            let refs = Self.references(page.items)
            guard let checked = await host.communitySafety.filterHidden(refs),
                  current(host, scope: scope, token: token), commentsGeneration == read else { return }
            hidden.subtract(refs)
            hidden.formUnion(checked)
            if let cursor {
                try comments.content.append(page.items, after: cursor, nextCursor: page.nextCursor)
            } else {
                try comments.content.replace(page.items, nextCursor: page.nextCursor)
                newReplies = []
            }
        } catch {
            guard current(host, scope: scope, token: token), commentsGeneration == read else { return }
            comments.issue = ForumFeedback.describe(error)
        }
    }

    func toggleReplies(for parent: ForumPublicComment, host: AppStateViewModel) async {
        if expanded.remove(parent.id) != nil { return }
        expanded.insert(parent.id)
        if replies[parent.id] == nil {
            await loadReplies(for: parent, host: host, first: true)
        }
    }

    func loadReplies(for parent: ForumPublicComment, host: AppStateViewModel, first: Bool) async {
        guard parent.depth == 0, !hidePost else { return }
        var state = replies[parent.id] ?? ForumThreadPage()
        guard !state.isLoading else { return }
        let cursor = first ? nil : state.content.nextCursor
        guard first || cursor != nil else { return }

        let scope = host.forumScreenScope
        let token = generation
        let read = commentsGeneration
        state.isLoading = true
        state.issue = nil
        replies[parent.id] = state
        defer {
            if generation == token, commentsGeneration == read {
                replies[parent.id]?.isLoading = false
            }
        }
        do {
            let page = try await host.socialReadClient().fetchForumReplies(
                postId: post.id, parentId: parent.id, cursor: cursor
            )
            guard current(host, scope: scope, token: token), commentsGeneration == read else { return }
            let refs = Self.references(page.items)
            guard let checked = await host.communitySafety.filterHidden(refs),
                  current(host, scope: scope, token: token), commentsGeneration == read else { return }
            hidden.subtract(refs)
            hidden.formUnion(checked)
            if let cursor {
                try state.content.append(page.items, after: cursor, nextCursor: page.nextCursor)
            } else {
                try state.content.replace(page.items, nextCursor: page.nextCursor)
            }
            state.isLoading = false
            replies[parent.id] = state
        } catch {
            guard current(host, scope: scope, token: token), commentsGeneration == read else { return }
            replies[parent.id]?.issue = ForumFeedback.describe(error)
        }
    }

    func refilter(_ host: AppStateViewModel) async {
        guard detail != nil else { return }
        let scope = host.forumScreenScope
        let token = generation
        let visibility = UUID()
        visibilityGeneration = visibility
        let postRef = Self.postReference(post.id)
        var refs = Set(Self.references(comments.content.items + newReplies))
        for replyPage in replies.values {
            refs.formUnion(Self.references(replyPage.content.items))
        }
        if post.kind == .topic { refs.insert(postRef) }
        guard let checked = await host.communitySafety.filterHidden(Array(refs)),
              current(host, scope: scope, token: token), visibilityGeneration == visibility else { return }
        let wasHidden = hidePost
        hidden.subtract(refs)
        hidden.formUnion(checked)
        hidePost = checked.contains(postRef)
        if let reply = replyingTo, checked.contains(Self.commentReference(reply.id)) {
            replyingTo = nil
        }
        if wasHidden, !hidePost {
            await loadComments(host, reset: true)
        }
    }

    // MARK: - Live conversation

    /// Follows the conversation until its page closes (Android `startLive`). A broken stream returns after a growing wait.
    func follow(_ host: AppStateViewModel) async {
        let run = UUID()
        liveRun = run
        liveWait = 1
        defer {
            if liveRun == run { isLive = false }
        }
        let scope = host.forumScreenScope
        while !Task.isCancelled, detail != nil, !hidePost {
            do {
                try await host.socialReadClient().followForumConversation(postId: post.id) { event in
                    await self.apply(event, host: host, scope: scope)
                }
            } catch HttpClientError.httpStatus(404, _) {
                return
            } catch {
                // The paginated reads keep working while the stream is away.
            }
            guard !Task.isCancelled, liveRun == run else { return }
            isLive = false
            try? await Task.sleep(for: .seconds(liveWait))
            liveWait = min(liveWait * 2, 30)
        }
    }

    private func apply(_ event: ForumLiveEvent, host: AppStateViewModel, scope: ForumScreenScope) async {
        guard isFollowing(host, scope: scope) else { return }
        liveWait = 1
        switch event {
        case .ready:
            isLive = true
        case .reconnect:
            isLive = false
        case .resync:
            isLive = false
            await loadComments(host, reset: true)
        case .postGone:
            forgetPost()
            detailIssue = ForumFeedback.describe(HttpClientError.httpStatus(404, nil))
        case .postReactions(let counts):
            savedCounts[.post(post.id)] = counts
        case .commentReactions(let id, let counts):
            if isShown(id) { savedCounts[.comment(id)] = counts }
        case .commentGone(let id, let parentId):
            // The person's own removal already lowered the count of the parent.
            if let parentId, !submittedCommentIds.contains(id.lowercased()) {
                updateComment(parentId) { $0.removing(replyId: id) }
            }
            dropFromView(id)
        case .comment(let comment):
            await receive(comment, host: host, scope: scope)
        }
    }

    /// A new reply is shown only once its author is known not to be blocked (B-BR-SAFE-06).
    private func receive(_ comment: ForumPublicComment, host: AppStateViewModel, scope: ForumScreenScope) async {
        let reference = Self.commentReference(comment.id)
        guard let checked = await host.communitySafety.filterHidden([reference]), isFollowing(host, scope: scope) else { return }
        guard !checked.contains(reference) else {
            hidden.insert(reference)
            return
        }
        hidden.remove(reference)
        savedCounts[.comment(comment.id)] = nil
        guard let parentId = comment.parentId else {
            if comments.content.items.contains(where: { $0.id == comment.id }) {
                updateComment(comment.id) { comment.keepingReplies(of: $0) }
            } else if !newReplies.contains(where: { $0.id == comment.id }) {
                newReplies.insert(comment, at: 0)
            }
            return
        }
        let isKnown = replies[parentId]?.content.items.contains { $0.id == comment.id } ?? false
        if isKnown {
            replies[parentId]?.content.update(comment.id) { _ in comment }
        } else {
            replies[parentId]?.content.add(comment)
            updateComment(parentId) { $0.adding(comment) }
        }
    }

    /// Brings the waiting replies to the top of the list when the reader asks.
    func showNewReplies() {
        comments.content.prepend(newReplies)
        newReplies = []
    }

    private func isFollowing(_ host: AppStateViewModel, scope: ForumScreenScope) -> Bool {
        !Task.isCancelled && host.forumScreenScope == scope && detail != nil && !hidePost
    }

    private func updateComment(_ id: String, _ change: (ForumPublicComment) -> ForumPublicComment) {
        comments.content.update(id, change)
        newReplies = newReplies.map { $0.id == id ? change($0) : $0 }
    }

    private func isShown(_ id: String) -> Bool {
        if commentValue(id: id) != nil || newReplies.contains(where: { $0.id == id }) { return true }
        return comments.content.items.contains { $0.topReply?.id == id }
    }

    private func refreshOwner(_ host: AppStateViewModel, scope: ForumScreenScope, token: UUID) async {
        let client = host.communityGateway
        guard scope.accountId != nil, let owner = client.transport.ownerScope() else { return }
        let postId = post.id
        let isTopic = post.kind == .topic
        async let ownComments = try? client.forumOwnCommentIds(postId: postId, expectedScope: owner)
        async let ownReactions = try? client.forumOwnReactions(postId: postId, expectedScope: owner)
        async let ownTopicRead: ForumOwnerTopic? = isTopic
            ? (try? client.forumOwnTopicDetail(topicId: postId, expectedScope: owner))
            : nil
        let (ids, reactions, topic) = await (ownComments, ownReactions, ownTopicRead)
        guard current(host, scope: scope, token: token), client.transport.ownerScope() == owner else { return }
        ownCommentIds = ids ?? []
        ownsTopic = topic != nil
        if !isWriting, pending == nil { ownTopic = topic }
        if let reactions, !isWriting, pending == nil {
            ownReactionsKnown = true
            selectedReactions = [.post(post.id): reactions.postReaction]
            for comment in reactions.comments {
                selectedReactions[.comment(comment.commentId)] = comment.reaction
            }
        }
    }

    func react(_ tapped: ForumReaction, target: ForumReactionTarget, base: ForumReactionCounts?, host: AppStateViewModel) async {
        guard !isWriting else { return }
        guard host.currentAccountIdOrNil != nil else {
            host.activeSheet = .auth
            return
        }
        if !ownReactionsKnown {
            let scope = host.forumScreenScope
            let token = generation
            await refreshOwner(host, scope: scope, token: token)
            guard current(host, scope: scope, token: token) else { return }
            guard ownReactionsKnown else {
                actionNotice = String(localized: "android.forum_unavailable_hint")
                return
            }
        }
        let next = reaction(to: target).toggled(with: tapped)
        let intent = ForumCommand.reaction(target: target, reaction: next)
        _ = await submit(intent, baseCounts: base, host: host)
    }

    func edit(_ comment: ForumPublicComment, text: String, host: AppStateViewModel) async -> Bool {
        guard canChange(comment) else { return false }
        let intent = ForumCommand.editComment(commentId: comment.id, revision: comment.revision, text: text)
        return await submit(intent, host: host)
    }

    func remove(_ comment: ForumPublicComment, host: AppStateViewModel) async {
        guard canChange(comment) else { return }
        let intent = ForumCommand.removeComment(commentId: comment.id, revision: comment.revision)
        _ = await submit(intent, host: host)
    }

    /// Android `ForumTopicFormViewModel.submit` in edit mode: the owner revision guards the change.
    func editTopic(_ draft: ForumTopicDraft, host: AppStateViewModel) async -> Bool {
        guard draft.isValid else { return false }
        guard post.kind == .topic, let owned = ownTopic, !hidePost else {
            actionNotice = String(localized: "android.forum_topic_not_found")
            return false
        }
        let intent = ForumCommand.editTopic(topicId: post.id, revision: owned.receipt.revision, draft: draft)
        return await submit(intent, host: host)
    }

    /// Android `ForumTopicFormViewModel.executeRemove` with `RemoveForumTopicUseCase`.
    func removeTopic(host: AppStateViewModel) async -> Bool {
        guard post.kind == .topic, let owned = ownTopic, !hidePost else {
            actionNotice = String(localized: "android.forum_topic_not_found")
            return false
        }
        return await submit(.removeTopic(topicId: post.id, revision: owned.receipt.revision), host: host)
    }

    func retry(_ host: AppStateViewModel) async {
        guard let pending else { return }
        _ = await submit(pending.intent, host: host)
    }

    private func submit(
        _ intent: ForumCommand, baseCounts: ForumReactionCounts? = nil, host: AppStateViewModel
    ) async -> Bool {
        guard !isWriting, !hidePost else { return false }
        let scope = host.forumScreenScope
        let client = host.communityGateway
        let token = generation
        guard scope.accountId != nil, let owner = client.transport.ownerScope() else {
            host.activeSheet = .auth
            return false
        }
        if pendingNeedsReview {
            actionNotice = String(localized: "forum.actions.resolve_first")
            return false
        }
        guard let command = ForumPendingCommand.next(intent, held: pending, now: .now) else {
            actionNotice = ForumFeedback.rateLimited(until: pending?.retryNotBefore)
            return false
        }

        let prior: (ForumReactionTarget, ForumReaction, ForumReactionCounts?)?
        if case .reaction(let target, let next) = intent {
            let previous = reaction(to: target)
            prior = (target, previous, savedCounts[target])
            selectedReactions[target] = next
            if let base = counts(for: target, base: baseCounts) {
                savedCounts[target] = base.applying(from: previous, to: next)
            }
        } else {
            prior = nil
        }
        pending = command
        isWriting = true
        actionNotice = nil
        receipt = nil
        defer {
            if generation == token { isWriting = false }
        }
        do {
            let result = try await client.submitForumCommand(command, expectedScope: owner)
            guard current(host, scope: scope, token: token), client.transport.ownerScope() == owner else { return false }
            pending = nil
            switch result {
            case .comment(let written):
                if written.publicationState == "PENDING_REVIEW" {
                    receipt = String(localized: "android.forum_comment_pending_receipt")
                }
                if case .editComment = intent {
                    // Android reloads after an edit. The public list returns the comment again once it is published.
                    removeFromView(id: written.id, remember: false)
                    isWriting = false
                    await loadComments(host, reset: true)
                } else {
                    let parentId = commentValue(id: written.id)?.parentId
                    removeFromView(id: written.id, remember: true)
                    if let parentId { updateComment(parentId) { $0.removing(replyId: written.id) } }
                }
            case .reaction(let written):
                if case .reaction(let target, _) = intent {
                    selectedReactions[target] = written.reaction
                    savedCounts[target] = written.counts
                }
            case .topic(let written):
                switch intent {
                case .editTopic(_, _, let draft):
                    ownTopic = ForumOwnerTopic(receipt: written, draft: draft)
                    if written.publicationState == "PENDING_REVIEW" {
                        receipt = String(localized: "android.forum_topic_pending_receipt")
                    }
                case .removeTopic:
                    ownTopic = nil
                    ownsTopic = false
                    topicRemoved = true
                case .editComment, .removeComment, .reaction:
                    break
                }
            }
            return true
        } catch {
            guard current(host, scope: scope, token: token), client.transport.ownerScope() == owner else { return false }
            if let (target, reaction, counts) = prior {
                selectedReactions[target] = reaction
                savedCounts[target] = counts
            }
            pending = command.keptAfterFailure(error, now: .now)
            if command.needsReload(after: error) { pendingNeedsReview = true }
            actionNotice = intent.topicUnavailable(after: error)
                ? String(localized: "android.forum_topic_not_found") : ForumFeedback.describe(error)
            return false
        }
    }

    func refreshAfterConflict(_ host: AppStateViewModel) async {
        let scope = host.forumScreenScope
        await open(host, reset: false)
        if scope == host.forumScreenScope, detailIssue == nil, comments.issue == nil {
            pendingNeedsReview = false
            actionNotice = nil
        }
    }

    /// Puts away the last answer. A command that may have reached the server stays, so it is sent again as the same one.
    func dismissNotice() {
        actionNotice = nil
        receipt = nil
    }

    /// False for a comment by a blocked author or one the person just changed or removed.
    func shows(_ comment: ForumPublicComment, safety: CommunitySafetyViewModel) -> Bool {
        let reference = Self.commentReference(comment.id)
        return !hidden.contains(reference) && !safety.isLocallyHidden(reference)
            && !submittedCommentIds.contains(comment.id.lowercased())
    }

    func closeScreen() {
        generation = UUID()
        commentsGeneration = UUID()
        visibilityGeneration = UUID()
        ownCommentIds = []
        ownsTopic = false
        ownTopic = nil
        ownReactionsKnown = false
        selectedReactions = [:]
        savedCounts = [:]
        replyingTo = nil
        newReplies = []
        pending = nil
        isWriting = false
    }

    func freshEditTarget(_ comment: ForumPublicComment) -> ForumPublicComment? {
        guard owns(comment), !hidePost else { return nil }
        let reference = Self.commentReference(comment.id)
        guard !hidden.contains(reference) else { return nil }
        return commentValue(id: comment.id)
    }

    private func current(_ host: AppStateViewModel, scope: ForumScreenScope, token: UUID) -> Bool {
        !Task.isCancelled && host.forumScreenScope == scope && generation == token
    }

    /// Only the person's own comment, at the revision on the screen. Anything else says why nothing happens.
    private func canChange(_ comment: ForumPublicComment) -> Bool {
        guard owns(comment), let shown = commentValue(id: comment.id) else {
            actionNotice = String(localized: "android.forum_post_not_found_hint")
            return false
        }
        guard shown.revision == comment.revision else {
            actionNotice = String(localized: "android.forum_conflict_error")
            return false
        }
        return true
    }

    private func commentValue(id: String) -> ForumPublicComment? {
        ForumThreads.comment(id, in: comments.content.items, replies: replies.values.flatMap(\.content.items))
    }

    /// `remember` keeps a removed comment out of later pages; an edited comment may come back once published.
    private func removeFromView(id: String, remember: Bool) {
        dropFromView(id)
        if remember {
            submittedCommentIds.insert(id.lowercased())
        } else {
            submittedCommentIds.remove(id.lowercased())
        }
    }

    private func dropFromView(_ id: String) {
        comments.content.remove(id)
        newReplies.removeAll { $0.id == id }
        replies[id] = nil
        expanded.remove(id)
        for parent in Array(replies.keys) {
            replies[parent]?.content.remove(id)
        }
        if replyingTo?.id == id { replyingTo = nil }
    }

    static func postReference(_ id: String) -> CommunitySafetyReference {
        CommunitySafetyReference(kind: .forumPost, id: id)
    }

    static func commentReference(_ id: String) -> CommunitySafetyReference {
        CommunitySafetyReference(kind: .forumComment, id: id)
    }

    private static func references(_ items: [ForumPublicComment]) -> [CommunitySafetyReference] {
        items.flatMap { comment in
            var refs = [commentReference(comment.id)]
            if let preview = comment.topReply { refs.append(commentReference(preview.id)) }
            return refs
        }
    }
}

enum ForumFeedback {
    static func describe(_ error: Error) -> String {
        if let write = error as? CommunityWriteError {
            switch write {
            case .signInRequired:
                return String(localized: "android.forum_sign_in_to_participate")
            case .invalid(let code):
                return response(400, code)
            default:
                break
            }
        }
        if let signed = error as? SignedTransportError {
            switch signed {
            case .refused(let status, let code, let retryAfter):
                if status == 429, let retryAfter {
                    return String(localized: "android.forum_rate_limited_error", defaultValue: "Limit exceeded. Please wait \(min(retryAfter, 86_400)) seconds.")
                }
                return response(status, code)
            case .sessionRequired:
                return String(localized: "android.forum_sign_in_to_participate")
            default:
                break
            }
        }
        if let read = error as? HttpClientError, case .httpStatus(let status, let code) = read {
            return response(status, code)
        }
        return String(localized: "android.forum_unavailable_hint")
    }

    private static func response(_ status: Int, _ code: String?) -> String {
        if code == "forum.comments-disabled" { return String(localized: "android.forum_comments_disabled") }
        if code == "forum.bad-cursor" { return String(localized: "forum.cursor_invalid") }
        switch status {
        case 401: return String(localized: "android.forum_sign_in_to_participate")
        case 404: return String(localized: "android.forum_post_not_found_hint")
        case 409: return String(localized: "android.forum_conflict_error")
        case 429: return String(localized: "forum.rate_limited")
        case 400: return String(localized: "forum.invalid_request")
        default: return String(localized: "android.forum_unavailable_hint")
        }
    }

    /// Why a new topic stays in its form.
    static func describe(_ problem: ForumTopicProgress.Problem) -> String {
        switch problem {
        case .rateLimited(let until): return rateLimited(until: Date(timeIntervalSince1970: TimeInterval(until) / 1_000))
        case .conflict: return String(localized: "android.forum_conflict_error")
        case .invalid: return String(localized: "forum.invalid_request")
        case .unavailable: return String(localized: "android.forum_unavailable_hint")
        }
    }

    static func rateLimited(until date: Date?) -> String {
        guard let date else { return String(localized: "forum.rate_limited") }
        let seconds = Int64(max(0, ceil(date.timeIntervalSinceNow)))
        return String(localized: "android.forum_rate_limited_error", defaultValue: "Limit exceeded. Please wait \(seconds) seconds.")
    }
}
