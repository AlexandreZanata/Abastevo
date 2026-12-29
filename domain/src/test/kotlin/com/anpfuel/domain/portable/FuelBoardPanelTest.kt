package com.anpfuel.domain.portable

import com.anpfuel.domain.portable.FuelBoardOcr.Row
import com.anpfuel.domain.portable.FuelBoardOcr.Token
import com.anpfuel.domain.valueobject.FuelProduct
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.Test

class FuelBoardPanelTest {
    private fun heading(text: String, top: Int) = Token(text, 10, top, 165, top + 20)
    private fun display(text: String, top: Int) = Token(text, 35, top + 25, 165, top + 85)
    private val labels = listOf(heading("ETANOL", 0), heading("GASOLINA", 110), heading("DIESEL S10", 220))
    private val digits = listOf(display("4,39", 0), display("5,78", 110), display("6,59", 220))
    private val expected = setOf(
        Row(FuelProduct.ETHANOL, 4390), Row(FuelProduct.GASOLINE_REGULAR, 5780), Row(FuelProduct.DIESEL_S10, 6590),
    )

    @Test fun tinyThirdDecimalInsideTheLampBoxCannotBeTruncated() {
        for (height in 18..21) {
            val raw = labels + Token("5,78", 35, 135, 149, 195) + Token("9", 150, 135, 165, 135 + height)
            assertTrue(Row(FuelProduct.GASOLINE_REGULAR, 5789) in FuelBoardOcr.associate(raw).rows)
            assertNull(FuelBoardPanel.resolve(raw, digits, emptyList()))
        }
    }

    @Test fun sameDisplayContributesOnlyOnceAndRetainsTheWarning() {
        val raw = labels + listOf(display("4.33", 0), display("578", 110), display("59", 220), heading("PIX", 360))
        val panel = requireNotNull(FuelBoardPanel.resolve(raw, digits, emptyList()))
        assertEquals(expected, panel.result.rows.toSet())
        assertTrue(panel.result.conditional)
        assertTrue(panel.result.orphans.isEmpty())
        assertEquals(expected, FuelBoardOcr.associate(panel.tokens).rows.toSet())
        assertEquals(expected, FuelBoardPanel.resolve(raw.reversed(), digits.reversed(), emptyList())?.result?.rows?.toSet())
    }

    @Test fun partiallyLitDisplayIsWithheldEvenIfGeneralOcrProducesDigits() {
        val raw = labels + heading("DIESEL S500", 330) + display("8,88", 330)
        val panel = requireNotNull(FuelBoardPanel.resolve(raw, digits, listOf(display("", 330))))
        assertTrue(panel.result.unresolved)
        assertEquals(expected, panel.result.rows.toSet())
        assertTrue(panel.result.orphans.isEmpty())
    }

    @Test fun anOverwideBoxMayOnlyRepeatTheExactSameAmount() {
        val repeated = Token("5.78", 26, 128, 202, 201)
        val clipped = Token("5.78", 20, 128, 226, 204)
        for (box in listOf(repeated, clipped)) {
            assertEquals(expected, FuelBoardPanel.resolve(labels + box, digits, emptyList())?.result?.rows?.toSet())
            assertNull(FuelBoardPanel.resolve(labels + box.copy(text = "5.73"), digits, emptyList()))
        }
    }

    @Test fun aFourthDigitOrAnotherOfferAlwaysBlocksReplacement() {
        val lastDigit = Token("9", 150, 135, 165, 166)
        for (numeric in listOf("5,78 9", "5,7 89", "5,78⁹", "5,78 6,80", "5,78 0,00", "5,78%")) {
            assertNull(FuelBoardPanel.resolve(labels + display(numeric, 110), digits, emptyList()), numeric)
        }
        assertNull(FuelBoardPanel.resolve(labels + display("5,78", 110) + lastDigit, digits, emptyList()))
        assertNull(FuelBoardPanel.resolve(labels + Token("5,39", 0, 135, 310, 195), digits, emptyList()))
    }

    @Test fun competingAmountsMissingHeadingsAndAmbiguousRegionsUseTheNormalPath() {
        val second = Token("5,83", 200, 135, 330, 195)
        for (change in listOf(second, display("0,00", 110), display("5,789", 110), display("R$ 5,789", 110),
            display("5789", 110), display("G0,00", 110))) {
            assertNull(FuelBoardPanel.resolve(labels + change, digits, emptyList()), change.text)
        }
        assertNull(FuelBoardPanel.resolve(labels.take(2), digits, emptyList()))
        assertNull(FuelBoardPanel.resolve(labels, digits.take(2), emptyList()))
        assertNull(FuelBoardPanel.resolve(labels, digits, listOf(display("", 110))))
        assertNull(FuelBoardPanel.resolve(labels.map { it.copy(text = "DIESEL") }, digits, emptyList()))
    }
}
