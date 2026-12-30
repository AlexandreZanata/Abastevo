import Foundation

/// The player has the red caps, on the near side; the phone has the cream caps, on the far side.
public enum CheckersSide: Int, CaseIterable, Sendable {
    case player, phone

    public var other: CheckersSide { self == .player ? .phone : .player }
}

public enum CheckersPiece: CaseIterable, Sendable {
    case playerMan, playerKing, phoneMan, phoneKing

    public var side: CheckersSide { self == .playerMan || self == .playerKing ? .player : .phone }
    public var isKing: Bool { self == .playerKing || self == .phoneKing }
}

/// B-BR-GAME-41. `drawKings`: twenty moves of each side with kings only and no capture.
public enum CheckersResult: String, CaseIterable, Sendable {
    case playerWins = "PLAYER_WINS"
    case phoneWins = "PHONE_WINS"
    case drawKings = "DRAW_KINGS"
    case drawRepetition = "DRAW_REPETITION"
}

/// One whole move. A square is 8 * row + column, from 0 (far left) to 63 (near right). `path` has every square where the
/// piece lands and `taken` every piece it passes over, both in order.
public struct CheckersMove: Hashable, Sendable {
    public let from: Int
    public let path: [Int]
    public let taken: [Int]

    public init(from: Int, path: [Int], taken: [Int]) {
        self.from = from
        self.path = path
        self.taken = taken
    }

    public var to: Int { path.last ?? from }

    /// The names of the squares, start first: "c3d4".
    public var text: String { ([from] + path).map(Self.name).joined() }

    /// Ways that start, end and take the same are one move.
    var end: [Int] { [from, to] + taken.sorted() }

    private static func name(_ square: Int) -> String {
        (0..<64).contains(square) ? String(UnicodeScalar(UInt8(97 + square % 8))) + String(8 - square / 8) : "?"
    }
}

/// A move while the player enters it: the piece, where it landed and what it took so far, and the squares where it may
/// land `next`. `move` is there when the move is whole.
public struct CheckersEntry: Equatable, Sendable {
    public let from: Int
    public let path: [Int]
    public let taken: [Int]
    public let next: [Int]
    public let move: CheckersMove?
}

/// The pieces as bit boards (see `CheckersMoves`) and the side that moves.
struct CheckersPosition: Equatable, Sendable {
    let player: UInt64
    let phone: UInt64
    let kings: UInt64
    let turn: CheckersSide

    private var isPlayer: Bool { turn == .player }
    var own: UInt64 { isPlayer ? player : phone }
    var foe: UInt64 { isPlayer ? phone : player }

    func pieceAt(_ square: Int) -> CheckersPiece? {
        let bit: UInt64 = 1 << square
        let isKing = kings & bit != 0
        if player & bit != 0 { return isKing ? .playerKing : .playerMan }
        if phone & bit != 0 { return isKing ? .phoneKing : .phoneMan }
        return nil
    }

    /// Every way that the rules allow, also those that end the same.
    func ways() -> [CheckersMove] {
        let moves = CheckersMoves(keepsWays: true)
        moves.fill(own: own, foe: foe, kings: kings, up: isPlayer)
        return moves.ways
    }

    func after(_ move: CheckersMove) -> CheckersPosition {
        let from: UInt64 = 1 << move.from
        let to: UInt64 = 1 << move.to
        let taken = move.taken.reduce(UInt64(0)) { $0 | (1 << $1) }
        let mine = CheckersMoves.moved(own, from: from, to: to)
        let left = foe & ~taken
        let crowned = CheckersMoves.crowned(kings, from: from, to: to, taken: taken, up: isPlayer)
        return CheckersPosition(player: isPlayer ? mine : left, phone: isPlayer ? left : mine, kings: crowned, turn: turn.other)
    }

    static func opening(_ turn: CheckersSide) -> CheckersPosition {
        CheckersPosition(player: CheckersMoves.dark & (0xFFFFFF << 40), phone: CheckersMoves.dark & 0xFFFFFF, kings: 0, turn: turn)
    }
}

/// Damas, Brazilian rules: B-BR-GAME-40 to 42.
public struct CheckersGame: SavedGame, Equatable, Sendable {
    public let opener: CheckersSide
    public let seed: UInt32
    let position: CheckersPosition
    public let log: [CheckersMove]

    /// From the last capture or move of a man until now: only these positions can come again.
    let recent: [CheckersPosition]

    /// Every way the player can enter; empty when the game is over.
    private let ways: [CheckersMove]
    public let result: CheckersResult?

    /// The legal moves of the side to move.
    public let moves: [CheckersMove]

    init(opener: CheckersSide, seed: UInt32, position: CheckersPosition, log: [CheckersMove] = [], recent: [CheckersPosition]? = nil) {
        self.opener = opener
        self.seed = seed
        self.position = position
        self.log = log
        let recent = recent ?? [position]
        self.recent = recent
        let all = position.ways()
        if all.isEmpty {
            result = position.turn == .player ? .phoneWins : .playerWins
        } else if recent.filter({ $0 == position }).count >= 3 {
            result = .drawRepetition
        } else if recent.count > Self.quietLimit {
            result = .drawKings
        } else {
            result = nil
        }
        ways = result == nil ? all : []
        moves = Self.distinct(ways)
    }

    public var turn: CheckersSide { position.turn }
    public var lastMove: CheckersMove? { log.last }
    public var isOver: Bool { result != nil }

    /// 64 squares, far row first.
    public var board: [CheckersPiece?] { (0..<64).map(position.pieceAt) }

    public func count(_ side: CheckersSide) -> Int { (side == .player ? position.player : position.phone).nonzeroBitCount }

    /// Nil when the rules forbid it.
    public func play(_ move: CheckersMove) -> CheckersGame? { play(from: move.from, path: move.path) }

    private func play(from: Int, path: [Int]) -> CheckersGame? {
        guard let way = ways.first(where: { $0.from == from && $0.path == path }) else { return nil }
        let next = position.after(way)
        let isQuiet = way.taken.isEmpty && position.pieceAt(from)?.isKing == true
        return CheckersGame(opener: opener, seed: seed, position: next, log: log + [way], recent: isQuiet ? recent + [next] : [next])
    }

    /// The squares of the pieces that may move.
    public var movable: [Int] { ways.map(\.from).firstOfEach() }

    /// Starts a move with the piece on `square`; nil when it has none.
    public func choose(_ square: Int) -> CheckersEntry? { entry(from: square, path: []) }

    /// The next landing square, or the last one when it leaves a single move; nil when `square` is neither. A second touch
    /// on the piece itself, also where it waits in a capture, is never a short way around the board.
    public func enter(_ entry: CheckersEntry, _ square: Int) -> CheckersEntry? {
        if let next = self.entry(from: entry.from, path: entry.path + [square]) { return next }
        if square == entry.from || square == entry.path.last { return nil }
        let whole = ways.filter { $0.from == entry.from && $0.to == square && $0.path.starts(with: entry.path) }
        guard let first = whole.first, Self.distinct(whole).count == 1 else { return nil }
        return self.entry(from: entry.from, path: first.path)
    }

    /// All ways have the same length, because only the largest captures count.
    private func entry(from: Int, path: [Int]) -> CheckersEntry? {
        let open = ways.filter { $0.from == from && $0.path.starts(with: path) }
        guard let first = open.first else { return nil }
        let next = open.compactMap { $0.path.count > path.count ? $0.path[path.count] : nil }.firstOfEach()
        return CheckersEntry(from: from, path: path, taken: Array(first.taken.prefix(path.count)), next: next, move: next.isEmpty ? first : nil)
    }

    private static func distinct(_ ways: [CheckersMove]) -> [CheckersMove] {
        var seen = Set<[Int]>()
        return ways.filter { seen.insert($0.end).inserted }
    }

    /// Where the last move of the player is in the log; negative when there is none.
    private var lastOwn: Int { turn == .player ? log.count - 2 : log.count - 1 }
    public var isStarted: Bool { lastOwn >= 0 }

    /// A won game stays won: taking back its last move would let one victory count twice.
    public var canUndo: Bool { isStarted && result != .playerWins }

    /// The last move of the player and the answer of the phone; never the opening of the phone alone.
    public func undo() -> CheckersGame? {
        guard canUndo else { return nil }
        var game = Self.start(opener: opener, seed: seed)
        for move in log.prefix(lastOwn) {
            guard let next = game.play(move) else { return nil }
            game = next
        }
        return game
    }

    public func encode() -> String { "\(Self.version);\(opener.rawValue);\(seed);\(log.map(\.text).joined(separator: " "))" }

    /// Twenty moves of each side.
    static let quietLimit = 40
    private static let version = "1"
    private static let maxText = 200_000

    public static func start(opener: CheckersSide, seed: UInt32) -> CheckersGame {
        CheckersGame(opener: opener, seed: seed, position: .opening(opener))
    }

    /// The player opens the first game; after that the opening alternates.
    public static func nextOpener(_ last: CheckersSide?) -> CheckersSide { last?.other ?? .player }

    /// Plays the moves again; nil when the text is not exactly what `encode` writes.
    public static func decode(_ text: String) -> CheckersGame? {
        guard text.utf8.count <= maxText else { return nil }
        let parts = text.split(separator: ";", maxSplits: 4, omittingEmptySubsequences: false)
        guard parts.count == 4, parts[0] == version, let opener = Int(parts[1]).flatMap(CheckersSide.init), let seed = UInt32(parts[2]) else { return nil }
        var game = start(opener: opener, seed: seed)
        for move in parts[3].split(separator: " ", omittingEmptySubsequences: false) where !parts[3].isEmpty {
            guard let squares = squares(move), let next = game.play(from: squares[0], path: Array(squares.dropFirst())) else { return nil }
            game = next
        }
        // As bytes: for `==` some signs outside ASCII are equal to a semicolon.
        return game.encode().utf8.elementsEqual(text.utf8) ? game : nil
    }

    private static func squares(_ text: Substring) -> [Int]? {
        let bytes = text.utf8.map(Int.init)
        guard bytes.count > 2, bytes.count % 2 == 0 else { return nil }
        var squares: [Int] = []
        for i in stride(from: 0, to: bytes.count, by: 2) {
            let column = bytes[i] - 97, row = 56 - bytes[i + 1]
            guard (0..<8).contains(column), (0..<8).contains(row) else { return nil }
            squares.append(row * 8 + column)
        }
        return squares
    }
}

private extension Array where Element == Int {
    func firstOfEach() -> [Int] {
        var seen = Set<Int>()
        return filter { seen.insert($0).inserted }
    }
}
