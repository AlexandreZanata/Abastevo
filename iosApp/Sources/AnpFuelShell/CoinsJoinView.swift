import AnpFuelCore
import SwiftUI

/// The wallet, or the invitation for who has none. One page, so that joining opens the wallet in the same place.
@MainActor
struct CoinsPage: View {
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var host: AppStateViewModel
    @State private var isJoining: Bool
    /// The wallet stays under an invitation that it opened itself.
    @State private var hasWallet: Bool

    init(host: AppStateViewModel, joins: Bool) {
        self.host = host
        _isJoining = State(initialValue: joins)
        _hasWallet = State(initialValue: !joins)
    }

    var body: some View {
        NavigationStack {
            if isJoining {
                CoinsJoinView(host: host, back: hasWallet ? { isJoining = false } : { dismiss() }) {
                    hasWallet = true
                    isJoining = false
                }
            } else {
                CoinsWalletScreen(host: host, back: { dismiss() }, join: { neverHadOne in
                    if neverHadOne { hasWallet = false }
                    isJoining = true
                })
            }
        }
        .lightsTab(.community)
    }
}

/// Explains Abastevo Coins and joins with one explicit command (Android `CoinsJoinScreen.kt`, BUC-COIN-01).
@MainActor
private struct CoinsJoinView: View {
    @ObservedObject var host: AppStateViewModel
    let back: () -> Void
    let joined: () -> Void
    @State private var model: CoinsJoinModel
    @State private var showsRules = false

    init(host: AppStateViewModel, back: @escaping () -> Void, joined: @escaping () -> Void) {
        self.host = host
        self.back = back
        self.joined = joined
        _model = State(initialValue: CoinsJoinModel(host.coins.services))
    }

    var body: some View {
        GeometryReader { proxy in
            // The actions sit at the bottom while everything fits and follow the text when it does not.
            ScrollView {
                VStack(spacing: 12) {
                    hero
                    earnings
                    conditions
                    CoinsTermsRow()
                    Spacer(minLength: 12)
                    actions
                }
                .padding(.horizontal, 16)
                .padding(.vertical, 12)
                .frame(minHeight: proxy.size.height)
            }
        }
        .abastevoScreen()
        .rootPageTitle(CoinsText.program)
        .toolbar { ToolbarItem(placement: .cancellationAction) { PageBackButton(action: back) } }
        .preference(key: HidesTabBar.self, value: true)
        .sheet(isPresented: $showsRules) { CoinsRulesSheet() }
        .inFront(host) { await model.returned() }
        .onChange(of: model.step) { _, step in
            switch step {
            case .signIn:
                model.signInOpened()
                host.activeSheet = .auth
            case .joined:
                IosHaptics.success()
                host.coins.accountChanged()
                joined()
            case .reading, .joining: break
            }
        }
    }

    private var hero: some View {
        BlackCoinCard {
            Text(String(localized: "android.coins_join_title")).font(.display(22)).accessibilityAddTraits(.isHeader)
            Text(String(format: String(localized: "android.coins_join_value"), CoinsPolicy.exchangeCoins, CoinsPolicy.exchangeDays))
                .font(.coinsSupport)
                .foregroundStyle(AbastevoTheme.chromeMuted)
        } below: {}
    }

    private var earnings: some View {
        CoinsCard {
            CoinsInfoRow(
                icon: "photo_camera", title: String(localized: "android.coins_join_photo"),
                detail: String(
                    format: String(localized: "android.coins_join_photo_hint"), CoinsPolicy.staleStationCoins, CoinsPolicy.stationStaleDays
                )
            )
            RowDivider()
            CoinsInfoRow(
                icon: "sell_outlined", title: String(localized: "android.coins_join_update"),
                detail: String(format: String(localized: "android.coins_join_update_hint"), CoinsPolicy.updatedPriceCoins)
            )
            RowDivider()
            CoinsInfoRow(
                icon: "check_circle", title: String(localized: "android.coins_join_confirm"),
                detail: String(format: String(localized: "android.coins_join_confirm_hint"), CoinsPolicy.confirmationCoins)
            )
        }
    }

    private var conditions: some View {
        let stations = CoinsPolicy.dayVisits
        return CoinsCard {
            CoinsInfoRow(
                icon: "near_me", title: String(localized: "android.coins_join_location"), detail: String(localized: "android.coins_join_location_hint")
            )
            RowDivider()
            CoinsInfoRow(
                icon: "schedule", title: String(localized: "android.coins_join_limits", defaultValue: "Up to \(stations) stations a day"),
                detail: String(format: String(localized: "android.coins_join_limits_hint"), CoinsPolicy.weekCoins)
            )
        }
    }

    private var actions: some View {
        VStack(spacing: 10) {
            if let error = model.error { CoinsNotice(text: CoinsText.failure(error)) }
            Button { Task { await model.participate() } } label: {
                CoinsBusyLabel(title: String(localized: "android.coins_join_action"), isBusy: model.isBusy)
            }
            .buttonStyle(.abastevoWideFilled)
            .disabled(model.isBusy)
            .accessibilityIdentifier("coins.join")
            Button { showsRules = true } label: { Text(String(localized: "android.coins_see_rules")) }
                .buttonStyle(.abastevoWideOutlined)
        }
        .onChange(of: model.error) { _, error in
            if let error { AppNotice.announce(CoinsText.failure(error)) }
        }
    }
}

/// The complete terms, on the site.
private struct CoinsTermsRow: View {
    @Environment(\.openURL) private var openURL

    var body: some View {
        CoinsEntryRow(icon: "description_outlined", title: String(localized: "android.coins_terms"), detail: String(localized: "android.coins_terms_hint")) {
            if let address = CoinsText.termsAddress { openURL(address) }
        }
    }
}

/// A summary of the terms named by `CoinsPolicy.termsVersion`: another text needs another version.
struct CoinsRulesSheet: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.openURL) private var openURL
    @Environment(\.colorScheme) private var scheme

    private var sections: [(title: String, text: String)] {
        [
            (String(localized: "android.coins_rules_worth_title"), String(localized: "android.coins_rules_worth")),
            (String(localized: "android.coins_rules_limits_title"), String(localized: "android.coins_rules_limits")),
            (String(localized: "android.coins_rules_location_title"), String(localized: "android.coins_rules_location")),
            (String(localized: "android.coins_rules_review_title"), String(localized: "android.coins_rules_review")),
            (String(localized: "android.coins_rules_exchange_title"), String(localized: "android.coins_rules_exchange")),
            (String(localized: "android.coins_rules_money_title"), String(localized: "android.coins_rules_money")),
            (String(localized: "android.coins_rules_account_title"), String(localized: "android.coins_rules_account")),
        ]
    }

    var body: some View {
        ContributionSheet(title: String(localized: "android.coins_rules_title")) {
            ForEach(sections, id: \.title) { section in
                VStack(alignment: .leading, spacing: 4) {
                    Text(section.title).font(.coinsRowTitle).accessibilityAddTraits(.isHeader)
                    Text(section.text).font(.coinsSupport).foregroundStyle(AbastevoTheme.muted(scheme))
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.bottom, 4)
            }
            Button(String(localized: "android.coins_rules_close")) { dismiss() }.buttonStyle(.abastevoWideFilled)
            Button(String(localized: "android.coins_terms")) {
                if let address = CoinsText.termsAddress { openURL(address) }
            }
            .buttonStyle(.abastevoWideOutlined)
        }
    }
}

// MARK: - In front

/// Runs each time a page is in front of the person: it opened, the page over it closed, or the app came back. A cover
/// leaves the page under it running, so `onAppear` alone misses the return.
private struct InFront: ViewModifier {
    @Environment(\.scenePhase) private var phase
    @Environment(\.pagePlace) private var place
    @ObservedObject var host: AppStateViewModel
    let run: @MainActor () async -> Void

    private var isInFront: Bool { phase == .active && host.openPages.page(over: place?.level ?? 0) == nil }

    func body(content: Content) -> some View {
        content.task(id: isInFront) { if isInFront { await run() } }
    }
}

extension View {
    func inFront(_ host: AppStateViewModel, run: @escaping @MainActor () async -> Void) -> some View {
        modifier(InFront(host: host, run: run))
    }
}
