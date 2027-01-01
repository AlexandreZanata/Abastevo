package com.anpfuel.domain.games

import com.anpfuel.domain.games.SolitaireAction.Draw
import com.anpfuel.domain.games.SolitaireAction.Move
import com.anpfuel.domain.games.SolitairePlace.Column
import com.anpfuel.domain.games.SolitairePlace.Pile
import com.anpfuel.domain.games.SolitairePlace.Stock
import com.anpfuel.domain.games.SolitairePlace.Waste
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNotNull
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class SolitaireGameTest {
    @Test fun `shared cases`() {
        for ((rule, input, expected) in gameCases("solitaire-v1")) assertEquals(expected, answer(rule, input), "$rule | $input")
    }

    private fun answer(rule: String, input: String): String {
        val (first, second) = input.split(" @ ").let { it[0] to it.getOrElse(1) { "" } }
        val words = second.split(" ")
        fun points(from: Int) = words.drop(from).map { it.toFloat() }.chunked(2)
        return when (rule) {
            "deal" -> SolitaireGame.start(first.toUInt().toInt()).text
            "page" -> solitaireActions(second)!!.fold(solitaire(";;0 0 0 0;0;").copy(board = SolitaireBoard.deal(cards(first)))) { game, action -> game.play(action)!! }.text
            "play" -> SolitaireGame.decode(first)?.text ?: NONE
            "hints" -> followHints(SolitaireGame.start(first.toUInt().toInt())).encode()
            "hint" -> solitaire(first).hint().text
            "advice" -> states(first).joinToString(" ") { it.hint().text }
            "follow" -> solitaire(first).let { game ->
                val hint = game.hint() as Move
                game.cardsAt(hint.from).indices.joinToString(" ", "${hint.code}: ") { "${game.touch(hint.from, it, hint).text}/${game.touch(hint.from, it).text}" }
            }
            "news" -> solitaireActions(second)!!.runningFold(solitaire(first)) { game, action -> game.play(action)!! }
                .zipWithNext { old, new -> "${new.news(old).text}/${old.news(new).text}" }.joinToString(" ")
            "legal" -> SolitaireGame.decode(first)!!.everyMove().joinToString(" ") { it.code }
            "touch" -> SolitaireGame.decode(first)!!.everyTouch().joinToString(" ") { it.text }
            "finish" -> generateSequence(solitaire(first)) { game -> game.finishStep()?.let(game::play) }.mapNotNull { it.finishStep() }.joinToString("") { it.code }.ifEmpty { NONE }
            "tops" -> SolitaireTable.tops(first.split(" ").let { (closed, open) -> solitaireColumn(closed.toInt(), open.toInt()) }).joinToString(" ") { "${(it * 100).toInt()}" }
            "hit" -> points(0).joinToString(" ") { (x, y) -> SolitaireTable.hit(solitaire(first), x, y).text }
            "drop" -> {
                val from = if (words[0] == "w") Waste else Column(words[0].toInt() - 1)
                points(2).joinToString(" ") { (x, y) -> SolitaireTable.drop(solitaire(first), from, words[1].toInt(), x, y)?.code ?: NONE }
            }
            else -> error(rule)
        }
    }

    @Test fun `the deal is the shared shuffle, row by row from the left`() {
        val game = SolitaireGame.start(-1)
        assertEquals(listOf(29, 30, 47, 48, 6, 13, 40), game.columns.map { (it.closed + it.open)[0].id })
        assertEquals(15, game.stock.last().id)
        for (seed in 0..300) {
            val dealt = SolitaireGame.start(seed)
            assertEquals((0..6).toList(), dealt.columns.map { it.closed.size })
            assertTrue(dealt.columns.all { it.open.size == 1 })
            assertEquals(24, dealt.stock.size)
            assertEquals(ALL, dealt.everyCard())
            assertFalse(dealt.isStarted || dealt.isOver || dealt.canFinish)
        }
    }

    @Test fun `one card is turned at a time and the pile turns over in the same order`() {
        var game = SolitaireGame.start(5)
        val order = game.stock.reversed()
        repeat(2) {
            for (n in 1..24) {
                game = game.draw()!!
                assertEquals(order.take(n), game.waste)
            }
            assertTrue(game.stock.isEmpty())
            game = game.draw()!!
            assertEquals(order.reversed(), game.stock)
            assertTrue(game.waste.isEmpty())
        }
        assertEquals(50, game.moves)
        assertEquals(0, game.points)
        assertNull(solitaire(";;0 0 0 0;0;/KS").draw())
    }

    @Test fun `only a king goes to an empty column`() {
        val game = solitaire(";KH;0 0 0 0;0;,/QS,2C/KDQC")
        assertEquals(";;0 0 0 0;5;/KH,/QS,2C/KDQC,,,,", game.move(Waste, 1, Column(0))!!.text)
        assertEquals(";KH;0 0 0 0;5;/KDQC,/QS,/2C,,,,", game.move(Column(2), 2, Column(0))!!.text)
        assertNull(game.move(Column(1), 1, Column(0)))
        assertNull(game.move(Column(2), 1, Column(0)))
    }

    @Test fun `a run goes together to a card of the other colour, one higher`() {
        val game = solitaire(";;0 0 0 0;0;/9H8S7D,/9D,/9C,/TH,/8C")
        assertEquals(";;0 0 0 0;0;/9H,/9D8S7D,/9C,/TH,/8C,,", game.move(Column(0), 2, Column(1))!!.text)
        assertEquals(";;0 0 0 0;0;/9H8S,/9D,/9C,/TH,/8C7D,,", game.move(Column(0), 1, Column(4))!!.text)
        assertNull(game.move(Column(0), 2, Column(2)), "same colour")
        assertNull(game.move(Column(0), 3, Column(3)), "red on red")
        assertNull(game.move(Column(0), 1, Column(1)), "two lower")
        assertNull(game.move(Column(0), 2, Column(0)), "the same column")
    }

    @Test fun `a suit pile goes from the ace to the king of its suit, one card at a time`() {
        val game = solitaire(";AH;1 0 0 0;10;/3H2S,/3S,/2D")
        assertEquals(";;1 1 0 0;20;/3H2S,/3S,/2D,,,,", game.move(Waste, 1, Pile(1))!!.text)
        assertEquals(";AH;2 0 0 0;20;/3H,/3S,/2D,,,,", game.move(Column(0), 1, Pile(0))!!.text)
        assertNull(game.move(Waste, 1, Pile(0)), "another suit")
        assertNull(game.move(Column(1), 1, Pile(0)), "the two is missing")
        assertNull(game.move(Column(2), 1, Pile(2)), "the ace is missing")
        assertNull(game.move(Column(0), 2, Pile(0)), "two cards")
    }

    @Test fun `points of every kind of move`() {
        val game = solitaire(";6D;0 0 0 4;40;8H/5C,/7S,/6H,/5D")
        assertEquals(45, game.move(Waste, 1, Column(1))!!.points, "waste to column")
        assertEquals(55, game.move(Column(0), 1, Pile(3))!!.points, "to a suit pile, and a closed card opens")
        assertEquals(45, game.move(Column(0), 1, Column(2))!!.points, "a closed card opens")
        assertEquals(40, game.move(Column(2), 1, Column(1))!!.points, "column to column")
        val back = game.move(Pile(3), 1, Column(3))!!
        assertEquals(";6D;0 0 0 3;30;8H/5C,/7S,/6H,/5D4C,,,", back.text)
        assertEquals(40, back.move(Column(3), 1, Pile(3))!!.points)
    }

    @Test fun `forbidden actions change nothing and never throw`() {
        val game = solitaire("2S;AS;0 0 0 2;20;3D/KH,,/9S")
        val places = listOf(Stock, Waste, Pile(-1), Pile(0), Pile(4), Pile(Int.MAX_VALUE), Column(-1), Column(1), Column(7), Column(Int.MIN_VALUE))
        for (from in places) for (to in places) for (count in listOf(Int.MIN_VALUE, -1, 0, 2, 14, Int.MAX_VALUE)) assertNull(game.move(from, count, to))
        for (from in places - Waste) for (to in places) assertNull(game.move(from, 1, to), "$from $to")
        assertNull(game.move(Waste, 1, Stock))
        assertNull(game.move(Waste, 1, Waste))
        assertNull(game.move(Column(0), 1, Stock))
        for (place in places) for (index in listOf(Int.MIN_VALUE, -1, 1, 13, Int.MAX_VALUE)) {
            assertFalse(game.canTake(place, index))
            assertTrue(game.targets(place, index).isEmpty())
            if (place != Stock) assertNull(game.touch(place, index))
        }
        assertNull(SolitaireGame.start(3).undo())
    }

    @Test fun `what can be dragged and where to`() {
        val game = solitaire("2S;3H;0 2 0 0;20;9C/8D7C,/9S,/4S,/4C,,/KD")
        assertFalse(game.canTake(Stock, 0))
        assertTrue(game.canTake(Waste, 0) && game.canTake(Pile(1), 0) && game.canTake(Column(0), 0) && game.canTake(Column(0), 1))
        assertFalse(game.canTake(Pile(0), 0) || game.canTake(Column(4), 0) || game.canTake(Column(0), 2))
        assertEquals(listOf(Pile(1), Column(2), Column(3)), game.targets(Waste, 0))
        assertEquals(listOf(Column(1)), game.targets(Column(0), 0))
        assertEquals(listOf(Column(4), Column(6)), game.targets(Column(5), 0))
        assertTrue(game.targets(Pile(1), 0).isEmpty())
        assertEquals("KD", game.cardsAt(Column(5)).joinToString("") { it.text })
    }

    @Test fun `a touch goes to the suit pile first, then to the first column from the left`() {
        val game = solitaire("2S;3H;0 2 0 0;20;9C/8D7C,/9S,/4S,/4C,/KD")
        assertEquals(Draw, game.touch(Stock, 0))
        assertEquals(Move(Waste, 1, Pile(1)), game.touch(Waste, 0))
        assertEquals(Move(Column(0), 2, Column(1)), game.touch(Column(0), 0))
        assertNull(game.touch(Column(0), 1), "the seven has no place")
        assertNull(game.touch(Column(4), 0), "a king that already stands alone")
        assertNull(game.touch(Pile(1), 0))
        assertEquals(Move(Waste, 1, Column(2)), solitaire("2S;3H;0 1 0 0;20;,/9S,/4S,/4C").touch(Waste, 0))
        assertNull(solitaire(";;13 13 13 12;0;/KC").touch(Stock, 0))
    }

    @Test fun `undo gives back every state, but not the time`() {
        for (seed in 1..40) {
            val states = randomSolitaire(seed, 120)
            var game = states.last().plus(77)
            for (before in states.dropLast(1).reversed()) {
                game = game.undo()!!
                assertEquals(before.copy(seconds = 77), game)
            }
            assertNull(game.undo())
            assertFalse(game.isStarted)
        }
    }

    @Test fun `every random game keeps the deck, the runs and the points`() {
        for (seed in 1..40) for ((before, after) in randomSolitaire(seed, 200).zipWithNext()) {
            assertEquals(ALL, after.everyCard())
            assertEquals(before.moves + 1, after.moves)
            assertTrue(after.points >= after.piles.sum() * 10)
            for (column in after.columns) {
                assertTrue(column.open.isNotEmpty() || column.closed.isEmpty())
                assertTrue(column.open.zipWithNext().all { (low, high) -> high.fits(low) })
            }
            val opened = before.columns.sumOf { it.closed.size } - after.columns.sumOf { it.closed.size }
            val up = after.piles.sum() - before.piles.sum()
            val placed = before.stock.size + before.waste.size - after.stock.size - after.waste.size - maxOf(up, 0)
            assertEquals(up * 10 + opened * 5 + maxOf(placed, 0) * 5, after.points - before.points)
        }
    }

    @Test fun `the time is added, kept and limited`() {
        val game = SolitaireGame.start(9).plus(40).plus(2)
        assertEquals(42, game.seconds)
        assertEquals(42, game.plus(-5).plus(0).seconds)
        assertEquals(42, game.draw()!!.undo()!!.seconds)
        assertEquals(9_999_999, game.plus(Int.MAX_VALUE).plus(Int.MAX_VALUE).seconds)
        assertFalse(game.isStarted)
        assertEquals(0, solitaire(";;13 13 13 13;0;").plus(5).seconds)
    }

    @Test fun `a player who follows only the hints always stops and often wins`() {
        val ends = (1..200).map { followHints(SolitaireGame.start(it)) }
        assertTrue(ends.count { it.isOver } > 50, "${ends.count { it.isOver }}")
        for (seed in 1..100) followHints(randomSolitaire(seed, 120).last())
        for (end in ends.filter { !it.isOver }.take(60)) {
            assertFalse(end.canFinish)
            assertNull(end.board.gain(2), "without a hint no two moves gain anything: ${end.text}")
        }
    }

    /** A way of at most [moves] moves, with any card of the stock and waste, to open a closed card or put one more card up. */
    private fun SolitaireBoard.gain(moves: Int, start: SolitaireBoard = this): SolitaireBoard? {
        if (columns.sumOf { it.closed.size } < start.columns.sumOf { it.closed.size } || piles.sum() > start.piles.sum()) return this
        if (moves == 0) return null
        val pile = stock + waste
        val turned = pile.map { copy(stock = pile - it, waste = listOf(it)) }.ifEmpty { listOf(this) }
        return turned.firstNotNullOfOrNull { board ->
            solitaire(";;0 0 0 0;0;").copy(board = board).everyMove().filter { it.from == Waste || board == turned[0] }
                .firstNotNullOfOrNull { board.play(it)?.gain(moves - 1, start) }
        }
    }

    @Test fun `with every card open the game can always be finished`() {
        var finished = 0
        for (seed in 1..400) {
            var game = randomOpenGame(seed)
            assertTrue(game.canFinish)
            var draws = 0
            while (!game.isOver) {
                val step = game.finishStep()!!
                draws = if (step == Draw) draws + 1 else 0
                assertTrue(draws <= 25)
                game = game.play(step)!!
            }
            assertNull(game.finishStep())
            assertNull(game.hint())
            assertFalse(game.canFinish)
            finished++
        }
        assertEquals(400, finished)
        assertNull(SolitaireGame.start(1).finishStep())
    }

    @Test fun `a whole game to the last card`() {
        val seed = (1..400).first { followHints(SolitaireGame.start(it)).isOver }
        val game = followHints(SolitaireGame.start(seed))
        assertEquals(listOf(13, 13, 13, 13), game.piles)
        assertTrue(game.stock.isEmpty() && game.waste.isEmpty() && game.columns.all { it.open.isEmpty() && it.closed.isEmpty() })
        assertTrue(game.points >= 52 * 10 + 21 * 5)
        assertNull(game.draw())
        assertEquals(game, SolitaireGame.decode(game.encode()))
    }

    @Test fun `a saved game comes back whole`() {
        for (seed in listOf(0, 1, -1, Int.MIN_VALUE, 20_261_229)) for (game in randomSolitaire(seed, 150)) {
            val saved = game.plus(seed and 0xffff).encode()
            assertEquals(saved, SolitaireGame.decode(saved)?.encode())
        }
        val last = randomSolitaire(8, 150).last().plus(9)
        assertEquals(last, SolitaireGame.decode(last.encode()))
        assertEquals(last.undo(), SolitaireGame.decode(last.encode())!!.undo())
        assertEquals("1;4294967295;0;", SolitaireGame.start(-1).encode())
    }

    @Test fun `a damaged saved text is no game`() {
        val good = randomSolitaire(8, 60).last().encode()
        assertNotNull(SolitaireGame.decode(good))
        val bad = listOf(
            "", ";", "1", "1;8;0", "1;8;0;x", "1;8;0;d;", "1;8;0;d ", " 1;8;0;d", "1;8;0;D", "1;8;0;wS", "1;8;0;w", "1;8;0;wS0", "1;8;0;wSe",
            "2;8;0;", "01;8;0;", "1;08;0;", "1;+8;0;", "1;-1;0;", "1;4294967296;0;", "1;;0;", "1;8;;", "1;8;-1;", "1;8;10000000;",
            "1;8;99999999999999999999;", "1;8;0;wS1", "1;8;0;121", "1;8;0;11d", "1;\u0668;0;", "1;8;0;\u00e9", "1;8;0;" + "d".repeat(60_001), "d".repeat(200_001),
            "1;8;0;" + "wS1".repeat(60_000), ";".repeat(200_000), good.replaceFirst("1;", "0;"), good + "8",
        )
        for (text in bad) assertNull(SolitaireGame.decode(text), text.take(40))
        for (cut in good.indices) SolitaireGame.decode(good.take(cut))?.let { assertEquals(good.take(cut), it.encode()) }
    }

    @Test fun `the longest game still has a saved text`() {
        val full = SolitaireGame.decode("1;8;0;" + "d".repeat(60_000))!!
        assertEquals(60_000, full.moves)
        assertNull(full.draw())
        assertEquals(59_999, full.undo()!!.moves)
    }
}

private val ALL = (0 until 52).toList()

private fun SolitaireGame.everyCard(): List<Int> =
    (stock + waste + columns.flatMap { it.closed + it.open } + piles.flatMapIndexed { suit, n -> (1..n).map { SolitaireCard.of(it, SolitaireSuit.entries[suit]) } })
        .map { it.id }.sorted()

/** Every state of a game that mixes hints, draws and any legal move, so that it goes far and also back from the suit piles. */
internal fun randomSolitaire(seed: Int, length: Int): List<SolitaireGame> {
    val random = GameRandom(seed xor 0x5EED)
    return generateSequence(SolitaireGame.start(seed)) { game ->
        val moves = game.everyMove()
        val action = when (random.next(4)) {
            0 -> null
            1 -> if (moves.isEmpty()) null else moves[random.next(moves.size)]
            else -> game.hint()
        }
        game.play(action ?: Draw)
    }.take(length).toList()
}

private fun SolitaireGame.everyMove(): List<Move> =
    (listOf(Waste) + (0..3).map { Pile(it) } + (0..6).map { Column(it) }).flatMap { from ->
        val cards = cardsAt(from).size
        (0 until cards).flatMap { index -> targets(from, index).map { Move(from, cards - index, it) } }
    }

private fun followHints(start: SolitaireGame): SolitaireGame {
    var game = start
    repeat(2_000) { game = game.play(game.hint() ?: return game)!! }
    error("the hints of ${start.seed} never stop")
}

private fun SolitaireGame.everyTouch(): List<SolitaireAction?> =
    (listOf(Stock, Waste) + (0..3).map { Pile(it) } + (0..6).map { Column(it) }).flatMap { place -> cardsAt(place).indices.map { touch(place, it) }.ifEmpty { listOf(touch(place, 0)) } }

/** The states of a saved game, from the deal to its last action. */
private fun states(saved: String): List<SolitaireGame> = SolitaireGame.decode(saved)!!.let { last ->
    last.actions.runningFold(SolitaireGame.start(last.seed)) { game, action -> game.play(action)!! }
}

/** A position without closed cards: random runs, random suit piles, the rest in the stock and waste. */
private fun randomOpenGame(seed: Int): SolitaireGame {
    val random = GameRandom(seed)
    val piles = List(4) { random.next(12) }
    val left = random.shuffled(ALL.map(::SolitaireCard).filter { it.rank > piles[it.suit.ordinal] }).toMutableList()
    val columns = List(7) {
        val run = mutableListOf<SolitaireCard>()
        repeat(random.next(9)) { left.firstOrNull { run.isEmpty() || it.fits(run.last()) }?.let { left -= it; run += it } }
        SolitaireColumn(emptyList(), run)
    }
    val stock = random.next(left.size + 1)
    return SolitaireGame(seed, 0, emptyList(), SolitaireBoard(columns, left.take(stock), left.drop(stock), piles, 0))
}

internal fun solitaireColumn(closed: Int, open: Int) = SolitaireColumn(List(closed) { SolitaireCard(it) }, List(open) { SolitaireCard(it) })

private const val NONE = "-"
private const val RANKS = "A23456789TJQK"
private const val SUITS = "SHDC"

private val SolitaireCard.text: String get() = "${RANKS[rank - 1]}${SUITS[suit.ordinal]}"

private val SolitaireAction?.text: String get() = this?.code ?: NONE

private val SolitaireSpot?.text: String get() = this?.let { "${it.place.code}${it.index}" } ?: NONE

private fun cards(text: String): List<SolitaireCard> =
    text.chunked(2).map { SolitaireCard.of(RANKS.indexOf(it[0]) + 1, SolitaireSuit.entries[SUITS.indexOf(it[1])]) }

/** stock;waste;suit piles;points;columns as closed/open. The last card of each list is on top. */
private val SolitaireGame.text: String
    get() {
        fun List<SolitaireCard>.text() = joinToString("") { it.text }
        val columns = columns.joinToString(",") { if (it.open.isEmpty()) "" else "${it.closed.text()}/${it.open.text()}" }
        return "${stock.text()};${waste.text()};${piles.joinToString(" ")};$points;$columns"
    }

internal fun solitaire(text: String): SolitaireGame {
    val (stock, waste, piles, points, columns) = text.split(";")
    val given = columns.split(",").map { SolitaireColumn(cards(it.substringBefore("/")), cards(it.substringAfter("/", ""))) }
    return SolitaireGame(
        1, 0, emptyList(),
        SolitaireBoard(given + List(7 - given.size) { SolitaireColumn(emptyList(), emptyList()) }, cards(stock), cards(waste), piles.split(" ").map { it.toInt() }, points.toInt()),
    )
}
