package com.anpfuel.domain.rule

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Test

class DetourSavingsTest {
    @Test fun volumeChangesTheDecision() {
        assertEquals(DetourResult(900, 527, 373), DetourSavings.compare("6,77", "6.59", "50", "10", "8"))
        assertEquals(DetourResult(360, 527, -167), DetourSavings.compare("6.77", "6.590", "20", "10", "8"))
        assertEquals(DetourResult(0, 0, 0), DetourSavings.compare("5", "5", "20", "7", "0"))
        assertEquals(DetourResult(-1, 1, -2), DetourSavings.compare("5", "5.005", "1", "10", "0.01"))
    }

    @Test fun missingAndMalformedNumbersDoNotBecomeRecommendations() {
        for (bad in listOf("", "0", "-1", "NaN", "1e2", "2,3.4", "9999999999999999", "0.0001")) {
            assertNull(DetourSavings.compare(bad, "5", "40", "10", "4"))
            assertNull(DetourSavings.compare("5", bad, "40", "10", "4"))
            assertNull(DetourSavings.compare("5", "4", bad, "10", "4"))
            assertNull(DetourSavings.compare("5", "4", "40", bad, "4"))
            if (bad != "0") assertNull(DetourSavings.compare("5", "4", "40", "10", bad))
        }
    }
}
