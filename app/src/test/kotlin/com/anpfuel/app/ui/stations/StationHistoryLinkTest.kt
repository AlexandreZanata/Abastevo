package com.anpfuel.app.ui.stations

import com.anpfuel.domain.valueobject.FuelProduct
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class StationHistoryLinkTest {
    private val id = "0014bc61-32eb-4425-b3ba-ca5d3e1f1097"

    @Test
    fun `only regular gasoline at a canonical station offers the web history`() {
        for (fuel in FuelProduct.entries) {
            if (fuel == FuelProduct.GASOLINE_REGULAR) {
                assertEquals("https://abastevo.com.br/postos/$id/#anp-history", stationHistoryLink(id, fuel, "pt"))
            } else {
                assertNull(stationHistoryLink(id, fuel, "pt"))
            }
            assertNull(stationHistoryLink("legacy", fuel, "pt"))
        }
    }

    @Test
    fun `a blocked browser exposes the link without a second launch`() {
        var attempts = 0
        assertFalse(openStationHistory {
            attempts++
            throw SecurityException()
        })
        assertEquals(1, attempts)
        assertTrue(openStationHistory { attempts++ })
        assertEquals(2, attempts)
    }
}
