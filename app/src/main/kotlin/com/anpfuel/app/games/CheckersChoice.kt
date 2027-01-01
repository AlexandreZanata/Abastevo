package com.anpfuel.app.games

import com.anpfuel.domain.games.CheckersEntry
import com.anpfuel.domain.games.CheckersGame
import com.anpfuel.domain.games.CheckersMove
import com.anpfuel.domain.games.CheckersSide

/** One way that the chosen piece can go now: over the squares of [line] to its last one, where the player touches. [entry] is the move after it. */
internal class CheckersWay(val line: List<Int>, val taken: List<Int>, val entry: CheckersEntry) {
    val target: Int get() = line.last()
}

/** The piece that the player chose or that the hint names, and where it can go now. */
internal class CheckersChoice private constructor(
    private val game: CheckersGame,
    val entry: CheckersEntry,
    val ways: List<CheckersWay>,
    val isHint: Boolean = false,
) {
    /** Where the piece stands: a capture that has a choice on its way waits there. */
    val at: Int get() = entry.path.lastOrNull() ?: entry.from
    val isHalfway: Boolean get() = entry.path.isNotEmpty()

    /** The move after a touch of [square]; null when the piece cannot go there. */
    fun touch(square: Int): CheckersEntry? = ways.find { it.target == square }?.entry ?: game.enter(entry, square)?.let(game::onward)

    companion object {
        fun of(game: CheckersGame, entry: CheckersEntry): CheckersChoice {
            val done = entry.path.size
            val ways = game.steps(entry).map { CheckersWay(it.path.drop(done), it.taken.drop(done), it) }
            val choice = CheckersChoice(game, entry, ways)
            // Two ways to one square, or a way back to the piece itself: the first step tells which one the player wants.
            val isClear = ways.distinctBy { it.target }.size == ways.size && ways.none { it.target == choice.at }
            return if (isClear) choice else CheckersChoice(game, entry, ways.map { CheckersWay(it.line.take(1), it.taken.take(1), it.entry) })
        }

        fun hint(game: CheckersGame, move: CheckersMove): CheckersChoice? = game.choose(move.from)?.let { entry ->
            CheckersChoice(game, entry, listOf(CheckersWay(move.path, move.taken, CheckersEntry(move.from, move.path, move.taken, emptyList(), move))), isHint = true)
        }
    }
}

/** Where each next step of [entry] leads. Whole moves that end and take the same are one. */
private fun CheckersGame.steps(entry: CheckersEntry): List<CheckersEntry> = entry.next.mapNotNull { enter(entry, it) }.map(::onward)
    .distinctBy { if (it.move == null) it.path else listOf(it.path.last(), it.taken.toSet()) }

/** Goes on while every step leads to the same, because only a choice needs another touch. */
private fun CheckersGame.onward(entry: CheckersEntry): CheckersEntry = steps(entry).singleOrNull() ?: entry

internal val CheckersGame.isPlayerTurn: Boolean get() = turn == CheckersSide.PLAYER && !isOver

/** The rules want a capture now. */
internal val CheckersGame.mustTake: Boolean get() = moves.any { it.taken.isNotEmpty() }
