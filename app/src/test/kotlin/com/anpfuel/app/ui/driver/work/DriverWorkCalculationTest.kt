package com.anpfuel.app.ui.driver.work

import com.anpfuel.application.usecase.driver.DriverEarningRecord
import com.anpfuel.application.usecase.driver.DriverReconciliationRecord
import java.time.LocalDate
import java.time.ZoneId
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Test

class DriverWorkCalculationTest {
    private val monday = LocalDate.of(2026, 12, 21)

    @Test fun `recorded result excludes personal cost share`() {
        val cost = DriverWorkViewModel.recordedCost(100_000, 20)
        assertEquals(80_000L, cost)
        assertEquals(20_000L, DriverWorkViewModel.recordedResult(100_000, cost))
    }

    @Test fun `earnings per km use only the day of the last distance`() {
        val earnings = listOf(earning(monday, 21_000), earning(monday, 9_000, "99"), earning(monday.minusDays(1), 900_000))
        assertEquals(DriverDayRate(monday, 300), DriverWorkViewModel.dayEarnings(earnings, distance(monday, 100_000)))
    }

    @Test fun `earnings per km need money and distance of the same day`() {
        assertNull(DriverWorkViewModel.dayEarnings(listOf(earning(monday, 21_000)), null))
        assertNull(DriverWorkViewModel.dayEarnings(listOf(earning(monday, 21_000)), distance(monday.plusDays(1), 100_000)))
        assertNull(DriverWorkViewModel.dayEarnings(listOf(earning(monday, 21_000)), distance(monday, 0)))
        assertNull(DriverWorkViewModel.dayEarnings(listOf(earning(monday, null)), distance(monday, 100_000)))
    }

    @Test fun `the day of an earning is the day where the driver was`() {
        val manaus = "America/Manaus"
        assertEquals(
            DriverDayRate(monday, 210),
            DriverWorkViewModel.dayEarnings(listOf(earning(monday, 21_000, zone = manaus)), distance(monday, 100_000)),
        )
    }

    private fun earning(day: LocalDate, net: Long?, platform: String = "UBER", zone: String = "America/Sao_Paulo"): DriverEarningRecord {
        val from = day.atStartOfDay(ZoneId.of(zone)).toInstant().toEpochMilli()
        return DriverEarningRecord(
            "local", "android", "$day-$platform", "car", platform, "SUMMARY", "BRL", from, from + 86_400_000, zone,
            "DETAILED", null, null, null, null, null, net, 1, "a".repeat(64), from,
        )
    }

    private fun distance(day: LocalDate, metres: Long) = DriverReconciliationRecord(
        "local", "android", "car", day.toString(), "ODOMETER", metres, null, metres, null, null, false, 0,
    )
}
