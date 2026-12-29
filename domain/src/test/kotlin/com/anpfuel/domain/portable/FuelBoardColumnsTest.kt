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

    private fun sign(vararg prices: Token) = listOf(
        Token("GASOLINA", 100, 50, 340, 90), Token("ETANOL", 520, 50, 740, 90),
        Token("DIESEL S10", 940, 50, 1180, 90), Token("DIESEL", 940, 50, 1090, 90), Token("S10", 1105, 50, 1180, 90),
    ) + prices
    private val signRows = setOf(
        Row(FuelProduct.GASOLINE_REGULAR, 5890), Row(FuelProduct.ETHANOL, 3990), Row(FuelProduct.DIESEL_S10, 6090),
    )

    @Test fun oneLineOverRaisedLastDigitsKeepsThePricesOfItsElements() {
        val elements = listOf(Triple(100, "5,89", "9"), Triple(520, "3,99", "7"), Triple(940, "6,09", "4")).flatMap { (x, amount, digit) ->
            listOf(Token(amount, x, 110, x + 225, 210), Token(digit, x + 235, 112, x + 268, 165))
        }
        val line = Token("5,89 9 3,99 7 6,09 4", 100, 110, 1208, 210)
        val rows = setOf(Row(FuelProduct.GASOLINE_REGULAR, 5899), Row(FuelProduct.ETHANOL, 3997), Row(FuelProduct.DIESEL_S10, 6094))
        for (tokens in listOf(elements, elements + line, elements + line.copy(text = "5,89 3,99 6,09"))) {
            assertEquals(rows, FuelBoardOcr.associate(sign() + tokens).rows.toSet())
        }
    }

    @Test fun aDisplayWithoutItsSeparatorStillBelongsToTheBoard() {
        val prices = arrayOf(Token("5,89", 100, 110, 340, 210), Token("3,99", 520, 110, 760, 210))
        assertEquals(signRows, FuelBoardOcr.associate(sign(*prices) + Token("609", 940, 110, 1180, 210)).rows.toSet())
        // The recognizer can also return one line around the three displays.
        for (line in listOf("5,89 3,99 609", "5,89 399 6,09", "589 3,99 6,09")) {
            val displays = line.split(' ').mapIndexed { index, text -> Token(text, 100 + index * 420, 110, 340 + index * 420, 210) }
            val read = FuelBoardOcr.associate(sign() + displays + Token(line, 100, 110, 1180, 210))
            assertEquals(signRows, read.rows.toSet(), line)
        }
        // A damaged piece inside that line is not a display. The two clear prices keep their names.
        val pieces = listOf(Token("5,89 3. i9 6,09", 100, 110, 1180, 210), Token("3.", 520, 110, 610, 210), Token("i9", 650, 110, 760, 210))
        val read = FuelBoardOcr.associate(sign(Token("5,89", 100, 110, 340, 210), Token("6,09", 940, 110, 1180, 210)) + pieces)
        assertEquals(signRows - Row(FuelProduct.ETHANOL, 3990), read.rows.toSet())
    }

    @Test fun twoBoxesOfOneWordNeverRemoveEachOther() {
        val prices = arrayOf(Token("5,89", 100, 110, 340, 210), Token("3,99", 520, 110, 760, 210), Token("6,09", 940, 110, 1180, 210))
        val again = listOf(Token("ETANOL", 521, 51, 739, 91), Token("3,99", 521, 109, 759, 211), Token("6,09", 939, 110, 1181, 209))
        assertEquals(signRows, FuelBoardOcr.associate(sign(*prices) + again).rows.toSet())
    }

    private val grid = listOf(
        Token("GASOLINA", 100, 50, 340, 90), Token("ETANOL", 520, 50, 720, 90),
        Token("5,89", 100, 110, 340, 210), Token("3,99", 520, 110, 760, 210),
        Token("DIESEL S10", 100, 240, 340, 280), Token("DIESEL S500", 520, 240, 760, 280),
        Token("6,19", 100, 300, 340, 400), Token("6,09", 520, 300, 760, 400),
    )

    @Test fun namesOfTheNextRowDoNotEraseTheClearlyCloserNames() {
        val rows = setOf(Row(FuelProduct.GASOLINE_REGULAR, 5890), Row(FuelProduct.ETHANOL, 3990))
        assertEquals(rows, FuelBoardOcr.associate(grid.dropLast(2)).rows.toSet())
        // At the same distance nobody can tell. Every amount stays for manual choice.
        val even = grid.take(4) + listOf(Token("DIESEL S10", 100, 230, 340, 270), Token("DIESEL S500", 520, 230, 760, 270))
        val doubt = FuelBoardOcr.associate(even)
        assertTrue(doubt.rows.isEmpty() && doubt.unresolved)
        assertEquals(setOf(5890L, 3990L), doubt.orphans.toSet())
    }

    @Test fun namesReadOnlyUnderThePricesAskForAnotherReading() {
        val partial = FuelBoardOcr.associate(grid.drop(2).dropLast(2))
        assertTrue(FuelBoardOcr.needsAnotherView(listOf(partial, partial)))
        assertFalse(FuelBoardOcr.needsAnotherView(listOf(partial, partial, partial)))
        val full = FuelBoardOcr.associate(grid)
        val rows = setOf(
            Row(FuelProduct.GASOLINE_REGULAR, 5890), Row(FuelProduct.ETHANOL, 3990),
            Row(FuelProduct.DIESEL_S10, 6190), Row(FuelProduct.DIESEL_S500, 6090),
        )
        assertEquals(rows, full.rows.toSet())
        assertEquals(rows, FuelBoardOcr.reconcile(listOf(partial, full, full)).rows.toSet())
    }

    @Test fun aBrandAfterAGapOrOutsideTheColumnLeavesTheFuelOpen() {
        val below = listOf(
            Token("5,99", 100, 100, 340, 200), Token("GASOLINA", 100, 210, 340, 250), Token("V-POWER", 100, 310, 340, 350),
            Token("3,99", 520, 100, 760, 200), Token("ETANOL", 520, 210, 740, 250),
        )
        val far = FuelBoardOcr.associate(below)
        assertTrue(far.rows.none { it.amountMilli == 5990L })
        assertTrue(5990L in far.orphans)
        // The cells of a fused line are only estimated, so "ADITIVADA" can end up between two columns.
        val wide = listOf(
            Token("GASOLINA", 60, 100, 260, 140), Token("ADITIVADA", 275, 100, 500, 140), Token("ETANOL", 560, 100, 720, 140),
            Token("6,193,99", 60, 160, 760, 250),
        )
        assertTrue(Row(FuelProduct.GASOLINE_REGULAR, 6190) !in FuelBoardOcr.associate(wide).rows)
    }

    @Test fun aStripInDoubtOffersItsAmountsForManualChoice() {
        val strip = word("6,749 4,097 6,525", 300, 220, 580, 68)
        assertEquals(setOf(6749L, 4097L, 6525L), FuelBoardOcr.associate(labels + strip + amounts).orphans.toSet())
        val rival = Token("DIESEL S500", 700, 230, 860, 270)
        val board = listOf(word("GASOLINA", 600, 100), word("ETANOL", 1000, 100), word("6,59", 600, 220, 160, 64), word("4,69", 1000, 220, 160, 64))
        val vetoed = FuelBoardOcr.associate(board + rival)
        assertTrue(vetoed.rows.isEmpty())
        assertEquals(setOf(6590L, 4690L), vetoed.orphans.toSet())
    }

    @Test fun aTiltedOrWideStripLineDoesNotContradictItsOwnElements() {
        val tilted = listOf(
            Token("5,893,996,09", 100, 122, 1180, 222), Token("5,89", 100, 110, 340, 210),
            Token("3,99", 520, 122, 760, 222), Token("6,09", 940, 134, 1180, 234),
        )
        assertEquals(signRows, FuelBoardOcr.associate(sign() + tilted).rows.toSet())
        // One display lost its separator, and the line can only estimate where each price stands.
        val wide = listOf(
            Token("DIESEL S500", 300, 240, 600, 284), Token("GASOLINA", 1018, 240, 1246, 284),
            Token("5,02 3,00", 343, 304, 1234, 411), Token("502", 343, 304, 547, 410), Token("3,00", 1033, 306, 1233, 412),
            Token("GNV", 403, 556, 488, 600), Token("346", 345, 625, 546, 734),
        )
        val rows = setOf(Row(FuelProduct.DIESEL_S500, 5020), Row(FuelProduct.GASOLINE_REGULAR, 3000), Row(FuelProduct.CNG, 3460))
        assertEquals(rows, FuelBoardOcr.associate(wide).rows.toSet())
    }
}
