package com.anpfuel.domain.portable

import com.anpfuel.domain.portable.FuelBoardOcr.Row
import com.anpfuel.domain.portable.FuelBoardOcr.Token
import com.anpfuel.domain.valueobject.FuelProduct
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.Test

class FuelBoardDisplayTest {
    private val labels = listOf(
        Token("PREÇOS", 24, 12, 167, 44),
        Token("ETANOL", 30, 92, 163, 116),
        Token("GASOLINA COMUM", 30, 202, 232, 228),
        Token("DIESEL S10", 30, 310, 190, 338),
        Token("SÓ NO PIX", 260, 14, 385, 46),
    )

    private fun panel(
        captions: List<Token> = labels,
        amounts: List<String> = listOf("4,93", "5,78", "6,12"),
        extraStroke: Boolean = false,
        horizontal: Boolean = false,
        bezel: Boolean = false,
    ): FuelBoardPanel.Reading? {
        val w = if (horizontal) 840 else 580
        val h = 395
        val pixels = IntArray(w * h) { 0xff101827.toInt() }
        val digits = listOf("abcdef", "bc", "abged", "abgcd", "fgbc", "afgcd", "afgecd", "abc", "abcdefg", "abcdfg")
        fun bar(x: Int, y: Int, width: Int, height: Int) {
            repeat(height) { i -> pixels.fill(0xffffae58.toInt(), (y + i) * w + x, (y + i) * w + x + width) }
        }
        for ((i, amount) in amounts.withIndex()) {
            var x = if (horizontal) 68 + 280 * i else 272
            val y = if (horizontal) 110 else 72 + 110 * i
            for (c in amount) {
                if (!c.isDigit()) {
                    if (c != ' ') bar(x + 2, y + 56, 8, 8)
                    if (c == ':') bar(x + 2, y + 16, 8, 8)
                    x += 18
                    continue
                }
                for (part in digits[c.digitToInt()]) when (part) {
                    'a' -> bar(x + 4, y, 30, 7)
                    'b' -> bar(x + 31, y + 4, 7, 28)
                    'c' -> bar(x + 31, y + 34, 7, 27)
                    'd' -> bar(x + 4, y + 58, 30, 7)
                    'e' -> bar(x, y + 34, 7, 27)
                    'f' -> bar(x, y + 4, 7, 28)
                    'g' -> bar(x + 4, y + 29, 30, 7)
                }
                x += 45
            }
        }
        if (bezel) bar(460, 20, 7, 367)
        if (extraStroke) bar(451, 89, 6, 18)
        return FuelBoardPanel.read(w, h, captions) { left, top, width, height ->
            IntArray(width * height) { pixels[(top + it / width) * w + left + it % width] }
        }
    }

    @Test fun readsOnlyTheIlluminatedPriceAtTheNamedRowAndPreservesPayment() {
        val expected = setOf(
            Row(FuelProduct.ETHANOL, 4930), Row(FuelProduct.GASOLINE_REGULAR, 5780), Row(FuelProduct.DIESEL_S10, 6120),
        )
        val read = requireNotNull(panel(labels.reversed() + Token("4.98", 271, 71, 423, 138)))
        assertEquals(expected, read.result.rows.toSet())
        assertTrue(read.result.conditional)
        assertEquals(expected, FuelBoardOcr.reconcile(listOf(read.result)).rows.toSet())
    }

    @Test fun preservesTheThirdDecimalIncludingZero() {
        val read = requireNotNull(panel(amounts = listOf("3,948", "5,790", "6,012")))
        assertEquals(setOf(3948L, 5790L, 6012L), read.result.rows.map { it.amountMilli }.toSet())
    }

    @Test fun neverDiscardsAZeroOrAnExtraDigitFromTheOriginalReading() {
        for (text in listOf("0,00", "000", "4,939", "4,93%", "4,93 7", "4,93⁹", "4,93 8,13")) {
            assertNull(panel(labels + Token(text, 271, 71, 423, 138)), text)
        }
        assertNull(panel(labels + Token("9", 427, 72, 440, 91)))
    }

    @Test fun changingAnyDigitChangesTheExactAmount() {
        for (cent in 0..9) {
            val reading = requireNotNull(panel(amounts = listOf("4,${cent}3", "5,7$cent", "6,12")))
            assertEquals(setOf(4030L + 100 * cent, 5700L + 10 * cent, 6120L),
                reading.result.rows.map { it.amountMilli }.toSet(), "digit $cent")
        }
    }

    @Test fun incompleteDisplaysAndDocumentsKeepTheOrdinaryReviewPath() {
        for (display in listOf("4 93", "4:93", "4,9", "4,9382", "0,00")) {
            assertNull(panel(amounts = listOf(display, "5,78", "6,12")), display)
        }
        for (text in listOf("TOTAL", "LITROS", "PREÇOS ANTERIORES", "RELATÓRIO DE IMPOSTOS")) {
            assertNull(panel(listOf(labels.first().copy(text = text)) + labels.drop(1)), text)
        }
        assertNull(panel(labels + Token("5,88", 461, 195, 544, 243)))
        assertNull(panel(labels + Token("SEM VIGÊNCIA", 10, 357, 245, 389)))
    }

    @Test fun requiresThreeCompletePricesAndNoPartialFourthDigit() {
        assertNull(panel(captions = labels.filterNot { it.text == "DIESEL S10" }, amounts = listOf("4,93", "5,78")))
        assertNull(panel(extraStroke = true))
        assertNull(panel(amounts = listOf("4,938", "5,78", "6,12")))
    }

    @Test fun everyThousandthMustBeVisibleAndNothingElseMayBeClipped() {
        for (last in 0..9) {
            val reading = requireNotNull(panel(amounts = listOf("4,93$last", "5,783", "6,124")))
            assertEquals(setOf(4930L + last, 5783L, 6124L), reading.result.rows.map { it.amountMilli }.toSet())
            assertNull(panel(amounts = listOf("4,938$last", "5,783", "6,124")))
        }
        assertNull(panel(labels + Token("721", 286, 35, 388, 128)))
        assertNull(panel(labels + Token("89", 315, 90, 355, 156)))
    }

    @Test fun noPixelWorkForUnsupportedSizesOrInsufficientCaptions() {
        for ((w, h, tokens) in listOf(
            Triple(2200, 400, labels), Triple(580, 400, labels.take(3)), Triple(580, 400, labels.drop(1)),
            Triple(580, 400, labels + Token("GNV", 44, 10, 152, 72, Float.NaN)),
        )) assertNull(FuelBoardDisplay.read(w, h, tokens) { _, _, _, _ -> error("unexpected scan") })
        assertNull(FuelBoardDisplay.read(580, 395, labels) { _, _, _, _ -> IntArray(0) })
    }

    @Test fun aSingleLineOfDisplaysCanHaveTheCaptionsBelowThem() {
        val names = listOf(
            Token("COMBUSTÍVEIS", 280, 16, 530, 57),
            Token("ETANOL", 70, 207, 210, 235),
            Token("GASOLINA", 345, 207, 495, 236),
            Token("DIESEL S10", 605, 206, 795, 237),
        )
        val read = requireNotNull(panel(names.reversed(), horizontal = true))
        assertEquals(setOf(
            Row(FuelProduct.ETHANOL, 4930), Row(FuelProduct.GASOLINE_REGULAR, 5780), Row(FuelProduct.DIESEL_S10, 6120),
        ), read.result.rows.toSet())
        val elements = listOf(
            Token("4,98", 67, 109, 218, 176), Token("5,78", 347, 109, 498, 176), Token("6,12", 627, 109, 778, 176),
        )
        val line = Token("4,98 5,78 6,12", 67, 109, 778, 176)
        assertEquals(read.result.rows, panel(names + line + elements, horizontal = true)?.result?.rows)
        assertNull(panel(names + line.copy(text = "4,98 5,78 6,129") + elements, horizontal = true))
        assertNull(panel(names + line.copy(text = "4,98 5,78 9,12") + elements, horizontal = true))
        assertNull(panel(names.dropLast(1), horizontal = true))
        assertNull(panel(names + Token("DIESEL", 358, 70, 495, 99), horizontal = true))
        assertNull(panel(names + Token("6,59", 332, 254, 500, 294), horizontal = true))
    }

    @Test fun discardsConfusedNumericGlyphsOnlyWhenTheLampsSupplyAllDigits() {
        val error = Token("B.38", 271, 71, 423, 138)
        val reading = requireNotNull(panel(labels + error))
        assertTrue(Row(FuelProduct.ETHANOL, 4930) in reading.result.rows)
        for (text in listOf("S10", "8.38L", "B.389", "TOTAL", "S500", "I.00")) {
            assertNull(panel(labels + error.copy(text = text)), text)
        }
    }

    @Test fun aBrightBezelIsNeverAnExtraOne() {
        val result = panel(bezel = true)
        assertTrue(result == null || result.result.rows.map { it.amountMilli }.toSet() == setOf(4930L, 5780L, 6120L))
    }
}
