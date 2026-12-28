package com.anpfuel.domain.portable

import com.anpfuel.domain.portable.FuelBoardOcr.Token
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.Test

class FuelBoardPartialPanelTest {
    private val labels = listOf("GASOLINA", "ETANOL", "DIESEL S10", "DIESEL S500").mapIndexed { i, name ->
        Token(name, 10, i * 110, 165, i * 110 + 18)
    }
    private fun display(text: String, row: Int) = Token(text, 35, row * 110 + 22, 165, row * 110 + 86)
    private val prices = listOf(display("5,48", 0), display("4,26", 1))
    private val uncertain = listOf(display("", 2), display("", 3))
    @Test fun aPartialStackSignalsASecondReadingButCannotStandAlone() {
        val raw = labels + display("4,21", 1)
        val partial = requireNotNull(FuelBoardPanel.resolve(raw, prices, uncertain))
        assertTrue(partial.needsConfirmation)
        assertTrue(partial.result.unresolved)
        val complete = requireNotNull(FuelBoardPanel.resolve(raw, prices + display("6,37", 2), uncertain.drop(1)))
        assertFalse(complete.needsConfirmation)
    }

    @Test fun aRetryHintNeverRelaxesCompleteReadingsOrPlausibleRivals() {
        val background = Token("97.32", 900, 1100, 1020, 1150)
        val partial = requireNotNull(FuelBoardPanel.resolve(labels + background, prices, uncertain))
        assertTrue(partial.needsConfirmation)
        assertTrue(partial.result.orphans.isNotEmpty())
        assertNull(FuelBoardPanel.resolve(labels + background, prices + display("6,37", 2), uncertain.drop(1)))
        assertNull(FuelBoardPanel.resolve(labels + background.copy(text = "5.32"), prices, uncertain))
        assertNull(FuelBoardPanel.resolve(labels, prices, emptyList()))
        assertNull(FuelBoardPanel.resolve(labels, prices.take(1), uncertain))
        assertNull(FuelBoardPanel.resolve(labels, prices, listOf(display("", 1))))
        assertNull(FuelBoardPanel.resolve(labels + display("4,210", 1), prices, uncertain))
        assertNull(FuelBoardPanel.resolve(labels + display("0,00", 1), prices, uncertain))
    }

    @Test fun partialRequiresBothExactRowsInACleanCrop() {
        val raw = labels + display("4,21", 1)
        val hint = requireNotNull(FuelBoardPanel.resolve(raw, prices, uncertain))
        val crop = FuelBoardOcr.associate(labels + prices + display("6,37", 2))
        assertTrue(hint.confirmedBy(crop))
        assertFalse(hint.confirmedBy(FuelBoardOcr.associate(raw + prices.first())))
        assertFalse(hint.confirmedBy(crop.copy(rows = crop.rows.drop(1))))
        assertFalse(hint.confirmedBy(crop.copy(conflictingProducts = setOf(crop.rows.first().product))))
        assertFalse(hint.confirmedBy(crop.copy(orphans = listOf(6450))))
    }

    @Test fun oneDifferentPriceOnAnUncertainDisplayStillRequiresAnotherVote() {
        val raw = FuelBoardOcr.associate(labels + prices + display("6,71", 2))
        val hint = requireNotNull(FuelBoardPanel.resolve(labels, prices, uncertain))
        val crop = FuelBoardOcr.associate(labels + prices + display("6,37", 2))
        val supported = hint.corroborated(raw.copy(conditional = true), crop)
        assertTrue(supported.unresolved)
        assertTrue(supported.conditional)
        val disputed = crop.rows.single { it.amountMilli == 6370L }
        val first = FuelBoardOcr.reconcile(listOf(supported, crop))
        assertFalse(disputed in first.rows)
        assertTrue(disputed.product in first.conflictingProducts)
        assertTrue(disputed in FuelBoardOcr.reconcile(listOf(supported, crop, crop)).rows)
    }
}
