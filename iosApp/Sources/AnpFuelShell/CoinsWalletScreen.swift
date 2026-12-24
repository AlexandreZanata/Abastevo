import AnpFuelCore
import SwiftUI
#if canImport(UIKit)
import UIKit
#endif

/// Balance, exchange, limits and movements (Android `CoinsWalletScreen.kt`). While the program is off it only shows them.
@MainActor
struct CoinsWalletScreen: View {
    @ObservedObject var host: AppStateViewModel
    let back: () -> Void
    /// Opens the invitation; true when there is no wallet to come back to.
    let join: (_ neverHadOne: Bool) -> Void
    @State private var model: CoinsWalletModel
    @State private var showsRules = false

    init(host: AppStateViewModel, back: @escaping () -> Void, join: @escaping (_ neverHadOne: Bool) -> Void) {
        self.host = host
        self.back = back
        self.join = join
        _model = State(initialValue: CoinsWalletModel(host.coins.services) { [weak host] in host?.premiumStore.foregrounded() })
    }

    var body: some View {
        CardPage {
            switch model.content {
            case .loading, .invite: skeleton
            case .signedOut:
                EmptyStateCard(
                    icon: "account_circle_outlined", message: String(localized: "android.coins_sign_in_needed"),
                    actionLabel: String(localized: "android.profile_action_sign_in")
                ) { host.activeSheet = .auth }
            case .failed(let failure):
                EmptyStateCard(
                    icon: "cloud_off_outlined", message: CoinsText.failure(failure), actionLabel: String(localized: "android.action_retry")
                ) { reload() }
            case .wallet(let wallet): CoinsWalletContent(host: host, model: model, wallet: wallet, join: { join(false) }, showsRules: $showsRules)
            }
        }
        .abastevoScreen()
        .rootPageTitle(CoinsText.program)
        .toolbar {
            ToolbarItem(placement: .cancellationAction) { PageBackButton(action: back) }
            ToolbarItem(placement: .primaryAction) { CoinsInfoButton { showsRules = true } }
        }
        .sheet(isPresented: $showsRules) { CoinsRulesSheet() }
        .privacySensitive()
        .refreshable { await model.load() }
        .inFront(host) { await model.load() }
        .onChange(of: model.content) { _, content in
            host.coins.accountChanged()
            if case .invite(let left) = content { left ? back() : join(true) }
        }
        .onChange(of: model.message) { _, message in
            guard let message else { return }
            host.bannerMessage = CoinsText.message(message)
            model.message = nil
        }
    }

    private func reload() { Task { await model.load() } }

    private var skeleton: some View {
        SkeletonGroup {
            SkeletonCard(height: 151)
            SkeletonCard(height: 146)
            SkeletonCard(height: 64)
            SkeletonCard(height: 240)
        }
    }
}

/// The rules, from the bar of a page.
struct CoinsInfoButton: View {
    let action: () -> Void

    var body: some View {
        Button(action: action) { AbIcon("info_outlined").frame(minWidth: 44, minHeight: 44).contentShape(Rectangle()) }
            .tint(.white)
            .accessibilityLabel(String(localized: "android.coins_see_rules"))
    }
}

@MainActor
private struct CoinsWalletContent: View {
    @Environment(\.openURL) private var openURL
    @ObservedObject var host: AppStateViewModel
    let model: CoinsWalletModel
    let wallet: OpenCoinsWallet
    let join: () -> Void
    @Binding var showsRules: Bool
    @State private var asksToLeave = false

    var body: some View {
        if let at = wallet.lastKnownAt { stale(at) }
        CoinsBalanceCard(balance: wallet.balance, pending: wallet.pendingCoins)
        notice
        if let card = wallet.exchange {
            CoinsExchangeCard(card: card, wallet: wallet, isBusy: model.isBusy, contribute: { host.activeSheet = .capturePrice }) {
                Task { await model.exchange() }
            }
        }
        if wallet.joined, !wallet.isPaused, let limits = wallet.details?.limits, let stations = wallet.stationsToday {
            CoinsLimitsCard(limits: limits, stationsToday: stations)
        }
        if wallet.details != nil || !wallet.movements.isEmpty { movements }
        if model.hasMore {
            Button(String(localized: "android.coins_movements_more")) { Task { await model.loadMore() } }.disabled(model.isLoadingMore)
        }
        if wallet.joined, !wallet.isPaused, let membership = wallet.details?.membership { guardianSwitch(membership) }
        Button(String(localized: "android.coins_see_rules")) { showsRules = true }
        if wallet.joined, wallet.lastKnownAt == nil {
            Button(String(localized: "android.coins_leave")) { asksToLeave = true }
                .disabled(model.isBusy)
                .alert(String(localized: "android.coins_leave_title"), isPresented: $asksToLeave) {
                    Button(String(localized: "android.coins_leave_confirm"), role: .destructive) { Task { await model.leave() } }
                    Button(String(localized: "android.action_cancel"), role: .cancel) {}
                } message: {
                    Text(String(localized: "android.coins_leave_body"))
                }
        }
    }

    private func stale(_ at: Date) -> some View {
        let text = wallet.staleBecause == .offline ? String(localized: "android.coins_stale_offline") : String(localized: "android.coins_stale")
        return CoinsNotice(text: String(format: text, CoinsText.readTime(at))) {
            Button(String(localized: "android.action_retry")) { Task { await model.load() } }
        }
    }

    @ViewBuilder
    private var notice: some View {
        if wallet.isPaused {
            // Without the wallet of today there is no exchange card to say it.
            if wallet.exchange == nil { CoinsNotice(text: String(localized: "android.coins_error_off")) }
        } else if !wallet.joined {
            CoinsCard {
                VStack(alignment: .leading, spacing: 12) {
                    CoinsRowTexts(title: String(localized: "android.coins_left_title"), detail: String(localized: "android.coins_left_hint"))
                    // One main action: the exchange while it is possible, otherwise the way back.
                    Button(String(localized: "android.coins_join_action"), action: join)
                        .buttonStyle(AbastevoButtonStyle(kind: wallet.canExchange ? .outlined : .filled, wide: true))
                }
                .padding(14)
            }
        } else if !model.hasPreciseLocation {
            CoinsNotice(text: String(localized: "android.coins_location_needed")) {
                Button(
                    model.changesLocationInSettings
                        ? String(localized: "android.capture_open_location_settings") : String(localized: "android.coins_location_allow")
                ) { allowLocation() }
            }
        }
    }

    private var movements: some View {
        VStack(alignment: .leading, spacing: 12) {
            CoinsSectionTitle(text: String(localized: "android.coins_movements"))
            if wallet.movements.isEmpty {
                EmptyStateCard(
                    icon: "photo_camera", message: String(localized: "android.coins_movements_empty"),
                    hint: String(localized: "android.coins_movements_empty_hint")
                )
            } else {
                CoinsCard {
                    ForEach(Array(wallet.movements.enumerated()), id: \.element.id) { index, movement in
                        if index > 0 { RowDivider() }
                        CoinsMovementRow(movement: movement, today: model.today, now: model.readAt)
                    }
                }
            }
        }
        .padding(.top, 3)
    }

    private func guardianSwitch(_ membership: CoinsMembership) -> some View {
        CoinsCard {
            Toggle(isOn: Binding(get: { membership.showGuardian }, set: { show in Task { await model.showGuardian(show) } })) {
                CoinsRowTexts(title: String(localized: "android.coins_guardian_switch"), detail: String(localized: "android.coins_guardian_switch_hint"))
            }
            .padding(14)
        }
        .disabled(model.isBusy || wallet.lastKnownAt != nil)
    }

    /// The system asks only once; after that the person changes the answer in its settings. The answer itself never
    /// leaves the app.
    private func allowLocation() {
        guard !model.changesLocationInSettings else {
            if let settings = URL(string: UIApplication.openSettingsURLString) { openURL(settings) }
            return
        }
        Task {
            await host.coins.location.ask()
            await model.load()
        }
    }
}

// MARK: - Cards

private struct CoinsBalanceCard: View {
    let balance: Int
    let pending: Int

    var body: some View {
        BlackCoinCard {
            VStack(alignment: .leading, spacing: 0) {
                Text(String(localized: "android.coins_balance_label")).font(.coinsSupport).foregroundStyle(AbastevoTheme.chromeMuted)
                Text(balance.formatted()).font(.display(48)).lineLimit(1).minimumScaleFactor(0.5)
            }
            .accessibilityElement(children: .combine)
        } below: {
            if pending > 0 {
                HStack(spacing: 8) {
                    AbIcon("schedule", size: 18).foregroundStyle(AbastevoTheme.coinsPendingOnBlack)
                    Text(waiting).font(.coinsSupport)
                }
                .accessibilityElement(children: .combine)
            }
        }
    }

    /// "+20 a liberar em até 48 h" with the amount standing out.
    private var waiting: AttributedString {
        let amount = "+" + pending.formatted()
        var text = AttributedString(String(format: String(localized: "android.coins_pending"), amount))
        if let range = text.range(of: amount) { text[range].font = .text(14, bold: true) }
        return text
    }
}

private struct CoinsExchangeCard: View {
    @Environment(\.colorScheme) private var scheme
    let card: ExchangeCard
    let wallet: OpenCoinsWallet
    let isBusy: Bool
    let contribute: () -> Void
    let exchange: () -> Void
    @State private var asks = false

    var body: some View {
        CoinsCard {
            VStack(alignment: .leading, spacing: 12) {
                HStack(spacing: 12) {
                    Image(decorative: "ic_premium_crown_3d").resizable().scaledToFit().frame(width: 42, height: 42)
                    CoinsRowTexts(title: CoinsText.premiumDays(card.offer.premiumDays), detail: CoinsText.offer(card), font: .titleMediumBold)
                }
                .accessibilityElement(children: .combine)
                CoinsProgressBar(fraction: card.fraction)
                ForEach(CoinsText.steps(card), id: \.self) { step in
                    Text(step).font(.coinsSupport).foregroundStyle(AbastevoTheme.muted(scheme))
                }
                if let until = wallet.details?.premiumUntil {
                    Text(String(format: String(localized: "android.coins_premium_until"), CoinsText.date(until))).font(.coinsSupport)
                }
                action
            }
            .padding(14)
        }
    }

    @ViewBuilder
    private var action: some View {
        if card.isPossible {
            // Coins are spent only over fresh numbers; the reason stays as long as the button is off.
            if let failure = wallet.staleBecause { Text(CoinsText.failure(failure)).font(.coinsSupport) }
            Button { asks = true } label: {
                CoinsBusyLabel(title: String(format: String(localized: "android.coins_exchange"), card.offer.coins), isBusy: isBusy)
            }
            .buttonStyle(.abastevoWideFilled)
            .disabled(isBusy || !wallet.canExchange)
            .accessibilityIdentifier("coins.exchange")
            .alert(String(format: String(localized: "android.coins_exchange_title"), card.offer.coins), isPresented: $asks) {
                Button(String(localized: "android.coins_exchange_confirm"), action: exchange)
                Button(String(localized: "android.action_cancel"), role: .cancel) {}
            } message: {
                Text(CoinsText.exchangeQuestion(card))
            }
        } else if wallet.joined, !wallet.isPaused {
            Button(action: contribute) { IconLabel(title: String(localized: "android.coins_inform_price"), icon: "photo_camera") }
                .buttonStyle(.abastevoWideFilled)
        }
    }
}

private struct CoinsLimitsCard: View {
    @Environment(\.dynamicTypeSize) private var typeSize
    @Environment(\.colorScheme) private var scheme
    let limits: CoinsLimits
    let stationsToday: Int

    var body: some View {
        CoinsCard {
            if typeSize.stacksCoins {
                today
                RowDivider()
                week
            } else {
                HStack(spacing: 0) {
                    today
                    Rectangle().fill(AbastevoTheme.divider(scheme)).frame(width: 1)
                    week
                }
                .fixedSize(horizontal: false, vertical: true)
            }
        }
    }

    private var today: some View {
        cell(String(localized: "android.coins_today"), String(format: String(localized: "android.coins_day_use"), stationsToday, limits.dayLimit))
    }

    private var week: some View {
        cell(
            String(localized: "android.coins_this_week"),
            String(format: String(localized: "android.coins_week_use"), limits.weekCoins, limits.weekLimit)
        )
    }

    private func cell(_ title: String, _ value: String) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            Text(title).font(.coinsSupport).foregroundStyle(AbastevoTheme.muted(scheme))
            Text(value).font(.coinsRowTitle)
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 11)
        .frame(maxWidth: .infinity, alignment: .leading)
        .accessibilityElement(children: .combine)
    }
}

/// One visit or one change of the balance.
private struct CoinsMovementRow: View {
    @Environment(\.colorScheme) private var scheme
    let movement: CoinsMovement
    let today: CoinDay
    let now: Date

    var body: some View {
        HStack(spacing: 12) {
            CoinsRowTexts(title: title, detail: detail)
            amount
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 10)
        .frame(minHeight: 48)
        .accessibilityElement(children: .combine)
    }

    private var title: String {
        switch movement.kind {
        case .visit(let visit): return visit.stationName.map { StationText.display($0) } ?? String(localized: "android.coins_station_unnamed")
        case .earlierVisit: return String(localized: "android.coins_station_unnamed")
        case .exchanged: return String(localized: "android.coins_row_exchange")
        case .takenBack: return String(localized: "android.coins_row_taken_back")
        case .other: return String(localized: "android.coins_row_other")
        }
    }

    private var detail: String {
        let day = CoinsText.day(movement.at, today)
        guard case .visit(let visit) = movement.kind else { return day }
        return day + " · " + CoinsText.story(CoinVisitStory(visit, at: now))
    }

    @ViewBuilder
    private var amount: some View {
        switch movement.kind {
        case .visit(let visit): story(CoinVisitStory(visit, at: now))
        case .earlierVisit(let coins), .takenBack(let coins), .other(let coins), .exchanged(let coins, _): signed(coins)
        }
    }

    @ViewBuilder
    private func story(_ story: CoinVisitStory) -> some View {
        switch story {
        case .earned(let coins, let credited, _, _, _):
            if credited {
                signed(coins)
            } else {
                CoinAmount(text: "+" + coins.formatted(), description: CoinsText.pending(coins)) { AbIcon("schedule", size: 18) }
                    .foregroundStyle(AbastevoTheme.coinsPending(scheme))
            }
        // The row already says that the prices are being checked.
        case .checking: AbIcon("schedule", size: 18).foregroundStyle(AbastevoTheme.coinsPending(scheme)).accessibilityHidden(true)
        case .noCoins:
            CoinAmount(text: "0", description: CoinsText.balance(0)) { EmptyView() }.foregroundStyle(AbastevoTheme.muted(scheme))
        case .unknown: EmptyView()
        }
    }

    private func signed(_ coins: Int) -> some View {
        let amount = abs(coins)
        // U+2212: the minus sign has the width of the plus.
        return CoinAmount(
            text: (coins >= 0 ? "+" : "\u{2212}") + amount.formatted(), description: coins >= 0 ? CoinsText.gained(amount) : CoinsText.spent(amount)
        ) { CoinImage(size: 20) }
    }
}
