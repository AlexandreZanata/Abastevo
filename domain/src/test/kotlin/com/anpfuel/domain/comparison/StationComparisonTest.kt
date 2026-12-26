package com.anpfuel.domain.comparison

import java.time.LocalDate
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.Test

class StationComparisonTest {
    private val today = LocalDate.parse("2026-12-26")
    private val latest = LocalDate.parse("2026-12-13")

    @Test fun emptyAndSparseSurveysNeverAdvertisePremium() {
        fun preview(vararg days: String) = ComparisonState.preview(days.map(LocalDate::parse), today)
        assertEquals(ComparisonState.Unsurveyed, preview())
        assertEquals(ComparisonState.Unsurveyed, preview("2025-01-05"))
        assertEquals(ComparisonState.Insufficient(latest), preview("2026-12-13", "2026-12-13"))
        assertEquals(ComparisonState.Insufficient(latest), preview("2026-12-13", "2026-11-01"))
        assertEquals(ComparisonState.Premium(latest), preview("2026-12-13", "2026-12-06"))
        assertNotEquals(ComparisonState.Loading, ComparisonState.Unavailable)
    }

    @Test fun laterPeriodsCanBeEligibleWhenTheLastMonthIsSparse() {
        val samples = listOf(6 to 12, 13 to 52)
        for ((count, length) in samples) {
            val dates = (0 until count).map { today.minusWeeks((length - 1 - it).toLong()) }
            assertEquals(ComparisonState.Insufficient(dates[count - 2]), ComparisonState.preview(dates.dropLast(1), today))
            assertEquals(ComparisonState.Premium(dates.last()), ComparisonState.preview(dates, today))
        }
        assertEquals(ComparisonState.Unsurveyed, ComparisonState.preview(listOf(today.minusWeeks(52), today.plusDays(1)), today))
    }

    @Test fun rulerNeverComparesDifferentWeeksOrFabricatesBounds() {
        val data = StationComparison(latest, 5500, latest, "5300108", 8, 5400, emptyList())
        val scale = data.withRange(5000, 6000)
        assertEquals(.5f, scale.marker)
        assertEquals(.4f, scale.meanMarker)
        assertNull(data.copy(day = latest.minusWeeks(1)).withRange(5000, 6000).marker)
        assertNull(data.withRange(5500, 6000).minimum)
        assertEquals(.5f, data.copy(mean = 5500).withRange(5500, 5500).marker)
    }
}
