import Foundation

public enum DominoSide: String, CaseIterable, Sendable {
    case player = "PLAYER"
    case phone = "PHONE"

    public var other: DominoSide { self == .player ? .phone : .player }
}

public enum DominoEnd: String, CaseIterable, Sendable {
    case left = "LEFT"
    case right = "RIGHT"
}

/// One of the 28 tiles, the smaller number first.
public struct DominoTile: Hashable, Sendable {
    public let a: Int
    public let b: Int

    public init(_ a: Int, _ b: Int) {
        self.a = a
        self.b = b
    }

    public var pips: Int { a + b }
    public var isDouble: Bool { a == b }

    public func has(_ number: Int) -> Bool { a == number || b == number }
    public func other(_ number: Int) -> Int { a == number ? b : a }

    public static let all: [DominoTile] = (0...6).flatMap { a in (a...6).map { DominoTile(a, $0) } }
}

/// A tile on the table, as the line of play reads from the left end to the right end.
public struct DominoLink: Hashable, Sendable {
    public let left: Int
    public let right: Int

    public init(_ left: Int, _ right: Int) {
        self.left = left
        self.right = right
    }

    public var tile: DominoTile { DominoTile(min(left, right), max(left, right)) }
    public var isDouble: Bool { left == right }

    public func has(_ number: Int) -> Bool { left == number || right == number }
}

public enum DominoMove: Hashable, Sendable {
    case play(DominoTile, DominoEnd)
    case draw
    case pass
}

/// What was done last in this round. `drawn` is the tile that came to the player; the phone keeps its own secret.
public struct DominoAction: Equatable, Sendable {
    public let side: DominoSide
    public let move: DominoMove
    public let drawn: DominoTile?
}

/// A finished round. `winner` is nil in a tie; `isBlocked` when it ended with tiles in both hands.
public struct DominoRound: Equatable, Sendable {
    public let winner: DominoSide?
    public let points: Int
    public let isBlocked: Bool
    public let playerPips: Int
    public let phonePips: Int
}

/// One side of the table. `could` has, for each number from 0 to 6, how many tiles of the hand could have it, as far as
/// the other side can tell: all of them at the deal, none when the side draws or passes on that number, and one more for
/// each tile that comes from the pile.
public struct DominoSeat: Equatable, Sendable {
    public var hand: [DominoTile]
    public var points: Int
    var could: [Int]

    init(hand: [DominoTile], points: Int, could: [Int]) {
        self.hand = hand
        self.points = points
        self.could = could
    }

    public var pips: Int { hand.reduce(0) { $0 + $1.pips } }

    func lacking(_ ends: [Int]) -> DominoSeat {
        DominoSeat(hand: hand, points: points, could: could.enumerated().map { ends.contains($0.offset) ? 0 : $0.element })
    }

    func drawing(_ tile: DominoTile) -> DominoSeat {
        DominoSeat(hand: hand + [tile], points: points, could: could.map { $0 + 1 })
    }

    /// Everybody knows which tile a side plays that has just drawn: the last one, because nothing else fitted.
    func playing(_ tile: DominoTile, hasDrawn: Bool) -> DominoSeat {
        let rest = hand.filter { $0 != tile }
        return DominoSeat(hand: rest, points: points, could: could.enumerated().map { number, count in
            hasDrawn || tile.has(number) ? count - 1 : min(count, rest.count)
        })
    }
}

/// B-BR-GAME-50 and 51: double six, the player against the phone, up to `goal` points. `play`, `draw` and `pass` act for
/// the side that has the `turn`. A forbidden action returns nil.
public struct DominoGame: SavedGame, Equatable, Sendable {
    public static let goal = 100
    private static let handSize = 7
    private static let version = "1"
    private static let maxText = 200_000

    public let seed: UInt32
    public internal(set) var player: DominoSeat
    public internal(set) var phone: DominoSeat
    /// The first tile is the next one to come.
    public internal(set) var pile: [DominoTile]
    public internal(set) var turn: DominoSide
    /// The side that opened this round.
    public let opener: DominoSide
    /// The only tile that may open the first round of a match, until it is played.
    public private(set) var openingTile: DominoTile?
    public private(set) var roundsPlayed: Int
    private let random: UInt32
    public private(set) var chain: [DominoLink] = []
    /// Where in the `chain` the tile lies that opened the round.
    public private(set) var start = 0
    public private(set) var lastAction: DominoAction?
    /// Nil while the round is played.
    public private(set) var roundResult: DominoRound?
    private var log = ""

    init(
        seed: UInt32, player: DominoSeat, phone: DominoSeat, pile: [DominoTile], turn: DominoSide, opener: DominoSide,
        openingTile: DominoTile?, roundsPlayed: Int, random: UInt32, chain: [DominoLink] = []
    ) {
        self.seed = seed
        self.player = player
        self.phone = phone
        self.pile = pile
        self.turn = turn
        self.opener = opener
        self.openingTile = openingTile
        self.roundsPlayed = roundsPlayed
        self.random = random
        self.chain = chain
    }

    public static func start(seed: UInt32) -> DominoGame {
        deal(seed: seed, random: GameRandom(seed: seed), opener: nil, playerPoints: 0, phonePoints: 0, rounds: 0)
    }

    public var isStarted: Bool { !log.isEmpty }
    public var isOver: Bool { isMatchOver }
    public var isMatchOver: Bool { matchWinner != nil }
    public var matchWinner: DominoSide? { DominoSide.allCases.first { seat($0).points >= Self.goal } }

    /// The numbers at the left and the right end; none before the first tile.
    public var ends: [Int] {
        guard let first = chain.first, let last = chain.last else { return [] }
        return [first.left, last.right]
    }

    public var canDraw: Bool { isStuck && !pile.isEmpty }
    public var canPass: Bool { isStuck && pile.isEmpty }
    private var isStuck: Bool { roundResult == nil && seat(turn).hand.allSatisfy { playableEnds($0).isEmpty } }

    public func seat(_ side: DominoSide) -> DominoSeat { side == .player ? player : phone }

    /// Where the side that has the turn may put this tile of its hand. The tile that opens a round goes to the right.
    public func playableEnds(_ tile: DominoTile) -> [DominoEnd] {
        guard roundResult == nil, seat(turn).hand.contains(tile) else { return [] }
        return dominoEnds(tile, chain, openingTile)
    }

    public func play(_ tile: DominoTile, _ end: DominoEnd) -> DominoGame? { act(.play(tile, end)) }

    /// One tile from the pile, only when nothing fits.
    public func draw() -> DominoGame? { act(.draw) }

    /// Only when nothing fits and the pile is empty.
    public func pass() -> DominoGame? { act(.pass) }

    public func act(_ move: DominoMove) -> DominoGame? {
        guard var game = step(move) else { return nil }
        switch move {
        case let .play(tile, end): game.log += "\(tile.a)\(tile.b)\(end == .left ? "L" : "R")"
        case .draw: game.log += "D"
        case .pass: game.log += "P"
        }
        return game
    }

    /// Deals again after a finished round, until the match is over.
    public func nextRound() -> DominoGame? {
        guard var game = dealtAgain() else { return nil }
        game.log = log + "N"
        return game
    }

    /// What the phone does now; nil when it is not its turn.
    public func phoneAction() -> DominoMove? { choice(.phone) }

    /// What the phone would do in the place of the player, with what the player may know.
    public func hint() -> DominoMove? { choice(.player) }

    private func choice(_ side: DominoSide) -> DominoMove? {
        turn == side && roundResult == nil ? DominoPhone.choose(view(side)) : nil
    }

    func view(_ side: DominoSide) -> DominoView {
        let other = seat(side.other)
        return DominoView(
            hand: seat(side).hand, chain: chain, openingTile: openingTile, pileCount: pile.count,
            otherCount: other.hand.count, otherCould: other.could
        )
    }

    public func encode() -> String { "\(Self.version);\(seed);\(log)" }

    private func step(_ move: DominoMove) -> DominoGame? {
        switch move {
        case let .play(tile, end): return put(tile, end)
        case .draw: return canDraw ? take() : nil
        case .pass:
            guard canPass else { return nil }
            var game = after(move, seat(turn).lacking(ends))
            game.turn = turn.other
            return game
        }
    }

    private func put(_ tile: DominoTile, _ end: DominoEnd) -> DominoGame? {
        guard playableEnds(tile).contains(end) else { return nil }
        let hasDrawn = lastAction?.side == turn && lastAction?.move == .draw
        var game = after(.play(tile, end), seat(turn).playing(tile, hasDrawn: hasDrawn))
        if chain.isEmpty {
            game.chain = [DominoLink(tile.a, tile.b)]
        } else if end == .left {
            game.chain = [DominoLink(tile.other(ends[0]), ends[0])] + chain
            game.start += 1
        } else {
            game.chain.append(DominoLink(ends[1], tile.other(ends[1])))
        }
        game.openingTile = nil
        game.turn = turn.other
        return game.counted()
    }

    private func take() -> DominoGame {
        let tile = pile[0]
        var game = after(.draw, seat(turn).lacking(ends).drawing(tile), drawn: turn == .player ? tile : nil)
        game.pile.removeFirst()
        return game
    }

    private func after(_ move: DominoMove, _ seat: DominoSeat, drawn: DominoTile? = nil) -> DominoGame {
        var game = self
        if turn == .player { game.player = seat } else { game.phone = seat }
        game.lastAction = DominoAction(side: turn, move: move, drawn: drawn)
        return game
    }

    /// Closes the round when a hand is empty or when no tile that is left fits, because all seven tiles of both open
    /// numbers are on the table. Then nobody draws the rest of the pile for nothing.
    private func counted() -> DominoGame {
        let out = DominoSide.allCases.first { seat($0).hand.isEmpty }
        if out == nil && ends.contains(where: { number in chain.filter { $0.has(number) }.count < 7 }) { return self }
        let tie = player.pips == phone.pips
        let winner = out ?? (tie ? nil : player.pips < phone.pips ? .player : .phone)
        let points = abs(player.pips - phone.pips)
        var game = self
        if winner == .player { game.player.points += points }
        if winner == .phone { game.phone.points += points }
        game.roundsPlayed += 1
        game.roundResult = DominoRound(
            winner: winner, points: points, isBlocked: out == nil, playerPips: player.pips, phonePips: phone.pips
        )
        return game
    }

    private func dealtAgain() -> DominoGame? {
        guard let roundResult, !isMatchOver else { return nil }
        return Self.deal(
            seed: seed, random: GameRandom(seed: random), opener: roundResult.winner ?? opener,
            playerPoints: player.points, phonePoints: phone.points, rounds: roundsPlayed
        )
    }

    /// Player, phone, pile. Without an `opener` it is the holder of the highest double, or else of the heaviest tile.
    private static func deal(
        seed: UInt32, random: GameRandom, opener: DominoSide?, playerPoints: Int, phonePoints: Int, rounds: Int
    ) -> DominoGame {
        var random = random
        let tiles = random.shuffled(DominoTile.all)
        let hand = Array(tiles[..<handSize])
        let opening = opener == nil ? tiles[..<(2 * handSize)].max { openingRank($0) < openingRank($1) } : nil
        let side = opener ?? (hand.contains { $0 == opening } ? .player : .phone)
        let could = [Int](repeating: handSize, count: 7)
        return DominoGame(
            seed: seed,
            player: DominoSeat(hand: hand, points: playerPoints, could: could),
            phone: DominoSeat(hand: Array(tiles[handSize..<(2 * handSize)]), points: phonePoints, could: could),
            pile: Array(tiles[(2 * handSize)...]),
            turn: side,
            opener: side,
            openingTile: opening,
            roundsPlayed: rounds,
            random: random.state
        )
    }

    /// Of two tiles with the same points, the one with the higher number is the heavier.
    private static func openingRank(_ tile: DominoTile) -> Int { (tile.isDouble ? 1000 : 0) + 10 * tile.pips + tile.b }

    /// The seed and all the actions, played again: "36L" is a play, D a draw, P a pass and N the next round.
    public static func decode(_ text: String) -> DominoGame? {
        guard text.utf8.count <= maxText else { return nil }
        let parts = text.utf8.split(separator: UInt8(ascii: ";"), maxSplits: 3, omittingEmptySubsequences: false).map { String($0) }
        guard parts.count == 3, parts[0] == version, let seed = parts[1].flatMap(UInt32.init), String(seed) == parts[1] else { return nil }
        guard let text = parts[2] else { return nil }
        let log = Array(text.utf8)
        var game = start(seed: seed)
        var at = 0
        while at < log.count {
            let next: DominoGame?
            var length = 1
            switch log[at] {
            case UInt8(ascii: "N"): next = game.dealtAgain()
            case UInt8(ascii: "D"): next = game.step(.draw)
            case UInt8(ascii: "P"): next = game.step(.pass)
            default:
                next = play(in: log, at: at).flatMap(game.step)
                length = 3
            }
            guard let next else { return nil }
            game = next
            at += length
        }
        game.log = text
        return game
    }

    private static func play(in log: [UInt8], at: Int) -> DominoMove? {
        guard at + 2 < log.count else { return nil }
        let end: DominoEnd
        switch log[at + 2] {
        case UInt8(ascii: "L"): end = .left
        case UInt8(ascii: "R"): end = .right
        default: return nil
        }
        return .play(DominoTile(Int(log[at]) - 48, Int(log[at + 1]) - 48), end)
    }
}

func dominoEnds(_ tile: DominoTile, _ chain: [DominoLink], _ openingTile: DominoTile?) -> [DominoEnd] {
    if let openingTile, tile != openingTile { return [] }
    guard let first = chain.first, let last = chain.last else { return [.right] }
    return DominoEnd.allCases.filter { tile.has($0 == .left ? first.left : last.right) }
}
