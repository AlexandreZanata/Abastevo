package com.anpfuel.app.ui.home

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Test

class HomeSavingsShareTest {

    @Test
    fun cityReadsAsProseInTheSharedMessage() {
        assertEquals("São Paulo, SP", savingsCityLabel("SÃO PAULO", "SP"))
        assertEquals("Rio de Janeiro, RJ", savingsCityLabel("RIO DE JANEIRO", "RJ"))
    }

    @Test
    fun missingPartsLeaveNoSeparator() {
        assertEquals("Sorriso", savingsCityLabel("SORRISO", null))
        assertEquals("MT", savingsCityLabel(null, "MT"))
    }

    @Test
    fun headlineSplitsCurrencyAndDigitsAcrossLocales() {
        val pt = savingsHeadlineRanges("R$\u00A021,50 a menos", "R$\u00A021,50")
        assertEquals(0..2, pt.currencyPrefix)
        assertEquals(3..7, pt.numericAmount)

        val zh = savingsHeadlineRanges("少花 R$ 21,50", "R$ 21,50")
        assertEquals(3..5, zh.currencyPrefix)
        assertEquals(6..10, zh.numericAmount)

        val plain = savingsHeadlineRanges("21,50 less", "21,50")
        assertEquals(null, plain.currencyPrefix)
        assertEquals(0..4, plain.numericAmount)

        val missing = savingsHeadlineRanges("Difference", "R$ 21,50")
        assertEquals(SavingsHeadlineRanges(), missing)
    }
}
