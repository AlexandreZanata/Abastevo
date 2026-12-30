package com.anpfuel.domain.games

import com.anpfuel.domain.games.CheckersSide.PHONE
import com.anpfuel.domain.games.CheckersSide.PLAYER
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class CheckersGameTest {
    @Test fun `the opening has the red caps near and seven moves`() {
        val game = CheckersGame.start(PLAYER, 1)
        assertEquals("cccccccccccc........rrrrrrrrrrrr:P", checkersText(game.position))
        assertEquals("a3b4 c3b4 c3d4 e3d4 e3f4 g3f4 g3h4", game.texts())
        assertEquals("b6a5 b6c5 d6c5 d6e5 f6e5 f6g5 h6g5", CheckersGame.start(PHONE, 1).texts())
        assertEquals(listOf(12, 12), CheckersSide.entries.map(game::count))
        assertEquals(CheckersPiece.PHONE_MAN, game.board[1])
        assertEquals(CheckersPiece.PLAYER_MAN, game.board[56])
        assertNull(game.board[0])
        assertNull(game.lastMove)
        assertFalse(game.isStarted || game.isOver)
        assertEquals(listOf(PLAYER, PHONE, PLAYER), listOf(null, PLAYER, PHONE).map(CheckersGame::nextOpener))
    }

    /**
     * Moves with the same start, end and taken pieces count once. The numbers, and 4431766 after nine moves, come from two
     * generators without common code: this one and `docs/assets/games/road-classics-v1/checkers/rules.mjs`. The published
     * 7, 49, 302, 1469, 7361, 36768, 179740, 845931, 3963680 are of English draughts, where a man captures only forward.
     */
    @Test fun `the number of positions after each depth is right`() {
        val counts = listOf(7L, 49, 302, 1469, 7473, 37628, 187302, 907830)
        for ((i, count) in counts.withIndex()) assertEquals(count, checkersLeaves(CheckersPosition.opening(PLAYER), i + 1))
        assertEquals(37628L, checkersLeaves(CheckersPosition.opening(PHONE), 6))
    }

    @Test fun `a man walks one square forward`() {
        assertEquals("d4c5 d4e5", checkers(PLAYER, "d4", "h8").texts())
        assertEquals("d4c3 d4e3", checkers(PHONE, "a1", "d4").texts())
    }

    @Test fun `a capture is an obligation and a man also captures backward`() {
        assertEquals("d4b6", checkers(PLAYER, "d4 a1", "c5").texts())
        val back = checkers(PLAYER, "d4 g1", "c3")
        assertEquals("d4b2", back.texts())
        assertNull(back.play(CheckersMove(62, listOf(53), emptyList())))
        val after = back.play(back.moves[0])!!
        assertEquals(listOf(2, 0), CheckersSide.entries.map(after::count))
        assertEquals(CheckersResult.PLAYER_WINS, after.result)
        assertEquals("d4f2", checkers(PHONE, "e3 a1", "d4 h8").texts())
    }

    @Test fun `only the ways that take the most pieces count`() {
        assertEquals("e3c5a7", checkers(PLAYER, "c3 e3", "d4 b6").texts())
        assertEquals("e3c5a7", checkers(PLAYER, "e3 h8K", "d4 b6").texts(), "a king has no preference")
        assertEquals("c3e5g7", checkers(PLAYER, "c3", "b4K d4 f6").texts(), "a taken king counts as one piece")
    }

    @Test fun `a king flies and stops where it wants behind the piece`() {
        assertEquals("b2a3 b2c3 b2d4 b2e5 b2f6 b2g7 b2h8 b2a1 b2c1", checkers(PLAYER, "b2K", "h2").texts())
        assertEquals("b2f6 b2g7 b2h8", checkers(PLAYER, "b2K", "e5").texts())
        assertEquals("a1b2", checkers(PLAYER, "a1K", "c3 d4").texts(), "two pieces without a gap are a wall")
    }

    @Test fun `a king has to stop where it can go on`() {
        assertEquals("a1d4a7", checkers(PLAYER, "a1K", "c3 b6").texts())
        assertEquals("a1d4f6 a1d4g7 a1d4h8", checkers(PLAYER, "a1K", "c3 e5").texts())
    }

    @Test fun `a passed piece stays until the end and stops a second passage`() {
        // Without b6 the king could come back from a7 and take f2 too.
        val game = checkers(PLAYER, "e3K", "b6 f2")
        assertEquals("e3a7 e3g1", game.texts())
        assertEquals(1, game.play(game.moves[0])!!.count(PHONE))
    }

    @Test fun `a man is crowned only where its move ends`() {
        val passes = checkers(PLAYER, "b6", "c7 e7 h2").let { it.play(it.moves.single())!! }
        assertEquals("b6d8f6", passes.lastMove?.text)
        assertEquals(CheckersPiece.PLAYER_MAN, passes.board[21])
        val stops = checkers(PLAYER, "b6", "c7 h2").let { it.play(it.moves.single())!! }
        assertEquals(CheckersPiece.PLAYER_KING, stops.board[3])
        val phone = checkers(PHONE, "h4", "b2").let { it.play(it.moves[0])!! }
        assertEquals(CheckersPiece.PHONE_KING, phone.board[56])
        val phonePasses = checkers(PHONE, "d2 f2 h4", "c3").let { it.play(it.moves.single())!! }
        assertEquals(CheckersPiece.PHONE_MAN, phonePasses.board[46])
    }

    @Test fun `ways that end the same are one move and each can be entered`() {
        val game = checkers(PLAYER, "c3", "b4 b6 d4 d6 h8")
        assertEquals("c3a5c7e5c3", game.texts())
        assertNull(game.enter(game.choose(square("c3"))!!, square("c3")), "a second touch on the piece is no move")
        for (names in listOf("a5 c7 e5 c3", "e5 c7 a5 c3")) {
            val entry = names.split(" ").fold(game.choose(square("c3"))) { entry, name -> game.enter(entry!!, square(name)) }
            val after = game.play(entry!!.move!!)!!
            assertEquals(listOf(1, 1), CheckersSide.entries.map(after::count))
            assertEquals(CheckersPiece.PLAYER_MAN, after.board[square("c3")])
        }
    }

    @Test fun `a side without a move or without pieces loses`() {
        val shut = checkers(PLAYER, "a3", "b4 c5")
        assertEquals(CheckersResult.PHONE_WINS, shut.result)
        assertTrue(shut.isOver && shut.moves.isEmpty() && shut.movable.isEmpty())
        assertNull(shut.choose(square("a3")))
        assertNull(shut.play(CheckersMove(square("a3"), listOf(square("b4")), emptyList())))
        assertEquals(CheckersResult.PLAYER_WINS, checkers(PHONE, "g5 f4", "h6").result)
        assertEquals(CheckersResult.PLAYER_WINS, checkers(PLAYER, "d4", "c5").let { it.play(it.moves[0]) }?.result)
    }

    @Test fun `twenty moves of each side with kings only are a draw`() {
        var game = checkers(PLAYER, "c1K a1", "f8K h8K")
        repeat(38) {
            game = quietKingMove(game)
            assertNull(game.result)
        }
        assertEquals(1, game.play("a1b2").recent.size, "a man starts the count again")
        game = quietKingMove(game)
        assertNull(game.result)
        game = quietKingMove(game)
        assertEquals(CheckersResult.DRAW_KINGS, game.result)
        assertTrue(game.moves.isEmpty())
    }

    @Test fun `a capture starts the count of quiet moves again`() {
        val game = checkers(PLAYER, "a1K c1K", "f8K h8K").play("c1d2").play("h8g7")
        assertEquals(3, game.recent.size)
        assertEquals(1, game.play("a1h8").recent.size)
    }

    @Test fun `the third time of a position is a draw`() {
        var game = checkers(PLAYER, "c1K", "f8K")
        for (move in "c1d2 f8e7 d2c1 e7f8 c1d2 f8e7 d2c1 e7f8".split(" ")) {
            assertNull(game.result, move)
            game = game.play(move)
        }
        assertEquals(CheckersResult.DRAW_REPETITION, game.result)
    }

    /** One king comes back in three moves and the other in two, so the same board also comes with the other side to move. */
    @Test fun `the same board with the other side to move is another position`() {
        var game = checkers(PLAYER, "c1K", "f8K")
        val board = game.board
        val round = "c1d2 f8e7 d2e3 e7f8 e3c1 f8e7 c1d2 e7d6 d2c1 d6f8".split(" ")
        for (move in round + round) {
            assertNull(game.result, "${game.log.size}")
            game = game.play(move)
            if (game.log.size % 5 == 0) assertEquals(board, game.board)
        }
        assertEquals(CheckersResult.DRAW_REPETITION, game.result)
    }

    @Test fun `a capture is entered square by square`() {
        val game = checkers(PLAYER, "a1K", "c3 b6")
        val start = game.choose(square("a1"))!!
        assertEquals(CheckersEntry(square("a1"), emptyList(), emptyList(), listOf(square("d4")), null), start)
        val step = game.enter(start, square("d4"))!!
        assertEquals(CheckersEntry(square("a1"), listOf(square("d4")), listOf(square("c3")), listOf(square("a7")), null), step)
        assertEquals(game.moves[0], game.enter(step, square("a7"))!!.move)
        assertEquals(game.moves[0], game.enter(start, square("a7"))!!.move, "the last square is enough")
        for (wrong in listOf(square("b2"), square("c3"), square("e5"), square("a1"), -1, 64)) assertNull(game.enter(start, wrong))
        assertNull(CheckersGame.start(PLAYER, 1).enter(step, square("a7")))
    }

    @Test fun `a last square that fits two moves needs the squares on the way`() {
        val game = checkers(PLAYER, "a5K", "b6 d6 f6 e3")
        assertEquals("a5c7e5g7 a5c7e5h8 a5c7f4d2 a5c7f4c1 a5d8g5d2 a5d8g5c1", game.texts())
        val start = game.choose(square("a5"))!!
        assertEquals(listOf("c7", "d8").map(::square), start.next)
        assertNull(game.enter(start, square("d2")))
        assertEquals("a5c7f4d2", game.enter(game.enter(start, square("c7"))!!, square("d2"))!!.move!!.text)
        assertEquals("a5c7e5g7", game.enter(start, square("g7"))!!.move!!.text)
        // b6 is the first stop of three ways and the last of another: the step comes first.
        val both = checkers(PLAYER, "g1K", "c7 f6 f4 f2")
        assertEquals(CheckersEntry(square("g1"), listOf(square("b6")), listOf(square("f2")), listOf(square("d8")), null), both.enter(both.choose(square("g1"))!!, square("b6")))
    }

    @Test fun `a second touch on a piece that waits in its capture is not the way around`() {
        val game = checkers(PLAYER, "a3 h2", "b4 d6 f6 f4 d4")
        val step = game.enter(game.choose(square("a3"))!!, square("c5"))!!
        assertEquals(listOf("e7", "e3").map(::square), step.next)
        assertNull(game.enter(step, square("c5")))
        val end = listOf("e7", "g5", "e3", "c5").fold(step) { entry, name -> game.enter(entry, square(name))!! }
        assertEquals("a3c5e7g5e3c5", end.move?.text)
    }

    @Test fun `only pieces with a move can be chosen`() {
        val game = CheckersGame.start(PLAYER, 1)
        assertEquals(listOf("a3", "c3", "e3", "g3"), game.movable.map { CheckersMove(it, emptyList(), emptyList()).text })
        for (wrong in listOf(-1, 64, 1000, square("b2"), square("b6"), square("d4"))) assertNull(game.choose(wrong))
        assertNull(game.play(CheckersMove(41, listOf(32), emptyList())))
        assertNull(game.play(CheckersMove(-5, listOf(900), listOf(77))))
        assertNull(game.play(CheckersMove(40, emptyList(), emptyList())))
        assertNull(game.play(CheckersMove(40, listOf(33, 24), emptyList())))
    }

    @Test fun `undo takes back the answer of the phone and the move of the player`() {
        var game = CheckersGame.start(PLAYER, 1)
        assertNull(game.undo())
        game = game.play("c3d4")
        assertTrue(game.isStarted)
        assertEquals("1;0;1;", game.undo()!!.encode(), "before the answer")
        game = game.play("b6a5")
        assertEquals("1;0;1;", game.undo()!!.encode())
        game = game.play("g3f4").play("a5b4")
        assertEquals("1;0;1;c3d4 b6a5", game.undo()!!.encode())
        assertEquals("1;0;1;", game.undo()!!.undo()!!.encode())
    }

    @Test fun `undo never takes back only the opening of the phone`() {
        val opening = CheckersGame.start(PHONE, 1).play("b6a5")
        assertFalse(opening.isStarted || opening.canUndo)
        assertNull(opening.undo())
        val game = opening.play("c3d4").play("d6e5")
        assertEquals(opening.encode(), game.undo()!!.encode())
        assertNull(game.undo()!!.undo())
    }

    /**
     * Kings that move at random walk into a capture long before a draw: one game in 4000 ends in one. So in two of three
     * games they first make the moves that offer nothing, and in one of the two only choose between the first two of them.
     */
    @Test fun `whole games keep the rules`() {
        val results = HashMap<CheckersResult, Int>()
        val buffers = CheckersMoves()
        for (seed in 1..180) {
            val random = GameRandom(seed)
            var game = CheckersGame.start(CheckersSide.entries[seed % 2], seed)
            while (!game.isOver) {
                val position = game.position
                buffers.fill(position.own, position.foe, position.kings, game.turn == PLAYER)
                val ends = game.moves.map { Triple(it.from, it.to, it.taken.fold(0L) { bits, square -> bits or (1L shl square) }) }
                assertEquals(ends, (0 until buffers.size).map { Triple(buffers.from[it], buffers.to[it], buffers.taken[it]) })
                assertEquals(game.moves.map { it.from }.toSet(), game.movable.toSet())
                val calm = calmKingMoves(game).take(listOf(0, 2, 99)[seed % 3])
                val move = calm.ifEmpty { game.moves }.let { it[random.next(it.size)] }
                val entry = move.path.fold(game.choose(move.from)) { entry, square -> game.enter(entry!!, square) }
                assertEquals(move, entry?.move)
                val next = game.play(move)!!
                assertEquals(0L, next.position.player and next.position.phone)
                assertEquals(0L, next.position.kings and (next.position.player or next.position.phone).inv())
                assertEquals(game.count(game.turn.other) - move.taken.size, next.count(game.turn.other))
                assertEquals(game.count(game.turn), next.count(game.turn))
                assertTrue(next.board.take(8).none { it == CheckersPiece.PLAYER_MAN } && next.board.drop(56).none { it == CheckersPiece.PHONE_MAN })
                assertTrue(next.recent.size <= CheckersGame.QUIET_LIMIT + 1)
                game = next
            }
            results.merge(game.result!!, 1, Int::plus)
            assertEquals(game, CheckersGame.decode(game.encode()))
            val back = game.undo()
            if (game.result == CheckersResult.PLAYER_WINS) assertNull(back) else {
                assertEquals(PLAYER, back!!.turn)
                assertTrue(game.log.size - back.log.size in 1..2)
            }
        }
        assertEquals(CheckersResult.entries.toSet(), results.keys, "$results")
    }

    @Test fun `a damaged text is no game`() {
        val good = "1;0;4294967295;c3d4 b6a5 g3f4"
        assertEquals(good, CheckersGame.decode(good)?.encode())
        assertEquals("1;1;0;", CheckersGame.decode("1;1;0;")?.encode())
        val wrong = listOf(
            "", ";", "1", "1;0;5", "2;0;5;", "1;2;5;", "1;-1;5;", "1;+0;5;", "1;00;5;", "1;0;-5;", "1;0;05;", "1;0;+5;", "1;0;4294967296;", "1;0;5;;",
            "1;0;5; ", "1;0;5;c3d4 ", "1;0;5;c3d4  b6a5", "1;0;5;c3", "1;0;5;c3d", "1;0;5;c3d4b6a5", "1;0;5;C3d4", "1;0;5;c3e5", "1;0;5;c3d9", "1;0;5;i3d4",
            "1;0;5;b6a5", "1;0;5;c3d4 c3b4", "1;1;5;c3d4", "1;0;\u0665;", " 1;0;5;", "1;0;5;c3d4\n", "1;0;99999999999999999999;",
            "1\u037e0;5;",
        )
        for (text in wrong) assertNull(CheckersGame.decode(text), text)
        for (length in 0 until good.length - 1) CheckersGame.decode(good.take(length))?.let { assertEquals(good.take(length), it.encode()) }
        assertNull(CheckersGame.decode("1;0;5;" + "c3d4 ".repeat(39_999)))
        assertNull(CheckersGame.decode("1;0;5;" + "a1".repeat(90_000)))
        assertNull(CheckersGame.decode(";".repeat(300_000)))
    }

    @Test fun `a touch 22 units beside the middle of a dark square still hits it`() {
        for (square in (0..63).filter { (it / 8 + it % 8) % 2 == 1 }) for (dx in listOf(-22f, 0f, 22f)) for (dy in listOf(-22f, 0f, 22f)) {
            assertEquals(square, CheckersTable.squareAt(CheckersTable.centerX(square) + dx, CheckersTable.centerY(square) + dy))
        }
        assertTrue(CheckersTable.WON_CAPS_TOP + CheckersTable.WON_CAP <= CheckersTable.TITLE + CheckersTable.BOARD)
    }

    @Test fun `the shared cases`() {
        for ((rule, input, expected) in gameCases("checkers-v1")) assertEquals(expected, checkersCase(rule, input), "$rule | $input")
    }

    private fun CheckersGame.play(text: String): CheckersGame = play(moves.single { it.text == text })!!

    /** Moves of kings that neither take nor offer a capture. */
    private fun calmKingMoves(game: CheckersGame): List<CheckersMove> = game.moves.filter { move ->
        move.taken.isEmpty() && game.board[move.from]!!.isKing && game.position.after(move).ways().all { it.taken.isEmpty() }
    }

    /** One of them that leads to a new position. */
    private fun quietKingMove(game: CheckersGame): CheckersGame =
        calmKingMoves(game).mapNotNull(game::play).first { it.position !in game.recent }
}

internal fun square(name: String): Int = ('8' - name[1]) * 8 + (name[0] - 'a')

internal fun CheckersGame.texts(): String = moves.joinToString(" ") { it.text }

/** A game from a position made by hand: "a1K c3" is a king and a man. */
internal fun checkers(turn: CheckersSide, player: String, phone: String, seed: Int = 1): CheckersGame {
    fun bits(names: String) = names.split(" ").filter { it.isNotEmpty() }.fold(0L) { bits, name -> bits or (1L shl square(name)) }
    val kings = "$player $phone".split(" ").filter { it.endsWith("K") }.joinToString(" ")
    return CheckersGame(turn, seed, CheckersPosition(bits(player), bits(phone), bits(kings), turn))
}

/** The 32 dark squares, far row first, and the side to move. r and R are the caps of the player, c and C of the phone. */
internal fun checkersText(position: CheckersPosition): String =
    (0..63).filter { (it / 8 + it % 8) % 2 == 1 }.joinToString("") {
        when (position.pieceAt(it)) {
            null -> "."
            CheckersPiece.PLAYER_MAN -> "r"
            CheckersPiece.PLAYER_KING -> "R"
            CheckersPiece.PHONE_MAN -> "c"
            CheckersPiece.PHONE_KING -> "C"
        }
    } + if (position.turn == PLAYER) ":P" else ":F"

internal fun checkersGame(text: String): CheckersGame {
    fun bits(letters: String) = (0..31).filter { text[it] in letters }.fold(0L) { bits, i -> bits or (1L shl (i * 2 + if (i / 4 % 2 == 0) 1 else 0)) }
    val turn = if (text.endsWith(":P")) PLAYER else PHONE
    return CheckersGame(turn, 1, CheckersPosition(bits("rR"), bits("cC"), bits("RC"), turn))
}

internal fun checkersLeaves(position: CheckersPosition, depth: Int, lists: List<CheckersMoves> = List(depth) { CheckersMoves() }): Long {
    val moves = lists[depth - 1]
    val up = position.turn == PLAYER
    moves.fill(position.own, position.foe, position.kings, up)
    if (depth == 1) return moves.size.toLong()
    var leaves = 0L
    for (i in 0 until moves.size) {
        val from = 1L shl moves.from[i]
        val to = 1L shl moves.to[i]
        val mine = CheckersMoves.moved(position.own, from, to)
        val left = position.foe and moves.taken[i].inv()
        val kings = CheckersMoves.crowned(position.kings, from, to, moves.taken[i], up)
        leaves += checkersLeaves(CheckersPosition(if (up) mine else left, if (up) left else mine, kings, position.turn.other), depth - 1, lists)
    }
    return leaves
}

/** The answer of this app to one row of `checkers-v1.psv`. */
internal fun checkersCase(rule: String, input: String): String {
    val parts = input.split(";", limit = 2)
    fun side(letter: String) = if (letter == "P") PLAYER else PHONE
    return when (rule) {
        "leaves" -> "${checkersLeaves(checkersGame(parts[0]).position, parts[1].toInt())}"
        "ways" -> checkersGame(input).let { game -> game.position.ways().joinToString(" ") { it.text } + ";" + game.moves.size }
        "enter" -> checkersGame(parts[0]).let { game ->
            val squares = parts[1].split(" ").map(::square)
            fun text(entry: CheckersEntry?) = entry?.run { "$from>${path.joinToString("-")} x${taken.joinToString("-")} ?${next.joinToString("-")}${if (move == null) "" else " " + move!!.text}" } ?: "no"
            var entry = game.choose(squares[0])
            (listOf(text(entry)) + squares.drop(1).map { square -> entry = entry?.let { game.enter(it, square) }; text(entry) }).joinToString(", ")
        }
        "game" -> checkersTrace(input)
        "undo" -> CheckersGame.decode(input)!!.undo()?.encode() ?: "no"
        "damaged" -> CheckersGame.decode(input)?.encode() ?: "no"
        "best" -> CheckersGame.decode(parts[1])!!.best(CheckersLevel.valueOf(parts[0]))?.text ?: "no"
        "end" -> parts[1].let { checkersGame(it).best(CheckersLevel.valueOf(parts[0]))?.text ?: "no" }
        "match" -> { // level of the player, level of the phone, opener, seed, most moves
            val words = input.split(";")
            var game = CheckersGame.start(side(words[2]), words[3].toUInt().toInt())
            while (!game.isOver && game.log.size < words[4].toInt()) game = game.play(game.best(CheckersLevel.valueOf(if (game.turn == PLAYER) words[0] else words[1]))!!)!!
            game.encode()
        }
        "touch" -> "${CheckersTable.squareAt(parts[0].toFloat(), parts[1].toFloat()) ?: "no"}"
        "cap" -> "${(CheckersTable.wonCapLeft(parts[0].toInt(), parts[1].toInt()) * 100).toInt()}"
        else -> error(rule)
    }
}

/** The end of a game and a sum over every position on the way with all its ways. */
internal fun checkersTrace(text: String): String {
    val game = CheckersGame.decode(text)!!
    var sum = 0
    var step = CheckersGame.start(game.opener, game.seed)
    fun add(text: String) = text.forEach { sum = sum * 31 + it.code }
    for (move in game.log) {
        add(checkersText(step.position) + step.position.ways().joinToString(" ") { it.text } + step.moves.size + step.movable + step.recent.size)
        step = step.play(move)!!
    }
    return "${checkersText(game.position)};${game.result ?: "-"};${CheckersSide.entries.joinToString(" ") { "${game.count(it)}" }};${game.recent.size};${sum.toUInt()}"
}
