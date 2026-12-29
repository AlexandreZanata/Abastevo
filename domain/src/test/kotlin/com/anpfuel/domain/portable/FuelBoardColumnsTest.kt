package com.anpfuel.domain.portable

import com.anpfuel.domain.portable.FuelBoardOcr.Row
import com.anpfuel.domain.portable.FuelBoardOcr.Token
import com.anpfuel.domain.valueobject.FuelProduct
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class FuelBoardColumnsTest {
    private fun word(text: String, x: Int, top: Int, width: Int = 132, height: Int = 30) =
        Token(text, x - width / 2, top, x + width / 2, top + height)

    private val labels = listOf(
        word("GASOLINA ETANOL DIESEL", 300, 100, 532),
        word("GASOLINA", 100, 100), word("ETANOL", 300, 100), word("DIESELS", 500, 100),
        word("ADITIVADA", 100, 146), word("COMUM", 300, 146), word("10", 500, 146, 42),
    )
    private val amounts = listOf(word("6,74", 100, 220, 160, 64), word("4,09", 300, 220, 160, 64), word("6,52", 500, 220, 160, 64))
    private val expected = setOf(
        Row(FuelProduct.GASOLINE_PREMIUM, 6740), Row(FuelProduct.ETHANOL, 4090), Row(FuelProduct.DIESEL_S10, 6520),
    )

    @Test fun oneLineCrossesColumnsAndDieselGradeWrapsOntoAnotherLine() {
        val tokens = labels + amounts + word("PIX", 300, 20)
        for (input in listOf(tokens, tokens.reversed(), tokens + tokens)) {
            val result = FuelBoardOcr.associate(input)
            assertTrue(result.conditional)
            assertEquals(expected, result.rows.toSet())
            assertTrue(result.orphans.isEmpty())
        }
    }

    @Test fun aSingleDisplayStripCanSpanSeveralCaptions() {
        val fused = word("6,744,096,52", 300, 220, 580, 68)
        val result = FuelBoardOcr.associate(labels + fused)
        assertEquals(expected, result.rows.toSet())
        assertFalse(result.conditional)
        assertTrue(result.orphans.isEmpty())
    }

    @Test fun captionsMayBeBelowThePricesWithAnExplicitGradeAndThreeDecimals() {
        val header = listOf(word("ETANOL", 120, 203), word("DIESEL S-500", 320, 203))
        val values = listOf(word("3.917", 120, 67, 176, 82), word("6.235", 320, 67, 176, 82))
        assertEquals(setOf(Row(FuelProduct.ETHANOL, 3917), Row(FuelProduct.DIESEL_S500, 6235)),
            FuelBoardOcr.associate(header + values).rows.toSet())
    }

    @Test fun ambiguousCaptionsAndNonOffersDoNotBecomeAnAutomaticGrade() {
        val invalid = labels.dropLast(1) + word("50", 500, 146, 48)
        val unpriced = labels + word("PREÇOS ANTERIORES", 300, 10) + amounts
        assertTrue(FuelBoardOcr.associate(unpriced).rows.isEmpty())
        assertFalse(FuelBoardOcr.associate(invalid + amounts).rows.any { it.amountMilli == 6520L })
        assertFalse(FuelBoardOcr.associate(labels + amounts.dropLast(1)).rows.any { it.product == FuelProduct.DIESEL_S10 })
        assertFalse(FuelBoardOcr.associate(labels + word("674409652", 300, 220, 580, 68)).rows.any { it in expected })
    }

    @Test fun wideVerticalGapAndAdjacentHeadersStayInTheirOwnCells() {
        val names = listOf(
            word("Diesel Etanol", 250, 73, 410), word("Diesel", 125, 73), word("Etanol", 375, 73),
            word("S-500", 125, 123), word("ÁLCOOL", 625, 73),
        )
        val prices = listOf(word("6,29", 125, 278, 114, 40), word("4,01", 375, 278, 114, 40))
        assertEquals(setOf(Row(FuelProduct.DIESEL_S500, 6290), Row(FuelProduct.ETHANOL, 4010)),
            FuelBoardOcr.associate(names.dropLast(1) + prices).rows.toSet())
    }

    @Test fun aLineSplitInsideTheNextPriceMustNeverDonateItsLeadingDigit() {
        val line = word("6,744, 096, 52", 300, 220, 580, 74)
        val fragments = listOf(word("6,744,", 124, 223, 224, 64), word("096,", 370, 223), word("52", 542, 223, 75))
        assertEquals(expected, FuelBoardOcr.associate(labels + line + fragments).rows.toSet())
    }

    @Test fun neverSilentlyDropAConflictingAmountOnTheSameLine() {
        val components = listOf(word("ETANOL", 100, 130), word("GNV", 300, 130)) + amounts.take(2)
        val third = word("5,12", 500, 220, 160, 64)
        assertEquals(null, FuelBoardColumns.read(components + third))
        assertEquals(null, FuelBoardColumns.read(components + word("3,19", 100, 30, 160, 64)))
    }

    @Test fun threeDigitAmountsFromALineAndTruncatedChildrenDoNotAgree() {
        val strip = word("6,749 4,097 6,525", 300, 220, 580, 68)
        val result = FuelBoardOcr.associate(labels + strip + amounts)
        assertTrue(result.rows.isEmpty())
        assertTrue(result.unresolved)
        assertEquals(expected, FuelBoardOcr.associate(labels + strip.copy(text = "6,740 4,090 6,520") + amounts).rows.toSet())
    }

    @Test fun isolatedDigitAndPartialOpposingCaptionAreNotEvidenceForAColumn() {
        val loose = listOf(amounts.first().copy(text = "6,74 4")) + amounts.drop(1)
        assertTrue(FuelBoardOcr.associate(labels + loose).rows.isEmpty())
        val opposite = word("ETANOL", 100, 306)
        assertTrue(FuelBoardOcr.associate(labels + amounts + opposite).rows.isEmpty())
    }

    @Test fun aCompetingRowNameNextToThePriceVetoesTheColumn() {
        val board = listOf(
            Token("GASOLINA", 110, 52, 190, 72), Token("ETANOL", 350, 52, 430, 72),
            Token("6,59", 100, 100, 200, 145), Token("4,69", 340, 100, 440, 145),
        )
        assertEquals(2, FuelBoardOcr.associate(board).rows.size)
        val other = Token("DIESEL S10", 12, 94, 100, 122)
        assertTrue(FuelBoardOcr.associate(board + other).rows.isEmpty())
    }

    @Test fun keepAnUnreadableGradeManualWithoutLosingTheOtherColumns() {
        val invalid = labels.dropLast(1) + word("50", 500, 146, 48)
        val result = FuelBoardOcr.associate(invalid + amounts)
        assertTrue(result.unresolved)
        assertEquals(expected.filterNot { it.product == FuelProduct.DIESEL_S10 }.toSet(), result.rows.toSet())
        assertEquals(listOf(6520L), result.orphans)
    }

    @Test fun useTheLineOnlyWhenTheOtherCellsConfirmTheSameValues() {
        val line = word("6,74 4, 09 6,52", 300, 220, 580, 74)
        val pieces = listOf(amounts.first(), word("4,", 262, 222, 60, 60), word("09", 340, 222, 70, 60), amounts.last())
        assertEquals(expected, FuelBoardOcr.associate(labels + line + pieces).rows.toSet())
        assertTrue(FuelBoardOcr.associate(labels + line.copy(text = "6,78 4, 09 6,52") + pieces).rows.isEmpty())
    }

    @Test fun aSeparatedDigitOnANeighbouringRowDoesNotBlockTheRowReader() {
        val board = listOf(
            word("GNv", 115, 72), word("3,85 2", 430, 68, 160, 50),
            word("DIESEL S10", 135, 196), word("6,975", 430, 188, 160, 50),
        )
        assertEquals(null, FuelBoardColumns.read(board))
        assertTrue(Row(FuelProduct.DIESEL_S10, 6975L) in FuelBoardOcr.associate(board).rows)
    }
}
