package com.anpfuel.domain.portable

import com.anpfuel.domain.portable.FuelBoardOcr.Token
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class FuelBoardDotMatrixTest {
    @Test fun repeatedLatticesWithVisibleDecimalMarksProduceBoundedTiles() {
        val board = Board()
        val a = board.display("GASOLINA", "6,52", 55)
        val b = board.display("ETANOL", "3.69", 137)
        val tiles = board.tiles()
        assertEquals(listOf(a, b), tiles.map { it.anchor })
        assertTrue(tiles.all { it.width * it.height == it.pixels.size })
        assertTrue(tiles.all { it.pixels.any { pixel -> pixel == BLACK } })
        assertEquals("6,52", tiles[0].read("6.52")?.text)
        assertEquals("3.69", tiles[1].read("3,69")?.text)
        for (result in listOf("652", "6,5", "6,521", "6,52 9", "6,52*", "6.5?", "R$ 6,52")) {
            assertNull(tiles[0].read(result), result)
        }
    }

    @Test fun aFourthPhysicalDigitRequiresAnExplicitThreeDecimalReading() {
        val board = Board()
        board.display("DIESEL S10", "6,520", 55)
        board.display("ETANOL", "3,689", 137)
        val tiles = board.tiles()
        assertEquals(2, tiles.size)
        assertNull(tiles[0].read("6,52"))
        assertEquals("6,520", tiles[0].read("6,520")?.text)
        assertEquals("3,689", tiles[1].read("3,689")?.text)
        assertNull(tiles[1].read("3,669"))
    }

    @Test fun fourWideDigitsFitInTheTileWithoutLosingTheFirstOne() {
        val board = Board(width = 420, height = 300, digits = WIDE_DIGITS)
        board.display("GASOLINA", "6,589", 55)
        board.display("ETANOL", "3,998", 175)
        val tiles = board.tiles()
        assertEquals(2, tiles.size)
        for (tile in tiles) {
            val black = (0 until tile.width).filter { x -> (0 until tile.height).any { tile.pixels[it * tile.width + x] == BLACK } }
            val shapes = black.fold(listOf<List<Int>>()) { found, x ->
                if (found.lastOrNull()?.last() == x - 1) found.dropLast(1) + listOf(found.last() + x) else found + listOf(listOf(x))
            }
            // One digit, the decimal mark and three digits. A dot cut at the left edge would continue on the right edge.
            assertEquals(5, shapes.size)
            assertEquals(1, shapes.filterIndexed { index, _ -> index != 1 }.map { it.size }.distinct().size, shapes.toString())
            assertTrue(black.last() < tile.width - 1)
        }
        assertEquals("6,589", tiles[0].read("6,589")?.text)
        assertEquals("3,998", tiles[1].read("3,998")?.text)
        assertNull(tiles[0].read("6,58"))
    }

    @Test fun aClosedInteriorVetoesAnOpenDigitWithoutCorrectingTheReading() {
        val board = Board()
        board.display("DIESEL S500", "6,76", 55)
        board.display("ETANOL", "4,30", 137)
        val tiles = board.tiles()
        assertEquals(2, tiles.size)
        assertEquals("6,76", tiles[0].read("6,76")?.text)
        assertEquals("4,30", tiles[1].read("4,30")?.text)
        for (openDigit in "12357") assertNull(tiles[0].read("6,7" + openDigit), openDigit.toString())
        assertNull(tiles[1].read("4,35"))
    }

    @Test fun theGridCannotSupplyASeparatorOrReplaceAPhysicalMark() {
        for (badMark in listOf(Decoration.NONE, Decoration.STAR, Decoration.HIGH, Decoration.TWO)) {
            val board = Board()
            board.display("GASOLINA", "6,52", 55, badMark)
            board.display("ETANOL", "3,69", 137)
            assertTrue(board.tiles().isEmpty(), badMark.name)
        }
    }

    @Test fun aTaxReportOrMixedQuantityStaysOutOfThePriceRetry() {
        val report = Board()
        report.display("GASOLINA", "6,52", 55)
        report.display("ETANOL", "3,69", 137)
        report.tokens += Token("COMPOSIÇÃO TRIBUTÁRIA", 18, 8, 300, 27)
        assertTrue(report.tiles().isEmpty())

        val quantity = Board()
        quantity.display("GASOLINA", "6,52", 55)
        quantity.display("ETANOL", "3,69", 137)
        quantity.tokens += Token("LITROS", 286, 74, 346, 90)
        assertTrue(quantity.tiles().isEmpty())
    }

    @Test fun captionsBesideLitNumbersWithoutAnOfferHeadingDoNotTriggerPixelReads() {
        val board = Board(hasOfferHeader = false)
        board.display("GASOLINA", "6,52", 55)
        board.display("ETANOL", "3,69", 137)
        assertTrue(FuelBoardDotMatrix.find(370, 270, board.tokens) { _, _, _, _ ->
            error("ambiguous unit")
        }.isEmpty())
    }

    @Test fun unequalPanelPositionsOrSolidStrokesCannotEstablishADotMatrix() {
        val offset = Board()
        offset.display("GASOLINA", "6,52", 55)
        offset.display("ETANOL", "3,69", 137, x = 213)
        assertTrue(offset.tiles().isEmpty())

        val stroke = Board()
        stroke.display("GASOLINA", "6,52", 55, radius = 5)
        stroke.display("ETANOL", "3,69", 137, radius = 5)
        assertTrue(stroke.tiles().isEmpty())
    }

    @Test fun anOrdinaryExactAmountIsNotReplacedAndInvalidBoundsNeverReadPixels() {
        val board = Board()
        board.display("GASOLINA", "6,52", 55)
        val missing = board.display("ETANOL", "3,69", 137)
        board.tokens += Token("6,52", 152, 51, 271, 106)
        assertEquals(listOf(missing), board.tiles().map { it.anchor })
        assertTrue(FuelBoardDotMatrix.find(0, 280, board.tokens) { _, _, _, _ -> error("unexpected read") }.isEmpty())
        assertTrue(FuelBoardDotMatrix.find(370, 280, List(513) { missing }) { _, _, _, _ ->
            error("unexpected read")
        }.isEmpty())
    }

    private enum class Decoration { DECIMAL, NONE, STAR, HIGH, TWO }

    private class Board(
        hasOfferHeader: Boolean = true,
        private val width: Int = 370,
        private val height: Int = 270,
        private val digits: Map<Char, List<String>> = DIGITS,
    ) {
        private val base = digits.getValue('0').lastIndex * 10
        private val advance = digits.getValue('0').first().length * 8 + 8
        private val bitmap = IntArray(width * height) { BLACK }
        val tokens = mutableListOf<Token>().apply {
            if (hasOfferHeader) add(Token("PREÇOS POR LITRO", 19, 6, 270, 27))
        }

        fun display(
            label: String, text: String, y: Int, mark: Decoration = Decoration.DECIMAL,
            x: Int = 155, radius: Int = 3,
        ): Token {
            val anchor = Token(label, 21, y + base / 2 - 11, 123, y + base / 2 + 16)
            tokens += anchor
            var offset = x
            for (c in text) {
                if (c == ',' || c == '.') {
                    when (mark) {
                        Decoration.DECIMAL -> {
                            circle(offset + 2, y + base + 3, 5)
                            if (c == ',') circle(offset, y + base + 7, 3)
                        }
                        Decoration.NONE -> Unit
                        Decoration.STAR -> {
                            for (d in -5..5) {
                                circle(offset + d, y + base + 1 + d, 1)
                                circle(offset + d, y + base + 1 - d, 1)
                            }
                        }
                        Decoration.HIGH -> circle(offset + 2, y + 4, 5)
                        Decoration.TWO -> {
                            circle(offset - 4, y + base + 3, 5)
                            circle(offset + 7, y + base + 3, 5)
                        }
                    }
                    offset += 19
                } else {
                    for ((v, line) in digits.getValue(c).withIndex()) {
                        for ((u, dot) in line.withIndex()) {
                            if (dot == '#') circle(offset + u * 8, y + v * 10, radius)
                        }
                    }
                    offset += advance
                }
            }
            return anchor
        }

        private fun circle(x: Int, y: Int, radius: Int) {
            for (v in -radius..radius) for (u in -radius..radius) {
                if (u * u + v * v <= radius * radius) bitmap[(y + v) * width + x + u] = WHITE
            }
        }

        fun tiles() = FuelBoardDotMatrix.find(width, height, tokens) { x, y, w, h ->
            assertTrue(x >= 0 && y >= 0 && x + w <= width && y + h <= height)
            assertTrue(w * h <= 250_000)
            IntArray(w * h) { bitmap[(y + it / w) * width + x + it % w] }
        }
    }

    companion object {
        private const val BLACK = -0x1000000
        private const val WHITE = -1
        private val DIGITS = mapOf(
            '0' to listOf(".#.", "#.#", "#.#", "#.#", ".#."),
            '2' to listOf("##.", "..#", ".#.", "#..", "###"),
            '3' to listOf("##.", "..#", ".#.", "..#", "##."),
            '4' to listOf(".##", "#.#", "###", "..#", "..#"),
            '5' to listOf("###", "#..", "##.", "..#", "##."),
            '6' to listOf(".##", "#..", "###", "#.#", ".#."),
            '7' to listOf("###", "..#", ".#.", "#..", "#.."),
            '8' to listOf("###", "#.#", ".#.", "#.#", "###"),
            '9' to listOf(".#.", "#.#", ".##", "..#", "##."),
        )
        private val WIDE_DIGITS = mapOf(
            '0' to listOf(".###.", "#...#", "#...#", "#...#", "#...#", "#...#", ".###."),
            '3' to listOf(".###.", "#...#", "....#", "..##.", "....#", "#...#", ".###."),
            '5' to listOf("#####", "#....", "####.", "....#", "....#", "#...#", ".###."),
            '6' to listOf(".###.", "#...#", "#....", "####.", "#...#", "#...#", ".###."),
            '8' to listOf(".###.", "#...#", "#...#", ".###.", "#...#", "#...#", ".###."),
            '9' to listOf(".###.", "#...#", "#...#", ".####", "....#", "#...#", ".###."),
        )
    }
}
