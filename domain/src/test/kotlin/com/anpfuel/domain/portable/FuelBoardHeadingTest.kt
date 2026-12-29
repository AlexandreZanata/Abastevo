package com.anpfuel.domain.portable

import com.anpfuel.domain.portable.FuelBoardOcr.Row
import com.anpfuel.domain.portable.FuelBoardOcr.Token
import com.anpfuel.domain.valueobject.FuelProduct
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class FuelBoardHeadingTest {
    private fun box(name: String, x: Int, y: Int, width: Int = 100, height: Int = 30, tilt: Float = 0f) =
        Token(name, x, y, x + width, y + height, tilt)

    @Test fun aPremiumCaptionAndItsContainedWordAreOneHeadingInEitherOrder() {
        val brand = box("PODIUM", 20, 10, 200, 55)
        val full = box("GASOLINA PREMIUM", 10, 69, 70, 10)
        val word = box("PREMIUM", 50, 69, 30, 10)
        val price = box("7,89", 315, 10, 175, 80)
        val expected = listOf(Row(FuelProduct.GASOLINE_PREMIUM_GRADE, 7890))
        for (caption in listOf(listOf(full, word), listOf(word, full))) {
            val result = FuelBoardOcr.associate(listOf(brand, price) + caption)
            assertEquals(expected, result.rows)
            assertTrue(result.orphans.isEmpty())
        }
        assertTrue(FuelBoardOcr.associate(listOf(word, price)).rows.isEmpty())
    }

    @Test fun tiltedButSeparateRowsCannotCompeteAsColumnHeadings() {
        val expected = listOf(Row(FuelProduct.ETHANOL, 4290))
        for (angle in listOf(3f, 5f, 11f)) {
            val tilted = listOf(
                box("GASOLINA", 145, 0), box("ETANOL", 30, 50, 100, 20), box("4,29", 145, 35, 100, 80),
            ).map { it.copy(angle = angle) }
            assertEquals(expected, FuelBoardOcr.associate(tilted).rows)
            assertEquals(expected, FuelBoardOcr.associate(tilted.reversed()).rows)
        }
    }

    @Test fun straightRowsStayIndependentUnderStaggeredPrices() {
        val staggered = listOf(
            box("GASOLINA", 145, 0), box("5,78", 265, 0), box("ETANOL", 30, 50, 100, 20),
            box("4,29", 145, 35, 100, 80),
        )
        val expected = setOf(Row(FuelProduct.GASOLINE_REGULAR, 5780), Row(FuelProduct.ETHANOL, 4290))
        assertEquals(expected, FuelBoardOcr.associate(staggered).rows.toSet())
    }

    @Test fun threeBareZerosAreNotASoldOutDisplayForAnAdjacentGasolinePrice() {
        val raw = listOf(box("GASOLINA", 0, 0, 90), box("000", 105, 0, 45, 35), box("6,49", 160, 0, 80, 35))
        assertEquals(listOf(Row(FuelProduct.GASOLINE_REGULAR, 6490)), FuelBoardOcr.associate(raw).rows)
    }

    @Test fun danglingGradePrefixCannotSupplyTheCommonDieselGrade() {
        for (partial in listOf("DIESEL S", "DIESEL S-", "DIESEL S ADITIVADO")) {
            val raw = listOf(box(partial, 0, 0, 160), box("6,90", 220, 0))
            assertTrue(FuelBoardOcr.associate(raw).rows.isEmpty(), partial)
        }
        val complete = listOf(box("DIESEL S", 0, 0), box("10", 104, 0, 45), box("6,90", 220, 0))
        assertEquals(listOf(Row(FuelProduct.DIESEL_S10, 6900)), FuelBoardOcr.associate(complete).rows)
    }

    @Test fun `only a separately sold out S500 can disambiguate two bare and two S10 readings`() {
        val board = listOf(
            box("DIESEL", 10, 0), box("S500", 10, 31), box("000", 150, 0, 90, 60),
            box("DIESEL", 10, 100), box("678", 150, 100, 90, 60),
        )
        val bare = FuelBoardOcr.associate(board)
        assertEquals(listOf(Row(FuelProduct.DIESEL_S500, 6780)), bare.rows)
        val confirmed = FuelBoardOcr.associate(board + box("S10", 10, 131))
        val expected = listOf(Row(FuelProduct.DIESEL_S10, 6780))
        assertEquals(expected, FuelBoardOcr.reconcile(listOf(bare, bare, confirmed, confirmed)).rows)
        val noOtherGrade = FuelBoardOcr.associate(board.takeLast(2))
        for (readings in listOf(
            listOf(bare, noOtherGrade, confirmed, confirmed),
            listOf(noOtherGrade, noOtherGrade, confirmed, confirmed),
            listOf(bare, bare, confirmed),
        )) assertTrue(FuelBoardOcr.reconcile(readings).rows.isEmpty())
    }

    @Test fun `a separate row with its own icon does not supply a second diesel price`() {
        val board = listOf(
            box("DIESEL S10", 60, 0), box("6,72", 180, 0), box("G", 0, 70, 30),
            box("G XXX7,89", 0, 62, 280, 44), box("XXX7,89", 60, 62, 220, 44),
        )
        val result = FuelBoardOcr.associate(board)
        assertEquals(listOf(Row(FuelProduct.DIESEL_S10, 6720)), result.rows)
        assertTrue(7890L in result.orphans)
    }

    @Test fun `an explicit grade fused to three digits needs a matching line and two word boxes`() {
        fun board(suffix: String) = listOf(
            box("DIESEL $suffix", 0, 0, 300, 70),
            box("DIESEL", 0, 0, 100, 65), box(suffix, 105, 0, 195, 70),
        )
        for ((suffix, fuel) in listOf("SI0678" to FuelProduct.DIESEL_S10, "S5OO678" to FuelProduct.DIESEL_S500)) {
            assertEquals(listOf(Row(fuel, 6780)), FuelBoardOcr.associate(board(suffix)).rows)
            assertTrue(FuelBoardOcr.associate(board(suffix).take(1)).rows.isEmpty())
        }
        for (bad in listOf("S10", "S100", "S5000", "S1067", "S100678", "S5000678")) {
            assertTrue(FuelBoardOcr.associate(board(bad)).rows.isEmpty(), bad)
        }
    }

    @Test fun hyphenatedNumericDieselGradesRequireTheWholeLineAndItsTwoElements() {
        fun board(suffix: String) = listOf(
            box("DIESEL $suffix", 0, 0, 300, 70),
            box("DIESEL", 0, 0, 100, 65), box(suffix, 105, 0, 195, 70),
        )
        for ((suffix, fuel) in listOf("S-10678" to FuelProduct.DIESEL_S10, "S-500678" to FuelProduct.DIESEL_S500)) {
            val tokens = board(suffix)
            val expected = listOf(Row(fuel, 6780L))
            assertEquals(expected, FuelBoardOcr.associate(tokens).rows)
            assertEquals(expected, FuelBoardOcr.associate(tokens.reversed()).rows)
            for (ambiguous in listOf(
                tokens.dropLast(1), tokens.drop(1), tokens.take(2) + tokens.last().copy(text = "S-10679"),
                tokens.take(2) + tokens.last().copy(top = 64, bottom = 94),
                tokens + box("7", 305, 0, 14, 27),
                tokens + box("TELEFONE", -120, 5),
                tokens + box("TOTAL", -115, 6),
            )) assertTrue(FuelBoardOcr.associate(ambiguous).rows.isEmpty())
        }
        for (suffix in listOf("S-10", "S-1067", "S-5000678", "S-106789", "S--10678", "S-1O678")) {
            assertTrue(FuelBoardOcr.associate(board(suffix)).rows.isEmpty(), suffix)
        }
        val symbol = listOf(box("E -483", 0, 0, 210), box("E", 0, 0, 30), box("-483", 70, 0))
        assertTrue(FuelBoardOcr.associate(symbol).rows.isEmpty())
    }

    @Test fun twoPlausibleS10CentsReadingsCanOutvoteOnlyAnImpossibleLeadingOne() {
        val fuel = FuelProduct.DIESEL_S10
        fun reading(amount: Long) = FuelBoardOcr.Result(listOf(Row(fuel, amount)), false, false)
        val clear = reading(6320L)
        val merged = reading(16320L)
        for (views in listOf(listOf(clear, merged, merged, clear), listOf(merged, merged, clear, clear))) {
            assertEquals(clear.rows, FuelBoardOcr.reconcile(views).rows)
        }
        for (views in listOf(
            listOf(clear, merged), listOf(clear, merged, merged),
            listOf(clear, clear, reading(6330L), reading(6330L)),
            listOf(clear, clear, reading(16330L), reading(16330L)),
            listOf(reading(4320L), reading(4320L), reading(14320L), reading(14320L)),
            listOf(reading(6321L), reading(6321L), reading(16321L), reading(16321L)),
            listOf(clear, clear, merged, merged.copy(conditional = true)),
            listOf(clear, clear, merged, merged.copy(conflictingProducts = setOf(fuel))),
            listOf(clear, clear, merged, merged.copy(competingAmounts = mapOf(fuel to setOf(6940L)))),
        )) assertTrue(FuelBoardOcr.reconcile(views).rows.isEmpty())
    }

    @Test fun `a damaged diesel heading cannot give the previous gasoline a second price`() {
        val board = listOf(box("GASOLINA", 0, 0), box("6,50", 140, 0), box("DESELSL7,19", 0, 60, 220, 35))
        val result = FuelBoardOcr.associate(board)
        assertEquals(listOf(Row(FuelProduct.GASOLINE_REGULAR, 6500)), result.rows)
        assertTrue(7190L in result.orphans)
    }

    @Test fun `tilted neighboring header cannot take a price directly under another fuel`() {
        val board = listOf(
            box("ETANOL COMUM", 0, 0, 160, 42, 12f),
            box("SHELL GAZLNA COMUM", 260, 46, 160, 42, 12f),
            box("6,49", 270, 68, 135, 90, 10f),
        )
        val expected = listOf(Row(FuelProduct.GASOLINE_REGULAR, 6490))
        assertEquals(expected, FuelBoardOcr.associate(board).rows)
        assertEquals(expected, FuelBoardOcr.associate(board.reversed()).rows)
    }

    @Test fun `a damaged name needs its brand and common qualifier or its compressed LI strokes`() {
        fun read(text: String) = FuelBoardOcr.associate(listOf(box(text, 0, 10), box("6,64", 140, 10)))
        val expected = listOf(Row(FuelProduct.GASOLINE_REGULAR, 6640))
        for (text in listOf("GOSOINT", "SHELL GAZLNA COMUM", "BR GAZLNA COMUM")) {
            assertEquals(expected, read(text).rows, text)
        }
        for (text in listOf("GAZLNA", "GAZLNA COMUM", "BR GAZLNA", "COMUM", "BR COMUM", "GAS NAT", "GANHA")) {
            assertTrue(read(text).rows.isEmpty(), text)
        }
    }
}
