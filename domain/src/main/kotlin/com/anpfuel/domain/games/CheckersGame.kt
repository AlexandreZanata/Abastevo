package com.anpfuel.domain.games

/** The player has the red caps, on the near side; the phone has the cream caps, on the far side. */
enum class CheckersSide {
    PLAYER, PHONE;

    val other: CheckersSide get() = if (this == PLAYER) PHONE else PLAYER
}

enum class CheckersPiece(val side: CheckersSide, val isKing: Boolean) {
    PLAYER_MAN(CheckersSide.PLAYER, false),
    PLAYER_KING(CheckersSide.PLAYER, true),
    PHONE_MAN(CheckersSide.PHONE, false),
    PHONE_KING(CheckersSide.PHONE, true),
}

/** B-BR-GAME-41. [DRAW_KINGS]: twenty moves of each side with kings only and no capture. */
enum class CheckersResult { PLAYER_WINS, PHONE_WINS, DRAW_KINGS, DRAW_REPETITION }

/**
 * One whole move. A square is 8 * row + column, from 0 (far left) to 63 (near right). [path] has every square where the
 * piece lands and [taken] every piece it passes over, both in order.
 */
data class CheckersMove(val from: Int, val path: List<Int>, val taken: List<Int>) {
    val to: Int get() = path.lastOrNull() ?: from

    /** The names of the squares, start first: "c3d4". */
    val text: String get() = (listOf(from) + path).joinToString("") { "${'a' + it % 8}${8 - it / 8}" }

    /** Ways that start, end and take the same are one move. */
    internal val end: List<Int> get() = listOf(from, to) + taken.sorted()
}

/**
 * A move while the player enters it: the piece, where it landed and what it took so far, and the squares where it may
 * land [next]. [move] is there when the move is whole.
 */
data class CheckersEntry(val from: Int, val path: List<Int>, val taken: List<Int>, val next: List<Int>, val move: CheckersMove?)

/** The pieces as bit boards (see [CheckersMoves]) and the side that moves. */
internal data class CheckersPosition(val player: Long, val phone: Long, val kings: Long, val turn: CheckersSide) {
    private val isPlayer get() = turn == CheckersSide.PLAYER
    val own: Long get() = if (isPlayer) player else phone
    val foe: Long get() = if (isPlayer) phone else player

    fun pieceAt(square: Int): CheckersPiece? {
        val bit = 1L shl square
        val isKing = kings and bit != 0L
        return when {
            player and bit != 0L -> if (isKing) CheckersPiece.PLAYER_KING else CheckersPiece.PLAYER_MAN
            phone and bit != 0L -> if (isKing) CheckersPiece.PHONE_KING else CheckersPiece.PHONE_MAN
            else -> null
        }
    }

    /** Every way that the rules allow, also those that end the same. */
    fun ways(): List<CheckersMove> {
        val ways = ArrayList<CheckersMove>()
        CheckersMoves(ways).fill(own, foe, kings, isPlayer)
        return ways
    }

    fun after(move: CheckersMove): CheckersPosition {
        val from = 1L shl move.from
        val to = 1L shl move.to
        val taken = move.taken.fold(0L) { bits, square -> bits or (1L shl square) }
        val mine = CheckersMoves.moved(own, from, to)
        val left = foe and taken.inv()
        val crowned = CheckersMoves.crowned(kings, from, to, taken, isPlayer)
        return CheckersPosition(if (isPlayer) mine else left, if (isPlayer) left else mine, crowned, turn.other)
    }

    companion object {
        fun opening(turn: CheckersSide) =
            CheckersPosition(CheckersMoves.DARK and (0xFFFFFFL shl 40), CheckersMoves.DARK and 0xFFFFFFL, 0L, turn)
    }
}

/** Damas, Brazilian rules: B-BR-GAME-40 to 42. */
@ConsistentCopyVisibility
data class CheckersGame internal constructor(
    val opener: CheckersSide,
    val seed: Int,
    internal val position: CheckersPosition,
    val log: List<CheckersMove> = emptyList(),
    /** From the last capture or move of a man until now: only these positions can come again. */
    internal val recent: List<CheckersPosition> = listOf(position),
) : SavedGame {
    /** Every way the player can enter; empty when the game is over. */
    private val ways: List<CheckersMove>
    val result: CheckersResult?

    init {
        val all = position.ways()
        result = when {
            all.isEmpty() -> if (position.turn == CheckersSide.PLAYER) CheckersResult.PHONE_WINS else CheckersResult.PLAYER_WINS
            recent.count { it == position } >= 3 -> CheckersResult.DRAW_REPETITION
            recent.size > QUIET_LIMIT -> CheckersResult.DRAW_KINGS
            else -> null
        }
        ways = if (result == null) all else emptyList()
    }

    /** The legal moves of the side to move. */
    val moves: List<CheckersMove> = ways.distinctBy { it.end }

    val turn: CheckersSide get() = position.turn
    val lastMove: CheckersMove? get() = log.lastOrNull()
    override val isOver: Boolean get() = result != null

    /** 64 squares, far row first. */
    val board: List<CheckersPiece?> get() = List(64) { position.pieceAt(it) }

    fun count(side: CheckersSide): Int = (if (side == CheckersSide.PLAYER) position.player else position.phone).countOneBits()

    /** Null when the rules forbid it. */
    fun play(move: CheckersMove): CheckersGame? = play(move.from, move.path)

    private fun play(from: Int, path: List<Int>): CheckersGame? {
        val way = ways.firstOrNull { it.from == from && it.path == path } ?: return null
        val next = position.after(way)
        val isQuiet = way.taken.isEmpty() && position.pieceAt(from)?.isKing == true
        return CheckersGame(opener, seed, next, log + way, if (isQuiet) recent + next else listOf(next))
    }

    /** The squares of the pieces that may move. */
    val movable: List<Int> get() = ways.map { it.from }.distinct()

    /** Starts a move with the piece on [square]; null when it has none. */
    fun choose(square: Int): CheckersEntry? = entry(square, emptyList())

    /**
     * The next landing square, or the last one when it leaves a single move; null when [square] is neither. A second touch
     * on the piece itself, also where it waits in a capture, is never a short way around the board.
     */
    fun enter(entry: CheckersEntry, square: Int): CheckersEntry? {
        entry(entry.from, entry.path + square)?.let { return it }
        if (square == entry.from || square == entry.path.lastOrNull()) return null
        val whole = ways.filter { it.from == entry.from && it.to == square && it.path.take(entry.path.size) == entry.path }
        return if (whole.distinctBy { it.end }.size == 1) entry(entry.from, whole[0].path) else null
    }

    /** All ways have the same length, because only the largest captures count. */
    private fun entry(from: Int, path: List<Int>): CheckersEntry? {
        val open = ways.filter { it.from == from && it.path.take(path.size) == path }
        val first = open.firstOrNull() ?: return null
        val next = open.mapNotNull { it.path.getOrNull(path.size) }.distinct()
        return CheckersEntry(from, path, first.taken.take(path.size), next, if (next.isEmpty()) first else null)
    }

    /** Where the last move of the player is in the log; negative when there is none. */
    private val lastOwn = if (turn == CheckersSide.PLAYER) log.size - 2 else log.size - 1
    override val isStarted: Boolean get() = lastOwn >= 0

    /** A won game stays won: taking back its last move would let one victory count twice. */
    val canUndo: Boolean get() = isStarted && result != CheckersResult.PLAYER_WINS

    /** The last move of the player and the answer of the phone; never the opening of the phone alone. */
    fun undo(): CheckersGame? =
        if (canUndo) log.take(lastOwn).fold(start(opener, seed)) { game, move -> game.play(move) ?: return null } else null

    override fun encode(): String = "$VERSION;${opener.ordinal};${seed.toUInt()};${log.joinToString(" ") { it.text }}"

    companion object {
        /** Twenty moves of each side. */
        internal const val QUIET_LIMIT = 40
        private const val VERSION = "1"
        private const val MAX_TEXT = 200_000

        fun start(opener: CheckersSide, seed: Int) = CheckersGame(opener, seed, CheckersPosition.opening(opener))

        /** The player opens the first game; after that the opening alternates. */
        fun nextOpener(last: CheckersSide?): CheckersSide = last?.other ?: CheckersSide.PLAYER

        /** Plays the moves again; null when the text is not exactly what [encode] writes. */
        fun decode(text: String): CheckersGame? {
            if (text.length > MAX_TEXT) return null
            val parts = text.split(";", limit = 5)
            if (parts.size != 4 || parts[0] != VERSION) return null
            val opener = parts[1].toIntOrNull()?.let(CheckersSide.entries::getOrNull) ?: return null
            var game = start(opener, parts[2].toUIntOrNull()?.toInt() ?: return null)
            for (move in parts[3].split(" ")) {
                if (parts[3].isEmpty()) break
                val squares = squares(move) ?: return null
                game = game.play(squares[0], squares.drop(1)) ?: return null
            }
            return game.takeIf { it.encode() == text }
        }

        private fun squares(text: String): List<Int>? = text.chunked(2)
            .map { if (it.length == 2 && it[0] in 'a'..'h' && it[1] in '1'..'8') ('8' - it[1]) * 8 + (it[0] - 'a') else return null }
            .takeIf { it.size > 1 }
    }
}
