package com.anpfuel.domain.games

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import kotlin.math.abs

class DominoGameTableTest {
    @Test fun `the chain of the approved page lies as on the page`() {
        val chain = dominoLinks("53 30 05 55 56 66 63 34 42 20 04 44")
        val layout = DominoTable.layout(chain, 5)
        assertEquals(36f, layout.half)
        // In half tiles from the middle of the start: left, top, width, height, first and second number.
        val page = listOf(
            "-2.5 1.5 2 1 35", "-4.5 1.5 2 1 03", "-4.5 -0.5 1 2 50", "-3.5 -1 1 2 55", "-2.5 -0.5 2 1 56", "-0.5 -1 1 2 66",
            "0.5 -0.5 2 1 63", "2.5 -0.5 2 1 34", "3.5 -2.5 1 2 24", "2.5 -3.5 2 1 02", "0.5 -3.5 2 1 40", "-0.5 -4 1 2 44",
        )
        val expected = page.map { row ->
            val (x, y, w, h, numbers) = row.split(" ")
            DominoPiece(DominoBox(206 + x.toFloat() * 36, 257 + y.toFloat() * 36, w.toFloat() * 36, h.toFloat() * 36), numbers[0] - '0', numbers[1] - '0')
        }
        assertEquals(expected, layout.pieces)
        assertEquals(mapOf(DominoEnd.LEFT to DominoBox(192f, 305f, 64f, 48f), DominoEnd.RIGHT to DominoBox(120f, 125f, 64f, 48f)), layout.places)
    }

    @Test fun `every chain of played matches is tidy and only gets smaller`() {
        val halves = HashMap<Float, Int>()
        for (seed in 1..200) {
            var start = 0
            var last = DominoTable.layout(emptyList(), 0)
            dominoMatch(seed, GameRandom(seed)) { game ->
                val layout = DominoTable.layout(game.chain, game.start)
                if (game.chain.isNotEmpty()) {
                    check(game.chain, game.start, layout)
                    halves.merge(layout.half, 1, Int::plus)
                    assertTrue(layout.half <= last.half)
                    if (layout.half == last.half) assertEquals(last.pieces, layout.pieces.drop(game.start - start).take(last.pieces.size))
                }
                start = game.start
                last = layout
            }
        }
        assertTrue(halves.getValue(36f) + halves.getValue(31f) > halves.values.sum() * 7 / 10, "$halves")
    }

    @Test fun `every chain of all 28 tiles has room, wherever it started`() {
        for (seed in 1..1500) {
            val random = GameRandom(seed)
            val chain = wholeChain(random)
            assertEquals(28, chain.map { it.tile }.toSet().size)
            for (start in listOf(0, 27, random.next(28))) check(chain, start, DominoTable.layout(chain, start))
        }
    }

    @Test fun `the doubles may come anywhere in the longest arm`() {
        val random = GameRandom(5)
        repeat(4000) {
            // Seven doubles, never two together, among 21 other tiles.
            val gaps = random.shuffled((0..21).toList()).take(7).toSet()
            val doubles = (0..21).flatMap { gap -> listOfNotNull(true.takeIf { gap in gaps }, false.takeIf { gap < 21 }) }
            val chain = doubles.map { if (it) DominoLink(0, 0) else DominoLink(0, 1) }
            for (start in listOf(0, 27)) checkRoom(DominoTable.layout(chain, start))
        }
    }

    @Test fun `the first tile has one free place in the middle`() {
        val layout = DominoTable.layout(emptyList(), 0)
        assertEquals(listOf(DominoEnd.RIGHT), layout.places.keys.toList())
        assertEquals(206f to 257f, layout.places.getValue(DominoEnd.RIGHT).let { it.centerX to it.centerY })
        assertEquals(DominoEnd.RIGHT, DominoTable.placeAt(layout, 206f, 257f))
    }

    @Test fun `a touch finds the free place, also a little outside`() {
        for (seed in 1..100) dominoMatch(seed, GameRandom(seed)) { game ->
            val layout = DominoTable.layout(game.chain, game.start)
            for ((end, box) in layout.places) {
                assertEquals(end, DominoTable.placeAt(layout, box.centerX, box.centerY))
                for (x in listOf(-23f, 23f)) for (y in listOf(-23f, 23f)) {
                    val touched = DominoTable.placeAt(layout, box.centerX + x, box.centerY + y)
                    assertTrue(touched == end || layout.places.size == 2 && touched != null)
                }
            }
            assertNull(DominoTable.placeAt(layout, 206f, 500f))
        }
    }

    @Test fun `the hand has room in the tray for 1 to 21 tiles`() {
        val page = DominoTable.hand(6)
        assertEquals(listOf(23f, 54f, 108f, 335f), listOf(page[0].x, page[0].width, page[0].height, page[5].x))
        assertEquals(484.72f, page[0].y, 0.01f)
        assertEquals(462.72f, page[5].y - DominoTable.handRise(6), 0.01f)
        for (count in 1..21) {
            val boxes = DominoTable.hand(count)
            val rise = DominoTable.handRise(count)
            assertEquals(count, boxes.size)
            for ((i, box) in boxes.withIndex()) {
                assertTrue(box.x >= 10f && box.right <= 402f && box.y - rise >= DominoTable.BED.y && box.bottom <= DominoTable.BED.bottom)
                assertEquals(box.height, 2 * box.width)
                for (other in boxes.drop(i + 1)) assertTrue(air(box, other) >= 0f, "$count")
                for (y in listOf(box.y - rise + 5, box.centerY, box.bottom)) {
                    val width = (0..412).count { DominoTable.handAt(count, it.toFloat(), y) == i }
                    assertTrue(width >= 36, "$count $i $width")
                    assertEquals(i, DominoTable.handAt(count, box.centerX, y))
                }
            }
            assertNull(DominoTable.handAt(count, 206f, 420f))
            assertNull(DominoTable.handAt(count, 206f, 640f))
        }
        assertNull(DominoTable.handAt(0, 206f, 520f))
        assertNull(DominoTable.handAt(1, 60f, 520f))
    }

    @Test fun `the row of the phone fits for 1 to 21 tiles`() {
        assertEquals(DominoBox(154f, 20f, 28f, 56f), DominoTable.phoneHand(3)[0])
        for (count in 1..21) {
            val boxes = DominoTable.phoneHand(count)
            assertEquals(count, boxes.size)
            assertTrue(boxes.first().x >= 14f && boxes.last().right <= 398f && boxes.all { it.bottom <= DominoTable.PHONE_TEXT_TOP })
            for (i in 1 until count) assertTrue(boxes[i].x - boxes[i - 1].right >= 1.9f)
        }
        assertEquals(emptyList<DominoBox>(), DominoTable.phoneHand(0))
    }

    /** What the player must see in every chain: one clear line of play, all of it inside its room. */
    private fun check(chain: List<DominoLink>, start: Int, layout: DominoLayout) {
        checkRoom(layout)
        val name = "$chain $start"
        assertEquals(chain.map { it.tile }, layout.pieces.map { DominoTile(minOf(it.first, it.second), maxOf(it.first, it.second)) })
        for (i in 1..chain.lastIndex) {
            val before = middles(layout.pieces[i - 1])
            val number = chain[i].left
            assertTrue(before.any { a -> middles(layout.pieces[i]).any { b -> a.third == number && b.third == number && abs(a.first - b.first) + abs(a.second - b.second) == layout.half } }, name)
        }
        // A double lies across the tile that it was joined to.
        for (i in chain.indices) if (chain[i].isDouble && i != start) {
            val joined = layout.pieces[if (i > start) i - 1 else i + 1]
            assertTrue(isUpright(layout.pieces[i]) != isUpright(joined), name)
        }
        assertEquals(chain[start].isDouble, isUpright(layout.pieces[start]))
    }

    private fun checkRoom(layout: DominoLayout) {
        val boxes = layout.pieces.map { it.box }
        val places = layout.places.values.toList()
        for (box in boxes + places) assertTrue(box.x >= 8f && box.right <= 404f && box.y >= DominoTable.TOP && box.bottom <= DominoTable.BOTTOM, "$box")
        for (i in boxes.indices) for (j in i + 1..boxes.lastIndex) {
            val air = air(boxes[i], boxes[j])
            if (j == i + 1) assertEquals(0f, air) else assertTrue(air >= layout.half / 2)
        }
        for ((end, box) in layout.places) {
            assertTrue(maxOf(box.width, box.height) >= 48f && minOf(box.width, box.height) >= layout.half)
            assertTrue(boxes.all { air(box, it) >= 0f })
            assertTrue(air(box, if (end == DominoEnd.LEFT) boxes.first() else boxes.last()) <= 4f)
        }
        assertTrue(air(places[0], places[1]) > 0f)
        assertTrue(layout.half >= 17f)
    }

    private fun air(a: DominoBox, b: DominoBox) = maxOf(maxOf(a.x - b.right, b.x - a.right), maxOf(a.y - b.bottom, b.y - a.bottom))
    private fun isUpright(piece: DominoPiece) = piece.box.height > piece.box.width

    /** The middle of each half with its number; a double can also be joined at its middle. */
    private fun middles(piece: DominoPiece): List<Triple<Float, Float, Int>> {
        val box = piece.box
        val half = minOf(box.width, box.height) / 2
        return listOf(
            Triple(box.x + half, box.y + half, piece.first),
            Triple(box.right - half, box.bottom - half, piece.second),
        ) + listOfNotNull(Triple(box.centerX, box.centerY, piece.first).takeIf { piece.first == piece.second })
    }

    /** All 28 tiles in one line: a random walk that takes in the rest wherever it got stuck. */
    private fun wholeChain(random: GameRandom): List<DominoLink> {
        val left = DominoTile.ALL.toMutableList()
        val stack = arrayListOf(random.next(7))
        val path = ArrayList<Int>()
        while (stack.isNotEmpty()) {
            val fitting = left.filter { it.has(stack.last()) }
            if (fitting.isEmpty()) path += stack.removeAt(stack.lastIndex) else {
                val tile = fitting[random.next(fitting.size)]
                left -= tile
                stack += tile.other(stack.last())
            }
        }
        return path.zipWithNext { a, b -> DominoLink(a, b) }
    }
}
