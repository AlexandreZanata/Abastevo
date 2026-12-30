package com.anpfuel.domain.games

/** What was touched. [index] is a position in [SolitaireGame.cardsAt]. */
data class SolitaireSpot(val place: SolitairePlace, val index: Int)

/**
 * The approved page in units of a table [GameTableFit.WIDTH] wide. Heights count from the top of the table with its title;
 * without the title everything stands [TITLE] higher.
 */
object SolitaireTable {
    /** The big lettering and the room above it. */
    const val TITLE = 92f
    const val BOARD = 542f
    const val LETTERING_TOP = 48f
    const val INSTRUCTION_TOP = 93f

    /** The picture of the empty tray with its rail and shadow, as wide as the table. */
    const val PICTURE_TOP = 145f
    const val PICTURE_HEIGHT = 489f
    const val TRAY_LEFT = 8f
    const val TRAY_TOP = 157f
    const val TRAY_WIDTH = 396f
    const val TRAY_HEIGHT = 456f

    const val CARD_WIDTH = 52f
    const val CARD_HEIGHT = 81.9f
    const val ROW_TOP = 169f
    const val COLUMN_TOP = 283f

    /** The picture of an empty suit pile, around the place of its card. */
    const val SLOT_SIZE = 91f
    const val SLOT_LEFT = -19.5f
    const val SLOT_TOP = -4.5f

    /** Words under the stock, the waste and, as one line, the suit piles, each centred on its places. */
    const val LABEL_TOP = 256f
    const val PILES_CENTER = 290f

    /** The number of cards in the stock, inside its card. */
    const val COUNT_SIZE = 37f
    const val COUNT_LEFT = 7.5f
    const val COUNT_TOP = 22.5f

    /** How far each edge below a card stands out: see [edges]. */
    const val EDGE_X = 0.4f
    const val EDGE_Y = 0.75f

    private const val MARGIN = 12f
    private const val GAP = 4f
    private const val PITCH = CARD_WIDTH + GAP
    private const val RAIL = 8f

    /** Between the words of the upper row and the columns. */
    private const val HALF = 279f

    private const val OPEN_STEP = 48f
    private const val CLOSED_STEP = 10f
    private const val CLOSED_LEAST = 4f

    /** The part of a card with its whole number and suit. */
    private const val NUMBER_STRIP = 26f
    private const val ROOM = TRAY_TOP + TRAY_HEIGHT - 5f - COLUMN_TOP - CARD_HEIGHT

    /** As far as a finger may slip in a touch. A finger that goes on takes the card. */
    const val SLIP = 16f

    /** Less than this part of a card over a place is no drop there. */
    private const val LEAST_DROP = CARD_WIDTH * CARD_HEIGHT / 4

    fun left(place: SolitairePlace): Float = MARGIN + PITCH * when (place) {
        SolitairePlace.Stock -> 0
        SolitairePlace.Waste -> 1
        is SolitairePlace.Pile -> place.index + 3
        is SolitairePlace.Column -> place.index
    }

    /**
     * The top of every card of a column, closed ones first. A long column first closes the open cards up to [NUMBER_STRIP], then
     * the closed ones up to [CLOSED_LEAST], and only then hides part of the numbers: never under 18 units, with 6 closed and
     * 13 open cards. A division by zero gives endless room, which the limits cut.
     */
    fun tops(column: SolitaireColumn): List<Float> {
        val closed = column.closed.size
        val covered = column.open.size - 1
        val closedStep = ((ROOM - covered * NUMBER_STRIP) / closed).coerceIn(CLOSED_LEAST, CLOSED_STEP)
        val openStep = minOf(OPEN_STEP, (ROOM - closed * closedStep) / covered)
        return List(closed + column.open.size) { COLUMN_TOP + minOf(it, closed) * closedStep + maxOf(it - closed, 0) * openStep }
    }

    /** How many edges show the thickness of a heap. Edge i, from 1, stands i times [EDGE_X] to the right and i times [EDGE_Y] lower. */
    fun edges(game: SolitaireGame, place: SolitairePlace): Int = when (place) {
        SolitairePlace.Stock -> minOf(game.stock.size / 2, 5)
        SolitairePlace.Waste -> (game.waste.size - 1).coerceIn(0, 4)
        is SolitairePlace.Pile -> (game.piles[place.index] - 1).coerceIn(0, 3)
        is SolitairePlace.Column -> 0
    }

    /** The places share the whole tray and its rail. The closed cards of a column count as its first open card, the room below as its last. */
    fun hit(game: SolitaireGame, x: Float, y: Float): SolitaireSpot? {
        if (x !in 0f..GameTableFit.WIDTH || y !in TRAY_TOP - RAIL..TRAY_TOP + TRAY_HEIGHT + RAIL) return null
        val at = ((x - MARGIN + GAP / 2) / PITCH).toInt().coerceIn(0, 6)
        if (y < HALF) {
            return when (at) {
                0 -> SolitaireSpot(SolitairePlace.Stock, 0)
                1 -> SolitaireSpot(SolitairePlace.Waste, 0)
                2 -> null
                else -> SolitaireSpot(SolitairePlace.Pile(at - 3), 0)
            }
        }
        val column = game.columns[at]
        val open = tops(column).drop(column.closed.size)
        return SolitaireSpot(SolitairePlace.Column(at), open.indexOfLast { y >= it }.coerceAtLeast(0))
    }

    /**
     * Where a card or run goes when it is let go with its first card at [left], [top]: the legal place that it covers most.
     * A column counts down to the end of the tray. The four suit piles count as one place, because only one of them can take a card.
     */
    fun drop(game: SolitaireGame, from: SolitairePlace, index: Int, left: Float, top: Float): SolitairePlace? {
        fun covered(to: SolitairePlace): Float {
            val isPile = to is SolitairePlace.Pile
            val x = left(if (isPile) SolitairePlace.Pile(0) else to) - GAP / 2
            val y = if (isPile) TRAY_TOP - RAIL else HALF
            val width = minOf(left + CARD_WIDTH, x + PITCH * if (isPile) 4 else 1) - maxOf(left, x)
            val height = minOf(top + CARD_HEIGHT, if (isPile) HALF else TRAY_TOP + TRAY_HEIGHT + RAIL) - maxOf(top, y)
            return if (width > 0 && height > 0) width * height else 0f
        }
        return game.targets(from, index).filter { covered(it) >= LEAST_DROP }.maxByOrNull(::covered)
    }
}
