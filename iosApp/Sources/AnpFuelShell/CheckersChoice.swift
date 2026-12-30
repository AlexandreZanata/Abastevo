import AnpFuelCore

/// One way that the chosen piece can go now: over the squares of `line` to its last one, where the player touches.
/// `entry` is the move after it.
struct CheckersWay {
    let line: [Int]
    let taken: [Int]
    let entry: CheckersEntry

    var target: Int { line.last ?? entry.from }
}

/// The piece that the player chose or that the hint names, and where it can go now.
struct CheckersChoice {
    let entry: CheckersEntry
    let ways: [CheckersWay]
    let isHint: Bool
    private let game: CheckersGame

    init(_ game: CheckersGame, _ entry: CheckersEntry) {
        (self.game, self.entry, isHint) = (game, entry, false)
        let done = entry.path.count
        let ways = game.steps(entry).map { step in
            CheckersWay(line: Array(step.path.dropFirst(done)), taken: Array(step.taken.dropFirst(done)), entry: step)
        }
        // Two ways to one square, or a way back to the piece itself: the first step tells which one the player wants.
        let targets = Set(ways.map(\.target))
        let isClear = targets.count == ways.count && !targets.contains(entry.path.last ?? entry.from)
        self.ways = isClear ? ways : ways.map { way in
            CheckersWay(line: Array(way.line.prefix(1)), taken: Array(way.taken.prefix(1)), entry: way.entry)
        }
    }

    /// The whole move that the phone advises.
    init?(hint move: CheckersMove, in game: CheckersGame) {
        guard let entry = game.choose(move.from) else { return nil }
        (self.game, self.entry, isHint) = (game, entry, true)
        let whole = move.path.reduce(entry) { game.enter($0, $1) ?? $0 }
        ways = [CheckersWay(line: move.path, taken: move.taken, entry: whole)]
    }

    /// Where the piece stands: a capture that has a choice on its way waits there.
    var at: Int { entry.path.last ?? entry.from }
    var isHalfway: Bool { !entry.path.isEmpty }

    func goes(to square: Int) -> Bool { ways.contains { $0.target == square } }

    /// The move after a touch of `square`; nil when the piece cannot go there.
    func touch(_ square: Int) -> CheckersEntry? {
        ways.first { $0.target == square }?.entry ?? game.enter(entry, square).map(game.onward)
    }
}

extension CheckersGame {
    /// Where each next step of `entry` leads. Whole moves that end and take the same are one.
    fileprivate func steps(_ entry: CheckersEntry) -> [CheckersEntry] {
        var seen = Set<[Int]>()
        return entry.next.compactMap { enter(entry, $0) }.map(onward).filter { step in
            seen.insert(step.move.map { [$0.to] + $0.taken.sorted() } ?? step.path).inserted
        }
    }

    /// Goes on while every step leads to the same, because only a choice needs another touch.
    fileprivate func onward(_ entry: CheckersEntry) -> CheckersEntry {
        let ends = steps(entry)
        return ends.count == 1 ? ends[0] : entry
    }

    var isPlayerTurn: Bool { turn == .player && !isOver }

    /// The rules want a capture now.
    var mustTake: Bool { moves.contains { !$0.taken.isEmpty } }
}
