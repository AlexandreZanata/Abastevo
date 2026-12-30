import Foundation

public struct CargoPoint: Equatable, Sendable {
    public let x: Float
    public let y: Float
}

public struct CargoBox: Equatable, Sendable {
    public let x: Float
    public let y: Float
    public let width: Float
    public let height: Float
}

/// One rounded corner of an outline: a line to `from`, then a quadratic curve to `to` with `corner` as its control.
public struct CargoCorner: Equatable, Sendable {
    public let from: CargoPoint
    public let corner: CargoPoint
    public let to: CargoPoint
}

/// Where Carga Certa is drawn, in units of the table (B-BR-GAME-07). The truck is one picture of the whole table.
public enum CargoTable {
    /// The whole truck is needed, so nothing leaves.
    public static let title: Float = 0
    public static let board: Float = 634

    public static let cell: Float = 35
    public static let field = CargoBox(x: 48, y: 72, width: Float(CargoGame.columnCount) * cell, height: Float(CargoGame.rowCount) * cell)
    public static let center: Float = 205.5

    /// The board of the lettering, the board behind the cab, and the cab.
    public static let tail = CargoBox(x: 20.7, y: 4, width: 369.6, height: 64.4)
    public static let head = CargoBox(x: 19.7, y: 561, width: 371.6, height: 23.1)
    public static let cab = CargoBox(x: 6, y: 583, width: 399, height: 52.5)

    /// Between the lamps of the tail: the line of instruction, letters of 32, centred.
    public static let lettering = CargoBox(x: 52, y: 10, width: 304, height: 44)

    /// The sign of the pace is as wide as its words, centred at `center`.
    public static let signTop: Float = 594
    public static let signHeight: Float = 30
    /// The place to touch goes from the sign to the edge of the table and as far above it.
    public static let signTouch = CargoBox(x: center - 100, y: board - 50, width: 200, height: 50)

    /// Crates of the next piece. Its box is at the right of the score cell, 16 from the edge, centred in the height.
    public static let nextCell: Float = 23
    public static let nextWidth: Float = 4 * nextCell
    public static let nextHeight: Float = 2 * nextCell

    private static let outlineInset: Float = 2
    private static let outlineRadius: Float = 6

    /// Top left corner of a place of the field.
    public static func place(_ cell: CargoCell) -> CargoPoint {
        CargoPoint(x: field.x + Float(cell.column) * Self.cell, y: field.y + Float(cell.row) * Self.cell)
    }

    /// Top left corners of the crates of the next piece inside its box, against the right side.
    public static func next(_ piece: CargoPiece) -> [CargoPoint] {
        piece.cells().map {
            CargoPoint(x: nextWidth - Float(piece.width() - $0.column) * nextCell, y: (nextHeight - Float(piece.height()) * nextCell) / 2 + Float($0.row) * nextCell)
        }
    }

    public static func touchesSign(x: Float, y: Float) -> Bool {
        x >= signTouch.x && x < signTouch.x + signTouch.width && y >= signTouch.y && y < signTouch.y + signTouch.height
    }

    /// The light from the falling piece down to its landing place, one lane for each column, from the left.
    public static func lanes(_ game: CargoGame) -> [CargoBox] {
        let cells = game.cells
        let landing = game.landingCells
        return Set(cells.map(\.column)).sorted().compactMap { column in
            guard let lowest = cells.filter({ $0.column == column }).map(\.row).max(),
                  let bottom = landing.filter({ $0.column == column }).map(\.row).min(), bottom > lowest + 1 else { return nil }
            let start = place(CargoCell(row: lowest + 1, column: column))
            return CargoBox(x: start.x, y: start.y, width: Self.cell, height: Float(bottom - lowest - 1) * Self.cell)
        }
    }

    /// The line just inside a piece, clockwise. `cells` are the crates of one piece in reading order.
    public static func outline(_ cells: [CargoCell]) -> [CargoCorner] {
        var sides: [CargoCell: CargoCell] = [:]
        for cell in cells {
            let right = CargoCell(row: cell.row, column: cell.column + 1)
            let below = CargoCell(row: cell.row + 1, column: cell.column)
            let across = CargoCell(row: cell.row + 1, column: cell.column + 1)
            if !cells.contains(CargoCell(row: cell.row - 1, column: cell.column)) { sides[cell] = right }
            if !cells.contains(right) { sides[right] = across }
            if !cells.contains(below) { sides[across] = below }
            if !cells.contains(CargoCell(row: cell.row, column: cell.column - 1)) { sides[below] = cell }
        }
        guard let start = cells.first else { return [] }
        let points = Array(sequence(first: start) { point in sides[point].flatMap { $0 == start ? nil : $0 } })
        return points.indices.compactMap { i in
            let point = points[i]
            let before = points[(i + points.count - 1) % points.count]
            let after = points[(i + 1) % points.count]
            let inX = Float((point.column - before.column).signum())
            let inY = Float((point.row - before.row).signum())
            let outX = Float((after.column - point.column).signum())
            let outY = Float((after.row - point.row).signum())
            if inX == outX && inY == outY { return nil }
            let edge = place(point)
            let x = edge.x - (inY + outY) * outlineInset
            let y = edge.y + (inX + outX) * outlineInset
            return CargoCorner(
                from: CargoPoint(x: x - inX * outlineRadius, y: y - inY * outlineRadius),
                corner: CargoPoint(x: x, y: y),
                to: CargoPoint(x: x + outX * outlineRadius, y: y + outY * outlineRadius)
            )
        }
    }
}
