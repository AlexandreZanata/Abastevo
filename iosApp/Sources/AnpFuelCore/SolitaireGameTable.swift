import Foundation

/// What was touched. `index` is a position in `SolitaireGame.cards(at:)`.
public struct SolitaireSpot: Hashable, Sendable {
    public let place: SolitairePlace
    public let index: Int

    public init(place: SolitairePlace, index: Int) { (self.place, self.index) = (place, index) }
}

/// The approved page in units of a table `GameTableFit.width` wide. Heights count from the top of the table with its title;
/// without the title everything stands `title` higher.
public enum SolitaireTable {
    /// The big lettering and the room above it.
    public static let title: Float = 92
    public static let board: Float = 542
    public static let letteringTop: Float = 48
    public static let instructionTop: Float = 93

    /// The picture of the empty tray with its rail and shadow, as wide as the table.
    public static let pictureTop: Float = 145
    public static let pictureHeight: Float = 489
    public static let trayLeft: Float = 8
    public static let trayTop: Float = 157
    public static let trayWidth: Float = 396
    public static let trayHeight: Float = 456

    public static let cardWidth: Float = 52
    public static let cardHeight: Float = 81.9
    public static let rowTop: Float = 169
    public static let columnTop: Float = 283

    /// The picture of an empty suit pile, around the place of its card.
    public static let slotSize: Float = 91
    public static let slotLeft: Float = -19.5
    public static let slotTop: Float = -4.5

    /// Words under the stock, the waste and, as one line, the suit piles, each centred on its places.
    public static let labelTop: Float = 256
    public static let pilesCenter: Float = 290

    /// The number of cards in the stock, inside its card.
    public static let countSize: Float = 37
    public static let countLeft: Float = 7.5
    public static let countTop: Float = 22.5

    /// How far each edge below a card stands out: see `edges`.
    public static let edgeX: Float = 0.4
    public static let edgeY: Float = 0.75

    private static let margin: Float = 12
    private static let gap: Float = 4
    private static let pitch = cardWidth + gap
    private static let rail: Float = 8

    /// Between the words of the upper row and the columns.
    private static let half: Float = 279

    private static let openStep: Float = 48
    private static let closedStep: Float = 10
    private static let closedLeast: Float = 4

    /// The part of a card with its whole number and suit.
    private static let numberStrip: Float = 26
    private static let room = trayTop + trayHeight - 5 - columnTop - cardHeight

    /// As far as a finger may slip in a touch. A finger that goes on takes the card.
    public static let slip: Float = 16

    /// Less than this part of a card over a place is no drop there.
    private static let leastDrop = cardWidth * cardHeight / 4

    public static func left(_ place: SolitairePlace) -> Float {
        switch place {
        case .stock: return margin
        case .waste: return margin + pitch
        case let .pile(index): return margin + pitch * Float(index + 3)
        case let .column(index): return margin + pitch * Float(index)
        }
    }

    /// The top of every card of a column, closed ones first. A long column first closes the open cards up to `numberStrip`, then
    /// the closed ones up to `closedLeast`, and only then hides part of the numbers: never under 18 units, with 6 closed and
    /// 13 open cards. A division by zero gives endless room, which the limits cut.
    public static func tops(_ column: SolitaireColumn) -> [Float] {
        let closed = column.closed.count
        let covered = column.open.count - 1
        let closedStep = min(max((room - Float(covered) * numberStrip) / Float(closed), closedLeast), Self.closedStep)
        let openStep = min(Self.openStep, (room - Float(closed) * closedStep) / Float(covered))
        return (0..<closed + column.open.count).map { columnTop + Float(min($0, closed)) * closedStep + Float(max($0 - closed, 0)) * openStep }
    }

    /// How many edges show the thickness of a heap. Edge i, from 1, stands i times `edgeX` to the right and i times `edgeY` lower.
    public static func edges(_ game: SolitaireGame, _ place: SolitairePlace) -> Int {
        switch place {
        case .stock: return min(game.stock.count / 2, 5)
        case .waste: return min(max(game.waste.count - 1, 0), 4)
        case let .pile(index): return min(max(game.piles[index] - 1, 0), 3)
        case .column: return 0
        }
    }

    /// The places share the whole tray and its rail. The closed cards of a column count as its first open card, the room below as its last.
    public static func hit(_ game: SolitaireGame, x: Float, y: Float) -> SolitaireSpot? {
        guard (0...GameTableFit.width).contains(x), (trayTop - rail...trayTop + trayHeight + rail).contains(y) else { return nil }
        let at = min(max(Int((x - margin + gap / 2) / pitch), 0), 6)
        if y < half {
            switch at {
            case 0: return SolitaireSpot(place: .stock, index: 0)
            case 1: return SolitaireSpot(place: .waste, index: 0)
            case 2: return nil
            default: return SolitaireSpot(place: .pile(at - 3), index: 0)
            }
        }
        let column = game.columns[at]
        let open = Array(tops(column).dropFirst(column.closed.count))
        return SolitaireSpot(place: .column(at), index: open.lastIndex { y >= $0 } ?? 0)
    }

    /// Where a card or run goes when it is let go with its first card at `left`, `top`: the legal place that it covers most.
    /// A column counts down to the end of the tray. The four suit piles count as one place, because only one of them can take a card.
    public static func drop(_ game: SolitaireGame, from: SolitairePlace, index: Int, left: Float, top: Float) -> SolitairePlace? {
        func covered(_ to: SolitairePlace) -> Float {
            var isPile = false
            if case .pile = to { isPile = true }
            let x = Self.left(isPile ? .pile(0) : to) - gap / 2
            let y = isPile ? trayTop - rail : half
            let width = min(left + cardWidth, x + pitch * (isPile ? 4 : 1)) - max(left, x)
            let height = min(top + cardHeight, isPile ? half : trayTop + trayHeight + rail) - max(top, y)
            return width > 0 && height > 0 ? width * height : 0
        }
        return game.targets(from: from, index: index).filter { covered($0) >= leastDrop }.max { covered($0) < covered($1) }
    }
}
