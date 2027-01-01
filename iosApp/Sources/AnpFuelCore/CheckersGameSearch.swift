import Foundation

/// How well the phone plays (B-BR-GAME-42).
public enum CheckersLevel: String, CaseIterable, Sendable {
    case easy = "EASY"
    case medium = "MEDIUM"
    case hard = "HARD"

    /// The most positions it looks at, how many moves ahead, and how many points below the best a move may be and still
    /// be played (a man is worth 100).
    var limits: (nodes: Int, depth: Int, slack: Int) {
        switch self {
        case .easy: return (1_000, 2, 40)
        case .medium: return (4_000, 6, 10)
        case .hard: return (60_000, 40, 3)
        }
    }
}

extension CheckersGame {
    /// The move of the phone for the side to move; nil when the game is over. The same game always gives the same move.
    public func best(_ level: CheckersLevel) -> CheckersMove? { isOver ? nil : CheckersSearch(self, level).best() }

    /// "Dica": the best move that the phone can find for the player.
    public func hint() -> CheckersMove? { best(.hard) }
}

/// Alpha-beta that goes one move deeper at a time until it has seen `nodes` positions. A capture does not use up depth, so
/// a line never stops in the middle of an exchange.
final class CheckersSearch {
    private let game: CheckersGame
    private let limits: (nodes: Int, depth: Int, slack: Int)
    private(set) var nodes = 0

    /// The last depth that it finished.
    private(set) var depth = 0
    private var isStopped = false

    /// The positions from the last capture or move of a man to the one on the search, each seen by its side to move.
    private let root: Int
    private let lists: [CheckersMoves]
    private var own: [UInt64]
    private var foe: [UInt64]
    private var kings: [UInt64]
    private var quiet: [Int]

    /// Moves that refuted others before are tried first.
    private var liked = [Int](repeating: 0, count: 64 * 64)

    init(_ game: CheckersGame, _ level: CheckersLevel) {
        self.game = game
        limits = level.limits
        root = game.recent.count - 1
        lists = (0...level.limits.depth + Self.maxCaptures).map { _ in CheckersMoves() }
        own = [UInt64](repeating: 0, count: root + lists.count + 1)
        foe = own
        kings = own
        quiet = [Int](repeating: 0, count: own.count)
    }

    func best() -> CheckersMove? {
        let moves = game.moves
        if moves.count <= 1 { return moves.first }
        for (at, position) in game.recent.enumerated() {
            own[at] = position.own
            foe[at] = position.foe
            kings[at] = position.kings
            quiet[at] = at
        }
        let up = game.turn == .player
        lists[0].fill(own: own[root], foe: foe[root], kings: kings[root], up: up)
        var scores = [Int](repeating: 0, count: moves.count)
        while depth < limits.depth, abs(top(scores)) <= Self.sure, let found = deeper(scores, up) { scores = found }
        let best = top(scores)
        let least = abs(best) > Self.sure ? best : best - limits.slack
        let good = moves.indices.filter { scores[$0] >= least }
        var random = GameRandom(seed: game.seed ^ (UInt32(truncatingIfNeeded: game.log.count + 1) &* Self.spread))
        return moves[good[random.next(good.count)]]
    }

    private func top(_ scores: [Int]) -> Int { scores.max() ?? 0 }

    /// The value of every first move, one move deeper; nil when the limit came first.
    private func deeper(_ scores: [Int], _ up: Bool) -> [Int]? {
        var found = [Int](repeating: 0, count: scores.count)
        var top = -Self.win
        for i in scores.indices.sorted(by: { scores[$0] != scores[$1] ? scores[$0] > scores[$1] : $0 < $1 }) {
            found[i] = value(lists[0], i, root, up, depth + 1, top - limits.slack - 1, Self.win)
            if isStopped { return nil }
            top = max(top, found[i])
        }
        depth += 1
        return found
    }

    /// The value of move `i` for the side that makes it.
    private func value(_ moves: CheckersMoves, _ i: Int, _ at: Int, _ up: Bool, _ depth: Int, _ low: Int, _ high: Int) -> Int {
        let from: UInt64 = 1 &<< UInt64(moves.from[i])
        let to: UInt64 = 1 &<< UInt64(moves.to[i])
        let taken = moves.taken[i]
        own[at + 1] = foe[at] & ~taken
        foe[at + 1] = CheckersMoves.moved(own[at], from: from, to: to)
        kings[at + 1] = CheckersMoves.crowned(kings[at], from: from, to: to, taken: taken, up: up)
        quiet[at + 1] = taken == 0 && kings[at] & from != 0 ? quiet[at] + 1 : 0
        return -search(at + 1, !up, taken == 0 ? depth - 1 : depth, -high, -low)
    }

    private func search(_ at: Int, _ up: Bool, _ depth: Int, _ low: Int, _ high: Int) -> Int {
        if nodes == limits.nodes {
            isStopped = true
            return 0
        }
        nodes += 1
        if quiet[at] >= CheckersGame.quietLimit || isRepeated(at) { return 0 }
        let moves = lists[at - root]
        if !moves.captures(own: own[at], foe: foe[at], kings: kings[at]) {
            if depth <= 0 { return worth(own[at], foe[at], kings[at], up) }
            moves.steps(own: own[at], foe: foe[at], kings: kings[at], up: up)
            if moves.size == 0 { return at - root - Self.win }
        }
        var best = -Self.win
        for i in 0..<moves.size {
            moves.swap(i, likedMost(moves, i))
            let score = value(moves, i, at, up, depth, max(low, best), high)
            if isStopped { return 0 }
            if score > best { best = score }
            if best >= high {
                liked[moves.from[i] * 64 + moves.to[i]] += (depth + 1) * (depth + 1)
                break
            }
        }
        return best
    }

    /// One return is already worth a draw, so a side that is winning looks for another way.
    private func isRepeated(_ at: Int) -> Bool {
        var old = at - 4
        while old >= at - quiet[at] {
            if own[old] == own[at] && foe[old] == foe[at] && kings[old] == kings[at] { return true }
            old -= 2
        }
        return false
    }

    private func likedMost(_ moves: CheckersMoves, _ start: Int) -> Int {
        var found = start
        var most = -1
        for i in start..<moves.size {
            let score = liked[moves.from[i] * 64 + moves.to[i]]
            if score > most {
                most = score
                found = i
            }
        }
        return found
    }

    private func worth(_ own: UInt64, _ foe: UInt64, _ kings: UInt64, _ up: Bool) -> Int {
        let ahead = own.nonzeroBitCount - foe.nonzeroBitCount
        // Who is ahead wants fewer pieces on the board.
        let trade = ahead * (24 - own.nonzeroBitCount - foe.nonzeroBitCount)
        return pieces(own, kings, up) - pieces(foe, kings, !up) + 2 * trade
    }

    private func pieces(_ own: UInt64, _ kings: UInt64, _ up: Bool) -> Int {
        let men = up ? own & ~kings : (own & ~kings).byteSwapped
        let men100 = 100 * men.nonzeroBitCount + 300 * (own & kings).nonzeroBitCount
        let walked = 2 * (men & Self.rows1).nonzeroBitCount + 4 * (men & Self.rows2).nonzeroBitCount + 8 * (men & Self.rows4).nonzeroBitCount
        let places = 8 * (men & Self.home).nonzeroBitCount + 3 * (men & Self.centre).nonzeroBitCount
        return men100 + walked + places + 20 * (own & kings & Self.road).nonzeroBitCount
    }

    private static let win = 20_000
    private static let sure = win - 1_000
    private static let maxCaptures = 32
    private static let spread: UInt32 = 0x9E37_79B9

    // For a side that walks up. The three sets add to 2 points for every row that a man walked.
    private static let rows1: UInt64 = 0x00FF_00FF_00FF_00FF
    private static let rows2: UInt64 = 0x0000_FFFF_0000_FFFF
    private static let rows4: UInt64 = 0x0000_0000_FFFF_FFFF
    private static let home: UInt64 = 0xFF << 56
    private static let centre: UInt64 = 0x0000_3C3C_3C3C_0000

    /// The long road from corner to corner, the best place for a king.
    private static let road: UInt64 = 0x0102_0408_1020_4080
}
