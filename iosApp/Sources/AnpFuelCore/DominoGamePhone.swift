import Foundation

/// All that one side may know (B-BR-GAME-51): its own hand, the table, the two counts and what the other side showed.
struct DominoView: Equatable, Sendable {
    let hand: [DominoTile]
    let chain: [DominoLink]
    let openingTile: DominoTile?
    let pileCount: Int
    let otherCount: Int
    /// See `DominoSeat.could`.
    let otherCould: [Int]
}

/// The reasoning of the phone, also used for the hint. It gets a `DominoView`, so it cannot look at a hidden tile.
enum DominoPhone {
    private static let pips = 2
    private static let double = 4
    private static let follow = 2
    private static let variety = 2
    private static let risk = 40
    private static let block = 10

    /// The best tile that fits; of equal ones the first in the hand, at the left end.
    static func choose(_ view: DominoView) -> DominoMove {
        var best: DominoMove?
        var most = Int.min
        for tile in view.hand {
            for end in dominoEnds(tile, view.chain, view.openingTile) {
                let score = score(view, tile, end)
                if best == nil || score > most {
                    best = .play(tile, end)
                    most = score
                }
            }
        }
        return best ?? (view.pileCount > 0 ? .draw : .pass)
    }

    private static func score(_ view: DominoView, _ tile: DominoTile, _ end: DominoEnd) -> Int {
        let rest = view.hand.filter { $0 != tile }
        if rest.isEmpty { return Int.max }
        var open = [tile.a, tile.b]
        if let first = view.chain.first, let last = view.chain.last {
            open = end == .left ? [tile.other(first.left), last.right] : [first.left, tile.other(last.right)]
        }
        if open[0] == open[1] { open.removeLast() }
        let table = view.chain.map(\.tile)
        let unseen = DominoTile.all.filter { !view.hand.contains($0) && !table.contains($0) }
        let follow = rest.filter { mine in open.contains(where: mine.has) }.count
        let hidden = open.map { number in unseen.filter { $0.has(number) }.count }
        if follow == 0 && hidden.allSatisfy({ $0 == 0 }) {
            // This closes the round: good when the other hand should have more points.
            let theirs = unseen.reduce(0) { $0 + $1.pips } * view.otherCount
            return block * (theirs - rest.reduce(0) { $0 + $1.pips } * unseen.count) / unseen.count
        }
        // Thousandths of a tile that the other side should have for the open ends.
        let risk = zip(open, hidden).reduce(0) { $0 + 1000 * $1.1 * view.otherCould[$1.0] / unseen.count }
        let variety = Set(rest.flatMap { [$0.a, $0.b] }).count
        return pips * tile.pips + (tile.isDouble ? double : 0) + Self.follow * follow + Self.variety * variety - Self.risk * risk / 1000
    }
}
