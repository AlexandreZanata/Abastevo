import AnpFuelCore
import SwiftUI

/// The celebration after a price arrived: the city goal, the coins and the visits of the month (Android `PriceSentScreen.kt`).
@MainActor
struct PriceSentView: View {
    @Environment(\.dynamicTypeSize) private var typeSize
    @Environment(\.colorScheme) private var scheme
    /// On a phone lying on its side pinned buttons would leave no room for the text.
    private static let pinnedFrom: CGFloat = 400
    let sent: PriceSent
    let goToNext: () -> Void
    let done: () -> Void
    let join: () -> Void

    private var summary: PriceSentSummary { sent.summary }

    var body: some View {
        GeometryReader { proxy in
            let isPinned = proxy.size.height >= Self.pinnedFrom && !typeSize.isAccessibilitySize
            ScrollView {
                VStack(spacing: 0) {
                    picture
                    Text(CoinsText.heading(summary.goal))
                        .font(.display(25))
                        .padding(.top, 18)
                        .accessibilityAddTraits(.isHeader)
                    if let line = CoinsText.stationLine(sent) {
                        Text(line).font(.text(15)).foregroundStyle(AbastevoTheme.muted(scheme)).padding(.top, 6)
                    }
                    rows.padding(.top, 16)
                    if !isPinned { actions.padding(.top, 16) }
                }
                .multilineTextAlignment(.center)
                .frame(maxWidth: .infinity)
                .padding(.horizontal, 16)
                .padding(.top, 22)
                .padding(.bottom, 12)
            }
            .safeAreaInset(edge: .bottom, spacing: 0) {
                if isPinned {
                    actions
                        .padding(.horizontal, 16)
                        .padding(.vertical, 12)
                        .background(AbastevoTheme.screenBackground(scheme))
                }
            }
        }
        .foregroundStyle(AbastevoTheme.primary(scheme))
        .abastevoScreen()
        .rootPageTitle(String(localized: "android.coins_sent_title"))
        .toolbar {
            ToolbarItem(placement: .cancellationAction) {
                Button(action: done) { AbIcon("close").frame(minWidth: 32, minHeight: 44).contentShape(Rectangle()) }
                    .tint(.white)
                    .accessibilityLabel(String(localized: "android.feed_close"))
            }
        }
        .preference(key: HidesTabBar.self, value: true)
        .onFirstAppear {
            IosHaptics.success()
            AppNotice.announce(CoinsText.heading(summary.goal))
        }
    }

    @ViewBuilder
    private var picture: some View {
        if let goal = summary.goal {
            CityGoalRing(goal: goal.goal)
        } else if case .none = summary.coins {
            CoinsBadge(icon: "check", size: 132)
        } else {
            CoinImage(size: 132)
        }
    }

    private var rows: some View {
        CoinsCard {
            coinsRow
            if let visits = summary.visits {
                RowDivider()
                HStack(spacing: 12) {
                    CoinsBadge(icon: "emoji_events", size: 46)
                    CoinsRowTexts(title: CoinsText.visits(visits.visits, in: visits.month), detail: CoinsText.detail(visits), font: .coinsAmount)
                }
                .padding(14)
                .accessibilityElement(children: .combine)
            }
        }
    }

    @ViewBuilder
    private var coinsRow: some View {
        let text = CoinsText.sent(summary.coins)
        let isInvitation = summary.coins == .none(.notJoined)
        let row = HStack(spacing: 12) {
            SentCoinsBadge(coins: summary.coins, size: 46)
            CoinsRowTexts(title: text.title, detail: text.detail, font: .coinsAmount)
            if isInvitation { CoinsChevron() }
        }
        .padding(14)
        .accessibilityElement(children: .combine)
        if isInvitation {
            Button(action: join) { row.contentShape(Rectangle()) }.buttonStyle(.plain)
        } else {
            row
        }
    }

    private var actions: some View {
        VStack(spacing: 10) {
            if summary.next != nil {
                let title = typeSize.stacksCoins ? String(localized: "android.coins_next_go") : String(localized: "android.coins_next_mission_go")
                Button(action: goToNext) { IconLabel(title: title, icon: "navigation") }
                    .buttonStyle(.abastevoWideFilled)
                    .accessibilityIdentifier("coins.sent.next")
            }
            Button(String(localized: "android.coins_done"), action: done)
                .buttonStyle(AbastevoButtonStyle(kind: summary.next == nil ? .filled : .outlined, wide: true))
                .accessibilityIdentifier("coins.sent.done")
        }
    }
}

/// The coin only where coins may still come.
struct SentCoinsBadge: View {
    let coins: SentCoins
    let size: CGFloat

    var body: some View {
        if case .none = coins { CoinsBadge(icon: "local_gas_station", size: size) } else { CoinImage(size: size) }
    }
}

/// Stations with a price over the weekly goal. Read as one phrase; the drawing adds nothing.
private struct CityGoalRing: View {
    private static let side: CGFloat = 186
    private static let line: CGFloat = 17
    @Environment(\.colorScheme) private var scheme
    let goal: CityGoal

    var body: some View {
        ZStack {
            Circle().stroke(AbastevoTheme.divider(scheme), lineWidth: Self.line)
            Circle()
                .trim(from: 0, to: goal.fraction)
                .stroke(AbastevoTheme.accent(scheme), style: StrokeStyle(lineWidth: Self.line, lineCap: .round))
                .rotationEffect(.degrees(-90))
                .opacity(goal.fraction > 0 ? 1 : 0)
        }
        .padding(Self.line / 2)
        .frame(width: Self.side, height: Self.side)
        .overlay {
            VStack(spacing: 0) {
                Text(goal.stationsWithPrice.formatted()).font(.display(58)).lineLimit(1).minimumScaleFactor(0.5)
                Text(CoinsText.ring(goal)).font(.text(16)).foregroundStyle(AbastevoTheme.muted(scheme))
            }
            .multilineTextAlignment(.center)
            .padding(.horizontal, 34)
            // The letters live inside a fixed drawing, so they stop growing with it.
            .dynamicTypeSize(...DynamicTypeSize.xxxLarge)
        }
        .accessibilityElement(children: .combine)
    }
}

/// The answer that came after its screen was left: Comunidade tells it once.
@MainActor
struct LatePriceSentCover: ViewModifier {
    @ObservedObject var host: AppStateViewModel
    @State private var sent: PriceSent?
    @State private var isPresented = false

    func body(content: Content) -> some View {
        content
            .onChange(of: host.showsTabs && host.coins.late.ready != nil, initial: true) { _, isReady in
                guard isReady, let news = host.coins.late.ready else { return }
                sent = news
                host.coins.late.shown()
                host.coins.accountChanged()
                isPresented = true
            }
            .pageCover(isPresented: $isPresented) {
                if let sent {
                    NavigationStack {
                        PriceSentView(sent: sent, goToNext: { leave { host.coins.openMissions(at: sent.stationId) } }, done: { isPresented = false }) {
                            leave { host.activeSheet = .coinsJoin }
                        }
                    }
                }
            }
    }

    /// The next page opens once this one is gone.
    private func leave(_ next: @escaping () -> Void) {
        isPresented = false
        Task {
            try? await Task.sleep(for: .milliseconds(600))
            if host.showsTabs { next() }
        }
    }
}

extension AppStateViewModel {
    /// No page covers the tabs.
    var showsTabs: Bool { openPages.page(over: 0) == nil && selectedStation == nil && navigationDestination == nil }
}
