package com.anpfuel.domain.games

/** The five offline games, in the order of the games page. */
enum class GameId { TILES, CARGO, SOLITAIRE, CHECKERS, DOMINOES }

/** B-BR-GAME-02: xorshift32 with 32-bit wrap and a logical right shift. Zero starts as 1. */
class GameRandom(seed: Int) {
    var state: Int = if (seed == 0) 1 else seed
        private set

    fun next(bound: Int): Int {
        require(bound > 0)
        var x = state
        x = x xor (x shl 13)
        x = x xor (x ushr 17)
        x = x xor (x shl 5)
        state = x
        return Integer.remainderUnsigned(x, bound)
    }

    /** From the last item down to the second. */
    fun <T> shuffled(items: List<T>): List<T> {
        val list = items.toMutableList()
        for (i in list.lastIndex downTo 1) {
            val j = next(i + 1)
            val item = list[i]
            list[i] = list[j]
            list[j] = item
        }
        return list
    }
}

/** B-BR-GAME-03: a game that the device keeps between visits, as one line of text. */
interface SavedGame {
    /** At least one action was made, so there is something to lose. */
    val isStarted: Boolean
    val isOver: Boolean
    fun encode(): String
}

/** B-BR-GAME-05. Zero means that there is no record yet. */
object GameRecords {
    private const val MAX = 9_999_999

    fun sanitize(value: Int): Int = if (value in 0..MAX) value else 0

    /** [result] is the score, the rows, the seconds, or 1 for a won game or match. */
    fun next(game: GameId, previous: Int, result: Int): Int {
        val old = sanitize(previous)
        if (result !in 1..MAX) return old
        return when (game) {
            GameId.TILES, GameId.CARGO -> maxOf(old, result)
            GameId.SOLITAIRE -> if (old == 0) result else minOf(old, result)
            GameId.CHECKERS, GameId.DOMINOES -> minOf(old + 1, MAX)
        }
    }
}

/** B-BR-GAME-07: how a table of [WIDTH] units is placed in the room of the screen. */
data class GameTableFit(val scale: Float, val showsTitle: Boolean) {
    companion object {
        const val WIDTH = 412f
        const val MAX_SCALE = 1.6f

        /** The table may shrink to this part of the full width before the title leaves. */
        private const val KEEPS_TITLE = 0.9f

        /** [title] and [board] are heights in units; the board includes the line of instruction. */
        fun of(width: Float, height: Float, title: Float, board: Float): GameTableFit {
            val wide = minOf(width / WIDTH, MAX_SCALE).coerceAtLeast(0f)
            val whole = height / (title + board)
            if (whole >= wide * KEEPS_TITLE) return GameTableFit(minOf(wide, whole), true)
            return GameTableFit(minOf(wide, height / board).coerceAtLeast(0f), false)
        }
    }
}
