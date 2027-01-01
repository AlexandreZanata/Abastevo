import AnpFuelCore
import SwiftUI

/// Cards and actions in words, for the hint and for VoiceOver.
enum SolitaireWords {
    private static let ranks = [
        GameText.plain("android.game_solitaire_rank_1"), GameText.plain("android.game_solitaire_rank_2"),
        GameText.plain("android.game_solitaire_rank_3"), GameText.plain("android.game_solitaire_rank_4"),
        GameText.plain("android.game_solitaire_rank_5"), GameText.plain("android.game_solitaire_rank_6"),
        GameText.plain("android.game_solitaire_rank_7"), GameText.plain("android.game_solitaire_rank_8"),
        GameText.plain("android.game_solitaire_rank_9"), GameText.plain("android.game_solitaire_rank_10"),
        GameText.plain("android.game_solitaire_rank_11"), GameText.plain("android.game_solitaire_rank_12"),
        GameText.plain("android.game_solitaire_rank_13"),
    ]

    static func rank(_ card: SolitaireCard) -> String { ranks[card.rank - 1] }

    static func suit(_ suit: SolitaireSuit) -> String {
        switch suit {
        case .spades: return GameText.plain("android.game_solitaire_spades")
        case .hearts: return GameText.plain("android.game_solitaire_hearts")
        case .diamonds: return GameText.plain("android.game_solitaire_diamonds")
        case .clubs: return GameText.plain("android.game_solitaire_clubs")
        }
    }

    static func card(_ card: SolitaireCard) -> String { GameText.format("android.game_solitaire_card", rank(card), suit(card.suit)) }

    static func action(_ action: SolitaireAction, in game: SolitaireGame) -> String {
        guard case let .move(from, count, to) = action, let first = game.cards(at: from).suffix(count).first else {
            if game.stock.isEmpty { return GameText.plain("android.game_solitaire_hint_again") }
            return GameText.plain("android.game_solitaire_hint_draw")
        }
        if case .pile = to { return GameText.format("android.game_solitaire_hint_pile", card(first)) }
        guard let onto = game.cards(at: to).last else { return GameText.format("android.game_solitaire_hint_empty", card(first)) }
        return GameText.format("android.game_solitaire_hint_card", card(first), card(onto))
    }

    /// A place or a card of it. The first open card of a column also speaks for the closed ones over it.
    static func spot(_ spot: SolitaireSpot, in game: SolitaireGame) -> String {
        let card = game.cards(at: spot.place).dropFirst(spot.index).first
        let empty = GameText.plain("android.game_solitaire_empty")
        let name = card.map(Self.card) ?? empty
        switch spot.place {
        case .stock: return GameText.plain("android.game_solitaire_stock") + ", " + closed(game.stock.count)
        case .waste: return GameText.plain("android.game_solitaire_waste") + ", " + name
        case let .pile(index):
            return GameText.format("android.game_solitaire_pile_of", suit(SolitaireSuit.allCases[index]), card.map(rank) ?? empty)
        case let .column(index):
            let count = spot.index == 0 ? game.columns[index].closed.count : 0
            return GameText.format("android.game_solitaire_column", index + 1, count > 0 ? closed(count) + ", " + name : name)
        }
    }

    private static func closed(_ count: Int) -> String {
        GameText.counted(count) { String(localized: "android.game_solitaire_closed", defaultValue: "\($0) closed cards") }
    }
}

/// The table for VoiceOver: an element for each place and each open card, over the drawing that has none. The fingers go to
/// the table itself.
struct SolitaireNodes: View {
    /// A little more than a card, up to the next one.
    private static let width = CGFloat(SolitaireTable.cardWidth) + 4

    let space: GameSpace
    let game: SolitaireGame
    let hint: SolitaireAction?
    let onTouch: (SolitairePlace, Int) -> Void
    let onMove: (SolitaireAction) -> Void

    var body: some View {
        ZStack(alignment: .topLeading) {
            ForEach(SolitaireTable.heaps, id: \.self) { heap($0) }
            ForEach(game.columns.indices, id: \.self) { column($0) }
        }
        .allowsHitTesting(false)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("game_table")
    }

    private func heap(_ place: SolitairePlace) -> some View {
        let corner = SolitaireTable.corner(place)
        let height = CGFloat(SolitaireTable.labelTop) + 18 - corner.y
        return node(place, 0).at(space, corner.x - 2, corner.y, Self.width, height)
    }

    /// An element around each column, so that VoiceOver reads one after the other.
    private func column(_ index: Int) -> some View {
        let place = SolitairePlace.column(index)
        let corner = SolitaireTable.corner(place)
        let cards = game.columns[index].open
        return ZStack(alignment: .topLeading) {
            if cards.isEmpty {
                node(place, 0)
                    .frame(width: Self.width * space.u, height: SolitaireTable.cardSize.height * space.u)
            }
            ForEach(cards.indices, id: \.self) { card(index, $0) }
        }
        .at(space, corner.x - 2, corner.y, Self.width, SolitaireTable.tray.maxY - corner.y)
        .accessibilityElement(children: .contain)
    }

    /// The first open card also takes the place of the closed ones over it.
    private func card(_ index: Int, _ at: Int) -> some View {
        let column = game.columns[index]
        let tops = SolitaireTable.tops(column).dropFirst(column.closed.count).map { CGFloat($0 - SolitaireTable.columnTop) }
        let top = at == 0 ? 0 : tops[at]
        let bottom = at + 1 < tops.count ? tops[at + 1] : tops[at] + SolitaireTable.cardSize.height
        return node(.column(index), at)
            .frame(width: Self.width * space.u, height: (bottom - top) * space.u)
            .offset(y: top * space.u)
    }

    private func node(_ place: SolitairePlace, _ index: Int) -> some View {
        let best = game.touch(place, index: index, hint: hint)
        let count = game.cards(at: place).count - index
        let others = game.targets(from: place, index: index).map { SolitaireAction.move(from: place, count: count, to: $0) }
        // A touch does nothing for a card on its suit pile.
        var isPile = false
        if case .pile = place { isPile = true }
        let canTouch = best != nil || !isPile && game.canTake(from: place, index: index)
        return Color.clear
            .accessibilityElement()
            .accessibilityLabel(SolitaireWords.spot(SolitaireSpot(place: place, index: index), in: game))
            .accessibilityHint(best.map { SolitaireWords.action($0, in: game) } ?? "")
            .accessibilityAddTraits(canTouch ? .isButton : [])
            .accessibilityAction { onTouch(place, index) }
            .accessibilityActions {
                ForEach(others.filter { $0 != best }, id: \.self) { move in
                    Button(SolitaireWords.action(move, in: game)) { onMove(move) }
                }
            }
    }
}
