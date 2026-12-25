import AnpFuelCore
import SwiftUI

/// Comunidade from the hero down to the guardian while the program is on (Android `CommunityCoinsSection.kt`).
@MainActor
struct CommunityCoinsSection: View {
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var host: AppStateViewModel
    let tab: CommunityCoinsTab

    private var coins: CoinsCenter { host.coins }
    private var today: CoinDay { coins.community.today }

    var body: some View {
        hero
        if !tab.board.rows.isEmpty { missions }
        if tab.board.hero != nil, let room { roomText(room) }
        CoinsTiles(tab: tab, openCoins: { coins.openCoins(tab.program) }, openRanking: { host.activeSheet = .driverRanking })
        if let guardian = tab.guardian {
            CoinsEntryRow(
                icon: "shield",
                title: String(format: String(localized: "android.coins_guardian_of"), StationText.display(guardian.stationName)),
                detail: CoinsText.guardianDays(guardian.days), isTonal: true, hint: String(localized: "android.coins_open_station")
            ) { coins.openStation(guardian.stationId) }
        }
    }

    @ViewBuilder
    private var hero: some View {
        if let mission = tab.board.hero {
            MissionHeroCard(
                mission: mission, coins: tab.board.coins, isNearest: tab.board.heroIsNearest, city: host.selectedMunicipality?.name, today: today
            ) {
                IosHaptics.lightTap()
                coins.informPrice(at: mission.stationId)
            }
            .disabled(coins.isOpening)
        } else if coins.community.isLoadingMissions {
            SkeletonGroup { SkeletonCard(height: 188) }
        } else {
            ContributePriceCard {
                IosHaptics.lightTap()
                host.activeSheet = .capturePrice
            }
        }
    }

    private var missions: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 8) {
                CoinsSectionTitle(text: String(localized: "android.coins_missions_title"))
                Button { coins.openMissions() } label: {
                    IconLabel(title: String(localized: "android.nav_map"), icon: "map_outlined", size: 16, spacing: 6)
                        .font(.titleSmall)
                        .foregroundStyle(AbastevoTheme.accent(scheme))
                        .padding(.horizontal, 12)
                        .frame(minHeight: 36)
                        .background(AbastevoTheme.cardBackground(scheme), in: RoundedRectangle(cornerRadius: 12, style: .continuous))
                        .overlay {
                            RoundedRectangle(cornerRadius: 12, style: .continuous).strokeBorder(AbastevoTheme.outline(scheme), lineWidth: 1)
                        }
                        // Smaller to see beside a title, whole to touch.
                        .frame(minHeight: 44)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(String(localized: "android.coins_missions_map"))
                .accessibilityIdentifier("coins.missions.map")
            }
            CoinsCard {
                ForEach(Array(tab.board.rows.enumerated()), id: \.element.id) { index, mission in
                    if index > 0 { RowDivider() }
                    MissionRow(mission: mission, coins: tab.board.coins, today: today) { coins.openMissions(at: mission.stationId) }
                }
            }
        }
        .padding(.top, 2)
    }

    private var room: String? {
        if let room = tab.room { return CoinsText.room(room) }
        if case .notJoined = tab.program { return String(localized: "android.coins_room_join") }
        return nil
    }

    private func roomText(_ text: String) -> some View {
        Text(text)
            .font(.coinsSupport)
            .foregroundStyle(AbastevoTheme.muted(scheme))
            .multilineTextAlignment(.center)
            .frame(maxWidth: .infinity)
    }
}

extension CoinsProgram {
    /// The balance to show; nil invites to join.
    var shownBalance: Int? { hasWallet ? holding?.balance : nil }
}

/// The nearest station that pays, with the main action of the tab.
struct MissionHeroCard: View {
    @Environment(\.dynamicTypeSize) private var typeSize
    /// The longest official names would push the actions away.
    static let nameLines = 4
    let mission: CommunityMission
    /// Nil when this person earns no more now.
    let coins: Int?
    let isNearest: Bool
    let city: String?
    let today: CoinDay
    let contribute: () -> Void

    private var label: String {
        if isNearest { return String(localized: "android.coins_mission_nearest") }
        guard let city else { return String(localized: "android.coins_missions_title") }
        return String(format: String(localized: "android.coins_mission_in_city"), StationText.display(city))
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack(alignment: .top, spacing: 12) {
                texts
                if let coins, !typeSize.stacksCoins {
                    VStack(spacing: 2) {
                        CoinImage(size: 78)
                        Text("+" + coins.formatted()).font(.coinsNumber).lineLimit(1)
                    }
                    .accessibilityElement(children: .ignore)
                    .accessibilityLabel(CoinsText.worth(coins))
                }
            }
            if let coins, typeSize.stacksCoins { WorthBelow(coins: coins) }
            Button(action: contribute) { IconLabel(title: String(localized: "android.community_hero_cta"), icon: "photo_camera") }
                .buttonStyle(.heroAction)
                .accessibilityIdentifier("coins.hero.contribute")
        }
        .padding(14)
        .heroSurface(.contribute)
    }

    private var texts: some View {
        VStack(alignment: .leading, spacing: 0) {
            Text(label).font(.titleSmallBold).foregroundStyle(HeroLook.contribute.accent)
            Text(CoinsText.station(mission))
                .font(.headlineSmall)
                .lineLimit(Self.nameLines)
                .padding(.vertical, 2)
                .accessibilityAddTraits(.isHeader)
            Group {
                if isNearest, let distance = CoinsText.distance(mission) {
                    Text(CoinsText.sentence(String(format: String(localized: "android.coins_distance_from_here"), distance)))
                }
                Text(CoinsText.sentence(CoinsText.age(mission, today)))
            }
            .font(.coinsSupport)
            .foregroundStyle(HeroText.subtitle)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding([.top, .leading], 2)
    }
}

/// Large text: the coin goes below, so that the name keeps the whole width.
struct WorthBelow: View {
    let coins: Int

    var body: some View {
        HStack(spacing: 8) {
            CoinImage(size: 48)
            Text("+" + coins.formatted()).font(.coinsNumber).lineLimit(1)
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(CoinsText.worth(coins))
    }
}

/// One station that needs a price, with its coins while the person can earn them; opens it on the missions map.
struct MissionRow: View {
    let mission: CommunityMission
    let coins: Int?
    let today: CoinDay
    let open: () -> Void

    var body: some View {
        Button(action: open) {
            HStack(spacing: 12) {
                CoinsRowTexts(title: CoinsText.station(mission), detail: CoinsText.line(mission, today))
                if let coins { CoinAmount(worth: coins) }
                CoinsChevron(isMuted: true)
            }
            .padding(.horizontal, 14)
            .padding(.vertical, 10)
            .frame(minHeight: 48)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(.isButton)
        .accessibilityHint(String(localized: "android.coins_missions_map"))
    }
}

/// Coins and the place in the city, side by side; one below the other with large text.
private struct CoinsTiles: View {
    @Environment(\.dynamicTypeSize) private var typeSize
    let tab: CommunityCoinsTab
    let openCoins: () -> Void
    let openRanking: () -> Void

    var body: some View {
        if typeSize.stacksCoins {
            coins
            ranking
        } else {
            HStack(alignment: .top, spacing: 12) {
                coins
                ranking
            }
            .fixedSize(horizontal: false, vertical: true)
        }
    }

    private var coins: some View {
        let balance = tab.program.shownBalance
        let price = tab.exchange?.offer.coins ?? CoinsPolicy.exchangeCoins
        let detail: String
        if balance == nil {
            detail = String(format: String(localized: "android.coins_tile_join_hint"), price)
        } else if tab.exchange?.isPossible == true {
            detail = String(localized: "android.coins_can_exchange")
        } else {
            detail = String(format: String(localized: "android.coins_premium_with"), price)
        }
        return CoinsTile(
            title: balance.map(CoinsText.balance) ?? String(localized: "android.coins_tile_join"), detail: detail,
            fraction: balance.map { tab.exchange?.fraction ?? Double($0) / Double(max(1, price)) }, action: openCoins
        ) { CoinImage(size: 40) }
        .accessibilityIdentifier("coins.tile")
    }

    private var ranking: some View {
        let visits = tab.standing?.inCity.visits ?? 0
        let detail = tab.standing.flatMap { visits > 0 ? CoinsText.visits(visits, in: $0.month) : nil }
        return CoinsTile(
            title: tab.standing?.inCity.place.map(CoinsText.place) ?? String(localized: "android.coins_ranking_tile"),
            detail: detail ?? String(localized: "android.coins_ranking_tile_hint"), action: openRanking
        ) { CoinsBadge(icon: "emoji_events") }
        .accessibilityIdentifier("coins.ranking")
    }
}

private struct CoinsTile<Mark: View>: View {
    @Environment(\.colorScheme) private var scheme
    let title: String
    let detail: String
    var fraction: Double?
    let action: () -> Void
    @ViewBuilder let mark: () -> Mark

    var body: some View {
        Button(action: action) {
            VStack(alignment: .leading, spacing: 0) {
                mark()
                Text(title).font(.coinsNumber).padding(.top, 7)
                Text(detail).font(.coinsSupport).foregroundStyle(AbastevoTheme.muted(scheme))
                if let fraction { CoinsProgressBar(fraction: fraction).padding(.top, 8) }
                Spacer(minLength: 0)
            }
            .multilineTextAlignment(.leading)
            .foregroundStyle(AbastevoTheme.primary(scheme))
            .padding(.horizontal, 14)
            .padding(.vertical, 12)
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
            .background(AbastevoTheme.cardBackground(scheme))
            .abastevoCardOutline(AbastevoTheme.cardBorder(scheme))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(.isButton)
    }
}

/// The way to the wallet while the program is off (B-BR-COIN-19), only for who has one.
struct PausedCoinsRow: View {
    let holding: CoinsHolding
    let open: () -> Void

    var body: some View {
        Button(action: open) {
            CoinsCard {
                HStack(spacing: 12) {
                    CoinsRowTexts(title: CoinsText.program, detail: CoinsText.balance(holding.balance))
                    CoinsChevron(isMuted: true)
                }
                .padding(.horizontal, 14)
                .padding(.vertical, 10)
                .frame(minHeight: 48)
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(.isButton)
        .accessibilityIdentifier("coins.paused")
    }
}

/// Reads the program while Comunidade is in front, and opens there what waited for the tab. A new account, city, server
/// or permission reads again.
@MainActor
struct CommunityCoinsReads: ViewModifier {
    private struct Key: Equatable {
        let isOpen: Bool
        let account: String?
        let city: String?
        let environment: ApiEnvironment
        let isOffline: Bool
        let canRead: Bool
        let attempt: Int
    }

    @Environment(\.scenePhase) private var phase
    @ObservedObject var host: AppStateViewModel
    let attempt: Int

    private var isInFront: Bool {
        phase == .active && host.openPages.page(over: 0) == nil && host.selectedStation == nil && host.navigationDestination == nil
    }

    private var key: Key {
        Key(
            isOpen: isInFront, account: host.currentAccountIdOrNil, city: host.selectedMunicipality?.ibgeCode,
            environment: host.snapshot.apiEnvironment, isOffline: host.isOfflineSimulation, canRead: host.coins.location.canRead,
            attempt: attempt
        )
    }

    func body(content: Content) -> some View {
        content
            .task(id: key) { if isInFront { await host.coins.community.read() } }
            .task(id: isInFront && host.coins.opensNextMission) {
                guard isInFront, host.coins.opensNextMission else { return }
                // The page of the price is still sliding away, and nothing can open over it.
                try? await Task.sleep(for: .milliseconds(600))
                if !Task.isCancelled { host.coins.openWaitingMission() }
            }
    }
}
