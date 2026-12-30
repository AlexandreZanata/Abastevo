package com.anpfuel.domain.games

import com.anpfuel.domain.games.SolitairePlace.Column
import com.anpfuel.domain.games.SolitairePlace.Pile
import com.anpfuel.domain.games.SolitairePlace.Stock
import com.anpfuel.domain.games.SolitairePlace.Waste
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class SolitaireGameTableTest {
    private val rows = listOf(Stock, Waste) + (0..3).map { Pile(it) }

    @Test fun `every column that can exist stays in the tray and shows every open card`() {
        for (closed in 0..6) for (open in 1..13) {
            val tops = SolitaireTable.tops(solitaireColumn(closed, open))
            val steps = tops.zipWithNext { a, b -> b - a }
            assertEquals(closed + open, tops.size)
            assertEquals(SolitaireTable.COLUMN_TOP, tops.first())
            assertTrue(tops.last() + SolitaireTable.CARD_HEIGHT <= SolitaireTable.TRAY_TOP + SolitaireTable.TRAY_HEIGHT - 4.9f, "$closed $open")
            assertTrue(steps.take(closed).all { it in 3.99f..10.01f }, "$closed $open $steps")
            assertTrue(steps.drop(closed).all { it in 18f..48.01f }, "$closed $open $steps")
            if (closed + open < 11) assertTrue(steps.drop(closed).all { it > 25.9f }, "$closed $open $steps")
        }
        assertTrue(SolitaireTable.tops(solitaireColumn(0, 0)).isEmpty())
    }

    @Test fun `the approved page`() {
        assertEquals(listOf(283f, 331f, 379f), SolitaireTable.tops(solitaireColumn(0, 3)))
        assertEquals(listOf(283f, 293f, 303f, 313f, 323f, 371f, 419f), SolitaireTable.tops(solitaireColumn(4, 3)))
        assertEquals(44.62f, SolitaireTable.tops(solitaireColumn(2, 6)).let { it[3] - it[2] }, 0.01f)
        assertEquals(listOf(12f, 68f, 180f, 236f, 292f, 348f), rows.map(SolitaireTable::left))
        assertEquals(348f, SolitaireTable.left(Column(6)))
        assertEquals(634f, SolitaireTable.TITLE + SolitaireTable.BOARD)
        val page = solitaire("8DQC6H5S9C4S9H7C3CKD;KHJH;3 0 4 2;180;/KC")
        assertEquals(listOf(5, 1, 2, 0, 3, 1), rows.map { SolitaireTable.edges(page, it) })
    }

    @Test fun `every open card answers in its own strip, in many positions`() {
        for (seed in 1..60) for (game in randomSolitaire(seed, 200).filterIndexed { i, _ -> i % 10 == 0 }) for ((k, column) in game.columns.withIndex()) {
            val middle = SolitaireTable.left(Column(k)) + SolitaireTable.CARD_WIDTH / 2
            val tops = SolitaireTable.tops(column).drop(column.closed.size) + (SolitaireTable.TRAY_TOP + SolitaireTable.TRAY_HEIGHT)
            for (i in column.open.indices) for (y in listOf(tops[i] + 0.5f, tops[i + 1] - 0.5f)) for (x in listOf(middle, middle - 27f, middle + 27f)) {
                assertEquals(SolitaireSpot(Column(k), i), SolitaireTable.hit(game, x, y))
            }
            assertEquals(SolitaireSpot(Column(k), 0), SolitaireTable.hit(game, middle, SolitaireTable.COLUMN_TOP + 1))
        }
    }

    @Test fun `places of the upper row, empty places and the outside`() {
        val game = solitaire(";;0 0 0 0;0;/KC")
        for (place in rows) {
            val x = SolitaireTable.left(place)
            for (at in listOf(x - 1.9f to 150f, x + 26 to 210f, x + 53.9f to 278f)) assertEquals(SolitaireSpot(place, 0), SolitaireTable.hit(game, at.first, at.second))
        }
        assertEquals(SolitaireSpot(Column(3), 0), SolitaireTable.hit(game, 206f, 600f))
        assertEquals(SolitaireSpot(Column(0), 0), SolitaireTable.hit(game, 0f, 620f))
        assertEquals(SolitaireSpot(Column(6), 0), SolitaireTable.hit(game, 412f, 280f))
        for ((x, y) in listOf(150f to 210f, 206f to 148f, 206f to 622f, -1f to 300f, 413f to 300f, Float.NaN to 300f, 50f to Float.NaN)) assertNull(SolitaireTable.hit(game, x, y))
    }

    @Test fun `a card falls on the legal place that it covers most`() {
        val game = solitaire(";2H;0 1 0 0;10;/3S,/3C,/9D,,/KD,/2D")
        fun drop(x: Float, y: Float) = SolitaireTable.drop(game, Waste, 0, x, y)
        assertEquals(Column(0), drop(12f, 331f))
        assertEquals(Column(0), drop(38f, 500f))
        assertEquals(Column(1), drop(42f, 300f))
        assertEquals(Pile(1), drop(236f, 169f))
        assertEquals(Pile(1), drop(348f, 190f), "over another suit pile")
        assertEquals(Column(1), drop(100f, 331f), "partly over a place that is not legal")
        assertNull(drop(124f, 331f))
        assertNull(drop(68f, 169f), "back at its own place")
        assertNull(drop(68f, 200f))
        assertNull(drop(-300f, 5_000f))
        assertNull(SolitaireTable.drop(game, Column(4), 0, 124f, 331f), "no legal place there")
        assertEquals(Column(3), SolitaireTable.drop(game, Column(4), 0, 200f, 331f))
        assertNull(SolitaireTable.drop(game, Stock, 0, 12f, 331f))
        assertNull(SolitaireTable.drop(game, Column(0), 5, 12f, 331f))
    }
}
