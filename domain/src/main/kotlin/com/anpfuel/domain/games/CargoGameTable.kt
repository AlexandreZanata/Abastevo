package com.anpfuel.domain.games

import kotlin.math.sign

data class CargoPoint(val x: Float, val y: Float)
data class CargoBox(val x: Float, val y: Float, val width: Float, val height: Float)

/** One rounded corner of an outline: a line to [from], then a quadratic curve to [to] with [corner] as its control. */
data class CargoCorner(val from: CargoPoint, val corner: CargoPoint, val to: CargoPoint)

/** Where Carga Certa is drawn, in units of the table (B-BR-GAME-07). The truck is one picture of the whole table. */
object CargoTable {
    /** The whole truck is needed, so nothing leaves. */
    const val TITLE = 0f
    const val BOARD = 634f

    const val CELL = 35f
    val FIELD = CargoBox(48f, 72f, CargoGame.COLUMNS * CELL, CargoGame.ROWS * CELL)
    const val CENTER = 205.5f

    /** The board of the lettering, the board behind the cab, and the cab. */
    val TAIL = CargoBox(20.7f, 4f, 369.6f, 64.4f)
    val HEAD = CargoBox(19.7f, 561f, 371.6f, 23.1f)
    val CAB = CargoBox(6f, 583f, 399f, 52.5f)

    /** Between the lamps of the tail: the line of instruction, letters of 32, centred. */
    val LETTERING = CargoBox(52f, 10f, 304f, 44f)

    /** The sign of the pace is as wide as its words, centred at [CENTER]; the place to touch it is larger. */
    const val SIGN_TOP = 594f
    const val SIGN_HEIGHT = 30f
    val SIGN_TOUCH = CargoBox(CENTER - 100f, BOARD - 50f, 200f, 50f)

    /** Crates of the next piece. Its box is at the right of the score cell, 16 from the edge, centred in the height. */
    const val NEXT_CELL = 23f
    const val NEXT_WIDTH = 4 * NEXT_CELL
    const val NEXT_HEIGHT = 2 * NEXT_CELL

    private const val OUTLINE_INSET = 2f
    private const val OUTLINE_RADIUS = 6f

    /** Top left corner of a place of the field. */
    fun place(cell: CargoCell) = CargoPoint(FIELD.x + cell.column * CELL, FIELD.y + cell.row * CELL)

    /** Top left corners of the crates of the next piece inside its box, against the right side. */
    fun next(piece: CargoPiece): List<CargoPoint> = piece.cells().map {
        CargoPoint(NEXT_WIDTH - (piece.width() - it.column) * NEXT_CELL, (NEXT_HEIGHT - piece.height() * NEXT_CELL) / 2 + it.row * NEXT_CELL)
    }

    fun touchesSign(x: Float, y: Float) =
        x >= SIGN_TOUCH.x && x < SIGN_TOUCH.x + SIGN_TOUCH.width && y >= SIGN_TOUCH.y && y < SIGN_TOUCH.y + SIGN_TOUCH.height

    /** The light from the falling piece down to its landing place, one lane for each column, from the left. */
    fun lanes(game: CargoGame): List<CargoBox> = game.cells.map { it.column }.distinct().sorted().mapNotNull { column ->
        val top = game.cells.filter { it.column == column }.maxOf { it.row } + 1
        val bottom = game.landingCells.filter { it.column == column }.minOf { it.row }
        val start = place(CargoCell(top, column))
        if (bottom > top) CargoBox(start.x, start.y, CELL, (bottom - top) * CELL) else null
    }

    /** The line just inside a piece, clockwise. [cells] are the crates of one piece in reading order. */
    fun outline(cells: List<CargoCell>): List<CargoCorner> {
        val sides = HashMap<CargoCell, CargoCell>()
        for (cell in cells) {
            val (row, column) = cell
            val right = CargoCell(row, column + 1)
            val below = CargoCell(row + 1, column)
            val across = CargoCell(row + 1, column + 1)
            if (CargoCell(row - 1, column) !in cells) sides[cell] = right
            if (right !in cells) sides[right] = across
            if (below !in cells) sides[across] = below
            if (CargoCell(row, column - 1) !in cells) sides[below] = cell
        }
        val start = cells.firstOrNull() ?: return emptyList()
        val points = generateSequence(start) { point -> sides[point].takeIf { it != start } }.toList()
        return points.indices.mapNotNull { i ->
            val point = points[i]
            val before = points[(i + points.size - 1) % points.size]
            val after = points[(i + 1) % points.size]
            val inX = (point.column - before.column).sign
            val inY = (point.row - before.row).sign
            val outX = (after.column - point.column).sign
            val outY = (after.row - point.row).sign
            if (inX == outX && inY == outY) return@mapNotNull null
            val edge = place(point)
            val x = edge.x - (inY + outY) * OUTLINE_INSET
            val y = edge.y + (inX + outX) * OUTLINE_INSET
            CargoCorner(
                from = CargoPoint(x - inX * OUTLINE_RADIUS, y - inY * OUTLINE_RADIUS),
                corner = CargoPoint(x, y),
                to = CargoPoint(x + outX * OUTLINE_RADIUS, y + outY * OUTLINE_RADIUS),
            )
        }
    }
}
