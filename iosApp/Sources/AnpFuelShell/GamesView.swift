import AnpFuelCore
import SwiftUI

extension GameId {
    var title: String {
        switch self {
        case .tiles: return GameText.plain("android.game_tiles_title")
        case .cargo: return GameText.plain("android.game_cargo_title")
        case .solitaire: return GameText.plain("android.game_solitaire_title")
        case .checkers: return GameText.plain("android.game_checkers_title")
        case .dominoes: return GameText.plain("android.game_dominoes_title")
        }
    }

    fileprivate var cover: String {
        switch self {
        case .tiles: return "cover_2048"
        case .cargo: return "cover_cargo"
        case .solitaire: return "cover_solitaire"
        case .checkers: return "cover_checkers"
        case .dominoes: return "cover_domino"
        }
    }

    /// The ground of the table of each game, as light, body and shade.
    fileprivate var ground: GameLight {
        switch self {
        case .tiles: return GameLight((0, 0xD2422F), (0.7, 0xA92617), (1, 0x8D1C10))
        case .cargo: return GameLight((0, 0x2A6596), (0.65, 0x17456F), (1, 0x0E3050))
        case .solitaire: return GameLight((0, 0x1C7A56), (0.65, 0x0E5B3E), (1, 0x083A27))
        case .checkers: return GameLight((0, 0xFFC845), (0.65, 0xEDA616), (1, 0xCF860A))
        case .dominoes: return GameLight((0, 0x3A2A1E), (0.7, 0x1D1510), (1, 0x120D0A))
        }
    }
}

/// The games page and, over it, the open game. Every game keeps itself in `store`, so nothing is lost on the way.
public struct GamesSheetView: View {
    @Environment(\.dismiss) private var dismiss
    @State private var open: GameId?
    /// The unfinished game that the page offers.
    @State private var last: GameId?
    @State private var options: GameOptions
    private let store: GameStore

    public init(store: GameStore = GameStore()) {
        self.store = store
        _options = State(initialValue: store.options)
        _last = State(initialValue: store.resumable())
    }

    public var body: some View {
        NavigationStack {
            switch open {
            case nil: GamesList(store: store, last: last, options: $options, onOpen: { open = $0 }, onBack: { dismiss() })
            case .tiles: TilesGameView(store: store, options: $options, onBack: close)
            case .cargo: CargoGameView(store: store, options: $options, onBack: close)
            case .solitaire: SolitaireGameView(store: store, options: $options, onBack: close)
            case .checkers: CheckersGameView(store: store, options: $options, onBack: close)
            case .dominoes: DominoGameView(store: store, options: $options, onBack: close)
            }
        }
        .onChange(of: options) { _, value in store.options = value }
        // The approved pages of the games have no bottom bar.
        .preference(key: HidesTabBar.self, value: open != nil)
    }

    private func close() {
        last = store.resumable()
        open = nil
    }
}

private struct GamesList: View {
    @Environment(\.colorScheme) private var scheme
    @Environment(\.horizontalSizeClass) private var width
    @Environment(\.dynamicTypeSize) private var typeSize
    let store: GameStore
    let last: GameId?
    @Binding var options: GameOptions
    let onOpen: (GameId) -> Void
    let onBack: () -> Void
    @State private var showsOptions = false

    private var rows: [[GameId]] {
        let all = GameId.allCases
        if width == .regular { return [Array(all.prefix(3)), Array(all.dropFirst(3))] }
        if typeSize >= .accessibility1 { return all.map { [$0] } }
        return stride(from: 0, to: all.count, by: 2).map { Array(all[$0..<min($0 + 2, all.count)]) }
    }

    var body: some View {
        CardPage {
            hero(last ?? .tiles, waiting: last != nil)
            ViewThatFits(in: .horizontal) {
                HStack(alignment: .firstTextBaseline) { heading; Spacer(minLength: 8); offline }
                VStack(alignment: .leading, spacing: 2) { heading; offline }
            }
            let widest = rows.map(\.count).max() ?? 1
            Grid(horizontalSpacing: 12, verticalSpacing: 12) {
                ForEach(rows, id: \.first) { row in
                    GridRow {
                        ForEach(row) { game in
                            // The last game takes the room that is left in its row.
                            let share = game == row.last ? widest - row.count + 1 : 1
                            card(game, height: row.count == 1 ? 94 : 123, atEnd: row.count == 1 || share > 1).gridCellColumns(share)
                        }
                    }
                }
            }
        }
        .frame(maxWidth: 760)
        .frame(maxWidth: .infinity)
        .background(AbastevoTheme.screenBackground(scheme).ignoresSafeArea())
        .rootPageTitle(GameText.plain("android.games_title"))
        .toolbar {
            ToolbarItem(placement: .cancellationAction) { PageBackButton(action: onBack) }
            ToolbarItem(placement: .primaryAction) {
                GameBarButton(icon: "tune", label: GameText.plain("android.games_options"), tag: "games_options") { showsOptions = true }
            }
        }
        .sheet(isPresented: $showsOptions) { GameOptionsSheet(options: $options) { EmptyView() } }
    }

    private var heading: some View {
        Text(GameText.plain("android.games_heading")).font(.titleLarge).lineLimit(1).accessibilityAddTraits(.isHeader)
    }

    private var offline: some View {
        Text(GameText.plain("android.games_offline")).font(.bodyLarge).foregroundStyle(.secondary)
    }

    /// The game that waits for the player, or the first one of the page.
    private func hero(_ game: GameId, waiting: Bool) -> some View {
        Button { onOpen(game) } label: {
            VStack(alignment: .leading, spacing: 0) {
                Text(waiting ? GameText.plain("android.games_resume_from") : GameText.plain("android.games_begin_with"))
                    .font(.labelLarge).foregroundStyle(AbastevoTheme.chromeMuted).multilineTextAlignment(.leading).padding(.trailing, Self.heroArt - 8)
                Text(game.title).font(.sign(30)).tracking(-0.3).foregroundStyle(GameColors.cream)
                    .lineLimit(1).minimumScaleFactor(0.7).padding(.trailing, Self.heroArt - 16)
                HStack(spacing: 6) {
                    AbIcon("play_arrow")
                    Text(waiting ? GameText.plain("android.games_continue") : GameText.plain("android.games_play")).font(.titleMediumBold)
                }
                .foregroundStyle(.black)
                .padding(.leading, 12).padding(.trailing, 18).frame(minHeight: 48)
                .background(AbastevoTheme.mist, in: RoundedRectangle(cornerRadius: 14, style: .continuous))
                .padding(.top, 12)
            }
            .padding(16)
            .frame(maxWidth: .infinity, minHeight: 148, alignment: .leading)
            .background(alignment: .trailing) {
                game.ground
                    .overlay {
                        if game == .tiles {
                            GameArt.image("hero_2048").resizable().frame(width: Self.heroArt, height: 148)
                        } else {
                            GameArt.image(game.cover).resizable().scaledToFill().frame(width: 212, height: 140).offset(y: 12)
                        }
                    }
                    .frame(width: Self.heroArt)
                    .clipShape(UnevenRoundedRectangle(topLeadingRadius: 74, bottomLeadingRadius: 74))
            }
            .background(.black)
            .clipShape(RoundedRectangle(cornerRadius: 20, style: .continuous))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("games_hero")
    }

    private static let heroArt: CGFloat = 176

    private func card(_ game: GameId, height: CGFloat, atEnd: Bool) -> some View {
        Button { onOpen(game) } label: {
            VStack(spacing: 0) {
                game.ground
                    .overlay(alignment: atEnd ? .trailing : .center) {
                        GameArt.image(game.cover).resizable().scaledToFit().frame(height: height).fixedSize(horizontal: true, vertical: false)
                    }
                    .overlay(alignment: .bottomLeading) {
                        let dark = game == .checkers
                        Text(game.title).font(.sign(25)).tracking(-0.3).lineLimit(1).minimumScaleFactor(0.7)
                            .foregroundStyle(dark ? Color(hex: 0x7A1A0E) : GameColors.cream)
                            .shadow(color: dark ? Color(hex: 0xFFE7A6) : .black.opacity(0.8), radius: dark ? 0 : 3, y: dark ? 1 : 2)
                            .padding(.leading, 12).padding(.trailing, 8).padding(.bottom, 5)
                    }
                    .frame(height: height)
                    .clipped()
                HStack(spacing: 6) {
                    Text(record(game)).font(.labelLarge).lineLimit(2).multilineTextAlignment(.leading).frame(maxWidth: .infinity, alignment: .leading)
                    AbIcon("play_arrow", size: 20).foregroundStyle(AbastevoTheme.onPrimary(scheme))
                        .frame(width: 32, height: 32).background(AbastevoTheme.primary(scheme), in: Circle())
                }
                .padding(.leading, 12).padding(.trailing, 10).padding(.vertical, 6).frame(minHeight: 48)
            }
            .background(AbastevoTheme.cardBackground(scheme))
            .abastevoCardOutline(AbastevoTheme.cardBorder(scheme))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("games_open_" + game.rawValue)
    }

    private func record(_ game: GameId) -> String {
        let best = store.record(game)
        guard best > 0 else { return GameText.plain("android.games_first") }
        switch game {
        case .tiles: return GameText.format("android.games_best", GameText.number(best))
        case .cargo: return String(localized: "android.games_best_rows", defaultValue: "\(best) rows")
        case .solitaire: return GameText.format("android.games_best_time", GameText.time(best))
        case .checkers, .dominoes: return String(localized: "android.games_wins", defaultValue: "\(best) wins")
        }
    }
}
