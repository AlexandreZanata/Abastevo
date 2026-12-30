package com.anpfuel.domain.games

import com.anpfuel.domain.games.DominoEnd.LEFT
import com.anpfuel.domain.games.DominoEnd.RIGHT
import com.anpfuel.domain.games.DominoSide.PHONE
import com.anpfuel.domain.games.DominoSide.PLAYER
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNotEquals
import org.junit.jupiter.api.Assertions.assertNotNull
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class DominoGameTest {
    // B-BR-GAME-50

    @Test fun `a deal gives seven tiles to each side and fourteen to the pile`() {
        for (seed in 0..500) {
            val game = DominoGame.start(seed)
            assertEquals(listOf(7, 7, 14), listOf(game.player.hand.size, game.phone.hand.size, game.pile.size))
            assertEquals(DominoTile.ALL.toSet(), allTiles(game).toSet())
            assertEquals(game, DominoGame.start(seed))
            assertFalse(game.isStarted || game.isOver)
        }
        assertEquals(28, DominoTile.ALL.toSet().size)
        assertNotEquals(DominoGame.start(1).player, DominoGame.start(2).player)
    }

    @Test fun `the highest double opens the first round, or else the heaviest tile`() {
        var withoutDouble = 0
        for (seed in 0..3000) {
            val game = DominoGame.start(seed)
            val hands = game.player.hand + game.phone.hand
            val best = hands.filter { it.isDouble }.maxByOrNull { it.a }
                ?: hands.maxWith(compareBy({ it.pips }, { it.b })).also { withoutDouble++ }
            assertEquals(best, game.openingTile)
            assertTrue(best in game.seat(game.turn).hand)
            assertEquals(game.turn, game.opener)
            for (tile in DominoTile.ALL) assertEquals(if (tile == best) listOf(RIGHT) else emptyList(), game.playableEnds(tile))
            assertNull(game.draw())
            assertNull(game.pass())
            assertNull(game.play(best, LEFT))
            val opened = game.play(best, RIGHT)!!
            assertEquals(listOf(DominoLink(best.a, best.b)), opened.chain)
            assertEquals(game.turn.other, opened.turn)
            assertNull(opened.openingTile)
        }
        assertTrue(withoutDouble > 5, "$withoutDouble")
    }

    @Test fun `a tile goes to an end with its number and turns to it`() {
        val game = position("13 25 56 00", "44 12", chain = "36 61")
        assertEquals(listOf(3, 1), game.ends)
        assertEquals(listOf(LEFT, RIGHT), game.playableEnds(tile("13")))
        assertEquals(emptyList<DominoEnd>(), game.playableEnds(tile("25")))
        assertEquals("13 36 61" to 1, game.play(tile("13"), LEFT)!!.let { text(it.chain) to it.start })
        assertEquals("36 61 13" to 0, game.play(tile("13"), RIGHT)!!.let { text(it.chain) to it.start })
        assertNull(game.play(tile("25"), LEFT))
        assertNull(game.play(tile("12"), RIGHT), "a tile of the phone")
        assertNull(game.play(tile("36"), LEFT), "a tile of the table")
        assertNull(game.play(DominoTile(3, 1), LEFT), "not a tile")
        val next = game.play(tile("13"), RIGHT)!!
        assertEquals(PHONE, next.turn)
        assertEquals("25 56 00", names(next.player.hand))
        assertEquals(DominoAction(PLAYER, DominoMove.Play(tile("13"), RIGHT)), next.lastAction)
        assertEquals(emptyList<DominoEnd>(), next.playableEnds(tile("25")), "not the turn of the player")
    }

    @Test fun `who cannot play draws one by one until a tile fits`() {
        val game = position("25 56", "44 12", pile = "00 13 22", chain = "36 61")
        assertTrue(game.canDraw)
        assertNull(game.pass())
        val once = game.draw()!!
        assertEquals("25 56 00", names(once.player.hand))
        assertEquals(PLAYER, once.turn)
        assertEquals(DominoAction(PLAYER, DominoMove.Draw, tile("00")), once.lastAction)
        val twice = once.draw()!!
        assertEquals("22", names(twice.pile))
        assertFalse(twice.canDraw || twice.canPass)
        assertNull(twice.draw())
        assertNotNull(twice.play(tile("13"), LEFT))
    }

    @Test fun `the phone does not tell which tile it drew`() {
        val once = position("33 14", "25 56", pile = "00 13", chain = "36 61", turn = PHONE).draw()!!
        assertEquals("25 56 00", names(once.phone.hand))
        assertEquals(DominoAction(PHONE, DominoMove.Draw), once.lastAction)
    }

    @Test fun `with an empty pile the turn passes`() {
        val game = position("25 56", "14 12", chain = "36 61")
        assertNull(game.draw())
        val next = game.pass()!!
        assertEquals(PHONE, next.turn)
        assertEquals(game.player.hand, next.player.hand)
        assertEquals(DominoAction(PLAYER, DominoMove.Pass), next.lastAction)
        assertNull(next.pass())
        assertNull(position("13", "44", chain = "36 61").pass(), "a tile fits")
    }

    // B-BR-GAME-51

    @Test fun `an empty hand wins the points left in the other hand`() {
        val end = position("13", "44 12", pile = "55 66", chain = "36 61").play(tile("13"), LEFT)!!
        assertEquals(DominoRound(PLAYER, 11, false, 0, 11), end.roundResult)
        assertEquals(listOf(11, 0, 1), listOf(end.player.points, end.phone.points, end.roundsPlayed))
        assertEquals(DominoRound(PHONE, 0, false, 0, 0), position("00", "13", chain = "36 61", turn = PHONE).play(tile("13"), LEFT)!!.roundResult)
        for (move in everyMove) assertNull(end.act(move), "$move")
        assertTrue(DominoTile.ALL.all { end.playableEnds(it).isEmpty() })
        assertNull(end.phoneAction())
        assertNull(end.hint())
    }

    @Test fun `the round is blocked when both open numbers are used up, also with tiles in the pile`() {
        val chain = "16 65 51 11 14 42 21 13 30"
        val phoneLess = position("01 25 66", "33 02", pile = "55", chain = chain).play(tile("01"), RIGHT)!!
        assertEquals(DominoRound(PHONE, 11, true, 19, 8), phoneLess.roundResult)
        assertEquals(11, phoneLess.phone.points)
        assertEquals(DominoRound(PLAYER, 8, true, 2, 10), position("01 02", "33 22", chain = chain).play(tile("01"), RIGHT)!!.roundResult)
        assertEquals(DominoRound(null, 0, true, 8, 8), position("01 35", "33 02", chain = chain).play(tile("01"), RIGHT)!!.roundResult)
    }

    @Test fun `the round goes on while one open tile fits, wherever it is`() {
        val chain = "26 65 51 11 14 42 21 13 30"
        assertNull(position("01 25 66", "33 02", pile = "55", chain = chain).play(tile("01"), RIGHT)!!.roundResult)
        assertNull(position("01 35 66", "33 04", pile = "25", chain = chain).play(tile("01"), RIGHT)!!.roundResult)
    }

    @Test fun `the winner opens the next round with any tile, and after a tie the same side again`() {
        fun next(end: DominoGame) = end.nextRound()!!.also { game ->
            assertEquals(listOf(7, 7, 14), listOf(game.player.hand.size, game.phone.hand.size, game.pile.size))
            assertTrue(game.seat(game.turn).hand.all { game.playableEnds(it) == listOf(RIGHT) })
            assertEquals(listOf(null, null, null, emptyList<DominoLink>()), listOf(game.openingTile, game.roundResult, game.lastAction, game.chain))
            assertEquals(1, game.roundsPlayed)
        }
        val won = position("13", "44 12", chain = "36 61", opener = PHONE).play(tile("13"), LEFT)!!
        assertEquals(PLAYER to 11, next(won).let { it.turn to it.player.points })
        val lost = position("44 12", "13", chain = "36 61", turn = PHONE).play(tile("13"), LEFT)!!
        assertEquals(PHONE to 11, next(lost).let { it.turn to it.phone.points })
        val chain = "16 65 51 11 14 42 21 13 30"
        for (side in DominoSide.entries) {
            val tie = position("01 35", "33 02", chain = chain, opener = side).play(tile("01"), RIGHT)!!
            assertEquals(side, next(tie).turn)
        }
        assertNull(position("13", "44", chain = "36 61").nextRound(), "the round is not over")
    }

    @Test fun `the first side with 100 points wins the match`() {
        val end = position("13", "44 12", chain = "36 61", points = 89 to 99).play(tile("13"), LEFT)!!
        assertEquals(100, end.player.points)
        assertTrue(end.isOver && end.isMatchOver)
        assertEquals(PLAYER, end.matchWinner)
        assertNull(end.nextRound())
        val near = position("13", "44 12", chain = "36 61", points = 88 to 99).play(tile("13"), LEFT)!!
        assertFalse(near.isOver)
        assertNull(near.matchWinner)
        assertNotNull(near.nextRound())
    }

    @Test fun `matches of random moves keep the rules from the first tile to the last`() {
        var blocked = 0
        var ties = 0
        var passes = 0
        for (seed in 1..60) {
            var game = DominoGame.start(seed)
            val random = GameRandom(seed + 9000)
            while (!game.isOver) {
                assertEquals(DominoTile.ALL.toSet(), allTiles(game).toSet())
                assertEquals(28, allTiles(game).size)
                for (i in 1..game.chain.lastIndex) assertEquals(game.chain[i - 1].right, game.chain[i].left)
                for (side in DominoSide.entries) for (number in 0..6) {
                    assertTrue(game.seat(side).hand.count { it.has(number) } <= game.seat(side).could[number])
                    assertTrue(game.seat(side).could[number] in 0..game.seat(side).hand.size)
                }
                val result = game.roundResult
                if (result != null) {
                    assertTrue(everyMove.all { game.act(it) == null })
                    if (result.isBlocked) blocked++ else assertEquals(0, minOf(result.playerPips, result.phonePips))
                    if (result.winner == null) ties++
                    game = game.nextRound()!!
                    continue
                }
                assertNull(game.nextRound())
                val moves = everyMove.filter { game.act(it) != null }
                assertEquals(moves.toSet(), options(game).toSet())
                assertTrue(moves.isNotEmpty())
                if (moves.first() !is DominoMove.Play) assertEquals(1, moves.size)
                if (moves.first() == DominoMove.Pass) passes++
                game = game.act(moves[random.next(moves.size)])!!
            }
            assertTrue(maxOf(game.player.points, game.phone.points) >= 100 && minOf(game.player.points, game.phone.points) < 100)
            assertNull(game.nextRound())
        }
        assertTrue(blocked > 20 && ties > 0 && passes > 20, "$blocked $ties $passes")
    }

    // B-BR-GAME-03

    @Test fun `a saved game comes back as it was after every action`() {
        for (seed in listOf(0, 7, -1, Int.MIN_VALUE)) {
            var game = DominoGame.start(seed)
            val random = GameRandom(seed)
            assertEquals(game, DominoGame.decode(game.encode()))
            while (!game.isOver) {
                game = if (game.roundResult != null) game.nextRound()!! else options(game).let { game.act(it[random.next(it.size)])!! }
                assertTrue(game.isStarted)
                assertEquals(game, DominoGame.decode(game.encode()))
            }
        }
        assertEquals("1;4294967295;", DominoGame.start(-1).encode())
    }

    @Test fun `a damaged text is no game`() {
        var game = DominoGame.start(20_261_229)
        while (game.roundResult == null) game = game.act(if (game.turn == PHONE) game.phoneAction()!! else game.hint()!!)!!
        val text = game.nextRound()!!.encode()
        assertNotNull(DominoGame.decode(text))
        val log = text.substringAfterLast(";")
        val bad = listOf(
            "", "1", "1;", "1;5", ";;", "2;20261229;$log", "01;20261229;$log", "1;20261229;$log;", "1;20261229;$log ", " $text", "$text\n",
            "1;;$log", "1;-1;", "1;+5;", "1;05;", "1;4294967296;", "1;99999999999999999999;", "1;1e3;", "1;x;", "1;\u0665;",
            "1;20261228;$log", "1;20261229;N", "1;20261229;D", "1;20261229;P", "1;20261229;R", "1;20261229;0", "1;20261229;66", "1;20261229;66X",
            "1;20261229;${log}N", "1;20261229;${log.lowercase()}", "1;20261229;${log.drop(1)}", "1;20261229;${log.dropLast(2)}",
            "1;20261229;${"N".repeat(150_000)}", "1;20261229;$log${"9".repeat(200_000)}", "é".repeat(300_000), "1;5;\u0000", "null",
        )
        for (item in bad) assertNull(DominoGame.decode(item), item.take(60))
        for (length in 0 until text.length) DominoGame.decode(text.take(length))?.let { assertEquals(text.take(length), it.encode()) }
        val random = GameRandom(3)
        repeat(3000) {
            val at = random.next(text.length)
            val other = text.replaceRange(at, at + 1, "0123456LRDPN;-x"[random.next(15)].toString())
            DominoGame.decode(other)?.let { assertEquals(other, it.encode()) }
        }
    }

    // The phone and the hint

    @Test fun `the phone keeps the rules and beats a player without a plan`() {
        var won = 0
        for (seed in 1..300) if (match(seed, GameRandom(seed + 70_000)) == PHONE) won++
        assertTrue(won in 255..299, "$won of 300")
    }

    @Test fun `the phone decides the same when the hidden tiles change places`() {
        val random = GameRandom(77)
        var swaps = 0
        var shown = 0
        for (seed in 1..60) dominoMatch(seed, GameRandom(seed + 500)) { game ->
            val side = game.turn
            val own = if (side == PHONE) game.phoneAction() else game.hint()
            val other = game.seat(side.other)
            repeat(4) {
                val hidden = random.shuffled(other.hand + game.pile)
                val hand = hidden.take(other.hand.size)
                if ((0..6).all { number -> hand.count { it.has(number) } <= other.could[number] }) {
                    val seat = other.copy(hand = hand)
                    val pile = hidden.drop(hand.size)
                    val changed = if (side == PHONE) game.copy(player = seat, pile = pile) else game.copy(phone = seat, pile = pile)
                    assertEquals(own, if (side == PHONE) changed.phoneAction() else changed.hint())
                    if (hand.toSet() != other.hand.toSet()) swaps++
                    if (0 in other.could) shown++
                }
            }
        }
        assertTrue(swaps > 5000 && shown > 500, "$swaps $shown")
    }

    @Test fun `the hint reasons for the player as the phone reasons for itself`() {
        for (seed in 1..30) dominoMatch(seed, GameRandom(seed)) { game ->
            val mirror = game.copy(player = game.phone, phone = game.player, turn = game.turn.other)
            assertEquals(game.phoneAction(), mirror.hint())
            assertEquals(game.hint(), mirror.phoneAction())
            assertEquals(game.turn == PHONE, game.phoneAction() != null)
            assertEquals(game.turn == PLAYER, game.hint() != null)
        }
    }

    @Test fun `the phone draws and passes when it must`() {
        assertEquals(DominoMove.Draw, position("44", "25 56", pile = "00", chain = "36 61", turn = PHONE).phoneAction())
        assertEquals(DominoMove.Pass, position("14", "25 56", chain = "36 61", turn = PHONE).phoneAction())
    }

    @Test fun `the phone gets rid of the heavier tile`() {
        val game = position("44 22 00 33 11", "35 34", pile = "66 55", chain = "36 61", turn = PHONE)
        assertEquals(tile("35"), game.phoneTile())
    }

    @Test fun `the phone leaves a number that the player showed it does not have`() {
        val even = position("00 11 12 02", "35 34 45", pile = "66 44 55 46 56", chain = "33", turn = PHONE)
        fun without(number: Int) = even.copy(player = even.player.lacking(listOf(number)).copy(hand = even.player.hand))
        assertEquals(tile("35"), without(5).phoneTile())
        assertEquals(tile("34"), without(4).phoneTile())
    }

    @Test fun `the phone closes the round only with the smaller hand`() {
        val chain = "16 65 51 11 14 42 21 13 30"
        val pile = "45 46 55 44 56"
        assertEquals(tile("01"), position("66 35 36", "01 02 00", pile = pile, chain = chain, turn = PHONE).phoneTile())
        assertNotEquals(tile("01"), position("00 02 22", "01 04 66 55 56", pile = "33 23", chain = chain, turn = PHONE).phoneTile())
    }

    @Test fun `a draw or a pass shows what is missing, until the next tile comes`() {
        val game = position("25 56", "44 12", pile = "00 13 22", chain = "36 61")
        assertEquals(listOf(2, 2, 2, 2, 2, 2, 2), game.player.could)
        val drawn = game.draw()!!.draw()!!
        assertEquals(listOf(4, 1, 4, 1, 4, 4, 4), drawn.player.could)
        assertEquals(listOf(3, 0, 3, 0, 3, 3, 3), drawn.play(tile("13"), RIGHT)!!.player.could)
        assertEquals(listOf(2, 0, 2, 0, 2, 2, 2), position("25 56", "14 12", chain = "36 61").pass()!!.player.could)
        assertEquals(List(7) { 1 }, position("16 25", "14 12", chain = "26 61").play(tile("16"), RIGHT)!!.player.could)
    }

    @Test fun `the shared cases`() {
        for ((rule, input, expected) in gameCases("domino-v1")) assertEquals(expected, dominoCase(rule, input), "$rule | $input")
    }
}

private val everyMove: List<DominoMove> =
    DominoTile.ALL.flatMap { tile -> DominoEnd.entries.map { DominoMove.Play(tile, it) } } +
        DominoMove.Draw + DominoMove.Pass

internal fun options(game: DominoGame): List<DominoMove> {
    val plays = game.seat(game.turn).hand.flatMap { tile -> game.playableEnds(tile).map { DominoMove.Play(tile, it) } }
    return plays + listOfNotNull(DominoMove.Draw.takeIf { game.canDraw }, DominoMove.Pass.takeIf { game.canPass })
}

/** A whole match: the player plays random tiles or takes every hint, the phone plays its own. [look] sees every position of a running round. */
internal fun dominoMatch(seed: Int, random: GameRandom, isRandom: Boolean = true, look: (DominoGame) -> Unit = {}): DominoGame {
    var game = DominoGame.start(seed)
    while (!game.isOver) {
        if (game.roundResult != null) {
            game = game.nextRound()!!
            continue
        }
        look(game)
        val hint = if (isRandom) null else game.hint()
        game = game.act(game.phoneAction() ?: hint ?: options(game).let { it[random.next(it.size)] })!!
    }
    return game
}

private fun match(seed: Int, random: GameRandom): DominoSide? = dominoMatch(seed, random).matchWinner

private fun tile(name: String) = DominoTile(name[0] - '0', name[1] - '0')
private fun tiles(names: String) = names.split(" ").filter { it.isNotEmpty() }.map(::tile)
internal fun dominoLinks(names: String) = names.split(" ").filter { it.isNotEmpty() }.map { DominoLink(it[0] - '0', it[1] - '0') }
private fun names(tiles: List<DominoTile>) = tiles.joinToString(" ") { "${it.a}${it.b}" }
private fun text(chain: List<DominoLink>) = chain.joinToString(" ") { "${it.left}${it.right}" }
private fun allTiles(game: DominoGame) = game.player.hand + game.phone.hand + game.pile + game.chain.map { it.tile }

private fun position(
    player: String, phone: String, pile: String = "", chain: String = "", turn: DominoSide = PLAYER, opener: DominoSide = turn,
    points: Pair<Int, Int> = 0 to 0,
): DominoGame {
    fun seat(hand: String, points: Int) = tiles(hand).let { DominoSeat(it, points, List(7) { _ -> it.size }) }
    return DominoGame(1, seat(player, points.first), seat(phone, points.second), tiles(pile), turn, opener, null, 0, 1, dominoLinks(chain))
}

/** The answers of the shared cases, written as text. `DominoGameTests.swift` has the same function. */
internal fun dominoCase(rule: String, input: String): String = when (rule) {
    "start" -> state(DominoGame.start(input.toUInt().toInt()))
    "game" -> DominoGame.decode(input)?.let(::state) ?: "null"
    "match", "random" -> trace(input.toUInt().toInt(), rule == "random")
    "layout" -> input.split(";").let { (chain, start) -> text(DominoTable.layout(dominoLinks(chain), start.toInt())) }
    "hand" -> boxes(DominoTable.hand(input.toInt()))
    "phone" -> boxes(DominoTable.phoneHand(input.toInt()))
    else -> error(rule)
}

private fun name(move: DominoMove?): String = when (move) {
    null -> "-"
    is DominoMove.Play -> "${names(listOf(move.tile))}${move.end.name.first()}"
    DominoMove.Draw -> "D"
    DominoMove.Pass -> "P"
}

private fun DominoGame.phoneTile() = (phoneAction() as? DominoMove.Play)?.tile

private fun state(game: DominoGame): String = listOf(
    names(game.player.hand), names(game.phone.hand), names(game.pile), text(game.chain),
    "${game.start} ${game.player.points} ${game.phone.points} ${game.roundsPlayed}",
    "${game.turn} ${game.opener}",
    game.player.could.joinToString(""), game.phone.could.joinToString(""),
    game.lastAction?.let { "${it.side} ${name(it.move)} ${names(listOfNotNull(it.drawn))}" } ?: "-",
    game.roundResult?.let { "${it.winner ?: "TIE"} ${it.points} ${it.isBlocked} ${it.playerPips} ${it.phonePips}" } ?: "-",
    name(game.phoneAction() ?: game.hint()),
    "${game.canDraw} ${game.canPass} ${game.isOver}",
).joinToString(";")

/** The phone against the hint or against random moves: the actions of the match and, at its end, the points. */
private fun trace(seed: Int, isRandom: Boolean): String {
    val end = dominoMatch(seed, GameRandom(seed), isRandom)
    return "${end.encode().substringAfterLast(";")};${end.player.points} ${end.phone.points} ${end.roundsPlayed}"
}

private fun tenth(value: Float) = "${(value * 10).toInt()}"
private fun box(box: DominoBox) = listOf(box.x, box.y, box.width, box.height).joinToString(" ", transform = ::tenth)
private fun boxes(boxes: List<DominoBox>) = boxes.joinToString(",", transform = ::box)
private fun text(layout: DominoLayout) = "${tenth(layout.half)};" + layout.pieces.joinToString(",") { "${box(it.box)} ${it.first}${it.second}" } +
    ";" + DominoEnd.entries.mapNotNull { layout.places[it] }.let(::boxes)
