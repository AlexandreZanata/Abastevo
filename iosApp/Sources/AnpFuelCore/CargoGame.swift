import Foundation

/// A place of the field, or of a crate inside its piece.
public struct CargoCell: Hashable, Sendable {
    public let row: Int
    public let column: Int

    public init(row: Int, column: Int) {
        self.row = row
        self.column = column
    }
}

/// B-BR-GAME-20: the nine pieces.
public enum CargoPiece: Int, CaseIterable, Sendable {
    case i3, l3, i4, o4, l4, j4, t4, s4, z4

    private static let letters: [Character] = Array("ilIOLJTSZ")
    private static let drawings = [
        ["###"], ["#.", "##"], ["####"], ["##", "##"], ["..#", "###"], ["#..", "###"], [".#.", "###"], [".##", "##."], ["##.", ".##"],
    ]
    private static let turns: [[[CargoCell]]] = drawings.map { drawing in
        let first = drawing.enumerated().flatMap { row, line in
            line.enumerated().filter { $0.element == "#" }.map { CargoCell(row: row, column: $0.offset) }
        }
        return (0..<3).reduce(into: [first]) { turns, _ in
            let cells = turns[turns.count - 1]
            let last = cells.map(\.row).max() ?? 0
            turns.append(cells.map { CargoCell(row: $0.column, column: last - $0.row) }.sorted { ($0.row, $0.column) < ($1.row, $1.column) })
        }
    }

    /// Stands for the piece in a saved game.
    public var letter: Character { Self.letters[rawValue] }

    /// The crates after 0 to 3 quarter turns clockwise, always from row 0 and column 0, in reading order.
    public func cells(_ turn: Int = 0) -> [CargoCell] { Self.turns[rawValue][turn] }
    public func width(_ turn: Int = 0) -> Int { (cells(turn).map(\.column).max() ?? 0) + 1 }
    public func height(_ turn: Int = 0) -> Int { (cells(turn).map(\.row).max() ?? 0) + 1 }
}

/// B-BR-GAME-21: ticks for one row at the start of a game, and the least that closed rows bring it to.
public enum CargoPace: String, CaseIterable, Sendable {
    case calm = "CALM"
    case normal = "NORMAL"
    case fast = "FAST"

    public func interval(_ rows: Int) -> Int {
        switch self {
        case .calm: return 60
        case .normal: return max(42 - rows / 5, 24)
        case .fast: return max(27 - rows / 5, 12)
        }
    }
}

public enum CargoAction: CaseIterable, Sendable { case left, right, turn, drop }

/// Carga Certa, B-BR-GAME-20 to 22.
///
/// A piece always locks in bounded time. No action lifts `row`, and only a fall or a drop that goes down starts
/// `ticksToFall` again. Both add at least one row, so a piece gets at most one interval for each row of the field.
public struct CargoGame: SavedGame, Equatable, Sendable {
    public internal(set) var seed: UInt32
    /// The field in reading order; nil is an empty place.
    public internal(set) var grid: [CargoPiece?]
    public internal(set) var piece: CargoPiece
    /// Quarter turns clockwise, 0 to 3.
    public internal(set) var turn: Int
    /// Top row and left column of the piece.
    public internal(set) var row: Int
    public internal(set) var column: Int
    public internal(set) var next: CargoPiece
    /// What is left of the round after `next`.
    var queue: [CargoPiece]
    var random: UInt32
    public internal(set) var score: Int
    public internal(set) var rows: Int
    /// Pieces that already stay in the truck.
    public internal(set) var placed: Int
    public internal(set) var pace: CargoPace
    /// From 1 to the interval of the pace.
    public internal(set) var ticksToFall: Int
    public internal(set) var isStarted: Bool
    /// The rows that left the last time that rows left, from the top, for the effect on the screen. `rows` changes
    /// each time that this happens. It is not saved: a game that comes back has no effect to show.
    public internal(set) var lastClosed: [Int]

    /// B-BR-GAME-22: the new piece does not fit.
    public var isOver: Bool { !fits(turn, row, column) }

    /// The row where the piece stops when it goes straight down.
    public var landingRow: Int { isOver ? row : (row..<Self.rowCount).first { !fits(turn, $0 + 1, column) } ?? row }
    public var cells: [CargoCell] { cellsAt(turn, row, column) }
    public var landingCells: [CargoCell] { cellsAt(turn, landingRow, column) }

    public func crate(row: Int, column: Int) -> CargoPiece? { grid[row * Self.columnCount + column] }

    /// Rows from the floor to the highest crate of each column, for a player who hears the truck.
    public var heights: [Int] {
        (0..<Self.columnCount).map { column in
            Self.rowCount - (0..<Self.rowCount).prefix { crate(row: $0, column: column) == nil }.count
        }
    }

    /// Nil when the rules forbid the action.
    public func act(_ action: CargoAction) -> CargoGame? {
        guard !isOver else { return nil }
        var game: CargoGame?
        switch action {
        case .left: game = moved(turn, column - 1)
        case .right: game = moved(turn, column + 1)
        case .turn:
            let turned = (turn + 1) % 4
            game = moved(turned, column) ?? moved(turned, column - 1) ?? moved(turned, column + 1)
        case .drop: game = lowered(landingRow)
        }
        game?.isStarted = true
        return game
    }

    /// One of the 60 ticks of a second.
    public func tick() -> CargoGame { ticks(1) }

    public func ticks(_ n: Int) -> CargoGame {
        var game = self
        var left = n
        while left > 0 && !game.isOver {
            let step = min(left, game.ticksToFall)
            if step < game.ticksToFall { game.ticksToFall -= step } else { game = game.lowered(game.row + 1) }
            left -= step
        }
        return game
    }

    /// The same game at another pace. A slower pace starts with the next row, a faster one at once.
    public func withPace(_ pace: CargoPace) -> CargoGame {
        var game = self
        game.pace = pace
        game.ticksToFall = min(ticksToFall, pace.interval(rows))
        return game
    }

    private func cellsAt(_ turn: Int, _ row: Int, _ column: Int) -> [CargoCell] {
        piece.cells(turn).map { CargoCell(row: row + $0.row, column: column + $0.column) }
    }

    private func fits(_ turn: Int, _ row: Int, _ column: Int) -> Bool {
        cellsAt(turn, row, column).allSatisfy {
            (0..<Self.rowCount).contains($0.row) && (0..<Self.columnCount).contains($0.column) && crate(row: $0.row, column: $0.column) == nil
        }
    }

    private func moved(_ turn: Int, _ column: Int) -> CargoGame? {
        guard fits(turn, row, column) else { return nil }
        var game = self
        game.turn = turn
        game.column = column
        return game
    }

    private func lowered(_ to: Int) -> CargoGame {
        guard landingRow > row else { return locked() }
        var game = self
        game.row = to
        game.ticksToFall = pace.interval(rows)
        return game
    }

    /// The piece stays, full rows leave together, what is above comes down as whole rows, and the next piece enters.
    private func locked() -> CargoGame {
        var field = grid
        for cell in cells { field[cell.row * Self.columnCount + cell.column] = piece }
        let lines = Self.lines(field)
        let full = lines.indices.filter { !lines[$0].contains(nil) }
        var dealer = GameRandom(seed: random)
        let round = queue.isEmpty ? dealer.shuffled(CargoPiece.allCases) : queue
        var game = self
        game.grid = Array(repeating: nil, count: full.count * Self.columnCount) + lines.filter { $0.contains(nil) }.joined()
        game.piece = next
        game.turn = 0
        game.row = 0
        game.column = Self.entryColumn(next)
        game.next = round[0]
        game.queue = Array(round.dropFirst())
        game.random = dealer.state
        game.score += Self.points[full.count]
        game.rows += full.count
        game.placed += 1
        game.ticksToFall = pace.interval(game.rows)
        if !full.isEmpty { game.lastClosed = full }
        return game
    }

    public func encode() -> String {
        let order = String(([piece, next] + queue).map(\.letter))
        let load = String(Self.loadedRows(grid).joined().map { $0?.letter ?? Self.empty })
        let numbers = [score, rows, placed, ticksToFall, turn, row, column].map(String.init)
        return ([Self.version, String(seed), String(random), pace.rawValue, isStarted ? "1" : "0"] + numbers + [order, load]).joined(separator: ";")
    }

    public static let columnCount = 9
    public static let rowCount = 14
    private static let points = [0, 100, 250, 450, 700]
    private static let version = "1"
    private static let empty: Character = "."
    private static let maxText = 200_000

    /// Months of play without a pause; keeps every number far from the limit of a 32-bit Int.
    private static let maxPlaced = 9_999_999

    public static func start(seed: UInt32, pace: CargoPace) -> CargoGame {
        var random = GameRandom(seed: seed)
        let round = random.shuffled(CargoPiece.allCases)
        return CargoGame(
            seed: seed, grid: Array(repeating: nil, count: rowCount * columnCount),
            piece: round[0], turn: 0, row: 0, column: entryColumn(round[0]),
            next: round[1], queue: Array(round.dropFirst(2)), random: random.state,
            score: 0, rows: 0, placed: 0, pace: pace, ticksToFall: pace.interval(0),
            isStarted: false, lastClosed: []
        )
    }

    /// In the middle; with an odd number of free columns, the smaller half is on the left.
    private static func entryColumn(_ piece: CargoPiece) -> Int { (columnCount - piece.width()) / 2 }

    public static func decode(_ text: String) -> CargoGame? {
        guard text.utf8.count <= maxText else { return nil }
        let parts = text.split(separator: ";", maxSplits: 14, omittingEmptySubsequences: false)
        guard parts.count == 14, parts[0] == version,
              let seed = UInt32(parts[1]), let random = UInt32(parts[2]), random != 0,
              let pace = CargoPace(rawValue: String(parts[3])) else { return nil }
        let numbers = parts[4..<12].compactMap { Int32($0) }.filter { $0 >= 0 }.map(Int.init)
        guard numbers.count == 8, let order = pieces(parts[12], most: 10), let load = pieces(parts[13], most: rowCount * columnCount) else { return nil }
        let (started, score, rows, placed, ticks) = (numbers[0], numbers[1], numbers[2], numbers[3], numbers[4])
        let (turn, row, column) = (numbers[5], numbers[6], numbers[7])
        let known = order.compactMap { $0 }
        guard known.count >= 2, known.count == order.count, placed <= maxPlaced, rows <= placed, turn <= 3 else { return nil }
        let grid = Array(repeating: nil, count: rowCount * columnCount - load.count) + load
        guard isPossible(order: known, grid: grid, score: score, rows: rows, placed: placed) else { return nil }
        let game = CargoGame(
            seed: seed, grid: grid, piece: known[0], turn: turn, row: row, column: column,
            next: known[1], queue: Array(known.dropFirst(2)), random: random,
            score: score, rows: rows, placed: placed, pace: pace, ticksToFall: ticks,
            isStarted: started == 1, lastClosed: []
        )
        // Only a piece that has just entered may have no room: the game is over.
        let entering = turn == 0 && row == 0 && column == entryColumn(game.piece)
        guard (1...pace.interval(rows)).contains(ticks), !game.isOver || entering else { return nil }
        return game.encode().utf8.elementsEqual(text.utf8) ? game : nil
    }

    private static func pieces(_ text: Substring, most: Int) -> [CargoPiece?]? {
        guard text.utf8.count <= most else { return nil }
        var pieces: [CargoPiece?] = []
        for letter in text {
            let piece = CargoPiece.allCases.first { $0.letter == letter }
            guard piece != nil || letter == empty else { return nil }
            pieces.append(piece)
        }
        return pieces
    }

    private static func lines(_ grid: [CargoPiece?]) -> [ArraySlice<CargoPiece?>] {
        stride(from: 0, to: grid.count, by: columnCount).map { grid[$0..<$0 + columnCount] }
    }

    private static func loadedRows(_ grid: [CargoPiece?]) -> ArraySlice<ArraySlice<CargoPiece?>> {
        lines(grid).drop { $0.allSatisfy { $0 == nil } }
    }

    /// What every real game keeps: whole rounds, every crate, no full row, no empty row under a crate, exact points.
    private static func isPossible(order: [CargoPiece], grid: [CargoPiece?], score: Int, rows: Int, placed: Int) -> Bool {
        let left = 9 - placed % 9
        let round = order.prefix(left)
        let following = order.dropFirst(left)
        guard order.count == (left == 1 ? 10 : left), Set(round).count == left, Set(following).count == following.count else { return false }
        let loaded = CargoPiece.allCases.map { (placed / 9 + (round.contains($0) ? 0 : 1)) * $0.cells().count }
        guard loaded.reduce(0, +) == grid.filter({ $0 != nil }).count + rows * columnCount else { return false }
        guard CargoPiece.allCases.allSatisfy({ piece in grid.filter { $0 == piece }.count <= loaded[piece.rawValue] }) else { return false }
        guard loadedRows(grid).allSatisfy({ row in row.contains(nil) && row.contains { $0 != nil } }) else { return false }
        // Two, three and four rows give 50, 150 and 300 points more than the same rows one by one.
        let extra = score - 100 * rows
        let fifties = extra / 50
        return extra >= 0 && extra % 50 == 0 && fifties / 6 * 4 + fifties % 6 / 3 * 3 + fifties % 3 * 2 <= rows
    }
}
