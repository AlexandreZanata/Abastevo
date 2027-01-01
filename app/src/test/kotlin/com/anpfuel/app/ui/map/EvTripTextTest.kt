package com.anpfuel.app.ui.map

import com.anpfuel.domain.ev.EnergyEstimate
import java.util.Locale
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Test

/** B-BR-MAP28-02: what the electric trip does not know is never written as zero. */
class EvTripTextTest {
    private val locale = Locale.forLanguageTag("pt-BR")

    @Test
    fun `an unknown road time is not zero minutes`() {
        assertEquals("?", formatDuration(null, locale))
        assertEquals("1", formatDuration(1, locale))
        assertEquals("1", formatDuration(60, locale))
        assertEquals("2", formatDuration(61, locale))
        assertEquals("1.000", formatDuration(60_000, locale))
    }

    @Test
    fun `an unknown cost is not a price`() {
        assertEquals("?", moneyText(EnergyEstimate.Unknown("tariff"), locale))
        assertFalse(moneyText(EnergyEstimate.Known(0L), locale) == "?")
    }
}
