package com.anpfuel.app.ui.driver.work

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Test

/** All cases are in contracts/testdata/parity/driver-work-v1.psv; here only that the page uses that rule. */
class DriverWorkParsingTest {
    @Test fun `pt-BR money and odometer convert exactly`() {
        assertEquals(123456L, DriverWorkViewModel.parseMoney("1.234,56", ','))
        assertEquals(12345600L, DriverWorkViewModel.parseKm("12.345,6", ','))
        assertEquals(0L, DriverWorkViewModel.parseMoney("0,00", ','))
        assertNull(DriverWorkViewModel.parseMoney("1,234", ','))
        assertNull(DriverWorkViewModel.parseKm("abc", ','))
    }

    @Test fun `a dot from the keyboard never multiplies the value by a hundred`() {
        assertEquals(1_250L, DriverWorkViewModel.parseMoney("12.50", ','))
        assertEquals(98_500L, DriverWorkViewModel.parseKm("98.5", ','))
        assertEquals(42_000_000L, DriverWorkViewModel.parseKm("42.000", ','))
    }
}
