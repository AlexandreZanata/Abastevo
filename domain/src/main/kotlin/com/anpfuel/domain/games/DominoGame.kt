package com.anpfuel.domain.games

import kotlin.math.abs

enum class DominoSide {
    PLAYER, PHONE;

    val other: DominoSide get() = if (this == PLAYER) PHONE else PLAYER
}

enum class DominoEnd { LEFT, RIGHT }

/** One of the 28 tiles, the smaller number first. */
data class DominoTile(val a: Int, val b: Int) {
    val pips: Int get() = a + b
    val isDouble: Boolean get() = a == b

    fun has(number: Int): Boolean = a == number || b == number
    fun other(number: Int): Int = if (a == number) b else a

    companion object {
        val ALL: List<DominoTile> = (0..6).flatMap { a -> (a..6).map { DominoTile(a, it) } }
    }
}

/** A tile on the table, as the line of play reads from the left end to the right end. */
data class DominoLink(val left: Int, val right: Int) {
    val tile: DominoTile get() = DominoTile(minOf(left, right), maxOf(left, right))
    val isDouble: Boolean get() = left == right

    fun has(number: Int): Boolean = left == number || right == number
}

sealed interface DominoMove {
    data class Play(val tile: DominoTile, val end: DominoEnd) : DominoMove
    data object Draw : DominoMove
    data object Pass : DominoMove
}

/** What was done last in this round. [drawn] is the tile that came to the player; the phone keeps its own secret. */
data class DominoAction(val side: DominoSide, val move: DominoMove, val drawn: DominoTile? = null)

/** A finished round. [winner] is null in a tie; [isBlocked] when it ended with tiles in both hands. */
data class DominoRound(val winner: DominoSide?, val points: Int, val isBlocked: Boolean, val playerPips: Int, val phonePips: Int)

/**
 * One side of the table. [could] has, for each number from 0 to 6, how many tiles of the hand could have it, as far as the
 * other side can tell: all of them at the deal, none when the side draws or passes on that number, and one more for each
 * tile that comes from the pile.
 */
@ConsistentCopyVisibility
data class DominoSeat internal constructor(val hand: List<DominoTile>, val points: Int, internal val could: List<Int>) {
    val pips: Int get() = hand.sumOf { it.pips }

    internal fun lacking(ends: List<Int>) = copy(could = could.mapIndexed { number, count -> if (number in ends) 0 else count })

    internal fun drawing(tile: DominoTile) = copy(hand = hand + tile, could = could.map { it + 1 })

    /** Everybody knows which tile a side plays that has just drawn: the last one, because nothing else fitted. */
    internal fun playing(tile: DominoTile, hasDrawn: Boolean): DominoSeat {
        val rest = hand - tile
        return copy(hand = rest, could = could.mapIndexed { number, count ->
            if (hasDrawn || tile.has(number)) count - 1 else minOf(count, rest.size)
        })
    }
}

/**
 * B-BR-GAME-50 and 51: double six, the player against the phone, up to [GOAL] points. [play], [draw] and [pass] act for the
 * side that has the [turn]. A forbidden action returns null.
 */
@ConsistentCopyVisibility
data class DominoGame internal constructor(
    val seed: Int,
    val player: DominoSeat,
    val phone: DominoSeat,
    /** The first tile is the next one to come. */
    val pile: List<DominoTile>,
    val turn: DominoSide,
    /** The side that opened this round. */
    val opener: DominoSide,
    /** The only tile that may open the first round of a match, until it is played. */
    val openingTile: DominoTile?,
    val roundsPlayed: Int,
    private val random: Int,
    val chain: List<DominoLink> = emptyList(),
    /** Where in the [chain] the tile lies that opened the round. */
    val start: Int = 0,
    val lastAction: DominoAction? = null,
    /** Null while the round is played. */
    val roundResult: DominoRound? = null,
    private val log: String = "",
) : SavedGame {
    override val isStarted: Boolean get() = log.isNotEmpty()
    override val isOver: Boolean get() = isMatchOver
    val isMatchOver: Boolean get() = matchWinner != null
    val matchWinner: DominoSide? get() = DominoSide.entries.firstOrNull { seat(it).points >= GOAL }

    /** The numbers at the left and the right end; none before the first tile. */
    val ends: List<Int> get() = if (chain.isEmpty()) emptyList() else listOf(chain.first().left, chain.last().right)

    val canDraw: Boolean get() = isStuck && pile.isNotEmpty()
    val canPass: Boolean get() = isStuck && pile.isEmpty()
    private val isStuck get() = roundResult == null && seat(turn).hand.all { playableEnds(it).isEmpty() }

    fun seat(side: DominoSide): DominoSeat = if (side == DominoSide.PLAYER) player else phone

    /** Where the side that has the turn may put this tile of its hand. The tile that opens a round goes to the RIGHT. */
    fun playableEnds(tile: DominoTile): List<DominoEnd> =
        if (roundResult == null && tile in seat(turn).hand) dominoEnds(tile, chain, openingTile) else emptyList()

    fun play(tile: DominoTile, end: DominoEnd): DominoGame? = act(DominoMove.Play(tile, end))

    /** One tile from the pile, only when nothing fits. */
    fun draw(): DominoGame? = act(DominoMove.Draw)

    /** Only when nothing fits and the pile is empty. */
    fun pass(): DominoGame? = act(DominoMove.Pass)

    fun act(move: DominoMove): DominoGame? = step(move)?.let { game ->
        game.copy(log = log + when (move) {
            is DominoMove.Play -> "${move.tile.a}${move.tile.b}${if (move.end == DominoEnd.LEFT) 'L' else 'R'}"
            DominoMove.Draw -> "D"
            DominoMove.Pass -> "P"
        })
    }

    /** Deals again after a finished round, until the match is over. */
    fun nextRound(): DominoGame? = dealtAgain()?.let { it.copy(log = log + "N") }

    /** What the phone does now; null when it is not its turn. */
    fun phoneAction(): DominoMove? = choice(DominoSide.PHONE)

    /** What the phone would do in the place of the player, with what the player may know. */
    fun hint(): DominoMove? = choice(DominoSide.PLAYER)

    private fun choice(side: DominoSide) = if (turn == side && roundResult == null) DominoPhone.choose(view(side)) else null

    internal fun view(side: DominoSide): DominoView {
        val other = seat(side.other)
        return DominoView(seat(side).hand, chain, openingTile, pile.size, other.hand.size, other.could)
    }

    override fun encode(): String = "$VERSION;${seed.toUInt()};$log"

    private fun step(move: DominoMove): DominoGame? = when (move) {
        is DominoMove.Play -> put(move)
        DominoMove.Draw -> if (canDraw) take(pile.first()) else null
        DominoMove.Pass -> if (canPass) after(move, seat(turn).lacking(ends)).copy(turn = turn.other) else null
    }

    private fun put(move: DominoMove.Play): DominoGame? {
        val (tile, end) = move
        if (end !in playableEnds(tile)) return null
        val links = when {
            chain.isEmpty() -> listOf(DominoLink(tile.a, tile.b))
            end == DominoEnd.LEFT -> listOf(DominoLink(tile.other(ends[0]), ends[0])) + chain
            else -> chain + DominoLink(ends[1], tile.other(ends[1]))
        }
        val hasDrawn = lastAction?.side == turn && lastAction.move == DominoMove.Draw
        return after(move, seat(turn).playing(tile, hasDrawn)).copy(
            chain = links,
            start = if (end == DominoEnd.LEFT) start + 1 else start,
            openingTile = null,
            turn = turn.other,
        ).counted()
    }

    private fun take(tile: DominoTile) =
        after(DominoMove.Draw, seat(turn).lacking(ends).drawing(tile), tile.takeIf { turn == DominoSide.PLAYER }).copy(pile = pile.drop(1))

    private fun after(move: DominoMove, seat: DominoSeat, drawn: DominoTile? = null): DominoGame {
        val action = DominoAction(turn, move, drawn)
        return if (turn == DominoSide.PLAYER) copy(player = seat, lastAction = action) else copy(phone = seat, lastAction = action)
    }

    /**
     * Closes the round when a hand is empty or when no tile that is left fits, because all seven tiles of both open numbers
     * are on the table. Then nobody draws the rest of the pile for nothing.
     */
    private fun counted(): DominoGame {
        val out = DominoSide.entries.firstOrNull { seat(it).hand.isEmpty() }
        if (out == null && ends.any { number -> chain.count { it.has(number) } < 7 }) return this
        val winner = out ?: when {
            player.pips == phone.pips -> null
            player.pips < phone.pips -> DominoSide.PLAYER
            else -> DominoSide.PHONE
        }
        val points = abs(player.pips - phone.pips)
        return copy(
            player = if (winner == DominoSide.PLAYER) player.copy(points = player.points + points) else player,
            phone = if (winner == DominoSide.PHONE) phone.copy(points = phone.points + points) else phone,
            roundsPlayed = roundsPlayed + 1,
            roundResult = DominoRound(winner, points, out == null, player.pips, phone.pips),
        )
    }

    private fun dealtAgain(): DominoGame? {
        if (roundResult == null || isMatchOver) return null
        return deal(seed, GameRandom(random), roundResult.winner ?: opener, player.points, phone.points, roundsPlayed)
    }

    companion object {
        const val GOAL = 100
        private const val HAND = 7
        private const val VERSION = "1"
        private const val MAX_TEXT = 200_000

        fun start(seed: Int): DominoGame = deal(seed, GameRandom(seed), null, 0, 0, 0)

        /** Player, phone, pile. Without an [opener] it is the holder of the highest double, or else of the heaviest tile. */
        private fun deal(seed: Int, random: GameRandom, opener: DominoSide?, playerPoints: Int, phonePoints: Int, rounds: Int): DominoGame {
            val tiles = random.shuffled(DominoTile.ALL)
            val hand = tiles.subList(0, HAND)
            val opening = if (opener == null) tiles.subList(0, 2 * HAND).maxByOrNull(::openingRank) else null
            val side = opener ?: if (opening in hand) DominoSide.PLAYER else DominoSide.PHONE
            val could = List(7) { HAND }
            return DominoGame(
                seed = seed,
                player = DominoSeat(hand.toList(), playerPoints, could),
                phone = DominoSeat(tiles.subList(HAND, 2 * HAND).toList(), phonePoints, could),
                pile = tiles.drop(2 * HAND),
                turn = side,
                opener = side,
                openingTile = opening,
                roundsPlayed = rounds,
                random = random.state,
            )
        }

        /** Of two tiles with the same points, the one with the higher number is the heavier. */
        private fun openingRank(tile: DominoTile): Int = (if (tile.isDouble) 1000 else 0) + 10 * tile.pips + tile.b

        /** The seed and all the actions, played again: "36L" is a play, D a draw, P a pass and N the next round. */
        fun decode(text: String): DominoGame? {
            if (text.length > MAX_TEXT) return null
            val parts = text.split(";", limit = 4)
            if (parts.size != 3 || parts[0] != VERSION) return null
            val seed = parts[1].toUIntOrNull()?.takeIf { "$it" == parts[1] } ?: return null
            val log = parts[2]
            var game = start(seed.toInt())
            var at = 0
            while (at < log.length) {
                val move = when (log[at]) {
                    'N' -> null
                    'D' -> DominoMove.Draw
                    'P' -> DominoMove.Pass
                    else -> playAt(log, at) ?: return null
                }
                game = (if (move == null) game.dealtAgain() else game.step(move)) ?: return null
                at += if (move is DominoMove.Play) 3 else 1
            }
            return game.copy(log = log)
        }

        private fun playAt(log: String, at: Int): DominoMove.Play? {
            if (at + 2 >= log.length) return null
            val end = when (log[at + 2]) {
                'L' -> DominoEnd.LEFT
                'R' -> DominoEnd.RIGHT
                else -> return null
            }
            return DominoMove.Play(DominoTile(log[at] - '0', log[at + 1] - '0'), end)
        }
    }
}

internal fun dominoEnds(tile: DominoTile, chain: List<DominoLink>, openingTile: DominoTile?): List<DominoEnd> = when {
    openingTile != null && tile != openingTile -> emptyList()
    chain.isEmpty() -> listOf(DominoEnd.RIGHT)
    else -> DominoEnd.entries.filter { tile.has(if (it == DominoEnd.LEFT) chain.first().left else chain.last().right) }
}
