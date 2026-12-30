package com.anpfuel.domain.games

import com.anpfuel.domain.games.CheckersLevel.EASY
import com.anpfuel.domain.games.CheckersLevel.HARD
import com.anpfuel.domain.games.CheckersLevel.MEDIUM
import com.anpfuel.domain.games.CheckersSide.PHONE
import com.anpfuel.domain.games.CheckersSide.PLAYER
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNotEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class CheckersGameSearchTest {
    @Test fun `a single legal move needs no search`() {
        val search = CheckersSearch(checkers(PLAYER, "d4 a1", "c5 h8"), HARD)
        assertEquals("d4b6", search.best().text)
        assertEquals(0, search.nodes)
    }

    @Test fun `a finished game has no move`() {
        val game = checkers(PLAYER, "a3", "b4 c5")
        assertNull(game.best(EASY))
        assertNull(game.hint())
    }

    @Test fun `every level gives a man to take three`() {
        for (level in CheckersLevel.entries) for (seed in 1..10) {
            val game = checkers(PLAYER, "d2 f2 c1 e1 g1", "b8 b6 d6 d4 h4", seed)
            val given = game.play(game.best(level)!!)!!
            assertEquals("f2g3", given.lastMove?.text)
            val answered = given.play(given.moves.single())!!
            assertEquals(3, answered.best(level)?.taken?.size)
            // The same position seen from the other side.
            assertEquals("c7b6", checkers(PHONE, "g1 g3 e3 e5 a5", "e7 c7 f8 d8 b8", seed).best(level)?.text)
        }
    }

    @Test fun `no level gives a man for nothing`() {
        for (level in CheckersLevel.entries) for (seed in 1..20) {
            assertNotEquals("e3d4", checkers(PLAYER, "e3 b2 h2", "c5 b8 h8", seed).best(level)?.text)
        }
    }

    @Test fun `the same game has the same answer and other seeds open in other ways`() {
        for (level in CheckersLevel.entries) {
            val openings = (1..20).map { CheckersGame.start(PHONE, it).best(level)?.text }
            assertTrue(openings.toSet().size >= 3, "$openings")
            assertEquals(openings[4], CheckersGame.start(PHONE, 5).best(level)?.text)
        }
        assertEquals(CheckersGame.start(PLAYER, 9).best(HARD), CheckersGame.start(PLAYER, 9).hint())
    }

    @Test fun `the limit is a number of positions`() {
        for (level in CheckersLevel.entries) {
            val search = CheckersSearch(CheckersGame.start(PLAYER, 3), level)
            search.best()
            assertTrue(search.nodes <= level.nodes && search.depth in 2..level.depth, "$level ${search.nodes} ${search.depth}")
        }
    }

    @Test fun `a won ending is won and not repeated`() {
        for (phone in listOf("h8K", "b8K", "g3K")) {
            var game = checkers(PLAYER, "a1K c1K e1K g1K", phone)
            while (!game.isOver) game = game.play(game.best(HARD)!!)!!
            assertEquals(CheckersResult.PLAYER_WINS, game.result, "$phone ${game.log.size}")
        }
    }

    @Test fun `the hard level beats the easy one`() = assertEquals(12, wins(HARD, EASY, 1..6))

    @Test fun `the medium level beats the easy one`() = assertTrue(wins(MEDIUM, EASY, 1..12) >= 20)

    /** Each seed gives one game with each side. */
    private fun wins(strong: CheckersLevel, weak: CheckersLevel, seeds: IntRange): Int = seeds.sumOf { seed ->
        CheckersSide.entries.count { side ->
            var game = CheckersGame.start(CheckersSide.entries[seed % 2], seed)
            while (!game.isOver) game = game.play(game.best(if (game.turn == side) strong else weak)!!)!!
            game.result == if (side == PLAYER) CheckersResult.PLAYER_WINS else CheckersResult.PHONE_WINS
        }
    }
}
