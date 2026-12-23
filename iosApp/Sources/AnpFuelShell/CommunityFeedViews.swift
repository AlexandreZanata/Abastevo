import SwiftUI
import AnpFuelCore

/// The Community tab. B-BR-FOR-01: contributing a price comes first, the forum second, the feed last.
@MainActor
public struct CommunityRootView: View {
    /// A change of any of these starts the reads again.
    private struct Reads: Equatable {
        let isOpen: Bool
        let place: CommunityPriceList.Place?
        let isOffline: Bool
        let fuel: FuelProduct
        let order: FeedSortOrder
    }

    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject private var prices: CommunityPricesModel
    @Environment(\.colorScheme) private var scheme
    @Environment(\.scenePhase) private var scenePhase
    @State private var showsRules = false
    /// Grows with each pull, so that the coins are read again.
    @State private var coinsAttempt = 0

    init(viewModel: AppStateViewModel) {
        self.viewModel = viewModel
        self.prices = viewModel.communityPrices
    }

    private var reads: Reads {
        let origin = viewModel.snapshot.apiEnvironment.origin
        return Reads(
            isOpen: scenePhase == .active,
            place: viewModel.selectedMunicipality.map { CommunityPriceList.Place(origin: origin, city: $0) },
            isOffline: viewModel.isOfflineSimulation, fuel: prices.list.fuel, order: prices.list.order
        )
    }

    private var order: Binding<FeedSortOrder> {
        Binding(get: { prices.list.order }, set: { prices.select($0) })
    }

    public var body: some View {
        NavigationStack(path: $viewModel.communityPath) {
            ScrollView {
                VStack(alignment: .leading, spacing: 12) {
                    entries
                    feedHeading
                    VStack(spacing: 8) {
                        CommunitySortMenu(order: order)
                        FuelSelectorMenu(selected: prices.list.fuel) { prices.select($0) }
                    }
                    CommunityPriceFeed(viewModel: viewModel, prices: prices)
                    rulesButton
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.horizontal, 16)
                .padding(.vertical, 12)
            }
            .abastevoScreen()
            .refreshable {
                coinsAttempt += 1
                await prices.refresh(viewModel)
            }
            .modifier(CommunityCoinsReads(host: viewModel, attempt: coinsAttempt))
            .modifier(LatePriceSentCover(host: viewModel))
            .task(id: reads) {
                if reads.isOpen { await prices.follow(viewModel) }
            }
            .alert(String(localized: "android.community_rules_title"), isPresented: $showsRules) {
                Button(String(localized: "android.feed_close"), role: .cancel) {}
            } message: {
                Text(rules)
            }
        }
    }

    /// The program changes the way into the tab only while the server offers it.
    @ViewBuilder
    private var entries: some View {
        if let tab = viewModel.coins.community.tab {
            CommunityCoinsSection(host: viewModel, tab: tab)
            CoinsEntryRow(
                icon: "forum_outlined", title: String(localized: "android.forum_card_title"),
                detail: String(localized: "android.forum_card_description"), hint: String(localized: "android.forum_card_cta")
            ) { viewModel.activeSheet = .forumFeed }
        } else {
            ContributePriceCard {
                IosHaptics.lightTap()
                viewModel.activeSheet = .capturePrice
            }
            if let paused = viewModel.coins.community.paused {
                PausedCoinsRow(holding: paused) { viewModel.activeSheet = .coinsWallet }
            }
            ForumEntryCard { viewModel.activeSheet = .forumFeed }
            Button { viewModel.activeSheet = .driverRanking } label: {
                IconLabel(title: String(localized: "android.drivers_ranking"), icon: "emoji_events")
            }
            .buttonStyle(.abastevoWideOutlined)
        }
    }

    private var rules: String {
        [
            String(localized: "android.community_rules_body"),
            String(localized: "android.community_moderation_body"),
            String(localized: "android.community_moderation_appeal"),
        ].joined(separator: "\n\n")
    }

    private var feedHeading: some View {
        HStack(spacing: 8) {
            VStack(alignment: .leading, spacing: 4) {
                Text(String(localized: "android.feed_prices_title"))
                    .font(.titleMediumBold)
                    .accessibilityAddTraits(.isHeader)
                Text(String(localized: "android.feed_standard_prices"))
                    .font(.bodySmall)
                    .foregroundStyle(AbastevoTheme.muted(scheme))
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            Button { Task { await prices.refresh(viewModel) } } label: {
                AbIcon("refresh").frame(minWidth: 48, minHeight: 48).contentShape(Rectangle())
            }
            .buttonStyle(DisabledAsAndroidStyle())
            .disabled(viewModel.selectedMunicipality == nil || isLoading)
            .accessibilityLabel(String(localized: "android.feed_refresh"))
        }
    }

    private var isLoading: Bool {
        viewModel.selectedMunicipality != nil && prices.list.isLoading
    }

    private var rulesButton: some View {
        Button { showsRules = true } label: {
            IconLabel(title: String(localized: "android.community_rules_title"), icon: "info", size: 18)
        }
        .buttonStyle(.abastevoWideText)
    }
}

/// Second entry of Community: the forum, on one white row.
private struct ForumEntryCard: View {
    @Environment(\.colorScheme) private var scheme
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            HStack(spacing: 12) {
                IconBadge(icon: "forum_outlined", size: 44)
                VStack(alignment: .leading, spacing: 2) {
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
}

/// Order of the prices, in a native menu behind Android's selector field.
private struct CommunitySortMenu: View {
    @Environment(\.colorScheme) private var scheme
    @Binding var order: FeedSortOrder

    var body: some View {
        Menu {
            Picker(String(localized: "community.sort_order"), selection: $order) {
                ForEach(FeedSortOrder.allCases) { option in
                    Text(Self.title(option)).tag(option)
                }
            }
        } label: {
            SelectorCard(title: Self.title(order)) {
                AbIcon(Self.icon(order), size: 20).foregroundStyle(AbastevoTheme.primary(scheme))
            }
        }
        .buttonStyle(.plain)
        .accessibilityLabel(String(localized: "community.sort_order"))
        .accessibilityValue(Self.title(order))
    }

    private static func title(_ order: FeedSortOrder) -> String {
        switch order {
        case .recent: return String(localized: "android.feed_recent")
        case .cheapest: return String(localized: "android.feed_cheapest")
        case .best: return String(localized: "android.feed_best")
        case .worst: return String(localized: "android.feed_worst")
        }
    }

    private static func icon(_ order: FeedSortOrder) -> String {
        switch order {
        case .recent: return "schedule"
        case .cheapest: return "trending_down"
        case .best: return "star"
        case .worst: return "star_outline"
        }
    }
}

/// The prices of the city with every state around them: hints, new prices, failure, waiting and nothing yet.
private struct CommunityPriceFeed: View {
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var prices: CommunityPricesModel

    var body: some View {
        let list = prices.list
        let items = list.prices.map(\.observation)
        let layout = CommunityFeedLayout(
            hasCity: viewModel.selectedMunicipality != nil, itemCount: items.count,
            loading: list.isLoading, failed: list.hasFailed, stale: list.isStale(at: Date())
        )
        if layout.showsCachedHint {
            Text(String(localized: "android.feed_cached_hint"))
                .font(.bodySmall)
                .foregroundStyle(AbastevoTheme.muted(scheme))
        }
        if list.isTrimmed { restart(String(localized: "android.feed_restart_list")) }
        if list.hasNewPrices { restart(String(localized: "android.feed_new_updates")) }
        if let failure = layout.failure { unavailable(failure) }
        if let placeholder = layout.placeholder { waiting(placeholder) }
        LongRows {
            ForEach(items) { observation in
                CommunityPriceCard(viewModel: viewModel, observation: observation)
            }
        }
        if !items.isEmpty, list.nextCursor != nil { loadMore }
    }

    private func restart(_ title: String) -> some View {
        Button(title) { Task { await prices.refresh(viewModel) } }.buttonStyle(.abastevoWideOutlined)
    }

    private func unavailable(_ failure: CommunityFeedLayout.Failure) -> some View {
        EmptyStateCard(
            icon: "cloud_off_outlined", message: String(localized: "android.feed_unavailable"),
            hint: failure == .savedPrices
                ? String(localized: "android.feed_cached_hint") : String(localized: "android.feed_unavailable_hint"),
            actionLabel: String(localized: "android.feed_retry")
        ) { Task { await prices.refresh(viewModel) } }
    }

    @ViewBuilder
    private func waiting(_ placeholder: CommunityFeedLayout.Placeholder) -> some View {
        switch placeholder {
        case .loading:
            SkeletonGroup {
                ForEach(0..<3, id: \.self) { _ in SkeletonCard(height: 190) }
            }
        case .chooseCity:
            EmptyStateCard(
                icon: "location_on_outlined", message: String(localized: "android.feed_choose_city"),
                hint: String(localized: "android.feed_no_city_hint"), actionLabel: String(localized: "android.feed_choose_city")
            ) { viewModel.activeSheet = .locationPicker }
        case .empty:
            EmptyStateCard(
                icon: "sell_outlined", message: String(localized: "android.feed_empty_title"),
                hint: String(localized: "android.feed_empty_hint"),
                actionLabel: String(localized: "android.community_action_contribute")
            ) { viewModel.activeSheet = .capturePrice }
        }
    }

    private var loadMore: some View {
        Button { Task { await prices.loadMore(viewModel) } } label: {
            if prices.list.isLoadingMore {
                ProgressView()
            } else {
                Text(String(localized: "android.feed_load_more"))
            }
        }
        .buttonStyle(.abastevoWideOutlined)
        .disabled(prices.list.isLoadingMore)
        .accessibilityLabel(String(localized: "android.feed_load_more"))
    }
}

/// One community price. The card opens its station; the row at the end votes, confirms or reports.
private struct CommunityPriceCard: View {
    @ObservedObject var viewModel: AppStateViewModel
    @Environment(\.colorScheme) private var scheme
    let observation: CommunityPriceObservation
    @State private var isOpening = false

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Button(action: openStation) {
                VStack(alignment: .leading, spacing: 12) {
                    place
                    RowDivider().opacity(0.5)
                    price
                    rating
                }
                .foregroundStyle(AbastevoTheme.primary(scheme))
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .disabled(isOpening)
            .accessibilityElement(children: .combine)
            .accessibilityAddTraits(.isButton)
            .accessibilityHint(String(localized: "android.feed_station_detail"))
            if let contribution = observation.contribution {
                CommunityPriceActionsRow(viewModel: viewModel, reference: contribution)
            } else {
                Text(String(localized: "android.community_action_unavailable"))
            }
        }
        .padding(16)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(AbastevoTheme.cardBackground(scheme))
        .abastevoCardOutline(AbastevoTheme.cardBorder(scheme))
    }

    private var place: some View {
        HStack(spacing: 10) {
            VStack(alignment: .leading, spacing: 0) {
                Text(observation.stationName).font(.titleSmallBold)
                Group {
                    if let legalName = observation.stationLegalName { Text(legalName) }
                    if let address = observation.stationAddress ?? knownStation?.address, !address.isEmpty { Text(address) }
                    Text(
                        String(localized: "android.feed_community_source") + " · "
                            + CommunityFeedText.observedAt(epochSeconds: observation.observedEpochSeconds)
                    )
                }
                .font(.bodySmall)
                .foregroundStyle(AbastevoTheme.muted(scheme))
            }
            .multilineTextAlignment(.leading)
            .frame(maxWidth: .infinity, alignment: .leading)
            if isOpening { ProgressView() } else { AbIcon("chevron_right", size: 20) }
        }
    }

    private var price: some View {
        HStack(spacing: 12) {
            FuelIcon(observation.product, size: 44)
            VStack(alignment: .leading, spacing: 0) {
                HStack(spacing: 6) {
                    Text(observation.product.localizedName).font(.bodyMedium)
                    ConfirmationBadge(count: Int64(observation.confirmations))
                }
                Text(CommunityFeedText.price(milli: observation.amountMilli))
                    .font(.headlineSmall)
                    .foregroundStyle(AbastevoTheme.fuelColor(observation.product, colorScheme: scheme))
                Text(observation.product.communityUnitLabel)
                    .font(.bodySmall)
                    .foregroundStyle(AbastevoTheme.muted(scheme))
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
    }

    @ViewBuilder
    private var rating: some View {
        if let average = observation.ratingsAverage, let count = observation.ratingsCount {
            HStack(spacing: 4) {
                AbIcon("star", size: 16)
                Text(String(format: String(localized: "android.feed_rating_value"), locale: Locale.current, average, Int64(count)))
                    .font(.bodySmall)
                    .foregroundStyle(AbastevoTheme.muted(scheme))
            }
        }
    }

    private var knownStation: StationRecord? {
        viewModel.stations.first { $0.id == observation.stationId }
    }

    /// The directory on the device holds only its first pages, so another station is read by its id.
    private func openStation() {
        if let station = knownStation {
            viewModel.selectedStation = station
            return
        }
        let id = observation.stationId
        let context = viewModel.officialQualityScope
        isOpening = true
        Task {
            defer { isOpening = false }
            let found = try? await viewModel.socialReadClient().fetchStationDossier(.canonical(id))
            guard context == viewModel.officialQualityScope, viewModel.selectedStation == nil else { return }
            if let station = found?.station {
                viewModel.selectedStation = station
            } else {
                viewModel.bannerMessage = String(localized: "alerts.station_unavailable")
            }
        }
    }
}
