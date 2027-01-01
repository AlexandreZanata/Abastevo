package com.anpfuel.domain.portable

import com.anpfuel.domain.portable.FuelBoardOcr.Result
import com.anpfuel.domain.portable.FuelBoardOcr.Row
import com.anpfuel.domain.portable.FuelBoardOcr.Token
import com.anpfuel.domain.valueobject.FuelProduct
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.Test

class FuelBoardAmberTest {
    private val width = 640
    private val height = 620
    private val labels = listOf("ETANOL", "GASOLINA COMUM", "DIESEL S10")
    private val prefixes = listOf("4,38", "5,62", "6,48")
    private val raw = labels.flatMapIndexed { index, text ->
        val cy = index * 180 + 110
        listOf(Token(text, 50, cy - 10, 230, cy + 10), Token(prefixes[index], 301, cy - 41, 515, cy + 41))
    }
    private val initial = FuelBoardOcr.associate(raw)
    private val ethanol = Row(FuelProduct.ETHANOL, 4380)

    private fun lamps(
        last: Int = 4,
        raised: Boolean = true,
        comma: Boolean = true,
        extra: Boolean = false,
        lit: Int = 0xffffb223.toInt(),
    ): IntArray {
        val rgb = IntArray(width * height)
        fun bar(x: Int, y: Int, w: Int, h: Int) {
            for (j in y until y + h) for (i in x until x + w) rgb[j * width + i] = lit
        }
        fun draw(number: Int, x: Int, y: Int, h: Int) {
            val w = h / 2
            val b = h / 9
            val bars = listOf("abcdef", "bc", "abdeg", "abcdg", "bcfg",
                "acdfg", "acdefg", "abc", "abcdefg", "abcdfg")[number]
            if ('a' in bars) bar(x + b, y, w - 2 * b, b)
            if ('b' in bars) bar(x + w - b, y + b, b, h / 2 - b)
            if ('c' in bars) bar(x + w - b, y + h / 2, b, h / 2 - b)
            if ('d' in bars) bar(x + b, y + h - b, w - 2 * b, b)
            if ('e' in bars) bar(x, y + h / 2, b, h / 2 - b)
            if ('f' in bars) bar(x, y + b, b, h / 2 - b)
            if ('g' in bars) bar(x + b, y + h / 2 - b / 2, w - 2 * b, b)
        }
        for ((index, prefix) in prefixes.withIndex()) {
            val y = 65 + index * 180
            val digits = prefix.filter(Char::isDigit)
            draw(digits[0].digitToInt(), 305, y, 90)
            if (comma) bar(362, y + 80, 8, 10)
            draw(digits[1].digitToInt(), 385, y, 90)
            draw(digits[2].digitToInt(), 448, y, 90)
            draw(last, 508, if (raised) y - 17 else y, if (raised) 56 else 90)
            if (extra) draw(8, 560, y - 17, 56)
        }
        return rgb
    }

    private fun read(
        data: IntArray = lamps(),
        tokens: List<Token> = raw,
        views: List<Result> = listOf(initial, initial),
    ) = FuelBoardAmber.verify(width, height, tokens, views) { x, y, w, h ->
        IntArray(w * h) { data[(y + it / w) * width + x + it % w] }
    }

    @Test fun aCompleteRaisedDigitCountsOnlyOnceAndKeepsPaymentConditions() {
        assertTrue(ethanol in initial.rows)
        assertEquals(3, initial.rows.size)
        val views = read(views = listOf(initial, initial.copy(conditional = true), initial))
        val result = FuelBoardOcr.reconcile(views)
        assertEquals(setOf(4384L, 5624L, 6484L), result.rows.map { it.amountMilli }.toSet())
        assertEquals(3, views.sumOf { it.rows.size })
        assertTrue(result.conditional)
        assertTrue(result.orphans.isEmpty())
    }

    @Test fun singleDarkSegmentAliasesAreNeverUsedToCompleteCents() {
        for (digit in listOf(1, 3, 5, 6, 9)) {
            val result = FuelBoardOcr.reconcile(read(lamps(digit)))
            assertTrue(result.rows.isEmpty(), "digit $digit")
            assertTrue(result.unresolved)
            assertEquals(setOf(4380L + digit, 5620L + digit, 6480L + digit), result.orphans.toSet())
        }
        for (digit in listOf(2, 4, 7, 8)) {
            val result = FuelBoardOcr.reconcile(read(lamps(digit)))
            assertTrue(ethanol.copy(amountMilli = 4380L + digit) in result.rows, "digit $digit")
        }
    }

    @Test fun noCorrectionWithoutAClearRaisedColumn() {
        for (data in listOf(lamps(0), lamps(raised = false), lamps(comma = false), lamps(extra = true),
            lamps(lit = 0xffffffff.toInt()), IntArray(width * height))) {
            assertEquals(listOf(initial, initial), read(data))
        }
        assertEquals(listOf(initial), FuelBoardAmber.verify(width, height, raw, listOf(initial)) { _, _, _, _ -> IntArray(0) })
    }

    @Test fun zeroDisputedNamesAndExistingFullAmountsSurvive() {
        for (other in listOf(initial.copy(explicitThousandths = setOf(4380L)),
            initial.copy(conflictingProducts = setOf(FuelProduct.ETHANOL)),
            initial.copy(competingAmounts = mapOf(FuelProduct.ETHANOL to setOf(4380L, 4320L))),
            initial.copy(rows = listOf(ethanol.copy(amountMilli = 4382))),
            initial.copy(rows = listOf(ethanol.copy(amountMilli = 4180))))) {
            val updated = read(views = listOf(initial, other))
            assertTrue(ethanol in updated.first().rows)
            assertFalse(updated.any { v -> v.rows.any { it.amountMilli == 4384L } })
        }
    }

    @Test fun noPixelsNeededForUnrelatedOrUnsafeBoards() {
        for (tokens in listOf(raw.take(4), raw + Token("PREÇOS ANTERIORES", 10, 4, 200, 30),
            raw + Token("TOTAL A PAGAR", 10, 4, 200, 30), raw + raw.first().copy(left = -1),
            raw.map { if (it.text == "DIESEL S10") it.copy(text = "DIESEL") else it })) {
            assertEquals(listOf(initial), FuelBoardAmber.verify(width, height, tokens, listOf(initial)) { _, _, _, _ ->
                error("not a qualified display")
            })
        }
    }

    @Test fun aBrokenBarCanTurnAnEightIntoANineButCannotFillTheCents() {
        val pixels = lamps(last = 8)
        // Remove the lower left segment from the first elevated eight.
        for (y in 76 until 98) for (x in 508 until 514) pixels[y * width + x] = 0
        val result = FuelBoardOcr.reconcile(read(pixels))
        assertTrue(result.rows.none { it.product == FuelProduct.ETHANOL })
        assertEquals(listOf(4389L), result.orphans)
        assertEquals(setOf(5628L, 6488L), result.rows.map { it.amountMilli }.toSet())
    }

    @Test fun anotherExplicitThousandthOrManualAlternativeIsNeverLost() {
        for (other in listOf(initial.copy(explicitThousandths = setOf(4387L)),
            initial.copy(orphans = listOf(4383L)), initial.copy(unreadBrands = setOf(4386L)))) {
            val after = read(views = listOf(initial, other))
            assertTrue(ethanol in after.first().rows)
            assertEquals(other.orphans, after.last().orphans)
        }
    }

    @Test fun extraOrMismatchedAmountOnTheSameLineIsNotCorroboration() {
        val duplicate = raw + Token("4,39", 523, 94, 606, 124)
        val changed = raw.map { if (it.text == "4,38") it.copy(text = "4,83") else it }
        for (tokens in listOf(duplicate, changed)) {
            assertTrue(ethanol in read(tokens = tokens).first().rows)
        }
        assertEquals(listOf(initial, initial), read(views = listOf(initial, initial),
            tokens = raw + Token("VIGENCIA", 20, 510, 90, 544)))
    }
}
