import Foundation

/// The legal moves of one position (B-BR-GAME-40), in buffers that the search fills again and again. Bit 8 * row + column
/// of a board is one square. Moves come by starting square, then far left, far right, near left, near right.
///
/// With `keepsWays` it also writes every way with its squares; without it, ways that start, end and take the same are one move.
final class CheckersMoves {
    private(set) var ways: [CheckersMove] = []
    private let keepsWays: Bool

    var size: Int { from.count }
    private(set) var from: [Int] = []
    private(set) var to: [Int] = []
    private(set) var taken: [UInt64] = []

    private var foe: UInt64 = 0
    private var empty: UInt64 = 0
    private var most = 0
    private var landings = [Int](repeating: 0, count: 32)
    private var passed = [Int](repeating: 0, count: 32)

    init(keepsWays: Bool = false) {
        self.keepsWays = keepsWays
        from.reserveCapacity(48)
        to.reserveCapacity(48)
        taken.reserveCapacity(48)
    }

    func fill(own: UInt64, foe: UInt64, kings: UInt64, up: Bool) {
        if !captures(own: own, foe: foe, kings: kings) { steps(own: own, foe: foe, kings: kings, up: up) }
    }

    /// The captures that take the most pieces; false when there is none.
    func captures(own: UInt64, foe: UInt64, kings: UInt64) -> Bool {
        clear()
        most = 1
        self.foe = foe
        let free = Self.dark & ~(own | foe)
        var able = own & kings
        for way in 0..<4 { able |= own & Self.step(Self.step(free, way) & foe, way) }
        while able != 0 {
            let piece = able & (~able &+ 1)
            able ^= piece
            empty = free | piece
            pass(from: piece.trailingZeroBitCount, at: piece, king: kings & piece != 0, taken: 0, count: 0)
        }
        return size > 0
    }

    /// The passed pieces stay on the board until the end, so they stop a second passage.
    private func pass(from: Int, at: UInt64, king: Bool, taken: UInt64, count: Int) {
        for way in 0..<4 {
            var piece = Self.step(at, way)
            if king { while piece & empty != 0 { piece = Self.step(piece, way) } }
            if piece & foe & ~taken == 0 { continue }
            var land = Self.step(piece, way)
            while land & empty != 0 {
                landings[count] = land.trailingZeroBitCount
                passed[count] = piece.trailingZeroBitCount
                addCapture(from: from, taken: taken | piece, count: count + 1)
                pass(from: from, at: land, king: king, taken: taken | piece, count: count + 1)
                if !king { break }
                land = Self.step(land, way)
            }
        }
    }

    private func addCapture(from: Int, taken: UInt64, count: Int) {
        if count < most { return }
        if count > most {
            most = count
            clear()
        }
        if keepsWays { ways.append(CheckersMove(from: from, path: Array(landings.prefix(count)), taken: Array(passed.prefix(count)))) }
        let to = landings[count - 1]
        for i in 0..<size where self.from[i] == from && self.to[i] == to && self.taken[i] == taken { return }
        add(from: from, to: to, taken: taken)
    }

    /// The moves without a capture; only for a position that has none.
    func steps(own: UInt64, foe: UInt64, kings: UInt64, up: Bool) {
        clear()
        let free = Self.dark & ~(own | foe)
        var rest = own
        while rest != 0 {
            let piece = rest & (~rest &+ 1)
            rest ^= piece
            let king = kings & piece != 0
            let from = piece.trailingZeroBitCount
            for way in (king || up ? 0 : 2)...(king || !up ? 3 : 1) {
                var land = Self.step(piece, way)
                while land & free != 0 {
                    let to = land.trailingZeroBitCount
                    if keepsWays { ways.append(CheckersMove(from: from, path: [to], taken: [])) }
                    add(from: from, to: to, taken: 0)
                    if !king { break }
                    land = Self.step(land, way)
                }
            }
        }
    }

    private func clear() {
        from.removeAll(keepingCapacity: true)
        to.removeAll(keepingCapacity: true)
        taken.removeAll(keepingCapacity: true)
        ways.removeAll(keepingCapacity: true)
    }

    private func add(from: Int, to: Int, taken: UInt64) {
        self.from.append(from)
        self.to.append(to)
        self.taken.append(taken)
    }

    func swap(_ i: Int, _ j: Int) {
        if i == j { return }
        from.swapAt(i, j)
        to.swapAt(i, j)
        taken.swapAt(i, j)
    }

    /// Pieces stand only here. A step over the left or right border falls on a light square, so this also removes it.
    static let dark: UInt64 = 0x55AA_55AA_55AA_55AA
    static let farRow: UInt64 = 0xFF
    static let nearRow: UInt64 = 0xFF << 56

    /// One square on: 0 far left, 1 far right, 2 near left, 3 near right.
    static func step(_ bits: UInt64, _ way: Int) -> UInt64 {
        switch way {
        case 0: return dark & (bits >> 9)
        case 1: return dark & (bits >> 7)
        case 2: return dark & (bits << 7)
        default: return dark & (bits << 9)
        }
    }

    static func moved(_ own: UInt64, from: UInt64, to: UInt64) -> UInt64 { (own & ~from) | to }

    /// The kings after a move of the side that walks `up`: a man is crowned only where its move ends.
    static func crowned(_ kings: UInt64, from: UInt64, to: UInt64, taken: UInt64, up: Bool) -> UInt64 {
        let crown = kings & from != 0 ? to : to & (up ? farRow : nearRow)
        return (kings & ~(from | taken)) | crown
    }
}
