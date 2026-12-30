import Foundation

/// The order of the suit piles on the table and of the rows of the picture sheet.
public enum SolitaireSuit: Int, CaseIterable, Sendable {
    case spades, hearts, diamonds, clubs

    public var isRed: Bool { self == .hearts || self == .diamonds }
}

/// `id` is 0..51: ace to king of each suit, in the order of `SolitaireSuit`.
public struct SolitaireCard: Hashable, Sendable {
    public let id: Int

    public init(id: Int) { self.id = id }
    public init(rank: Int, suit: SolitaireSuit) { id = suit.rawValue * SolitaireGame.king + rank - 1 }

    public var suit: SolitaireSuit { SolitaireSuit.allCases[id / SolitaireGame.king] }

    /// 1 for the ace, 13 for the king.
    public var rank: Int { id % SolitaireGame.king + 1 }

    func fits(_ onto: SolitaireCard) -> Bool { rank == onto.rank - 1 && suit.isRed != onto.suit.isRed }
}

public enum SolitairePlace: Hashable, Sendable {
    case stock
    case waste
    /// The raw value of its `SolitaireSuit`.
    case pile(Int)
    case column(Int)
}

public enum SolitaireAction: Hashable, Sendable {
    /// Turns one card, or turns the waste over when the stock is empty.
    case draw
    case move(from: SolitairePlace, count: Int, to: SolitairePlace)
}

/// Both lists start with the card that lies deepest. The open cards always form one run.
public struct SolitaireColumn: Equatable, Sendable {
    public let closed: [SolitaireCard]
    public let open: [SolitaireCard]
}

/// B-BR-GAME-30 to 32: Klondike, one card at a time. A forbidden action returns nil.
public struct SolitaireGame: SavedGame, Equatable, Sendable {
    public let seed: UInt32
    public private(set) var seconds: Int
    private(set) var actions: [SolitaireAction]
    private(set) var board: SolitaireBoard

    init(seed: UInt32, seconds: Int, actions: [SolitaireAction], board: SolitaireBoard) {
        self.seed = seed
        self.seconds = seconds
        self.actions = actions
        self.board = board
    }

    public var columns: [SolitaireColumn] { board.columns }

    /// The last card is the next one to turn.
    public var stock: [SolitaireCard] { board.stock }

    /// The last card is the one that shows.
    public var waste: [SolitaireCard] { board.waste }

    /// How many cards each suit pile has, which is also the rank of its top card.
    public var piles: [Int] { board.piles }
    public var points: Int { board.points }
    public var moves: Int { actions.count }
    public var isStarted: Bool { !actions.isEmpty }
    public var isOver: Bool { piles.allSatisfy { $0 == Self.king } }

    /// "Terminar" can be offered: see `finishStep`.
    public var canFinish: Bool { !isOver && columns.allSatisfy { $0.closed.isEmpty } }

    public func play(_ action: SolitaireAction) -> SolitaireGame? {
        guard actions.count < Self.maxActions, let next = board.play(action) else { return nil }
        return SolitaireGame(seed: seed, seconds: seconds, actions: actions + [action], board: next)
    }

    public func draw() -> SolitaireGame? { play(.draw) }

    public func move(from: SolitairePlace, count: Int, to: SolitairePlace) -> SolitaireGame? {
        play(.move(from: from, count: count, to: to))
    }

    /// The points and the moves go back, the seconds do not.
    public func undo() -> SolitaireGame? {
        guard !actions.isEmpty else { return nil }
        let left = Array(actions.dropLast())
        return Self.replay(seed, left).map { SolitaireGame(seed: seed, seconds: seconds, actions: left, board: $0) }
    }

    /// More time played. The clock stops with the last card.
    public func plus(seconds: Int) -> SolitaireGame {
        guard !isOver, seconds > 0 else { return self }
        var game = self
        game.seconds = min(self.seconds + min(seconds, Self.maxSeconds), Self.maxSeconds)
        return game
    }

    /// The cards of a place that a player can take: the open ones of a column, the top one of the waste or of a suit pile.
    public func cards(at place: SolitairePlace) -> [SolitaireCard] { board.cards(at: place) }

    /// `index` is a position in `cards(at:)`: that card and all that lie on it go together.
    public func canTake(from: SolitairePlace, index: Int) -> Bool { cards(at: from).indices.contains(index) }

    private func count(_ from: SolitairePlace, _ index: Int) -> Int {
        canTake(from: from, index: index) ? cards(at: from).count - index : 0
    }

    /// Every place where the rules let this card or run go, suit pile first.
    public func targets(from: SolitairePlace, index: Int) -> [SolitairePlace] {
        board.targets(from: from, count: count(from, index))
    }

    /// What one touch does: draws at the stock, else sends the card or run to its best place. A card on a suit pile is
    /// already at its best place, so only dragging or a `hint` brings it back. Any card that the hint on the table marks
    /// does what the hint says.
    public func touch(_ place: SolitairePlace, index: Int, hint: SolitaireAction? = nil) -> SolitaireAction? {
        if case let .move(from, marked, _) = hint, from == place, (1...marked).contains(count(place, index)) { return hint }
        switch place {
        case .stock: return stock.isEmpty && waste.isEmpty ? nil : .draw
        case .pile: return nil
        case .waste, .column: return board.best(from: place, count: count(place, index))
        }
    }

    /// The card to name to a player who does not see the table: the top one now, where the last action or its undo since
    /// `before` turned a card, took cards away or, when it did neither, brought one back.
    public func news(since before: SolitaireGame) -> SolitaireSpot? {
        if waste != before.waste { return SolitaireSpot(place: .waste, index: 0) }
        let grown = zip(columns, before.columns).map { $0.closed.count + $0.open.count - $1.closed.count - $1.open.count }
        guard let column = grown.firstIndex(where: { $0 < 0 }) ?? grown.firstIndex(where: { $0 > 0 }) else { return nil }
        return SolitaireSpot(place: .column(column), index: max(columns[column].open.count - 1, 0))
    }

    /// A useful action, or nil when none is left in the columns and in a whole turn of the stock.
    public func hint() -> SolitaireAction? { board.hint() }

    /// The next action of "Terminar", or nil when it cannot be offered.
    public func finishStep() -> SolitaireAction? { canFinish ? board.finishStep() : nil }

    public func encode() -> String { "\(Self.version);\(seed);\(seconds);" + actions.map(\.code).joined() }

    static let king = 13
    private static let version = "1"
    private static let maxText = 200_000
    private static let maxSeconds = 9_999_999

    /// Keeps the longest saved text under `maxText`.
    private static let maxActions = 60_000

    public static func start(seed: UInt32) -> SolitaireGame {
        SolitaireGame(seed: seed, seconds: 0, actions: [], board: .deal(seed: seed))
    }

    public static func decode(_ text: String) -> SolitaireGame? {
        guard text.utf8.count <= maxText else { return nil }
        let parts = text.split(separator: ";", maxSplits: 3, omittingEmptySubsequences: false)
        guard parts.count == 4, parts[0] == version, let seed = UInt32(parts[1]),
              let seconds = Int(parts[2]), (0...maxSeconds).contains(seconds),
              let actions = solitaireActions(parts[3]), actions.count <= maxActions,
              let board = replay(seed, actions) else { return nil }
        let game = SolitaireGame(seed: seed, seconds: seconds, actions: actions, board: board)
        return game.encode() == text ? game : nil
    }

    private static func replay(_ seed: UInt32, _ actions: [SolitaireAction]) -> SolitaireBoard? {
        var board = SolitaireBoard.deal(seed: seed)
        for action in actions {
            guard let next = board.play(action) else { return nil }
            board = next
        }
        return board
    }
}

/// The cards on the table, without the history.
struct SolitaireBoard: Equatable, Sendable {
    var columns: [SolitaireColumn]
    var stock: [SolitaireCard]
    var waste: [SolitaireCard]
    var piles: [Int]
    var points: Int

    func play(_ action: SolitaireAction) -> SolitaireBoard? {
        switch action {
        case .draw:
            var next = self
            if let card = next.stock.popLast() {
                next.waste.append(card)
            } else if !waste.isEmpty {
                next.stock = waste.reversed()
                next.waste = []
            } else {
                return nil
            }
            return next
        case let .move(from, count, to): return move(from: from, count: count, to: to)
        }
    }

    func cards(at place: SolitairePlace) -> [SolitaireCard] {
        switch place {
        case .stock: return []
        case .waste: return waste.suffix(1)
        case let .pile(index):
            guard piles.indices.contains(index), piles[index] > 0 else { return [] }
            return [SolitaireCard(rank: piles[index], suit: SolitaireSuit.allCases[index])]
        case let .column(index): return columns.indices.contains(index) ? columns[index].open : []
        }
    }

    func targets(from: SolitairePlace, count: Int) -> [SolitairePlace] {
        let cards = cards(at: from)
        guard count >= 1, count <= cards.count else { return [] }
        let card = cards[cards.count - count]
        return (count == 1 && goesUp(card) ? [.pile(card.suit.rawValue)] : []) + columns(for: card)
    }

    /// The next card of its suit pile.
    func goesUp(_ card: SolitaireCard) -> Bool { card.rank == piles[card.suit.rawValue] + 1 }

    func columns(for card: SolitaireCard) -> [SolitairePlace] {
        columns.indices.filter { i in
            guard let last = columns[i].open.last else { return card.rank == SolitaireGame.king }
            return card.fits(last)
        }.map { .column($0) }
    }

    /// B-BR-GAME-32. Whether a closed card opens depends on what leaves, never on the column that receives, so the
    /// columns count from the left. One empty column for another is no progress and is left to dragging.
    func best(from: SolitairePlace, count: Int) -> SolitaireAction? {
        var leavesEmpty = false
        if case let .column(index) = from, columns.indices.contains(index) {
            leavesEmpty = columns[index].closed.isEmpty && columns[index].open.count == count
        }
        let place = targets(from: from, count: count).first { to in
            guard leavesEmpty, case let .column(index) = to else { return true }
            return !columns[index].open.isEmpty
        }
        return place.map { .move(from: from, count: count, to: $0) }
    }

    /// B-BR-GAME-31. The points never go below zero: a card that leaves a suit pile brought its 10 before.
    private func move(from: SolitairePlace, count: Int, to: SolitairePlace) -> SolitaireBoard? {
        guard targets(from: from, count: count).contains(to) else { return nil }
        let run = cards(at: from).suffix(count)
        var next = self
        if case let .column(index) = from {
            let closed = columns[index].closed, open = columns[index].open
            let opens = open.count == count && !closed.isEmpty
            next.columns[index] = opens
                ? SolitaireColumn(closed: closed.dropLast(), open: closed.suffix(1))
                : SolitaireColumn(closed: closed, open: open.dropLast(count))
            if opens { next.points += 5 }
        }
        if case let .pile(index) = from {
            next.piles[index] -= 1
            next.points -= 10
        }
        if from == .waste { next.waste.removeLast() }
        if case let .column(index) = to {
            next.columns[index] = SolitaireColumn(closed: columns[index].closed, open: columns[index].open + run)
            if from == .waste { next.points += 5 }
        }
        if case let .pile(index) = to {
            next.piles[index] += 1
            next.points += 10
        }
        return next
    }

    private static let columnCount = 7

    static func deal(seed: UInt32) -> SolitaireBoard {
        var random = GameRandom(seed: seed)
        return deal(deck: random.shuffled((0..<52).map(SolitaireCard.init(id:))))
    }

    /// Row by row from the left, the last card of each column open. The rest is the stock.
    static func deal(deck: [SolitaireCard]) -> SolitaireBoard {
        var columns = Array(repeating: [SolitaireCard](), count: columnCount)
        var next = 0
        for row in 0..<columnCount {
            for column in row..<columnCount {
                columns[column].append(deck[next])
                next += 1
            }
        }
        return SolitaireBoard(columns: columns.map { SolitaireColumn(closed: $0.dropLast(), open: $0.suffix(1)) },
                              stock: Array(deck.dropFirst(next)), waste: [], piles: [0, 0, 0, 0], points: 0)
    }
}

/// Waste, suit piles, columns. The stock never takes part in a move.
private let places = Array("wSHDC1234567".utf8)
private let counts = Array("123456789abcd".utf8)

private func sign(_ byte: UInt8) -> String { String(UnicodeScalar(byte)) }

extension SolitaireAction {
    /// "d", or three signs: from, to and how many cards.
    var code: String {
        switch self {
        case .draw: return "d"
        case let .move(from, count, to): return from.code + to.code + sign(counts[count - 1])
        }
    }
}

extension SolitairePlace {
    var code: String {
        switch self {
        case .stock: return "d"
        case .waste: return "w"
        case let .pile(index): return sign(places[index + 1])
        case let .column(index): return sign(places[index + 5])
        }
    }
}

func solitaireActions(_ text: Substring) -> [SolitaireAction]? {
    let signs = Array(text.utf8)
    var actions: [SolitaireAction] = []
    var at = 0
    while at < signs.count {
        if signs[at] == UInt8(ascii: "d") {
            actions.append(.draw)
            at += 1
            continue
        }
        guard at + 3 <= signs.count, let from = solitairePlace(signs[at]), let to = solitairePlace(signs[at + 1]),
              let count = counts.firstIndex(of: signs[at + 2]) else { return nil }
        actions.append(.move(from: from, count: count + 1, to: to))
        at += 3
    }
    return actions
}

private func solitairePlace(_ sign: UInt8) -> SolitairePlace? {
    guard let i = places.firstIndex(of: sign) else { return nil }
    switch i {
    case 0: return .waste
    case 1...4: return .pile(i - 1)
    default: return .column(i - 5)
    }
}
