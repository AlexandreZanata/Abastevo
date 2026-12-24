import AnpFuelCore
import SwiftUI

/// B-BR-COIN-23: the drivers of the month by visits, with a podium (Android `MonthlyRanking.kt`). It takes the place of
/// the ranking of all contributions while the program is on.
@MainActor
struct MonthlyRankingContent: View {
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var host: AppStateViewModel
    /// Nil until the answer comes, and after a failure.
    let board: RankingBoard?
    let isLoading: Bool
    let retry: () -> Void

    var body: some View {
        if isLoading {
            ProgressView().padding(24).frame(maxWidth: .infinity)
        } else if let board {
            Podium(host: host, drivers: board.podium)
            if board.isEmpty {
                Text(String(localized: "android.coins_ranking_empty"))
                    .font(.coinsRowTitle)
                    .multilineTextAlignment(.center)
                    .frame(maxWidth: .infinity)
            }
            rows(of: board)
        } else {
            DriverFailureView(retry: retry)
        }
        HStack(alignment: .top, spacing: 8) {
            AbIcon("info_outlined", size: 18).accessibilityHidden(true)
            Text(String(localized: "android.coins_ranking_note")).font(.coinsSupport)
        }
        .foregroundStyle(AbastevoTheme.muted(scheme))
        .padding(.horizontal, 4)
        .padding(.vertical, 2)
        NavigationLink(String(localized: "android.drivers_mine")) { CommunityDriverProfileView(host: host, selected: nil) }
            .buttonStyle(.abastevoWideOutlined)
    }

    /// One card for the rows above the person, the outlined own row, and one card for the rest.
    @ViewBuilder
    private func rows(of board: RankingBoard) -> some View {
        let mine = board.rows.firstIndex(where: \.isOwn)
        let widest = (board.rows.map(\.entry.place) + [board.ownBelow?.place].compactMap { $0 }).max() ?? 0
        card(Array(board.rows[..<(mine ?? board.rows.endIndex)]), widest)
        if let own = mine.map({ board.rows[$0].entry }) {
            ownRow(place: own.place, visits: own.visits, widest)
        } else if let below = board.ownBelow {
            ownRow(place: below.place, visits: below.visits, widest)
        }
        if let mine { card(Array(board.rows[(mine + 1)...]), widest) }
    }

    @ViewBuilder
    private func card(_ rows: [RankingRow], _ widest: Int) -> some View {
        if !rows.isEmpty {
            CoinsCard {
                ForEach(rows) { row in
                    if row.id != rows.first?.id { RowDivider() }
                    let driver = row.entry.driver
                    NavigationLink {
                        CommunityDriverProfileView(host: host, selected: driver)
                    } label: {
                        PlaceRow(place: row.entry.place, widest: widest, name: driver.shownName, visits: row.entry.visits) {
                            DriverPortrait(driver: driver, environment: host.snapshot.apiEnvironment, side: PlaceRowSize.avatar)
                        }
                    }
                    .buttonStyle(.plain)
                }
            }
        }
    }

    private func ownRow(place: Int?, visits: Int, _ widest: Int) -> some View {
        NavigationLink {
            CommunityDriverProfileView(host: host, selected: nil)
        } label: {
            CoinsCard(ownRow: true) {
                PlaceRow(place: place, widest: widest, name: String(localized: "android.coins_you"), visits: visits) {
                    CoinsBadge(icon: "person", size: PlaceRowSize.avatar)
                }
            }
        }
        .buttonStyle(.plain)
        .accessibilityIdentifier("coins.ranking.own")
    }
}

private enum PlaceRowSize {
    static let avatar: CGFloat = 36
}

private struct PlaceRow<Avatar: View>: View {
    @Environment(\.dynamicTypeSize) private var typeSize
    @Environment(\.colorScheme) private var scheme
    let place: Int?
    /// The widest place of the list, so that the photos of 9 and 10 stand in one column.
    let widest: Int
    let name: String
    let visits: Int
    @ViewBuilder let avatar: () -> Avatar

    var body: some View {
        HStack(spacing: 12) {
            // Without a place there is nothing to say before the name.
            if let place {
                Text(widest.formatted()).hidden().accessibilityHidden(true).overlay { Text(place.formatted()) }
                    .font(.display(15, .bold).monospacedDigit())
                    .fixedSize()
            }
            avatar()
            if typeSize.stacksCoins {
                VStack(alignment: .leading, spacing: 0) {
                    DriverRowName(name: name)
                    count
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            } else {
                DriverRowName(name: name).frame(maxWidth: .infinity, alignment: .leading)
                count.fixedSize()
            }
        }
        .multilineTextAlignment(.leading)
        .foregroundStyle(AbastevoTheme.primary(scheme))
        .padding(.horizontal, 14)
        .padding(.vertical, 9)
        .frame(minHeight: 48)
        .contentShape(Rectangle())
        .accessibilityElement(children: .combine)
    }

    /// "9 visitas" with the number standing out, wherever the language puts it.
    private var count: some View {
        var text = AttributedString(CoinsText.visits(visits))
        text.font = .coinsSupport
        text.foregroundColor = AbastevoTheme.muted(scheme)
        if let number = text.range(of: visits.formatted()) {
            text[number].font = .display(15, .bold)
            text[number].foregroundColor = AbastevoTheme.primary(scheme)
        }
        return Text(text)
    }
}

/// A single word, as a public code, gets smaller instead of breaking in the middle.
struct DriverRowName: View {
    let name: String

    var body: some View {
        if name.trimmingCharacters(in: .whitespaces).contains(" ") {
            Text(name).font(.coinsRowTitle)
        } else {
            Text(name).font(.coinsRowTitle).lineLimit(1).minimumScaleFactor(0.6)
        }
    }
}

// MARK: - Podium

/// Second, first and third side by side. A place without a driver keeps its block, white with an outline.
@MainActor
private struct Podium: View {
    @ObservedObject var host: AppStateViewModel
    let drivers: [RankingRow]

    var body: some View {
        CoinsCard {
            HStack(alignment: .bottom, spacing: 8) {
                ForEach([2, 1, 3], id: \.self) { place in
                    PodiumPlace(host: host, place: place, row: drivers.first { $0.entry.place == place })
                        // Read in the order of the places, not from left to right.
                        .accessibilitySortPriority(Double(4 - place))
                }
            }
            .padding(.horizontal, 14)
            .padding(.top, 16)
        }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("coins.ranking.podium")
    }
}

@MainActor
private struct PodiumPlace: View {
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var host: AppStateViewModel
    let place: Int
    let row: RankingRow?

    private var isFirst: Bool { place == 1 }
    private var height: CGFloat { isFirst ? 84 : place == 2 ? 58 : 42 }

    var body: some View {
        if let row {
            NavigationLink {
                CommunityDriverProfileView(host: host, selected: row.entry.driver)
            } label: {
                VStack(spacing: 7) {
                    driver(row)
                    block
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityElement(children: .ignore)
            .accessibilityAddTraits(.isButton)
            .accessibilityLabel([CoinsText.place(place), name(row), CoinsText.visits(row.entry.visits)].joined(separator: ", "))
        } else {
            block.accessibilityHidden(true)
        }
    }

    /// The person on the podium keeps the name that others see on the profile; "Você" says who it is.
    private func name(_ row: RankingRow) -> String { row.isOwn ? String(localized: "android.coins_you") : row.entry.driver.shownName }

    private func driver(_ row: RankingRow) -> some View {
        VStack(spacing: 0) {
            DriverPortrait(
                driver: row.entry.driver, environment: host.snapshot.apiEnvironment, side: (isFirst ? 60 : 50) - (row.isOwn ? 10 : 0),
                showsInitials: true
            )
            .padding(row.isOwn ? 5 : 0)
            .overlay { if row.isOwn { Circle().strokeBorder(AbastevoTheme.primary(scheme), lineWidth: 3) } }
            Text(name(row)).font(.display(14, .semiBold)).padding(.top, 6)
            Text(CoinsText.visits(row.entry.visits)).font(.text(13)).foregroundStyle(AbastevoTheme.muted(scheme))
        }
        // Three narrow columns: the letters stop growing early and get smaller before a name is cut.
        .lineLimit(1)
        .minimumScaleFactor(0.7)
        .dynamicTypeSize(...DynamicTypeSize.xxLarge)
        .foregroundStyle(AbastevoTheme.primary(scheme))
    }

    private var block: some View {
        let shape = UnevenRoundedRectangle(topLeadingRadius: 12, topTrailingRadius: 12, style: .continuous)
        return Text(place.formatted())
            .font(.display(isFirst ? 24 : 19))
            .foregroundStyle(row == nil ? AbastevoTheme.muted(scheme) : AbastevoTheme.onPrimary(scheme))
            .frame(maxWidth: .infinity, minHeight: height)
            .background(row == nil ? AbastevoTheme.cardBackground(scheme) : AbastevoTheme.primary(scheme), in: shape)
            .overlay { if row == nil { shape.strokeBorder(AbastevoTheme.cardBorder(scheme)) } }
    }
}
