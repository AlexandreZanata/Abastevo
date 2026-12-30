import Foundation

/// The saved text keeps the first letter, and the first direction wins a tie of the hint.
public enum TilesMove: String, CaseIterable, Sendable {
    case left = "LEFT"
    case right = "RIGHT"
    case up = "UP"
    case down = "DOWN"

    var letter: UInt8 {
        switch self {
        case .left: return UInt8(ascii: "L")
        case .right: return UInt8(ascii: "R")
        case .up: return UInt8(ascii: "U")
        case .down: return UInt8(ascii: "D")
        }
    }

    /// The cell of place `i` in `line`, counted from the side that the plates go to.
    func cell(_ line: Int, _ i: Int) -> Int {
        switch self {
        case .left: return line * TilesRules.side + i
        case .right: return line * TilesRules.side + 3 - i
        case .up: return i * TilesRules.side + line
        case .down: return (3 - i) * TilesRules.side + line
        }
    }
}

/// One plate of the last move, with its `value` before it. `from` equals `to` when it stood still.
public struct TilesSlide: Equatable, Sendable {
    public let from: Int
    public let to: Int
    public let value: Int
    public internal(set) var joined: Bool
}

/// B-BR-GAME-10 and B-BR-GAME-11: 2048. The seed and the moves are the whole game.
public struct TilesGame: SavedGame, Equatable, Sendable {
    public static let goal = 2048
    private static let version = "1"

    /// No game gets near it: the plates of a full board sum less than 2^18 and every move adds 2 or 4.
    private static let maxText = 200_000

    public let seed: UInt32
    private let history: [UInt8]
    private let random: UInt32
    /// 16 values in reading order; 0 is an empty place.
    public let board: [Int]
    public let score: Int
    /// Every plate that was on the board before the last move; the two plates of a join end in one cell.
    public let slides: [TilesSlide]
    /// Where plates entered after the last move, or at the start.
    public let entered: [Int]

    public var moves: Int { history.count }
    public var largest: Int { board.max() ?? 0 }
    public var reached: Bool { largest >= Self.goal }
    public var isStarted: Bool { !history.isEmpty }
    public var isOver: Bool { !TilesMove.allCases.contains(where: canMove) }

    public static func start(seed: UInt32) -> TilesGame {
        var random = GameRandom(seed: seed)
        var board = [Int](repeating: 0, count: TilesRules.cells)
        let entered = (0..<2).map { _ in TilesRules.deal(&board, &random) }
        return TilesGame(seed: seed, history: [], random: random.state, board: board, score: 0, slides: [], entered: entered)
    }

    public static func decode(_ text: String) -> TilesGame? {
        guard text.utf8.count <= maxText else { return nil }
        let parts = text.utf8.split(separator: UInt8(ascii: ";"), maxSplits: 4, omittingEmptySubsequences: false).map(Array.init)
        guard parts.count == 4, parts[0] == Array(version.utf8), parts[2] == Array(String(parts[3].count).utf8) else { return nil }
        guard let seed = UInt32(String(decoding: parts[1], as: UTF8.self)), parts[1] == Array(String(seed).utf8) else { return nil }
        return start(seed: seed).playAll(parts[3])
    }

    public func canMove(_ move: TilesMove) -> Bool { TilesRules.canMove(board, move) }

    public func play(_ move: TilesMove) -> TilesGame? { playAll([move.letter]) }

    /// Plays the game again up to the last move, so the random sequence goes back too.
    public func undo() -> TilesGame? { isStarted ? Self.start(seed: seed).playAll(history.dropLast(1)) : nil }

    /// The best direction for the player, or nil at the end.
    public func hint() -> TilesMove? { TilesHint.best(board) }

    /// The number of moves shows when a text was cut.
    public func encode() -> String { "\(Self.version);\(seed);\(moves);\(String(decoding: history, as: UTF8.self))" }

    /// Nil when one of the `letters` is not a move that changes the board.
    private func playAll(_ letters: [UInt8]) -> TilesGame? {
        var next = board
        var dice = GameRandom(seed: random)
        var points = score
        var places = entered
        var last: [TilesSlide]?
        for (i, letter) in letters.enumerated() {
            guard let move = TilesMove.allCases.first(where: { $0.letter == letter }) else { return nil }
            if i == letters.count - 1 { last = [] }
            let gained = TilesRules.slide(&next, move, &last)
            guard gained >= 0 else { return nil }
            points += gained
            places = [TilesRules.deal(&next, &dice)]
        }
        return TilesGame(seed: seed, history: history + letters, random: dice.state, board: next, score: points, slides: last ?? [], entered: places)
    }
}

/// The rules on a plain board, for the game and for the search of the hint.
enum TilesRules {
    static let side = 4
    static let cells = side * side

    static func slide(_ board: inout [Int], _ move: TilesMove) -> Int {
        var none: [TilesSlide]?
        return slide(&board, move, &none)
    }

    /// Moves the plates of `board` and returns the points, or -1 when nothing changed.
    static func slide(_ board: inout [Int], _ move: TilesMove, _ slides: inout [TilesSlide]?) -> Int {
        var points = 0
        var changed = false
        for line in 0..<side {
            var filled = 0
            var canJoin = false
            for i in 0..<side {
                let from = move.cell(line, i)
                let value = board[from]
                if value == 0 { continue }
                let joins = canJoin && board[move.cell(line, filled - 1)] == value
                if !joins { filled += 1 }
                let to = move.cell(line, filled - 1)
                board[from] = 0
                board[to] = joins ? 2 * value : value
                if joins {
                    points += 2 * value
                    if let last = slides?.indices.last { slides?[last].joined = true }
                }
                slides?.append(TilesSlide(from: from, to: to, value: value, joined: joins))
                changed = changed || from != to
                canJoin = !joins
            }
        }
        return changed ? points : -1
    }

    static func canMove(_ board: [Int], _ move: TilesMove) -> Bool {
        (0..<side).contains { line in
            (1..<side).contains { i in
                let value = board[move.cell(line, i)]
                let ahead = board[move.cell(line, i - 1)]
                return value != 0 && (ahead == 0 || ahead == value)
            }
        }
    }

    /// One plate enters; returns its cell. A start and a move always leave an empty place.
    static func deal(_ board: inout [Int], _ random: inout GameRandom) -> Int {
        var cell = 0
        var before = random.next(board.filter { $0 == 0 }.count)
        while board[cell] != 0 || before > 0 {
            if board[cell] == 0 { before -= 1 }
            cell += 1
        }
        board[cell] = random.next(10) == 0 ? 4 : 2
        return cell
    }
}
