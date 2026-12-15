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
}
