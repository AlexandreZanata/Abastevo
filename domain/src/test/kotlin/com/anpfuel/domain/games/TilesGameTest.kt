package com.anpfuel.domain.games

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNotNull
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import kotlin.math.roundToInt

class TilesGameTest {
    @Test fun `shared cases`() {
        for ((rule, input, expected) in gameCases("tiles-v1")) {
            val parts = input.split(";")
            val actual = when (rule) {
                "slide" -> numbers(parts[0]).let { board ->
                    val slides = mutableListOf<TilesSlide>()
                    val points = TilesRules.slide(board, TilesMove.valueOf(parts[1]), slides)
                    "$points;${board.joinToString(" ")};${text(slides)}"
                }
                "can" -> numbers(input).let { board -> TilesMove.entries.filter { TilesRules.canMove(board, it) }.joinToString(" ") }
                "hint" -> TilesHint.best(numbers(input))?.name ?: "-"
                "decode" -> "${TilesGame.decode(input) != null}"
                "game" -> state(game(input))
                "undo" -> state(game(input).undo() ?: error(input))
                "swipe" -> TilesTable.swipe(parts[0].toFloat(), parts[1].toFloat())?.name ?: "-"
                "plate" -> parts.map(String::toInt).let { (cell, value) ->
                    listOf(TilesTable.plateX(cell), TilesTable.plateY(cell), TilesTable.numberSize(value), TilesTable.numberShift(value))
                        .joinToString(";") { "${(it * 10).roundToInt()}" }
                }
                else -> error(rule)
            }
            assertEquals(expected, actual, "$rule | $input")
        }
    }

    @Test fun `a new game has two plates and nothing to lose`() {
        for (seed in -300..300) {
            val game = TilesGame.start(seed)
            assertEquals(14, game.board.count { it == 0 })
            assertEquals(2, game.entered.distinct().size)
            assertTrue(game.entered.all { game.board[it] == 2 || game.board[it] == 4 })
            assertEquals(listOf(0, 0), listOf(game.score, game.moves))
            assertFalse(game.isStarted || game.isOver || game.reached)
            assertTrue(game.slides.isEmpty())
            assertNull(game.undo())
        }
    }

    @Test fun `one plate enters by the shared random sequence`() {
        for (seed in 0..200) {
            val random = GameRandom(seed)
            val board = IntArray(16)
            fun enter() {
                val empty = (0..15).filter { board[it] == 0 }
                val cell = empty[random.next(empty.size)]
                board[cell] = if (random.next(10) == 0) 4 else 2
            }
            repeat(2) { enter() }
            var game = TilesGame.start(seed)
            assertEquals(board.toList(), game.board)
            for (move in turns(seed, 40)) {
                game = game.play(move) ?: continue
                TilesRules.slide(board, move)
                enter()
                assertEquals(board.toList(), game.board)
            }
        }
    }

    @Test fun `every move keeps the plates and the points in order`() {
        for (seed in 1..60) {
            var game = TilesGame.start(seed)
            for (move in turns(seed, 2_000)) {
                val next = game.play(move)
                assertEquals(next != null, game.canMove(move))
                if (next == null) continue
                val entered = next.board[next.entered.single()]
                val plates = (0..15).filter { game.board[it] != 0 }
                assertEquals(game.board.sum() + entered, next.board.sum())
                assertEquals(plates, next.slides.map { it.from }.sorted())
                assertTrue(next.slides.all { game.board[it.from] == it.value })
                assertEquals(next.score - game.score, next.slides.filter { it.joined }.sumOf { it.value })
                for ((to, slides) in next.slides.groupBy { it.to }) {
                    assertEquals(if (slides[0].joined) 2 else 1, slides.size)
                    assertEquals(slides.sumOf { it.value }, next.board[to])
                }
                assertFalse(next.entered.single() in next.slides.map { it.to })
                assertEquals(game.moves + 1, next.moves)
                assertEquals(next.board.max(), next.largest)
                game = next
            }
            assertTrue(game.isOver)
            assertFalse(0 in game.board)
            assertTrue(TilesMove.entries.all { game.play(it) == null })
            assertNull(game.hint())
            assertSame(game, TilesGame.decode(game.encode()))
        }
    }

    @Test fun `undo goes back to the start and gives no new luck`() {
        for (seed in 1..20) {
            val line = generateSequence(TilesGame.start(seed)) { game -> TilesMove.entries.firstNotNullOfOrNull(game::play) }.take(60).toList()
            for ((before, after) in line.zipWithNext().reversed()) {
                assertSame(before, after.undo())
                assertSame(after, TilesMove.entries.firstNotNullOf(before::play))
                assertSame(before, TilesGame.decode(after.encode())?.undo())
            }
        }
    }

    @Test fun `a damaged text is no game`() {
        val game = played(7, 50)
        val text = game.encode()
        val letters = text.substringAfterLast(';')
        assertEquals("1;7;${game.moves};$letters", text)
        for (end in text.indices) assertNull(TilesGame.decode(text.take(end)))
        for (bad in listOf("$text ", "$text\n", "$text;", "${text}L", "\uFEFF$text", "2${text.drop(1)}", "1;\u0665;0;", "1;5;1;\u00e9", "1;5;2;\uD83D\uDE00"))
            assertNull(TilesGame.decode(bad))
        for (filler in listOf("L", "LURD", ";", "9", "1;")) {
            val long = filler.repeat(199_900 / filler.length)
            for (bad in listOf(long, "1;$long;0;", "1;5;$long;", "1;5;${long.length};$long", "1;5;${long.length};$long$long")) assertNull(TilesGame.decode(bad))
        }
    }

    @Test fun `a move that changes nothing is not a move in a saved text`() {
        for (seed in 1..100) {
            val game = played(seed, seed)
            val letters = game.encode().substringAfterLast(';')
            for (move in TilesMove.entries) {
                assertEquals(game.play(move), TilesGame.decode("1;$seed;${game.moves + 1};$letters${move.name[0]}"))
            }
        }
    }

    @Test fun `a game played only with hints reaches 1024`() {
        val largest = (1..10).map { seed ->
            var game = TilesGame.start(seed)
            while (game.largest < 1024) game = game.play(game.hint() ?: break)!!
            game.largest
        }
        assertTrue(largest.count { it >= 1024 } >= 9, "$largest")
    }

    private fun played(seed: Int, count: Int): TilesGame = turns(seed, count).fold(TilesGame.start(seed)) { game, move -> game.play(move) ?: game }

    private fun turns(seed: Int, count: Int): List<TilesMove> = GameRandom(seed xor 0x5EED).let { random -> List(count) { TilesMove.entries[random.next(4)] } }

    private fun assertSame(expected: TilesGame, actual: TilesGame?) {
        assertEquals(expected, actual)
        assertEquals(state(expected), actual?.let(::state))
        assertEquals(expected.encode(), actual?.encode())
    }

    private fun game(text: String) = TilesGame.decode(text) ?: error(text)

    private fun numbers(text: String) = text.split(" ").map(String::toInt).toIntArray()

    private fun text(slides: List<TilesSlide>) = slides.joinToString(" ") { "${it.from}-${it.to}:${it.value}${if (it.joined) "+" else ""}" }

    private fun state(game: TilesGame) = listOf(
        game.score, game.moves, game.largest, game.reached, game.isOver,
        game.board.joinToString(" "), game.entered.joinToString(" "), text(game.slides),
    ).joinToString(";")
}
