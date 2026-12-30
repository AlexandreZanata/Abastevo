package com.anpfuel.domain.games

/** Where things are on the table of 412 units (B-BR-GAME-07), as on the approved page. y counts from the top of the table. */
object CheckersTable {
    /** Height of the lettering, which leaves when there is no room, and of all the rest. */
    const val TITLE = 68f
    const val BOARD = 548f

    const val TITLE_BASELINE = 60f
    const val LINE_TOP = 77f
    const val LINE_HEIGHT = 24f

    /** The picture of the board with its frame has the full width. */
    const val PICTURE_TOP = 112f
    const val PICTURE_HEIGHT = 444f

    const val LEFT = 22f
    const val TOP = 146f
    const val CELL = 46f
    const val CAP = 47f

    /** Marks around the middle of a square: ring of a piece, ring and dot of a landing square. */
    const val PIECE_RING = 21f
    const val LANDING_RING = 17f
    const val LANDING_DOT = 9f

    const val WON_TOP = 548f
    const val WON_CAPS_TOP = 570f
    const val WON_CAP = 38f

    fun centerX(square: Int): Float = LEFT + CELL * (square % 8) + CELL / 2

    fun centerY(square: Int): Float = TOP + CELL * (square / 8) + CELL / 2

    /** The nearest dark square, so each one takes 65 units; null more than half a square outside the board. */
    fun squareAt(x: Float, y: Float): Int? {
        val edge = CELL / 2
        if (x < LEFT - edge || x > LEFT + 8 * CELL + edge || y < TOP - edge || y > TOP + 8 * CELL + edge) return null
        return (0..63).filter { (it / 8 + it % 8) % 2 == 1 }.minByOrNull {
            val dx = x - centerX(it)
            val dy = y - centerY(it)
            dx * dx + dy * dy
        }
    }

    /** The caps that the player won stand in one centred row; from the tenth on they overlap a little. */
    fun wonCapLeft(index: Int, count: Int): Float {
        val step = if (count > 1) minOf(WON_CAP + 1, (8 * CELL - WON_CAP) / (count - 1)) else 0f
        return GameTableFit.WIDTH / 2 - (step * (count - 1) + WON_CAP) / 2 + step * index
    }
}
