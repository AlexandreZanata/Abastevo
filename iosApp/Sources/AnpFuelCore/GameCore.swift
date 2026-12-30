import Foundation

/// The five offline games, in the order of the games page. Rules: `docs/android/games.md`.
public enum GameId: String, CaseIterable, Codable, Identifiable, Sendable {
    case tiles = "TILES"
    case cargo = "CARGO"
    case solitaire = "SOLITAIRE"
    case checkers = "CHECKERS"
    case dominoes = "DOMINOES"

    public var id: String { rawValue }
}

/// B-BR-GAME-02: xorshift32 with 32-bit wrap and a logical right shift. Zero starts as 1.
public struct GameRandom: Equatable, Sendable {
    public private(set) var state: UInt32

    public init(seed: UInt32) { state = seed == 0 ? 1 : seed }

    public mutating func next(_ bound: Int) -> Int {
        precondition(bound > 0)
        state ^= state << 13
        state ^= state >> 17
        state ^= state << 5
        return Int(state) % bound
    }

    /// From the last item down to the second.
    public mutating func shuffled<T>(_ items: [T]) -> [T] {
        var list = items
        for i in stride(from: list.count - 1, to: 0, by: -1) { list.swapAt(i, next(i + 1)) }
        return list
    }
}

/// B-BR-GAME-03: a game that the device keeps between visits, as one line of text.
public protocol SavedGame {
    /// At least one action was made, so there is something to lose.
    var isStarted: Bool { get }
    var isOver: Bool { get }
    func encode() -> String
}

/// B-BR-GAME-05. Zero means that there is no record yet.
public enum GameRecordRule {
    private static let limit = 9_999_999

    public static func sanitize(_ value: Int) -> Int { (0...limit).contains(value) ? value : 0 }

    /// `result` is the score, the rows, the seconds, or 1 for a won game or match.
    public static func next(_ game: GameId, previous: Int, result: Int) -> Int {
        let old = sanitize(previous)
        guard (1...limit).contains(result) else { return old }
        switch game {
        case .tiles, .cargo: return max(old, result)
        case .solitaire: return old == 0 ? result : min(old, result)
        case .checkers, .dominoes: return min(old + 1, limit)
        }
    }
}

/// B-BR-GAME-07: how a table of `width` units is placed in the room of the screen.
public struct GameTableFit: Equatable, Sendable {
    public static let width: Float = 412
    public static let maxScale: Float = 1.6

    /// The table may shrink to this part of the full width before the title leaves.
    private static let keepsTitle: Float = 0.9

    public let scale: Float
    public let showsTitle: Bool

    /// `title` and `board` are heights in units; the board includes the line of instruction.
    public init(width: Float, height: Float, title: Float, board: Float) {
        let wide = max(min(width / Self.width, Self.maxScale), 0)
        let whole = height / (title + board)
        showsTitle = whole >= wide * Self.keepsTitle
        scale = showsTitle ? min(wide, whole) : max(min(wide, height / board), 0)
    }
}
