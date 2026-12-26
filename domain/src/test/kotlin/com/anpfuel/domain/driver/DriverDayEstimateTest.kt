package com.anpfuel.domain.driver

import java.time.LocalDate
import java.time.ZonedDateTime
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.Test

class DriverDayEstimateTest {
    private val input = DayInput("120", "12.50", "101", "6", "40.5", "0.25", "100")

    @Test fun dotAndCommaHaveTheSameValueAndCostsRoundIndependently() {
        val result = input.estimate(',')!!
        assertEquals(result, input.copy(fuel = "12,50", kilometres = "40,5").estimate('.'))
        assertEquals(1683L, result.dailyRent)
        assertEquals(1013L, result.distanceCost)
        assertEquals(8054L, result.takeHome)
        assertEquals(80, result.progress)
        assertEquals(98L, result.minimumPerKm)
    }

    @Test fun zeroDistanceEarningsAndGoalDoNotHideALoss() {
        val loss = input.copy(earned = "0", kilometres = "0", goal = "0").estimate(',')!!
        assertEquals(-2933L, loss.takeHome)
        assertNull(loss.minimumPerKm)
        assertNull(loss.progress)
        assertEquals(0, input.copy(earned = "0").estimate(',')!!.progress)
        assertEquals(100, input.copy(goal = "1").estimate(',')!!.progress)
        assertEquals(99, input.copy(goal = "80.55").estimate(',')!!.progress)
    }

    @Test fun refusesUnknownsInvalidDaysAndOversizedAmounts() {
        for (days in listOf("", "0", "8", "-2", "1.2")) assertNull(input.copy(days = days).estimate(','))
        assertNull(input.copy(earned = "").estimate(','))
        assertNull(input.copy(weeklyRent = "-1").estimate(','))
        assertNull(input.copy(kilometres = "1e2").estimate(','))
        assertNull(input.copy(fuel = "12,500").estimate(','))
        assertNull(input.copy(goal = "??").estimate(','))
        assertNull(input.copy(costPerKm = "10000000000").estimate(','))
        assertNull(input.copy(fuel = "10000000000").estimate(','))
    }

    @Test fun savingPreservesTheStartDayAndExactDistanceAcrossRegions() {
        val start = java.time.LocalDate.of(2026, 12, 31)
        val sample = input.copy(kilometres = "40,015")
        val saved = sample.encode(start, ',')
        assertEquals(sample.estimate(','), DayInput.decode(saved, start, '.')!!.estimate('.'))
        assertNull(DayInput.decode(saved, start.plusDays(1), ','))
        assertNull(DayInput.decode("broken", start, '.'))
        assertNull(DayInput.decode(null, start, '.'))
        assertNull(input.copy(days = "8").encode(start, ','))
    }

    @Test fun midnightAndResumeRefreshDatesWithoutChangingTheEditedShift() {
        val start = ZonedDateTime.parse("2026-12-31T23:59:59.500-03:00[America/Sao_Paulo]")
        val selected = start.toLocalDate()
        val before = EstimateCalendar(start)
        assertEquals(500L, before.millisUntilTomorrow)
        assertEquals(listOf(selected, selected.minusDays(1)), before.choices(selected))
        val next = EstimateCalendar(start.plusSeconds(1))
        assertEquals(listOf(LocalDate.of(2027, 1, 1), selected), next.choices(selected))
        val resumed = EstimateCalendar(start.plusDays(4))
        assertEquals(listOf(selected.plusDays(4), selected.plusDays(3), selected), resumed.choices(selected))
        assertEquals(2, resumed.choices(resumed.today).size)
        val changedClock = EstimateCalendar(ZonedDateTime.parse("2026-03-08T00:00:00-05:00[America/New_York]"))
        assertEquals(23 * 3_600_000L, changedClock.millisUntilTomorrow)
    }
}
