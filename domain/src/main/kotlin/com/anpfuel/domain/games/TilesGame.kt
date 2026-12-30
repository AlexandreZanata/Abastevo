package com.anpfuel.domain.games

/** The saved text keeps the first letter, and the first direction wins a tie of the hint. */
enum class TilesMove {
    LEFT, RIGHT, UP, DOWN;

    internal val letter = name[0]

    /** The cell of place [i] in [line], counted from the side that the plates go to. */
    internal fun cell(line: Int, i: Int): Int = when (this) {
        LEFT -> line * TilesRules.SIDE + i
        RIGHT -> line * TilesRules.SIDE + 3 - i
        UP -> i * TilesRules.SIDE + line
        DOWN -> (3 - i) * TilesRules.SIDE + line
    }
}

/** One plate of the last move, with its [value] before it. [from] equals [to] when it stood still. */
data class TilesSlide(val from: Int, val to: Int, val value: Int, val joined: Boolean)

/** B-BR-GAME-10 and B-BR-GAME-11: 2048. The seed and the moves are the whole game. */
class TilesGame private constructor(
    val seed: Int,
    private val history: String,
    private val random: Int,
    private val cells: IntArray,
    val score: Int,
    /** Every plate that was on the board before the last move; the two plates of a join end in one cell. */
    val slides: List<TilesSlide>,
    /** Where plates entered after the last move, or at the start. */
    val entered: List<Int>,
) : SavedGame {
    /** 16 values in reading order; 0 is an empty place. */
    val board: List<Int> = cells.asList()
    val moves: Int get() = history.length
    val largest: Int get() = cells.max()
    val reached: Boolean get() = largest >= GOAL
    override val isStarted: Boolean get() = history.isNotEmpty()
    override val isOver: Boolean get() = TilesMove.entries.none(::canMove)

    fun canMove(move: TilesMove): Boolean = TilesRules.canMove(cells, move)

    fun play(move: TilesMove): TilesGame? = playAll("${move.letter}")

    /** Plays the game again up to the last move, so the random sequence goes back too. */
    fun undo(): TilesGame? = if (isStarted) start(seed).playAll(history.dropLast(1)) else null

    /** The best direction for the player, or null at the end. */
    fun hint(): TilesMove? = TilesHint.best(cells)

    /** The number of moves shows when a text was cut. */
    override fun encode(): String = "$VERSION;${seed.toUInt()};$moves;$history"

    override fun equals(other: Any?): Boolean = other is TilesGame && seed == other.seed && history == other.history

    override fun hashCode(): Int = 31 * seed + history.hashCode()

    /** Null when one of the [letters] is not a move that changes the board. */
    private fun playAll(letters: String): TilesGame? {
        val next = cells.copyOf()
        val dice = GameRandom(random)
        var points = score
        var places = entered
        val last = mutableListOf<TilesSlide>()
        letters.forEachIndexed { i, letter ->
            val move = TilesMove.entries.find { it.letter == letter } ?: return null
            val gained = TilesRules.slide(next, move, last.takeIf { i == letters.lastIndex })
            if (gained < 0) return null
            points += gained
            places = listOf(TilesRules.deal(next, dice))
        }
        return TilesGame(seed, history + letters, dice.state, next, points, last, places)
    }

    companion object {
        const val GOAL = 2048
        private const val VERSION = "1"

        /** No game gets near it: the plates of a full board sum less than 2^18 and every move adds 2 or 4. */
        private const val MAX_TEXT = 200_000

        fun start(seed: Int): TilesGame {
            val random = GameRandom(seed)
            val cells = IntArray(TilesRules.CELLS)
            val entered = List(2) { TilesRules.deal(cells, random) }
            return TilesGame(seed, "", random.state, cells, 0, emptyList(), entered)
        }

        fun decode(text: String): TilesGame? {
            if (text.length > MAX_TEXT) return null
            val parts = text.split(";", limit = 5)
            if (parts.size != 4 || parts[0] != VERSION || parts[2] != "${parts[3].length}") return null
            val seed = parts[1].toUIntOrNull()?.takeIf { "$it" == parts[1] } ?: return null
            return start(seed.toInt()).playAll(parts[3])
        }
    }
}

/** The rules on a plain board, for the game and for the search of the hint. */
internal object TilesRules {
    const val SIDE = 4
    const val CELLS = SIDE * SIDE

    /** Moves the plates of [board] and returns the points, or -1 when nothing changed. */
    fun slide(board: IntArray, move: TilesMove, slides: MutableList<TilesSlide>? = null): Int {
        var points = 0
        var changed = false
        for (line in 0 until SIDE) {
            var filled = 0
            var canJoin = false
            for (i in 0 until SIDE) {
                val from = move.cell(line, i)
                val value = board[from]
                if (value == 0) continue
                val joins = canJoin && board[move.cell(line, filled - 1)] == value
                if (!joins) filled++
                val to = move.cell(line, filled - 1)
                board[from] = 0
                board[to] = if (joins) 2 * value else value
                if (joins) {
                    points += 2 * value
                    slides?.let { it[it.lastIndex] = it.last().copy(joined = true) }
                }
                slides?.add(TilesSlide(from, to, value, joins))
                changed = changed || from != to
                canJoin = !joins
            }
        }
        return if (changed) points else -1
    }

    fun canMove(board: IntArray, move: TilesMove): Boolean = (0 until SIDE).any { line ->
        (1 until SIDE).any { i ->
            val value = board[move.cell(line, i)]
            val ahead = board[move.cell(line, i - 1)]
            value != 0 && (ahead == 0 || ahead == value)
        }
    }

    /** One plate enters; returns its cell. A start and a move always leave an empty place. */
    fun deal(board: IntArray, random: GameRandom): Int {
        var before = random.next(board.count { it == 0 })
        val cell = board.indices.first { board[it] == 0 && before-- == 0 }
        board[cell] = if (random.next(10) == 0) 4 else 2
        return cell
    }
}
