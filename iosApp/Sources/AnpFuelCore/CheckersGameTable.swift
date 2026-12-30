import Foundation

/// Where things are on the table of 412 units (B-BR-GAME-07), as on the approved page. y counts from the top of the table.
public enum CheckersTable {
    /// Height of the lettering, which leaves when there is no room, and of all the rest.
    public static let title: Float = 68
    public static let board: Float = 548

    public static let titleBaseline: Float = 60
    public static let lineTop: Float = 77
    public static let lineHeight: Float = 24

    /// The picture of the board with its frame has the full width.
    public static let pictureTop: Float = 112
    public static let pictureHeight: Float = 444

    public static let left: Float = 22
    public static let top: Float = 146
    public static let cell: Float = 46
    public static let cap: Float = 47

    /// Marks around the middle of a square: ring of a piece, ring and dot of a landing square.
    public static let pieceRing: Float = 21
    public static let landingRing: Float = 17
    public static let landingDot: Float = 9

    public static let wonTop: Float = 548
    public static let wonCapsTop: Float = 570
    public static let wonCap: Float = 38

    public static func centerX(_ square: Int) -> Float { left + cell * Float(square % 8) + cell / 2 }

    public static func centerY(_ square: Int) -> Float { top + cell * Float(square / 8) + cell / 2 }

    /// The nearest dark square, so each one takes 65 units; nil more than half a square outside the board.
    public static func squareAt(x: Float, y: Float) -> Int? {
        let edge = cell / 2
        if x < left - edge || x > left + 8 * cell + edge || y < top - edge || y > top + 8 * cell + edge { return nil }
        func distance(_ square: Int) -> Float {
            let dx = x - centerX(square)
            let dy = y - centerY(square)
            return dx * dx + dy * dy
        }
        return (0..<64).filter { ($0 / 8 + $0 % 8) % 2 == 1 }.min { distance($0) < distance($1) }
    }

    /// The caps that the player won stand in one centred row; from the tenth on they overlap a little.
    public static func wonCapLeft(_ index: Int, count: Int) -> Float {
        let step = count > 1 ? min(wonCap + 1, (8 * cell - wonCap) / Float(count - 1)) : 0
        return GameTableFit.width / 2 - (step * Float(count - 1) + wonCap) / 2 + step * Float(index)
    }
}
