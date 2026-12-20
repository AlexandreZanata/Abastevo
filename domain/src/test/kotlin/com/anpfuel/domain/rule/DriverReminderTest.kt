package com.anpfuel.domain.rule

import java.time.LocalDate
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.Test

class DriverReminderTest {
    private val date = LocalDate.of(2026, 12, 19)

    @Test fun strictComparisonUsesBothEfficienciesWithNoRoundedThreshold() {
        val car = requireNotNull(DriverEfficiency.parse("7,5", "10"))
        assertTrue(car.ethanolWins("4.49".toBigDecimal(), "6".toBigDecimal()))
        assertFalse(car.ethanolWins("4.50".toBigDecimal(), "6".toBigDecimal()))
        assertFalse(car.ethanolWins("4.51".toBigDecimal(), "6".toBigDecimal()))
        assertFalse(car.ethanolWins("0".toBigDecimal(), "6".toBigDecimal()))
        for (invalid in listOf("0", "", "1e3", "-2", "8,3456")) {
            assertNull(DriverEfficiency.parse(invalid, "10"))
            assertNull(DriverEfficiency.parse("7", invalid))
        }
    }

    @Test fun skipFutureOldAndAlreadyNotifiedPeriods() {
        assertTrue(DriverEfficiency.eligible(date, date, null))
        assertTrue(DriverEfficiency.eligible(date, date.minusDays(6), date.minusDays(13).toString()))
        assertFalse(DriverEfficiency.eligible(date, date.minusDays(7), null))
        assertFalse(DriverEfficiency.eligible(date, date.plusDays(1), null))
        assertFalse(DriverEfficiency.eligible(date, date, date.toString()))
        assertFalse(DriverEfficiency.eligible(date, date.minusDays(1), date.toString()))
    }
}
