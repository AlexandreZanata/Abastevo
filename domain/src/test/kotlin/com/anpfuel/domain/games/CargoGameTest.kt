package com.anpfuel.domain.games

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNotNull
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class CargoGameTest {
    @Test fun `the shared cases`() {
        var game = CargoGame.start(1, CargoPace.CALM)
        for ((rule, input, expected) in gameCases("cargo-v1")) {
            val parts = input.split(";")
            val actual = when (rule) {
                "shape" -> CargoPiece.valueOf(parts[0]).cells(parts[1].toInt()).joinToString(" ") { "${it.row},${it.column}" }
                "interval" -> CargoPace.valueOf(parts[0]).let { pace -> parts[1].split(" ").joinToString(" ") { "${pace.interval(it.toInt())}" } }
                "start" -> CargoGame.start(parts[0].toUInt().toInt(), CargoPace.valueOf(parts[1])).also { game = it }.encode()
                "play" -> {
                    val (accepted, after) = play(game, input)
                    game = after
                    "$accepted ${game.landingRow} ${game.lastClosed.joinToString(",").ifEmpty { "-" }} ${game.encode()}"
                }
                "saved" -> CargoGame.decode(input)?.let { game = it; "kept" } ?: "dropped"
                "outline" -> {
                    val (turn, row, column) = parts.drop(1).map(String::toInt)
                    val cells = CargoPiece.valueOf(parts[0]).cells(turn).map { CargoCell(row + it.row, column + it.column) }
                    CargoTable.outline(cells).joinToString(" ") { c -> listOf(c.from, c.corner, c.to).joinToString(",") { "${it.x.toInt()},${it.y.toInt()}" } }
                }
                else -> error(rule)
            }
            assertEquals(expected, actual, "$rule | $input")
        }
    }

    // B-BR-GAME-20

    @Test fun `a new game has an empty truck and a piece in the middle of the first row`() {
        for (seed in 0..200) {
            val game = CargoGame.start(seed, CargoPace.NORMAL)
            assertEquals(126, game.grid.size)
            assertTrue(game.grid.all { it == null })
            assertEquals(listOf(0, 0, 0, 0, 0), listOf(game.turn, game.row, game.score, game.rows, game.placed))
            assertEquals(if (game.piece == CargoPiece.I4) 2 else 3, game.column)
            assertEquals(42, game.ticksToFall)
            assertFalse(game.isStarted || game.isOver)
        }
    }

    @Test fun `nine different pieces of three or four crates`() {
        assertEquals(9, CargoPiece.entries.size)
        assertEquals(9, CargoPiece.entries.map { piece -> (0..3).map { piece.cells(it) }.toSet() }.toSet().size)
        for (piece in CargoPiece.entries) for (turn in 0..3) {
            assertEquals(piece.name.last().digitToInt(), piece.cells(turn).toSet().size)
            assertEquals(0, piece.cells(turn).minOf { it.row })
            assertEquals(0, piece.cells(turn).minOf { it.column })
            assertEquals(piece.width(turn), piece.height((turn + 1) % 4))
        }
    }

    // B-BR-GAME-21

    @Test fun `one row falls at the last tick of the interval`() {
        for ((pace, interval) in listOf(CargoPace.CALM to 60, CargoPace.NORMAL to 42, CargoPace.FAST to 27)) {
            val game = CargoGame.start(7, pace)
            assertEquals(0, game.ticks(interval - 1).row)
            assertEquals(1, game.ticks(interval - 1).ticksToFall)
            val fallen = game.ticks(interval - 1).tick()
            assertEquals(1 to interval, fallen.row to fallen.ticksToFall)
            assertEquals(3, game.ticks(3 * interval).row)
        }
    }

    @Test fun `ticks one by one and together are the same`() {
        var single = CargoGame.start(5, CargoPace.FAST)
        val start = single
        repeat(2_000) { single = single.tick() }
        assertEquals(single, start.ticks(2_000))
        assertEquals(start, start.ticks(0))
        assertEquals(start, start.ticks(-5))
    }

    @Test fun `calm never speeds up and the others lose one tick for each five rows`() {
        assertEquals(listOf(60, 60), listOf(0, 9_999).map(CargoPace.CALM::interval))
        assertEquals(listOf(42, 42, 41, 25, 24, 24), listOf(0, 4, 5, 89, 90, 500).map(CargoPace.NORMAL::interval))
        assertEquals(listOf(27, 27, 26, 13, 12, 12), listOf(0, 4, 5, 74, 75, 500).map(CargoPace.FAST::interval))
    }

    @Test fun `a piece that cannot fall at its turn stays and the next one enters`() {
        val start = position(CargoPiece.O4, row = 12, column = 0, next = CargoPiece.I4)
        val game = start.ticks(60)
        assertEquals("OO......./OO.......", load(game))
        assertEquals(listOf(CargoPiece.I4, 0, 0, 2, 1), listOf(game.piece, game.turn, game.row, game.column, game.placed))
        assertEquals(0 to emptyList<Int>(), game.score to game.lastClosed)
        assertEquals("", load(start.ticks(59)))
    }

    @Test fun `one to four rows leave together and give their points`() {
        val rows = listOf("11111111.", "11111111.", "11111111.", "11111111.")
        for ((count, points) in listOf(1 to 100, 2 to 250, 3 to 450, 4 to 700)) {
            val lines = List(4 - count) { "1111111.." } + rows.take(count)
            val game = position(CargoPiece.I4, turn = 1, row = 10, column = 8, lines = lines, rows = 3, score = 300).ticks(60)
            assertEquals(points + 300 to count + 3, game.score to game.rows)
            assertEquals((14 - count until 14).toList(), game.lastClosed)
            assertEquals(List(4 - count) { "iiiiiii.I" }.joinToString("/"), load(game))
        }
    }

    @Test fun `rows apart leave together and the rest comes down as whole rows`() {
        val game = position(CargoPiece.I3, turn = 1, row = 11, column = 8, lines = listOf("1........", "11111111.", "1.111111.", "11111111."))
            .act(CargoAction.DROP)!!
        assertEquals(250 to listOf(11, 13), game.score to game.lastClosed)
        assertEquals("i......../i.iiiiiii", load(game))
    }

    @Test fun `the effect keeps the last rows until rows leave again`() {
        val game = position(CargoPiece.I3, row = 13, column = 6, lines = listOf("111111...")).act(CargoAction.DROP)!!
        assertEquals(listOf(13) to 1, game.lastClosed to game.rows)
        assertEquals(listOf(13) to 1, game.ticks(2_000).let { it.lastClosed to it.rows })
    }

    @Test fun `a closed row can make the next interval shorter`() {
        val game = position(CargoPiece.I3, row = 13, column = 6, lines = listOf("111111..."), rows = 4, score = 400, pace = CargoPace.NORMAL)
        assertEquals(41, game.act(CargoAction.DROP)!!.ticksToFall)
    }

    // B-BR-GAME-22

    @Test fun `left and right act when there is room and never touch the counter`() {
        val game = position(CargoPiece.O4, row = 5, column = 1).ticks(20)
        val left = game.act(CargoAction.LEFT)!!
        assertEquals(0 to 40, left.column to left.ticksToFall)
        assertNull(left.act(CargoAction.LEFT))
        val right = position(CargoPiece.O4, row = 5, column = 6).act(CargoAction.RIGHT)!!
        assertEquals(7, right.column)
        assertNull(right.act(CargoAction.RIGHT))
        val between = position(CargoPiece.O4, row = 12, column = 3, lines = listOf("111..1111"))
        assertNull(between.act(CargoAction.LEFT))
        assertNull(between.act(CargoAction.RIGHT))
    }

    @Test fun `a turn tries its place, then the left, then the right`() {
        val game = position(CargoPiece.T4, row = 5, column = 4)
        assertEquals(listOf(1, 5, 4, 60), game.act(CargoAction.TURN)!!.let { listOf(it.turn, it.row, it.column, it.ticksToFall) })
        // At the right wall a standing piece of three goes one place to the left.
        assertEquals(6 to 2, position(CargoPiece.T4, turn = 1, row = 5, column = 7).act(CargoAction.TURN)!!.let { it.column to it.turn })
        fun among(vararg lines: String) = position(CargoPiece.S4, row = 11, lines = lines.toList()).act(CargoAction.TURN)?.column
        assertEquals(3, among(".........", ".........", "........."))
        assertEquals(2, among("...1.....", ".........", "........."))
        assertEquals(4, among("...1.....", ".........", "...1....."))
        assertNull(among("...1.....", ".........", "...1.1..."))
        // Two places away is too far.
        assertNull(position(CargoPiece.I4, turn = 1, row = 5, column = 8).act(CargoAction.TURN))
        assertNull(position(CargoPiece.I4, turn = 0, row = 13, column = 3).act(CargoAction.TURN))
        // After four turns it is the first position again.
        assertEquals(0, (1..4).fold(game) { it, _ -> it.act(CargoAction.TURN)!! }.turn)
    }

    @Test fun `drop goes to the landing place and gives a whole interval to slide`() {
        val game = position(CargoPiece.O4, row = 2, column = 3, lines = listOf("...1.....")).ticks(50)
        assertEquals(11, game.landingRow)
        val down = game.act(CargoAction.DROP)!!
        assertEquals(listOf(11, 11, 60, 0), listOf(down.row, down.landingRow, down.ticksToFall, down.placed))
        val aside = down.ticks(59).act(CargoAction.LEFT)!!.act(CargoAction.LEFT)!!
        assertEquals(listOf(11, 12, 1), listOf(aside.row, aside.landingRow, aside.ticksToFall))
        assertEquals(12, aside.tick().row)
        assertEquals(1, aside.ticks(61).placed)
        assertEquals("...OO..../...OO..../...i.....", load(down.ticks(60)))
    }

    @Test fun `a second drop locks at once`() {
        val game = position(CargoPiece.O4, row = 2, column = 3)
        val locked = game.act(CargoAction.DROP)!!.act(CargoAction.DROP)!!
        assertEquals("...OO..../...OO....", load(locked))
        assertEquals(1 to 0, locked.placed to locked.row)
        // It also locks a piece that came down alone.
        assertEquals(1, position(CargoPiece.O4, row = 12, column = 3).act(CargoAction.DROP)!!.placed)
    }

    @Test fun `the landing place counts from where the piece is, not from the top`() {
        val under = position(CargoPiece.I3, row = 12, column = 0, lines = listOf("111......", ".........", ".........", "........1"))
        assertEquals(13, under.copy(row = 11, column = 0).landingRow)
        assertEquals(listOf(CargoCell(13, 0), CargoCell(13, 1), CargoCell(13, 2)), under.landingCells)
    }

    @Test fun `the height of a column goes up to its highest crate, over the holes`() {
        val game = position(CargoPiece.O4, lines = listOf(".11......", "111...11.", "1........", "..1.11111"))
        assertEquals(listOf(3, 4, 4, 0, 1, 1, 3, 3, 1), game.heights)
        assertEquals(List(9) { 0 }, CargoGame.start(1, CargoPace.CALM).heights)
        assertEquals(14, position(CargoPiece.O4, lines = List(14) { "1........" }).heights.first())
    }

    @Test fun `a piece locks in bounded time whatever the player does`() {
        for (seed in 1..150) {
            val random = GameRandom(seed)
            for (pace in CargoPace.entries) {
                var game = CargoGame.start(seed, pace)
                var ticks = 0
                while (game.placed == 0) {
                    repeat(random.next(4)) {
                        val action = CargoAction.entries[random.next(3)]
                        game = game.act(action) ?: game
                    }
                    // A drop that goes down starts the counter again; the one that would lock is not used.
                    if (game.landingRow > game.row && random.next(20) == 0) game = game.act(CargoAction.DROP)!!
                    game = game.tick()
                    ticks++
                }
                assertTrue(ticks <= 14 * pace.interval(0), "$seed $pace $ticks")
            }
        }
        // The worst case: a stick that turns at every chance.
        var stick = position(CargoPiece.I4, column = 2)
        var ticks = 0
        while (stick.placed == 0) { stick = (stick.act(CargoAction.TURN) ?: stick).tick(); ticks++ }
        assertTrue(ticks <= 840)
    }

    @Test fun `the game ends when a new piece does not fit`() {
        var game = CargoGame.start(3, CargoPace.CALM)
        while (!game.isOver) {
            assertNotNull(game.act(CargoAction.DROP))
            game = game.act(CargoAction.DROP)!!
        }
        assertTrue(game.placed in 5..14)
        for (action in CargoAction.entries) assertNull(game.act(action))
        assertEquals(game, game.ticks(10_000))
        assertEquals(game.row, game.landingRow)
        assertEquals(game, CargoGame.decode(game.encode()))
    }

    @Test fun `an action starts the game, time and a forbidden action do not`() {
        val game = CargoGame.start(9, CargoPace.CALM)
        assertFalse(game.ticks(2_000).isStarted)
        assertFalse(game.withPace(CargoPace.FAST).isStarted)
        for (action in CargoAction.entries) assertTrue(game.act(action)!!.isStarted)
        assertTrue(game.act(CargoAction.LEFT)!!.act(CargoAction.RIGHT)!!.isStarted)
    }

    @Test fun `another pace keeps the game and never waits longer than its interval`() {
        val game = CargoGame.start(4, CargoPace.CALM).ticks(10)
        val fast = game.withPace(CargoPace.FAST)
        assertEquals(27, fast.ticksToFall)
        assertEquals(game.copy(pace = CargoPace.FAST, ticksToFall = 27), fast)
        assertEquals(20, game.ticks(30).withPace(CargoPace.FAST).ticksToFall)
        assertEquals(27, fast.withPace(CargoPace.CALM).ticksToFall)
        assertEquals(60, fast.withPace(CargoPace.CALM).ticks(27).ticksToFall)
        assertEquals(26, position(CargoPiece.O4, rows = 5, score = 500).withPace(CargoPace.FAST).ticksToFall)
    }

    // B-BR-GAME-02, whole games

    @Test fun `random play keeps every crate, ends, and deals each piece once in a round`() {
        for (seed in 1..250) {
            val random = GameRandom(seed * 7_919)
            var game = CargoGame.start(seed, CargoPace.entries[seed % 3])
            val dealt = mutableListOf(game.piece)
            var steps = 0
            while (!game.isOver) {
                assertTrue(steps++ < 20_000, "seed $seed never ends")
                val before = game
                val choice = random.next(6)
                game = if (choice < 4) game.act(CargoAction.entries[choice]) ?: game else game.ticks(random.next(12))
                assertTrue(game.ticksToFall in 1..game.pace.interval(game.rows))
                assertTrue(game.landingRow >= game.row)
                if (game.placed == before.placed) {
                    assertTrue(game.row >= before.row)
                    assertEquals(before.grid, game.grid)
                } else {
                    assertEquals(before.placed + 1, game.placed)
                    assertEquals(before.next, game.piece)
                    assertEquals(dealt.sumOf { it.cells().size }, game.grid.count { it != null } + 9 * game.rows)
                    assertTrue(game.grid.chunked(9).none { null !in it })
                    dealt += game.piece
                }
                if (steps % 7 == 0) assertEquals(game.copy(lastClosed = emptyList()), CargoGame.decode(game.encode()))
            }
            dealt += game.next
            for (round in dealt.chunked(9)) assertEquals(round.size, round.toSet().size)
            assertEquals(game, CargoGame.decode(game.encode())!!.copy(lastClosed = game.lastClosed))
        }
    }

    @Test fun `a simple player goes far at the calm pace`() {
        val ends = (1..4).map { seed -> greedy(CargoGame.start(seed, CargoPace.CALM), pieces = 400, pause = 30) }
        assertTrue(ends.all { it.placed == 400 && it.rows >= 150 }, ends.joinToString { "${it.placed}/${it.rows}" })
    }

    // B-BR-GAME-03

    @Test fun `a saved game goes on in the same way`() {
        var game = CargoGame.start(-5, CargoPace.NORMAL).act(CargoAction.DROP)!!.ticks(333).act(CargoAction.TURN)!!
        var back = CargoGame.decode(game.encode())!!
        assertEquals(game, back)
        while (!game.isOver) {
            game = (game.act(CargoAction.LEFT) ?: game).ticks(100)
            back = (back.act(CargoAction.LEFT) ?: back).ticks(100)
        }
        assertEquals(game, back)
    }

    @Test fun `a damaged text is dropped`() {
        val good = greedy(CargoGame.start(20_261_229, CargoPace.NORMAL), pieces = 40, pause = 5).ticks(3).encode()
        assertNotNull(CargoGame.decode(good), good)
        for (end in good.indices) assertNull(CargoGame.decode(good.take(end)), good.take(end))
        for (text in listOf("", ";", "1", good + good, "$good ", " $good", "$good;", "$good\n", "x".repeat(200_001), ";".repeat(200_000), "I".repeat(200_000), good.replace(";", ","))) {
            assertNull(CargoGame.decode(text))
        }
        // One wrong letter gives nothing, or another possible game that says exactly what the text says.
        for (i in good.indices) for (letter in "09;.IOZx-+ \u0661\u037e\u0000") {
            val text = good.replaceRange(i, i + 1, "$letter")
            val game = CargoGame.decode(text)
            if (game != null) assertEquals(text, game.encode())
        }
        for (i in 0..13) for (value in listOf("", "-1", "-0", "+1", "01", "2147483647", "2147483648", "4294967295", "4294967296", "9".repeat(4_000), "1e3", "NaN", "null")) {
            val text = good.split(";").toMutableList().also { it[i] = value }.joinToString(";")
            val game = CargoGame.decode(text)
            if (game != null) assertEquals(text, game.encode())
        }
    }

    @Test fun `an impossible text is dropped`() {
        fun text(
            random: String = "5", pace: String = "CALM", started: String = "1", score: Int = 0, rows: Int = 0, placed: Int = 1, ticks: Int = 60,
            turn: Int = 0, row: Int = 0, column: Int = 3, order: String = "OLJTSZil", load: String = "IIII.....",
        ) = "1;7;$random;$pace;$started;$score;$rows;$placed;$ticks;$turn;$row;$column;$order;$load"
        assertNotNull(CargoGame.decode(text()))
        val wrong = mapOf(
            "version" to text().replaceFirst("1;", "2;"), "random state" to text(random = "0"), "pace" to text(pace = "SLOW"), "started" to text(started = "2"),
            "score without rows" to text(score = 100), "too many crates" to text(load = "IIII....I"), "too few crates" to text(load = "III......"),
            "no ticks" to text(ticks = 0), "too many ticks" to text(ticks = 61), "too many ticks for the pace" to text(pace = "FAST", ticks = 28),
            "turn" to text(turn = 4), "outside" to text(column = 8), "below the floor" to text(row = 13), "on a crate" to text(row = 12, column = 0),
            "same piece twice" to text(order = "OLJTSZii"), "piece that already came" to text(order = "ILJTSZil"), "short round" to text(order = "OLJTSZi"),
            "long round" to text(order = "OLJTSZilI"), "unknown piece" to text(order = "OLJTSZix"), "empty piece" to text(order = "OLJTSZi."),
            "unknown crate" to text(load = "IIIx....."), "crate in the air" to text(load = "IIII.............."),
            "full row" to text(placed = 3, order = "JTSZil", load = "....OO..LIIIIOOLLL"), "empty row first" to text(load = ".........IIII....."),
            "row cut" to text(load = "IIII...."), "field too long" to text(load = ".".repeat(126) + "IIII....."),
        )
        for ((what, saved) in wrong) assertNull(CargoGame.decode(saved), what)
        // Three rows give 3 x 100, 100 + 250 or 450.
        fun scores(rows: Int, load: String) =
            (0..1_000 step 10).filter { CargoGame.decode(text(score = it, rows = rows, placed = 9, order = "OLJTSZilI", load = load)) != null }
        assertEquals(listOf(200, 250), scores(2, "IIIIOOOO.LLLLJJJJ."))
        assertEquals(listOf(300, 350, 450), scores(3, "IIIIOOO.."))
    }
}

/** Rows of the bottom of the truck: 1 is a crate. */
internal fun position(
    piece: CargoPiece, turn: Int = 0, row: Int = 0, column: Int = 3, lines: List<String> = emptyList(), rows: Int = 0, score: Int = 0,
    next: CargoPiece = CargoPiece.O4, pace: CargoPace = CargoPace.CALM,
): CargoGame = CargoGame.start(1, pace).copy(
    grid = List(126 - 9 * lines.size) { null } + lines.joinToString("").map { if (it == '1') CargoPiece.I3 else null },
    piece = piece, turn = turn, row = row, column = column, next = next, rows = rows, score = score, ticksToFall = pace.interval(rows),
).also { check(!it.isOver) }

/** The rows with crates, from the top. */
private fun load(game: CargoGame): String = game.grid.map { it?.letter ?: '.' }.joinToString("").chunked(9)
    .dropWhile { it == "........." }.joinToString("/")

/** Plays "L R T D 12 F": actions, ticks and paces (C, N, F). Gives 1 or 0 for each action that the rules took or not. */
private fun play(start: CargoGame, program: String): Pair<String, CargoGame> {
    var game = start
    val accepted = StringBuilder()
    for (word in program.split(" ")) {
        val action = CargoAction.entries.find { it.name.take(1) == word }
        val pace = CargoPace.entries.find { it.name.take(1) == word }
        game = when {
            action != null -> game.act(action).also { accepted.append(if (it == null) 0 else 1) } ?: game
            pace != null -> game.withPace(pace)
            else -> game.ticks(word.toInt())
        }
    }
    return accepted.ifEmpty { "-" }.toString() to game
}

/** A simple player that looks only at the falling piece and makes one action each [pause] ticks. */
private fun greedy(start: CargoGame, pieces: Int, pause: Int): CargoGame {
    var game = start
    while (!game.isOver && game.placed < pieces) {
        val (turn, column) = greedyPlace(game)
        val placed = game.placed
        while (!game.isOver && game.placed == placed) {
            val action = when {
                game.turn != turn -> CargoAction.TURN
                game.column > column -> CargoAction.LEFT
                game.column < column -> CargoAction.RIGHT
                else -> CargoAction.DROP
            }
            game = (game.act(action) ?: game.act(CargoAction.DROP)!!).ticks(pause)
        }
    }
    return game
}

private fun greedyPlace(game: CargoGame): Pair<Int, Int> {
    var best = Int.MIN_VALUE
    var place = 0 to game.column
    for (turn in 0..3) for (column in 0..8) {
        val there = game.copy(turn = turn, column = column)
        if (there.isOver) continue
        val after = there.copy(row = there.landingRow).act(CargoAction.DROP)!!
        val value = 270 * (after.rows - game.rows) - cost(after)
        if (value > best) { best = value; place = turn to column }
    }
    return place
}

private fun cost(game: CargoGame): Int {
    val heights = (0..8).map { column -> 14 - ((0..13).firstOrNull { game.crate(it, column) != null } ?: 14) }
    val holes = heights.sum() - game.grid.count { it != null }
    val steps = heights.zipWithNext { a, b -> maxOf(a, b) - minOf(a, b) }.sum()
    return 51 * heights.sum() + 330 * holes + 30 * steps + 300 * maxOf(0, heights.max() - 8)
}
