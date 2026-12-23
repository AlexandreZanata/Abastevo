import SwiftUI
import AnpFuelCore

/// The forum as a social feed: categories, posts edge to edge and a round button that starts a topic.
@MainActor
public struct ForumFeedSheetView: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject private var safety: CommunitySafetyViewModel
    @State private var selectedCategory: String?
    @State private var showNewDraft = false
    @State private var opened: OpenPost?
    @State private var categories: [ForumPublicCategory] = []
    @State private var feed = ForumPageAccumulator<ForumPublicPost>()
    @State private var hidden: Set<CommunitySafetyReference> = []
    @State private var isRefreshing = true
    @State private var isPaging = false
    @State private var issue: String?
    /// The first page could not be read again, so the posts on the screen are older.
    @State private var showsOlderPosts = false
    @State private var restartCursor = false
    @State private var generation = UUID()
    @State private var loadedQuery: Query?
    @State private var categoryScope: ForumScreenScope?
    @State private var searchQuery = ""
    @State private var filters = ForumFeedFilters()
    @State private var showFilters = false

    /// Kept apart from the list, which is read again after a sign-in in the open post.
    private struct OpenPost: Hashable {
        let post: ForumPublicPost
        static func == (one: OpenPost, other: OpenPost) -> Bool { one.post.id == other.post.id }
        func hash(into hasher: inout Hasher) { hasher.combine(post.id) }
    }

    private struct Query: Hashable {
        let scope: ForumScreenScope
        let category: String?
        let filters: ForumFeedFilters
    }

    public init(viewModel: AppStateViewModel) {
        self.viewModel = viewModel
        self.safety = viewModel.communitySafety
    }

    private var query: Query {
        Query(scope: viewModel.forumScreenScope, category: selectedCategory, filters: filters)
    }

    private var isNarrowed: Bool { filters.narrowsFeed || !searchQuery.isEmpty }

    private var visiblePosts: [ForumPublicPost] {
        let admitted = feed.items.filter { post in
            guard post.kind == .topic else { return true }
            let ref = ForumDiscussionModel.postReference(post.id)
            return !hidden.contains(ref) && !safety.isLocallyHidden(ref)
        }
        return ForumReadWire.filteredPosts(admitted, query: searchQuery)
    }

    public var body: some View {
        NavigationStack {
            page
                .rootPageTitle(String(localized: "android.forum_screen_title"))
                .lightsTab(.community)
                .toolbar { barItems }
                .navigationDestination(item: $opened) { ForumPostDetailView(viewModel: viewModel, post: $0.post) }
                .pageCover(isPresented: $showNewDraft) { ForumNewTopicSheetView(viewModel: viewModel, categories: categories) }
                .sheet(isPresented: $showFilters) { filterSheet }
                .task(id: query.scope) { await loadCategories() }
                .task(id: query) {
                    guard loadedQuery != query else { return }
                    loadedQuery = nil
                    feed = ForumPageAccumulator()
                    hidden = []
                    await loadPage(reset: true)
                }
                .task(id: safety.revision) { await refilter() }
                .onDisappear {
                    generation = UUID()
                    isPaging = false
                    isRefreshing = false
                }
        }
    }

    private var page: some View {
        VStack(spacing: 0) {
            ForumCategoryTabs(categories: categories, selected: $selectedCategory)
            ScrollView {
                VStack(alignment: .leading, spacing: 0) {
                    header
                    posts
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.bottom, 96)
            }
            .refreshable { await refresh() }
        }
        .background(AbastevoTheme.cardBackground(scheme))
        .overlay(alignment: .bottomTrailing) { newTopicButton }
    }

    private var newTopicButton: some View {
        Button { showNewDraft = true } label: {
            AbIcon("edit")
                .foregroundStyle(AbastevoTheme.onPrimary(scheme))
                .padding(16)
                .background(AbastevoTheme.primary(scheme), in: Circle())
                .shadow(color: .black.opacity(0.25), radius: 5, y: 3)
        }
        .buttonStyle(.plain)
        .padding(16)
        .accessibilityLabel(String(localized: "android.forum_new_topic"))
    }

    @ToolbarContentBuilder
    private var barItems: some ToolbarContent {
        ToolbarItem(placement: .cancellationAction) {
            PageBackButton { dismiss() }
        }
        ToolbarItemGroup(placement: .primaryAction) {
            Button { showFilters = true } label: {
                AbIcon("tune").overlay(alignment: .topTrailing) {
                    if isNarrowed { Circle().fill(AbastevoTheme.accentDark).frame(width: 8, height: 8) }
                }
            }
            .accessibilityLabel(String(localized: "android.forum_filters"))
            .accessibilityAddTraits(isNarrowed ? .isSelected : [])
            Button { Task { await refresh() } } label: { AbIcon("refresh") }
                .disabled(isRefreshing || isPaging)
                .accessibilityLabel(String(localized: "android.forum_retry"))
        }
    }

    private var filterSheet: some View {
        ForumFeedFilterSheet(current: filters, search: searchQuery, city: viewModel.selectedMunicipality) { applied, search in
            filters = applied
            searchQuery = search
        }
    }

    // MARK: - Rows

    @ViewBuilder
    private var header: some View {
        if isNarrowed {
            HStack(spacing: 8) {
                PillButton(title: String(localized: "android.forum_filters"), icon: "tune", selected: true) { showFilters = true }
                Button(String(localized: "android.forum_filter_clear")) {
                    filters = ForumFeedFilters()
                    searchQuery = ""
                }
                .buttonStyle(.abastevoText)
            }
            .padding(.horizontal, 16)
            .padding(.vertical, 8)
            RowDivider()
        }
        if viewModel.isOfflineSimulation || showsOlderPosts, !feed.items.isEmpty {
            Text(String(localized: "android.forum_offline_notice"))
                .font(.bodySmall)
                .foregroundStyle(AbastevoTheme.muted(scheme))
                .padding(.horizontal, 16)
                .padding(.vertical, 10)
            RowDivider()
        }
        mine
    }

    @ViewBuilder
    private var posts: some View {
        if feed.items.isEmpty && isRefreshing {
            ForumFeedSkeleton()
        } else if feed.items.isEmpty, let issue {
            EmptyStateCard(
                icon: "cloud_off_outlined", message: String(localized: "android.forum_unavailable_title"), hint: issue,
                actionLabel: String(localized: "android.forum_retry")
            ) { Task { await refresh() } }
            .padding(16)
        } else if visiblePosts.isEmpty, issue == nil {
            EmptyStateCard(
                icon: "forum_outlined", message: String(localized: "android.forum_feed_empty_title"), hint: emptyFeedText,
                actionLabel: String(localized: "android.forum_new_topic")
            ) { showNewDraft = true }
            .padding(16)
        }
        LongRows(spacing: 0) {
            ForEach(visiblePosts) { post in
                ForumPostRow(post: post, label: rowLabel(post)) { opened = OpenPost(post: post) }
                RowDivider()
            }
        }
        if !feed.items.isEmpty { pageEnd }
    }

    private var pageEnd: some View {
        VStack(spacing: 12) {
            if let issue {
                Text(issue).font(.bodyMedium).foregroundStyle(AbastevoTheme.muted(scheme)).multilineTextAlignment(.center)
            }
            if isPaging {
                ProgressView()
            } else if feed.nextCursor != nil && !restartCursor {
                Button(issue == nil ? String(localized: "android.forum_load_more") : String(localized: "android.forum_retry")) {
                    Task { await loadPage(reset: false) }
                }
                .buttonStyle(.abastevoOutlined)
                .disabled(isRefreshing)
            } else if issue != nil {
                Button(String(localized: "android.forum_retry")) { Task { await loadPage(reset: true) } }
                    .buttonStyle(.abastevoOutlined)
                    .disabled(isRefreshing)
            }
        }
        .frame(maxWidth: .infinity)
        .padding(16)
    }

    /// The person's own topics and older drafts, only when there are any.
    @ViewBuilder
    private var mine: some View {
        let topics = viewModel.identity.items(of: .forumTopic)
        if !topics.isEmpty {
            VStack(alignment: .leading, spacing: 8) {
                GroupTitle(text: String(localized: "forum.my_topics"))
                ForEach(topics) { CommunityOutboxRow(viewModel: viewModel, item: $0) }
            }
            .padding(16)
            RowDivider()
        }
        if !viewModel.snapshot.forumTopics.isEmpty {
            VStack(alignment: .leading, spacing: 8) {
                GroupTitle(text: String(localized: "forum.local_drafts"))
                ForEach(viewModel.snapshot.forumTopics) { draft in
                    NavigationLink(draft.title.isEmpty ? String(localized: "forum.comment_drafts") : draft.title) {
                        CardPage {
                            if !draft.body.isEmpty { Text(draft.body) }
                            ForEach(draft.comments.filter(\.isOwn)) { Text($0.body) }
                        }
                        .pageTitle(String(localized: "forum.local_draft"))
                        .lightsTab(.community)
                    }
                    .buttonStyle(.abastevoText)
                }
            }
            .padding(16)
            RowDivider()
        }
    }

    private func rowLabel(_ post: ForumPublicPost) -> String {
        let category = categories.first { $0.code == post.category }?.name
        return [post.kind.label, category].compactMap { $0 }.joined(separator: " · ")
    }

    private var emptyFeedText: String {
        if !searchQuery.isEmpty { return String(localized: "forum.search.no_matches") }
        return filters.narrowsFeed
            ? String(localized: "android.forum_feed_empty_filtered_hint") : String(localized: "android.forum_feed_empty_hint")
    }

    // MARK: - Reads

    private func loadCategories() async {
        let scope = query.scope
        if let last = categoryScope, last != scope {
            let owner = ForumTopicDraftOwner(origin: last.origin, accountId: last.accountId)
            // Signing in from the form of a new topic returns to it with the text.
            if !owner.keepsDraft(for: ForumTopicDraftOwner(origin: scope.origin, accountId: scope.accountId)) {
                categories = []
                searchQuery = ""
                showNewDraft = false
            }
        }
        categoryScope = scope
        guard categories.isEmpty else { return }
        guard let client = try? viewModel.socialReadClient(),
              let loaded = try? await client.fetchForumCategories(),
              !Task.isCancelled, query.scope == scope else { return }
        categories = loaded
    }

    private func refresh() async {
        await loadPage(reset: true)
        if categories.isEmpty { await loadCategories() }
    }

    private func loadPage(reset: Bool) async {
        let request = query
        let cursor = reset ? nil : feed.nextCursor
        if reset {
            generation = UUID()
            isRefreshing = true
            isPaging = false
            restartCursor = false
        } else {
            guard cursor != nil, !isPaging, !isRefreshing else { return }
            isPaging = true
        }
        let token = generation
        issue = nil
        defer {
            if generation == token {
                isRefreshing = false
                isPaging = false
            }
        }
        do {
            var filters = request.filters
            filters.category = request.category
            let page = try await viewModel.socialReadClient().fetchForumFeed(filters: filters, cursor: cursor)
            guard !Task.isCancelled, generation == token, query == request else { return }
            let refs = topicReferences(page.items)
            guard let result = await safety.filterHidden(refs),
                  !Task.isCancelled, generation == token, query == request else { return }
            hidden.subtract(refs)
            hidden.formUnion(result)
            if let cursor {
                try feed.append(page.items, after: cursor, nextCursor: page.nextCursor)
            } else {
                try feed.replace(page.items, nextCursor: page.nextCursor)
                loadedQuery = request
                showsOlderPosts = false
            }
        } catch {
            guard !Task.isCancelled, generation == token, query == request else { return }
            if let read = error as? HttpClientError {
                if case .httpStatus(400, "forum.bad-cursor") = read {
                    restartCursor = true
                } else if read == .invalidJson, !reset {
                    restartCursor = true
                }
                if case .httpStatus(404, _) = read { feed = ForumPageAccumulator() }
            }
            if reset { showsOlderPosts = HttpClientError.isOffline(error) }
            issue = restartCursor ? String(localized: "forum.cursor_invalid") : ForumFeedback.describe(error)
        }
    }

    private func refilter() async {
        let request = query
        let token = generation
        let refs = topicReferences(feed.items)
        guard let checked = await safety.filterHidden(refs),
              !Task.isCancelled, generation == token, query == request else { return }
        hidden.subtract(refs)
        hidden.formUnion(checked)
    }

    private func topicReferences(_ posts: [ForumPublicPost]) -> [CommunitySafetyReference] {
        posts.filter { $0.kind == .topic }.map { ForumDiscussionModel.postReference($0.id) }
    }
}

/// Rows of the feed while the first page is read.
private struct ForumFeedSkeleton: View {
    var body: some View {
        SkeletonGroup {
            ForEach(0..<4, id: \.self) { _ in
                HStack(alignment: .top, spacing: 12) {
                    SkeletonBlock(width: 44, height: 44, radius: 22)
                    VStack(alignment: .leading, spacing: 8) {
                        SkeletonBlock(width: 160, height: 14)
                        SkeletonBlock(height: 18)
                        SkeletonBlock(height: 14)
                        SkeletonBlock(width: 200, height: 14)
                    }
                }
            }
        }
        .padding(16)
    }
}
