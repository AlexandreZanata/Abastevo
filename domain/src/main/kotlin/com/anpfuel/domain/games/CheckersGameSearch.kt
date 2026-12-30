package com.anpfuel.domain.games

import kotlin.math.abs

/**
 * How well the phone plays (B-BR-GAME-42): the most positions it looks at, how many moves ahead, and how many points
 * below the best a move may be and still be played (a man is worth 100).
 */
enum class CheckersLevel(internal val nodes: Int, internal val depth: Int, internal val slack: Int) {
    EASY(1_000, 2, 40),
    MEDIUM(4_000, 6, 10),
    HARD(60_000, 40, 3),
}

/** The move of the phone for the side to move; null when the game is over. The same game always gives the same move. */
fun CheckersGame.best(level: CheckersLevel): CheckersMove? = if (isOver) null else CheckersSearch(this, level).best()

/** "Dica": the best move that the phone can find for the player. */
fun CheckersGame.hint(): CheckersMove? = best(CheckersLevel.HARD)

/**
 * Alpha-beta that goes one move deeper at a time until it has seen [CheckersLevel.nodes] positions. A capture does not
 * use up depth, so a line never stops in the middle of an exchange.
 */
internal class CheckersSearch(private val game: CheckersGame, private val level: CheckersLevel) {
    var nodes = 0
        private set

    /** The last depth that it finished. */
    var depth = 0
        private set
    private var isStopped = false

    /** The positions from the last capture or move of a man to the one on the search, each seen by its side to move. */
    private val root = game.recent.size - 1
    private val lists = Array(level.depth + MAX_CAPTURES + 1) { CheckersMoves() }
    private val own = LongArray(root + lists.size + 1)
    private val foe = LongArray(own.size)
    private val kings = LongArray(own.size)
    private val quiet = IntArray(own.size)

    /** Moves that refuted others before are tried first. */
    private val liked = IntArray(64 * 64)

    fun best(): CheckersMove {
        val moves = game.moves
        if (moves.size == 1) return moves[0]
        game.recent.forEachIndexed { at, position ->
            own[at] = position.own
            foe[at] = position.foe
            kings[at] = position.kings
            quiet[at] = at
        }
        val up = game.turn == CheckersSide.PLAYER
        lists[0].fill(own[root], foe[root], kings[root], up)
        var scores = IntArray(moves.size)
        while (depth < level.depth && scores.max() in -SURE..SURE) scores = deeper(scores, up) ?: break
        val top = scores.max()
        val least = if (abs(top) > SURE) top else top - level.slack
        val good = moves.indices.filter { scores[it] >= least }
        return moves[good[GameRandom(game.seed xor (game.log.size + 1) * SPREAD).next(good.size)]]
    }

    /** The value of every first move, one move deeper; null when the limit came first. */
    private fun deeper(scores: IntArray, up: Boolean): IntArray? {
        val found = IntArray(scores.size)
        var top = -WIN
        for (i in scores.indices.sortedWith(compareByDescending<Int> { scores[it] }.thenBy { it })) {
            found[i] = value(lists[0], i, root, up, depth + 1, top - level.slack - 1, WIN)
            if (isStopped) return null
            top = maxOf(top, found[i])
        }
        depth++
        return found
    }

    /** The value of move [i] for the side that makes it. */
    private fun value(moves: CheckersMoves, i: Int, at: Int, up: Boolean, depth: Int, low: Int, high: Int): Int {
        val from = 1L shl moves.from[i]
        val to = 1L shl moves.to[i]
        val taken = moves.taken[i]
        own[at + 1] = foe[at] and taken.inv()
        foe[at + 1] = CheckersMoves.moved(own[at], from, to)
        kings[at + 1] = CheckersMoves.crowned(kings[at], from, to, taken, up)
        quiet[at + 1] = if (taken == 0L && kings[at] and from != 0L) quiet[at] + 1 else 0
        return -search(at + 1, !up, if (taken == 0L) depth - 1 else depth, -high, -low)
    }

    private fun search(at: Int, up: Boolean, depth: Int, low: Int, high: Int): Int {
        if (nodes == level.nodes) {
            isStopped = true
            return 0
        }
        nodes++
        if (quiet[at] >= CheckersGame.QUIET_LIMIT || isRepeated(at)) return 0
        val moves = lists[at - root]
        if (!moves.captures(own[at], foe[at], kings[at])) {
            if (depth <= 0) return worth(own[at], foe[at], kings[at], up)
            moves.steps(own[at], foe[at], kings[at], up)
            if (moves.size == 0) return at - root - WIN
        }
        var best = -WIN
        for (i in 0 until moves.size) {
            moves.swap(i, likedMost(moves, i))
            val score = value(moves, i, at, up, depth, maxOf(low, best), high)
            if (isStopped) return 0
            if (score > best) best = score
            if (best >= high) {
                liked[moves.from[i] * 64 + moves.to[i]] += (depth + 1) * (depth + 1)
                break
            }
        }
        return best
    }

    /** One return is already worth a draw, so a side that is winning looks for another way. */
    private fun isRepeated(at: Int): Boolean {
        var old = at - 4
        while (old >= at - quiet[at]) {
            if (own[old] == own[at] && foe[old] == foe[at] && kings[old] == kings[at]) return true
            old -= 2
        }
        return false
    }

    private fun likedMost(moves: CheckersMoves, start: Int): Int {
        var found = start
        var most = -1
        for (i in start until moves.size) {
            val score = liked[moves.from[i] * 64 + moves.to[i]]
            if (score > most) {
                most = score
                found = i
            }
        }
        return found
    }

    private fun worth(own: Long, foe: Long, kings: Long, up: Boolean): Int {
        val ahead = own.countOneBits() - foe.countOneBits()
        // Who is ahead wants fewer pieces on the board.
        val trade = ahead * (24 - own.countOneBits() - foe.countOneBits())
        return pieces(own, kings, up) - pieces(foe, kings, !up) + 2 * trade
    }

    private fun pieces(own: Long, kings: Long, up: Boolean): Int {
        val men = (own and kings.inv()).let { if (up) it else java.lang.Long.reverseBytes(it) }
        return 100 * men.countOneBits() + 300 * (own and kings).countOneBits() +
            2 * (men and ROWS_1).countOneBits() + 4 * (men and ROWS_2).countOneBits() + 8 * (men and ROWS_4).countOneBits() +
            8 * (men and HOME).countOneBits() + 3 * (men and CENTRE).countOneBits() + 20 * (own and kings and ROAD).countOneBits()
    }

    private companion object {
        const val WIN = 20_000
        const val SURE = WIN - 1_000
        const val MAX_CAPTURES = 32
        const val SPREAD = -0x61c88647

        // For a side that walks up. The three sets add to 2 points for every row that a man walked.
        const val ROWS_1 = 0x00FF00FF00FF00FFL
        const val ROWS_2 = 0x0000FFFF0000FFFFL
        const val ROWS_4 = 0x00000000FFFFFFFFL
        const val HOME = 0xFFL shl 56
        const val CENTRE = 0x00003C3C3C3C0000L

        /** The long road from corner to corner, the best place for a king. */
        const val ROAD = 0x0102040810204080L
    }
}
