import SwiftUI
import Foundation
import Combine
import AnpFuelCore
#if os(iOS) && canImport(UIKit)
import UIKit
#endif

/// Community Tab + Forum + Contributors.
/// B-BR-FOR-01: contributing a price comes first, the forum second, the feed last.
public struct CommunityRootView: View {
    @ObservedObject var viewModel: AppStateViewModel
    @Environment(\.colorScheme) private var scheme
    @Environment(\.scenePhase) private var scenePhase
    @State private var showsRules = false

    public var body: some View {
        NavigationStack(path: $viewModel.communityPath) {
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 12) {
                    contributeCard
                    forumCard
                    Button { viewModel.activeSheet = .driverRanking } label: {
                        HStack(spacing: 8) {
                            AbIcon("emoji_events_outlined", size: 20)
                            Text(String(localized: "android.drivers_ranking"))
                        }
                        .frame(maxWidth: .infinity)
                    }
                    .buttonStyle(.abastevoOutlined)
                    feedHeading
                    sortMenu
                    FuelSelectorMenu(selected: viewModel.snapshot.selectedFuel) { viewModel.selectFuel($0) }
                    feed
                    Button { showsRules = true } label: {
                        HStack(spacing: 8) {
                            AbIcon("info", size: 18)
                            Text(String(localized: "android.community_rules_title")).font(.labelLarge)
                        }
                        .foregroundStyle(AbastevoTheme.accent(scheme))
                        .frame(maxWidth: .infinity, minHeight: 48)
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                }
                .padding(.horizontal, 16)
                .padding(.vertical, 12)
            }
            .abastevoScreen()
            .refreshable { await viewModel.refreshCityData() }
            .task(id: scenePhase) {
                guard scenePhase == .active else { return }
                while !Task.isCancelled {
                    await viewModel.refreshCommunityFeedIfDue()
                    try? await Task.sleep(for: .seconds(15))
                }
            }
            .alert(String(localized: "android.community_rules_title"), isPresented: $showsRules) {
                Button(String(localized: "android.feed_close"), role: .cancel) {}
            } message: {
                Text([
                    String(localized: "android.community_rules_body"),
                    String(localized: "android.community_moderation_body"),
                    String(localized: "android.community_moderation_appeal"),
                ].joined(separator: "\n\n"))
            }
        }
    }

    private var contributeCard: some View {
        VStack(alignment: .leading, spacing: 16) {
            HStack(alignment: .top, spacing: 12) {
                VStack(alignment: .leading, spacing: 4) {
                    Text(String(localized: "android.community_card_contribute_label").uppercased())
                        .font(.labelSmall)
                        .foregroundStyle(AbastevoTheme.chromeMuted)
                    Text(String(localized: "android.feed_contribute_title"))
                        .font(.titleLarge)
                        .accessibilityAddTraits(.isHeader)
                    Text(String(localized: "android.feed_contribute_hint"))
                        .font(.bodyMedium)
                        .foregroundStyle(AbastevoTheme.chromeMuted)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                AbIcon("sell_outlined")
                    .padding(12)
                    .background(AbastevoTheme.chromeControl, in: Circle())
            }
            Button {
                IosHaptics.lightTap()
                viewModel.activeSheet = .capturePrice
            } label: {
                HStack(spacing: 8) {
                    AbIcon("add", size: 20)
                    Text(String(localized: "android.community_action_contribute"))
                }
                .frame(maxWidth: .infinity)
            }
            .buttonStyle(.abastevoOnHero)
        }
        .foregroundStyle(.white)
        .padding(16)
        .background(AbastevoTheme.hero(scheme), in: RoundedRectangle(cornerRadius: 20, style: .continuous))
    }

    private var forumCard: some View {
        Button { viewModel.activeSheet = .forumFeed } label: {
            HStack(spacing: 12) {
                IconBadge(icon: "forum_outlined", size: 44)
                VStack(alignment: .leading, spacing: 4) {
                    Text(String(localized: "android.forum_card_title")).font(.titleMediumBold)
                    Text(String(localized: "android.forum_card_description"))
                        .font(.bodySmall)
                        .foregroundStyle(AbastevoTheme.muted(scheme))
                }
                .multilineTextAlignment(.leading)
                .frame(maxWidth: .infinity, alignment: .leading)
                AbIcon("chevron_right")
            }
            .foregroundStyle(AbastevoTheme.primary(scheme))
            .padding(16)
            .background(AbastevoTheme.cardBackground(scheme))
            .abastevoCardOutline(AbastevoTheme.cardBorder(scheme))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(.isButton)
        .accessibilityHint(String(localized: "android.forum_card_cta"))
    }

    private var feedHeading: some View {
        HStack(spacing: 8) {
            VStack(alignment: .leading, spacing: 2) {
                Text(String(localized: "android.feed_prices_title"))
                    .font(.titleMediumBold)
                    .accessibilityAddTraits(.isHeader)
                Text(String(localized: "android.feed_standard_prices"))
                    .font(.bodySmall)
                    .foregroundStyle(AbastevoTheme.muted(scheme))
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            Button { Task { await viewModel.refreshCityData() } } label: {
                AbIcon("refresh").frame(minWidth: 48, minHeight: 48).contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .disabled(viewModel.selectedMunicipality == nil)
            .accessibilityLabel(String(localized: "android.feed_refresh"))
        }
        .padding(.trailing, -4)
    }

    private var sortMenu: some View {
        Menu {
            Picker(String(localized: "community.sort_order"), selection: $viewModel.feedSortOrder) {
                ForEach(FeedSortOrder.allCases) { order in
                    Text(sortTitle(order)).tag(order)
                }
            }
        } label: {
            SelectorCard(title: sortTitle(viewModel.feedSortOrder)) {
                AbIcon(sortIcon(viewModel.feedSortOrder))
                    .foregroundStyle(AbastevoTheme.primary(scheme))
            }
        }
        .buttonStyle(.plain)
        .accessibilityLabel(String(localized: "community.sort_order"))
        .accessibilityValue(sortTitle(viewModel.feedSortOrder))
    }

    private func sortTitle(_ order: FeedSortOrder) -> String {
        switch order {
        case .recent: return String(localized: "android.feed_recent")
        case .cheapest: return String(localized: "android.feed_cheapest")
        case .best: return String(localized: "android.feed_best")
        case .worst: return String(localized: "android.feed_worst")
        }
    }

    private func sortIcon(_ order: FeedSortOrder) -> String {
        switch order {
        case .recent: return "schedule"
        case .cheapest: return "trending_down"
        case .best: return "star"
        case .worst: return "star_outline"
        }
    }

    @ViewBuilder
    private var feed: some View {
        let items = viewModel.visibleCommunityFeed
        if viewModel.selectedMunicipality == nil {
            EmptyStateCard(
                icon: "location_on_outlined",
                message: String(localized: "android.feed_choose_city"),
                hint: String(localized: "android.feed_no_city_hint"),
                actionLabel: String(localized: "android.feed_choose_city")
            ) { viewModel.activeSheet = .locationPicker }
        } else if items.isEmpty && viewModel.communityReadState == .loading {
            ProgressView().frame(maxWidth: .infinity, minHeight: 120)
        } else if items.isEmpty && viewModel.communityReadState == .unavailable {
            EmptyStateCard(
                icon: "cloud_off_outlined",
                message: String(localized: "android.feed_unavailable"),
                hint: String(localized: "android.feed_unavailable_hint"),
                actionLabel: String(localized: "android.feed_retry")
            ) { Task { await viewModel.refreshCityData() } }
        } else if items.isEmpty {
            EmptyStateCard(
                icon: "sell_outlined",
                message: String(localized: "android.feed_empty_title"),
                hint: String(localized: "android.feed_empty_hint"),
                actionLabel: String(localized: "android.community_action_contribute")
            ) { viewModel.activeSheet = .capturePrice }
        } else {
            if let cachedAt = viewModel.communityCachedAt {
                Text(viewModel.cachedLabel(cachedAt)).font(.bodySmall).foregroundStyle(AbastevoTheme.muted(scheme))
            }
            if viewModel.hasNewCommunityPrices {
                Button { Task { await viewModel.refreshCityData() } } label: {
                    Text(String(localized: "android.feed_new_updates")).frame(maxWidth: .infinity)
                }
                .buttonStyle(.abastevoOutlined)
            }
            ForEach(items) { observation in
                FeedPriceCard(viewModel: viewModel, observation: observation)
            }
        }
        if viewModel.communityPageUnavailable {
            Text(String(localized: "observation.feed.page_failed"))
                .font(.bodySmall)
                .foregroundStyle(AbastevoTheme.muted(scheme))
        }
        if viewModel.isLoadingMoreCommunity {
            ProgressView().frame(maxWidth: .infinity)
        } else if viewModel.nextCommunityCursor != nil {
            Button { Task { await viewModel.loadMoreCommunity() } } label: {
                Text(String(localized: "android.feed_load_more")).frame(maxWidth: .infinity)
            }
            .buttonStyle(.abastevoOutlined)
        }
    }
}

/// One community price. The whole card opens its station; the action below opens the price's votes.
private struct FeedPriceCard: View {
    @ObservedObject var viewModel: AppStateViewModel
    @Environment(\.colorScheme) private var scheme
    let observation: CommunityPriceObservation

    private var station: StationRecord? {
        viewModel.stations.first { $0.id == observation.stationId }
    }

    private var observedAt: String {
        let date = Date(timeIntervalSince1970: TimeInterval(observation.observedEpochSeconds))
        return date.formatted(.dateTime.day().month(.abbreviated)) + " · " + date.formatted(date: .omitted, time: .shortened)
    }

    var body: some View {
        EnergiaCard {
            Button { if let station { viewModel.selectedStation = station } } label: {
                VStack(alignment: .leading, spacing: 12) {
                    HStack(spacing: 10) {
                        VStack(alignment: .leading, spacing: 2) {
                            Text(observation.stationName).font(.titleSmall)
                            if let legalName = observation.stationLegalName {
                                Text(legalName).font(.bodySmall).foregroundStyle(AbastevoTheme.muted(scheme))
                            }
                            if let address = observation.stationAddress ?? station?.address, !address.isEmpty {
                                Text(address).font(.bodySmall).foregroundStyle(AbastevoTheme.muted(scheme))
                            }
                            Text(String(localized: "android.feed_community_source") + " · " + observedAt)
                                .font(.bodySmall)
                                .foregroundStyle(AbastevoTheme.muted(scheme))
                        }
                        .multilineTextAlignment(.leading)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        if station != nil { AbIcon("chevron_right", size: 20) }
                    }
                    RowDivider()
                    HStack(spacing: 12) {
                        FuelIcon(observation.product, size: 44)
                        VStack(alignment: .leading, spacing: 2) {
                            HStack(spacing: 6) {
                                Text(observation.product.localizedName).font(.bodyMedium)
                                ConfirmationBadge(count: Int64(observation.confirmations))
                            }
                            Text(AbastevoTheme.formatBrlMilli(observation.amountMilli))
                                .font(.headlineSmall)
                                .foregroundStyle(AbastevoTheme.fuelColor(observation.product, colorScheme: scheme))
                            Text(observation.product.communityUnitLabel + " · " + observation.condition.localizedLabel)
                                .font(.bodySmall)
                                .foregroundStyle(AbastevoTheme.muted(scheme))
                            if observation.hasPhotoEvidence {
                                HStack(spacing: 4) {
                                    AbIcon("photo_camera_outlined", size: 16)
                                    Text(String(localized: "community.with_photo")).font(.bodySmall)
                                }
                                .foregroundStyle(AbastevoTheme.accent(scheme))
                            }
                        }
                        .frame(maxWidth: .infinity, alignment: .leading)
                    }
                    if let average = observation.ratingsAverage, let count = observation.ratingsCount {
                        HStack(spacing: 4) {
                            AbIcon("star", size: 16)
                            Text(String(format: String(localized: "android.feed_rating_value"), locale: Locale.current, average, Int64(count)))
                                .font(.bodySmall)
                                .foregroundStyle(AbastevoTheme.muted(scheme))
                        }
                    }
                }
                .foregroundStyle(AbastevoTheme.primary(scheme))
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .allowsHitTesting(station != nil)
            .accessibilityElement(children: .combine)
            .accessibilityHint(station == nil ? "" : String(localized: "android.feed_station_detail"))
            if let contribution = observation.contribution, viewModel.communityCachedAt == nil {
                NavigationLink {
                    CommunityObservationActionsView(
                        viewModel: viewModel, observation: observation, reference: contribution,
                        origin: viewModel.snapshot.apiEnvironment.origin
                    )
                } label: {
                    Text(String(localized: "observation.actions.open")).frame(maxWidth: .infinity)
                }
                .buttonStyle(.abastevoOutlined)
            }
        }
    }
}

@MainActor
public struct ForumFeedSheetView: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject private var safety: CommunitySafetyViewModel
    @State private var selectedCategory: String?
    @State private var showNewDraft = false
    @State private var categories: [ForumPublicCategory] = []
    @State private var feed = ForumPageAccumulator<ForumPublicPost>()
    @State private var hidden: Set<CommunitySafetyReference> = []
    @State private var isRefreshing = true
    @State private var isPaging = false
    @State private var issue: String?
    @State private var restartCursor = false
    @State private var generation = UUID()
    @State private var loadedQuery: Query?
    @State private var categoryScope: ForumScreenScope?
    @State private var searchText = ""
    @State private var searchQuery = ""
    @State private var filters = ForumFeedFilters()
    @State private var showFilters = false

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
            VStack(spacing: 0) {
                ForumCategoryTabs(categories: categories, selected: $selectedCategory)
                ScrollView {
                    LazyVStack(alignment: .leading, spacing: 0) { posts }
                        .padding(.bottom, 96)
                }
                .scrollDismissesKeyboard(.immediately)
                .refreshable { await loadPage(reset: true) }
            }
            .background(AbastevoTheme.cardBackground(scheme))
            .overlay(alignment: .bottomTrailing) {
                if !categories.isEmpty {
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
            }
            .rootPageTitle(String(localized: "android.forum_screen_title"))
            .searchable(text: $searchText, prompt: Text(String(localized: "forum.search.loaded_posts")))
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    PageBackButton { dismiss() }
                }
                ToolbarItemGroup(placement: .primaryAction) {
                    Button { showFilters = true } label: {
                        AbIcon("tune").overlay(alignment: .topTrailing) {
                            if filters.narrowsFeed { Circle().fill(AbastevoTheme.accentDark).frame(width: 8, height: 8) }
                        }
                    }
                    .accessibilityLabel(String(localized: "android.map_filters"))
                    .accessibilityAddTraits(filters.narrowsFeed ? .isSelected : [])
                    Button { Task { await loadPage(reset: true) } } label: { AbIcon("refresh") }
                        .disabled(isRefreshing || isPaging)
                        .accessibilityLabel(String(localized: "android.feed_refresh"))
                }
            }
            .pageCover(isPresented: $showNewDraft) {
                ForumNewTopicSheetView(viewModel: viewModel, categories: categories)
            }
            .sheet(isPresented: $showFilters) {
                ForumFeedFilterSheet(current: filters, city: viewModel.selectedMunicipality) { applied in
                    filters = applied
                }
            }
            .task(id: query.scope) {
                let scope = query.scope
                if categoryScope != scope {
                    categoryScope = scope
                    categories = []
                    searchText = ""
                    searchQuery = ""
                    showNewDraft = false
                }
                guard categories.isEmpty else { return }
                guard let client = try? viewModel.socialReadClient(),
                      let loaded = try? await client.fetchForumCategories(),
                      !Task.isCancelled, query.scope == scope else { return }
                categories = loaded
            }
            .task(id: query) {
                guard loadedQuery != query else { return }
                loadedQuery = nil
                feed = ForumPageAccumulator()
                hidden = []
                await loadPage(reset: true)
            }
            .task(id: searchText) {
                do {
                    try await Task.sleep(for: .milliseconds(400))
                    guard !Task.isCancelled else { return }
                    searchQuery = searchText.trimmingCharacters(in: .whitespacesAndNewlines)
                } catch {}
            }
            .task(id: safety.revision) {
                await refilter()
            }
            .onDisappear {
                generation = UUID()
                isPaging = false
                isRefreshing = false
            }
        }
    }

    @ViewBuilder
    private var posts: some View {
        if filters.narrowsFeed {
            FlowRow {
                PillButton(title: String(localized: "android.map_filters"), icon: "tune", selected: true) { showFilters = true }
                Button(String(localized: "android.occurrence_clear")) { filters = ForumFeedFilters() }
                    .buttonStyle(.abastevoText)
            }
            .padding(.horizontal, 16)
            .padding(.vertical, 8)
            RowDivider()
        }
        mine
        if feed.items.isEmpty && isRefreshing {
            ProgressView().frame(maxWidth: .infinity).padding(32)
        } else if feed.items.isEmpty, let issue {
            EmptyStateCard(
                icon: "cloud_off_outlined", message: String(localized: "android.forum_unavailable_title"), hint: issue,
                actionLabel: String(localized: "android.forum_retry")
            ) { Task { await loadPage(reset: true) } }
            .padding(16)
        } else if visiblePosts.isEmpty, issue == nil {
            EmptyStateCard(
                icon: "forum_outlined", message: String(localized: "android.forum_feed_empty_title"), hint: emptyFeedText,
                actionLabel: categories.isEmpty ? nil : String(localized: "android.forum_new_topic")
            ) { showNewDraft = true }
            .padding(16)
        }
        ForEach(visiblePosts) { post in
            ForumPostRow(post: post, label: rowLabel(post)) { ForumPostDetailView(viewModel: viewModel, post: post) }
            RowDivider()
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
                .buttonStyle(.abastevoWideOutlined)
                .disabled(isRefreshing)
            } else if issue != nil {
                Button(String(localized: "android.forum_retry")) { Task { await loadPage(reset: true) } }
                    .buttonStyle(.abastevoWideOutlined)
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

    private var emptyFeedText: String {
        if !searchQuery.isEmpty { return String(localized: "forum.search.no_matches") }
        if filters.narrowsFeed {
            return String(
                localized: "android.forum_feed_empty_filtered_hint",
                defaultValue: "No publications match these filters. Try changing or clearing them."
            )
        }
        return String(localized: "android.forum_feed_empty_hint")
    }

    private func topicReferences(_ posts: [ForumPublicPost]) -> [CommunitySafetyReference] {
        posts.filter { $0.kind == .topic }.map { ForumDiscussionModel.postReference($0.id) }
    }
}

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
    @State private var removingTopic = false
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

    private var conversation: some View {
        List {
            if hidePost {
                Section {
                    Text(String(localized: "android.safety_topic_hidden_title")).font(.titleMedium)
                    Text(String(localized: "android.safety_topic_hidden_message")).foregroundStyle(.secondary)
                }
            } else {
                postSection
                if let detail = discussion.detail {
                    if detail.commentsEnabled == false {
                        Text(String(localized: "android.forum_comments_disabled")).foregroundStyle(.secondary)
                    } else {
                        discussionSection
                    }
                }
            }
            CommunitySafetyNoticeLine(model: safety)
            if let notice = discussion.actionNotice {
                Section {
                    Text(notice).foregroundStyle(.secondary)
                    if discussion.pendingNeedsReview {
                        Button(String(localized: "android.forum_retry")) {
                            Task { await discussion.refreshAfterConflict(viewModel) }
                        }
                        .buttonStyle(.abastevoText)
                    } else if discussion.pending != nil {
                        Button(String(localized: "android.forum_retry")) {
                            Task { await discussion.retry(viewModel) }
                        }
                        .buttonStyle(.abastevoText)
                        .disabled(discussion.isWriting)
                    }
                }
            }
        }
        .listStyle(.plain)
        .scrollContentBackground(.hidden)
        .background(AbastevoTheme.cardBackground(scheme))
    }

    public var body: some View {
        ScrollViewReader { scroll in
            conversation.overlay(alignment: .top) { newRepliesButton(scroll) }
        }
        .pageTitle(String(localized: "android.forum_detail_title"))
        .toolbar {
            ToolbarItemGroup(placement: .primaryAction) {
                if post.kind == .topic, let owned = discussion.ownTopic {
                    Button { editingTopic = owned } label: { AbIcon("edit") }
                        .disabled(changesLocked)
                        .accessibilityLabel(String(localized: "android.forum_edit_topic", defaultValue: "Edit topic"))
                }
                Button { Task { await discussion.open(viewModel, reset: false) } } label: { AbIcon("refresh") }
                    .disabled(discussion.isLoadingDetail)
                    .accessibilityLabel(String(localized: "android.feed_refresh"))
                if post.kind == .topic, !discussion.ownsTopic, !hidePost {
                    CommunitySafetyActions(
                        model: safety, reference: ForumDiscussionModel.postReference(post.id),
                        onSignIn: { viewModel.activeSheet = .auth }
                    )
                }
            }
        }
        .task(id: viewModel.forumScreenScope) {
            editing = nil
            removing = nil
            editingTopic = nil
            removingTopic = false
            await discussion.open(viewModel, reset: true)
        }
        .onChange(of: discussion.topicRemoved) { _, removed in
            if removed { dismiss() }
        }
        .task(id: safety.revision) {
            await discussion.refilter(viewModel)
        }
        .task(id: discussion.sort) {
            if discussion.detail != nil && !discussion.isLoadingDetail {
                await discussion.loadComments(viewModel, reset: true)
            }
        }
        .task(id: live) {
            if live.isOnScreen { await discussion.follow(viewModel) }
        }
        .refreshable { await discussion.open(viewModel, reset: false) }
        .onDisappear { discussion.closeScreen() }
        .sheet(item: $editing) { comment in
            ForumEditCommentSheet(viewModel: viewModel, discussion: discussion, comment: comment)
        }
        .sheet(item: $editingTopic) { topic in
            ForumTopicEditSheet(viewModel: viewModel, discussion: discussion, topic: topic)
        }
        .alert(
            String(localized: "android.forum_delete_topic_dialog_title", defaultValue: "Delete topic?"),
            isPresented: $removingTopic
        ) {
            Button(String(localized: "android.forum_delete_confirm"), role: .destructive) {
                Task { _ = await discussion.removeTopic(host: viewModel) }
            }
            Button(String(localized: "android.action_cancel"), role: .cancel) {}
        } message: {
            Text(String(
                localized: "android.forum_delete_topic_dialog_message",
                defaultValue: "Are you sure you want to delete this topic? This action cannot be undone."
            ))
        }
        .alert(
            String(localized: "android.forum_delete_dialog_title"),
            isPresented: Binding(get: { removing != nil }, set: { if !$0 { removing = nil } }),
            presenting: removing
        ) { comment in
            Button(String(localized: "android.forum_delete_confirm"), role: .destructive) {
                Task { await discussion.remove(comment, host: viewModel) }
                removing = nil
            }
            Button(String(localized: "android.action_cancel"), role: .cancel) { removing = nil }
        } message: { _ in
            Text(String(localized: "android.forum_delete_dialog_message"))
        }
    }

    private func isUpdated(_ detail: ForumPublicDetail) -> Bool {
        detail.updatedAt.map { $0 != post.firstPublishedAt } ?? false
    }

    private var changesLocked: Bool {
        discussion.isWriting || discussion.pendingNeedsReview || discussion.pending != nil
    }

    private var postSection: some View {
        VStack(alignment: .leading, spacing: 16) {
            if let detail = discussion.detail {
                let author = ForumAuthor(post: post)
                HStack(spacing: 12) {
                    ForumAvatar(author: author)
                    VStack(alignment: .leading, spacing: 2) {
                        ForumAuthorLine(author: author, publishedAt: post.firstPublishedAt)
                        Text(isUpdated(detail) ? post.kind.label + " · " + String(localized: "android.forum_updated_label") : post.kind.label)
                            .font(.labelMedium)
                            .foregroundStyle(AbastevoTheme.muted(scheme))
                    }
                }
                .accessibilityElement(children: .combine)
                Text(post.title).font(.headlineSmall).accessibilityAddTraits(.isHeader)
                if let excerpt = post.excerpt, !excerpt.isEmpty {
                    Text(excerpt).font(.bodyLarge).fontWeight(.semibold)
                }
                if let body = detail.bodyText { ForumBodyText(text: body) }
                if let bulletin = detail.bulletin {
                    ForumBulletinCard(bulletin: bulletin, isCorrection: detail.supersedesPostId != nil)
                }
                if let source = detail.source { ForumSourceButton(source: source) }
                RowDivider()
                HStack {
                    if detail.commentsEnabled != false {
                        Button { commentRequests += 1 } label: {
                            ForumActionIcon(name: "chat_bubble_outline", count: Int64(discussion.comments.content.items.count))
                        }
                        .buttonStyle(.borderless)
                        .frame(maxWidth: .infinity)
                        .accessibilityLabel(String(localized: "android.forum_action_comment"))
                    }
                    reactionBar(to: .post(post.id), counts: detail.reactionCounts, spread: true)
                    if detail.id == post.id { ForumPublicShare(post: post).frame(maxWidth: .infinity) }
                }
                RowDivider()
                if post.kind == .topic, discussion.ownTopic != nil {
                    Button(String(localized: "android.forum_delete_topic", defaultValue: "Delete topic"), role: .destructive) {
                        removingTopic = true
                    }
                    .buttonStyle(.abastevoText)
                    .disabled(changesLocked)
                }
            } else if discussion.isLoadingDetail {
                ProgressView().frame(maxWidth: .infinity)
            }
            if let issue = discussion.detailIssue {
                EmptyStateCard(
                    icon: "cloud_off_outlined", message: String(localized: "android.forum_unavailable_title"), hint: issue,
                    actionLabel: String(localized: "android.forum_retry")
                ) { Task { await discussion.open(viewModel, reset: false) } }
            }
        }
        .forumRow(scheme)
    }

    private static let repliesAnchor = "replies"

    /// New replies wait behind this button instead of moving the list.
    private func newRepliesButton(_ scroll: ScrollViewProxy) -> some View {
        let count = discussion.newReplies.filter(commentIsVisible).count
        return Group {
            if count > 0 {
                Button {
                    discussion.showNewReplies()
                    withAnimation { scroll.scrollTo(Self.repliesAnchor, anchor: .top) }
                } label: {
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
                .padding(.top, 8)
                .transition(.move(edge: .top).combined(with: .opacity))
            }
        }
        .animation(.snappy, value: count > 0)
    }

    private var discussionSection: some View {
        Group {
            HStack(spacing: 8) {
                Text(String(localized: "android.forum_comments_title"))
                    .font(.titleMediumBold)
                    .accessibilityAddTraits(.isHeader)
                if discussion.isLive {
                    Circle().fill(likeColor).frame(width: 8, height: 8).accessibilityHidden(true)
                    Text(String(localized: "android.forum_live"))
                        .font(.labelMedium)
                        .foregroundStyle(AbastevoTheme.muted(scheme))
                }
                Spacer(minLength: 0)
                Menu {
                    Picker(String(localized: "android.forum_sort_label"), selection: $discussion.sort) {
                        Text(String(localized: "android.forum_sort_relevant")).tag(ForumReplySort.relevant)
                        Text(String(localized: "android.forum_sort_recent")).tag(ForumReplySort.recent)
                        Text(String(localized: "android.forum_sort_liked")).tag(ForumReplySort.liked)
                    }
                } label: {
                    HStack(spacing: 4) {
                        Text(sortTitle).font(.labelLarge)
                        AbIcon("arrow_drop_down", size: 20)
                    }
                    .foregroundStyle(AbastevoTheme.primary(scheme))
                    .frame(minHeight: 44)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(String(localized: "android.forum_sort_label"))
                .accessibilityValue(sortTitle)
                .disabled(discussion.comments.isLoading)
            }
            .id(Self.repliesAnchor)
            ForumCommentComposer(
                viewModel: viewModel, postId: post.id, replyingTo: $discussion.replyingTo, requests: commentRequests
            )
            let visible = discussion.comments.content.items.filter(commentIsVisible)
            if visible.isEmpty, !discussion.comments.isLoading, discussion.comments.issue == nil {
                Text(String(localized: "forum.no_comments")).foregroundStyle(.secondary)
            }
            ForEach(visible) { comment in
                commentRow(comment, continues: hasReplies(below: comment))
                if comment.replyCount > 0 {
                    repliesSection(for: comment)
                }
            }
            if discussion.comments.isLoading { ProgressView() }
            if let issue = discussion.comments.issue {
                Text(issue).foregroundStyle(.secondary)
                Button(String(localized: "android.forum_retry")) {
                    Task { await discussion.loadComments(viewModel, reset: true) }
                }
                .buttonStyle(.abastevoText)
            } else if !discussion.comments.isLoading, discussion.comments.content.nextCursor != nil {
                Button(String(localized: "android.forum_load_more")) {
                    Task { await discussion.loadComments(viewModel, reset: false) }
                }
                .buttonStyle(.abastevoText)
            }
        }
        .forumRow(scheme)
    }

    private var sortTitle: String {
        switch discussion.sort {
        case .relevant: return String(localized: "android.forum_sort_relevant")
        case .recent: return String(localized: "android.forum_sort_recent")
        case .liked: return String(localized: "android.forum_sort_liked")
        }
    }

    private func topReply(of parent: ForumPublicComment) -> ForumPublicComment? {
        guard !discussion.expanded.contains(parent.id), let reply = parent.topReply?.comment, commentIsVisible(reply) else { return nil }
        return reply
    }

    private func shownReplies(to parent: ForumPublicComment) -> [ForumPublicComment] {
        guard discussion.expanded.contains(parent.id) else { return [] }
        return discussion.replies[parent.id]?.content.items.filter(commentIsVisible) ?? []
    }

    private func hasReplies(below parent: ForumPublicComment) -> Bool {
        topReply(of: parent) != nil || !shownReplies(to: parent).isEmpty
    }

    @ViewBuilder
    private func repliesSection(for parent: ForumPublicComment) -> some View {
        let isExpanded = discussion.expanded.contains(parent.id)
        let preview = topReply(of: parent)
        if let preview { replyRow(preview) }
        if isExpanded {
            let page = discussion.replies[parent.id]
            let shown = shownReplies(to: parent)
            ForEach(shown) { reply in
                replyRow(reply, continues: reply.id != shown.last?.id)
            }
            if page?.isLoading == true {
                ProgressView().padding(.leading, 52)
            } else if let issue = page?.issue {
                Text(issue).foregroundStyle(.secondary)
                Button(String(localized: "android.forum_retry")) {
                    Task { await discussion.loadReplies(for: parent, host: viewModel, first: true) }
                }
                .buttonStyle(.abastevoText)
            } else if page?.content.nextCursor != nil {
                Button(String(localized: "android.forum_show_more_replies")) {
                    Task { await discussion.loadReplies(for: parent, host: viewModel, first: false) }
                }
                .buttonStyle(.abastevoText)
                .padding(.leading, 44)
            }
        }
        // The button only promises replies that are not on screen yet.
        if isExpanded || parent.replyCount > (preview == nil ? 0 : 1) {
            Button(isExpanded
                   ? String(localized: "android.forum_hide_replies")
                   : String(localized: "android.forum_replies_count", defaultValue: "Replies (\(parent.replyCount))")) {
                Task { await discussion.toggleReplies(for: parent, host: viewModel) }
            }
            .buttonStyle(.abastevoText)
            .padding(.leading, 44)
        }
    }

    private func replyRow(_ reply: ForumPublicComment, continues: Bool = false) -> some View {
        commentRow(reply, continues: continues).padding(.leading, 52)
    }

    private func commentIsVisible(_ comment: ForumPublicComment) -> Bool {
        let ref = ForumDiscussionModel.commentReference(comment.id)
        return !discussion.hidden.contains(ref) && !safety.isLocallyHidden(ref)
            && !discussion.submittedCommentIds.contains(comment.id.lowercased())
    }

    /// `continues` draws Android's line from the avatar to the next reply of the conversation.
    private func commentRow(_ comment: ForumPublicComment, continues: Bool = false) -> some View {
        let author = ForumAuthor(alias: comment.publicAlias)
        let portrait: CGFloat = comment.depth == 0 ? 40 : 32
        return HStack(alignment: .top, spacing: 12) {
            ForumAvatar(author: author, size: portrait)
            VStack(alignment: .leading, spacing: 4) {
                ForumAuthorLine(author: author, publishedAt: comment.createdAt)
                Text(comment.bodyText).font(.bodyMedium)
                HStack(spacing: 8) {
                    if comment.depth == 0 {
                        Button { discussion.replyingTo = comment } label: { ForumActionIcon(name: "chat_bubble_outline") }
                            .buttonStyle(.borderless)
                            .accessibilityLabel(String(localized: "android.forum_reply_button"))
                    }
                    reactionBar(to: .comment(comment.id), counts: comment.reactionCounts)
                    Spacer(minLength: 0)
                    if discussion.owns(comment) {
                        Button { editing = comment } label: { ForumActionIcon(name: "edit") }
                            .buttonStyle(.borderless)
                            .disabled(discussion.isWriting)
                            .accessibilityLabel(String(localized: "android.forum_edit_comment"))
                        Button { removing = comment } label: { ForumActionIcon(name: "delete_outline") }
                            .buttonStyle(.borderless)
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
                .padding(.leading, -12)
            }
        }
        .background(alignment: .topLeading) {
            if continues {
                Rectangle()
                    .fill(AbastevoTheme.cardBorder(scheme))
                    .frame(width: 2)
                    .frame(maxHeight: .infinity)
                    .padding(.top, portrait + 4)
                    .padding(.leading, portrait / 2 - 1)
                    .padding(.bottom, -8)
            }
        }
    }

    private func reactionBar(to target: ForumReactionTarget, counts base: ForumReactionCounts?, spread: Bool = false) -> some View {
        let counts = discussion.counts(for: target, base: base)
        return Group {
            reactionButton(.like, target: target, title: String(localized: "android.forum_like"),
                           symbol: "favorite", plain: "favorite_border", count: counts?.likes, base: base)
                .frame(maxWidth: spread ? .infinity : nil)
            reactionButton(.dislike, target: target, title: String(localized: "android.forum_dislike"),
                           symbol: "thumb_down", plain: "thumb_down_outlined", count: counts?.dislikes, base: base)
                .frame(maxWidth: spread ? .infinity : nil)
        }
    }

    private var likeColor: Color {
        scheme == .dark ? Color(red: 0.976, green: 0.094, blue: 0.502) : Color(red: 0.784, green: 0.063, blue: 0.373)
    }

    private func reactionButton(
        _ reaction: ForumReaction, target: ForumReactionTarget, title: String,
        symbol: String, plain: String, count: Int64?, base: ForumReactionCounts?
    ) -> some View {
        let selected = discussion.reaction(to: target) == reaction
        let selection: String
        if discussion.ownReactionsKnown {
            selection = selected ? String(localized: "android.forum_reaction_on")
                : String(localized: "android.forum_reaction_off")
        } else {
            selection = ""
        }
        let tint: Color? = selected ? (reaction == .like ? likeColor : AbastevoTheme.primary(scheme)) : nil
        return Button {
            Task { await discussion.react(reaction, target: target, base: base, host: viewModel) }
        } label: {
            ForumActionIcon(name: selected ? symbol : plain, count: count, tint: tint)
        }
        .buttonStyle(.borderless)
        .disabled(discussion.isWriting || discussion.isLoadingDetail)
        .accessibilityLabel(title)
        .accessibilityValue([selection, count.map { $0.formatted() } ?? ""].filter { !$0.isEmpty }.joined(separator: ", "))
    }
}

@MainActor
private struct ForumEditCommentSheet: View {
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

    var body: some View {
        NavigationStack {
            CardPage {
                TextField(
                    String(localized: "android.forum_comment_composer_hint"), text: $text,
                    prompt: Text(String(localized: "android.forum_comment_composer_hint")).foregroundStyle(AbastevoTheme.muted(scheme)), axis: .vertical
                )
                .lineLimit(3...8)
                if let notice = discussion.actionNotice {
                    Text(notice).foregroundStyle(.secondary)
                }
                if discussion.pendingNeedsReview {
                    Button(String(localized: "android.forum_retry")) {
                        Task {
                            await discussion.refreshAfterConflict(viewModel)
                            refreshedTarget = discussion.freshEditTarget(comment)
                            refreshed = true
                        }
                    }
                    .disabled(discussion.isLoadingDetail)
                }
                if refreshed {
                    if let latest = refreshedTarget {
                        PageSection(String(localized: "android.forum_updated_label")) {
                            Text(latest.bodyText)
                        }
                    } else {
                        Text(String(localized: "android.forum_post_not_found_hint")).foregroundStyle(.secondary)
                    }
                }
                let target = refreshed ? refreshedTarget : comment
                Button(String(localized: "android.forum_edit_save")) {
                    guard let target else { return }
                    Task {
                        if await discussion.edit(target, text: text, host: viewModel) { dismiss() }
                    }
                }
                .buttonStyle(.abastevoWideFilled)
                .disabled(target == nil || discussion.isWriting || discussion.pendingNeedsReview
                          || !PortableText.isValidComment(text))
            }
            .rootPageTitle(String(localized: "android.forum_edit_dialog_title"))
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button(String(localized: "android.action_cancel")) { dismiss() }
                }
            }
        }
    }
}

public struct ForumNewTopicSheetView: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel
    let categories: [ForumPublicCategory]
    @State private var categoryCode = ""
    @State private var title = ""
    @State private var bodyText = ""
    @State private var uf: String?
    @State private var municipality = ""
    @State private var fuel: ForumFuelProduct?
    @State private var alias = ""
    @State private var errorText: String?
    @State private var confirmsDiscard = false

    private var hasDraft: Bool {
        [title, bodyText, alias].contains { !$0.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty }
    }

    public var body: some View {
        NavigationStack {
            CardPage(spacing: 16) {
                if let errorText { PageNotice(text: errorText, isError: true) }
                VStack(spacing: 4) {
                    FormField(
                        String(localized: "android.forum_topic_title_label"), text: $title,
                        prompt: String(localized: "android.forum_topic_title_hint")
                    )
                    TextCounter(text: title, limit: CommunityWire.maxTopicTitleScalars)
                }
                ChipPicker(
                    title: String(localized: "android.forum_topic_category_label"),
                    values: categories.map(\.code), selection: $categoryCode
                ) { code in categories.first { $0.code == code }?.name ?? code }
                VStack(spacing: 4) {
                    FormField(
                        String(localized: "android.forum_topic_body_label"), text: $bodyText,
                        prompt: String(localized: "android.forum_topic_body_hint"), axis: .vertical
                    )
                    .lineLimit(5...15)
                    TextCounter(text: bodyText, limit: CommunityWire.maxTopicBodyScalars)
                }
                ForumRegionFields(uf: $uf, municipality: $municipality)
                ForumFuelChips(fuel: $fuel)
                FormField(
                    String(localized: "android.forum_topic_alias_label"), text: $alias,
                    prompt: String(localized: "android.forum_topic_alias_hint")
                )
                .textInputAutocapitalization(.words)
                Text(String(localized: "forum.moderation_notice"))
                    .font(.bodySmall)
                    .foregroundStyle(AbastevoTheme.muted(scheme))
                if viewModel.currentAccountIdOrNil == nil {
                    Text(String(localized: "forum.topic_draft"))
                        .font(.bodySmall)
                        .foregroundStyle(AbastevoTheme.muted(scheme))
                }
                Button(String(localized: "android.forum_topic_publish"), action: publish)
                    .buttonStyle(.abastevoWideFilled)
                    .disabled(categoryCode.isEmpty)
            }
            .onAppear {
                guard categoryCode.isEmpty else { return }
                categoryCode = categories.first?.code ?? ""
                uf = viewModel.selectedMunicipality?.state.rawValue
                municipality = viewModel.selectedMunicipality?.ibgeCode ?? ""
            }
            .rootPageTitle(String(localized: "android.forum_new_topic"))
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    PageBackButton { if hasDraft { confirmsDiscard = true } else { dismiss() } }
                }
            }
            .interactiveDismissDisabled(hasDraft)
            .discardDraftAlert(isPresented: $confirmsDiscard) { dismiss() }
        }
    }

    private func publish() {
        let code: Int?
        do {
            code = try ForumRegionRules.municipality(municipality)
        } catch {
            errorText = ForumFilterLabels.issue(.municipality)
            return
        }
        guard ForumRegionRules.issue(uf: uf, municipalityIbge: code) == nil else {
            errorText = ForumFilterLabels.issue(.municipality)
            return
        }
        switch viewModel.publishForumTopic(
            categoryCode: categoryCode, title: title, body: bodyText, uf: uf, municipalityIbge: code, fuel: fuel, alias: alias
        ) {
        case .success:
            dismiss()
        case .failure(let error):
            errorText = error.localizedDescription
        }
    }
}
