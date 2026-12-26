package com.anpfuel.domain.comparison

import java.time.LocalDate
import java.time.temporal.ChronoUnit

sealed interface ComparisonState {
    data object Loading : ComparisonState
    data object Unavailable : ComparisonState
    data object Unsurveyed : ComparisonState
    data class Insufficient(val day: LocalDate) : ComparisonState
    data class Premium(val day: LocalDate) : ComparisonState
    data class Available(val report: StationComparison) : ComparisonState

    companion object {
        val samples = mapOf(4 to 2, 12 to 6, 52 to 13)

        /** Public observations are necessary but cannot prove the city's sample size. */
        fun preview(days: List<LocalDate>, today: LocalDate): ComparisonState {
            val recent = days.distinct().filter { ChronoUnit.DAYS.between(it, today) in 0L..363L }
            val latest = recent.maxOrNull() ?: return Unsurveyed
            val possible = samples.any { (weeks, needed) ->
                recent.count { it.isAfter(today.minusWeeks(weeks.toLong())) } >= needed
            }
            return if (possible) Premium(latest) else Insufficient(latest)
        }
    }
}

data class ComparisonPeriod(val weeks: Int, val deviation: Long?, val change: Long?)

/** ANP amounts are milli-BRL. A station may have missed the latest city survey. */
data class StationComparison(
    val day: LocalDate,
    val station: Long,
    val cityDay: LocalDate,
    val municipality: String,
    val observations: Int,
    val mean: Long?,
    val periods: List<ComparisonPeriod>,
    val minimum: Long? = null,
    val maximum: Long? = null,
) {
    fun withRange(low: Long, high: Long): StationComparison =
        if (low > 0 && mean != null && mean in low..high && (day != cityDay || station in low..high)) {
            copy(minimum = low, maximum = high)
        } else this

    private fun position(value: Long?): Float? {
        val low = minimum ?: return null
        val high = maximum ?: return null
        if (value == null || value !in low..high) return null
        return if (low == high) .5f else (value - low).toFloat() / (high - low)
    }

    val marker get() = position(station.takeIf { day == cityDay })
    val meanMarker get() = position(mean)
}
