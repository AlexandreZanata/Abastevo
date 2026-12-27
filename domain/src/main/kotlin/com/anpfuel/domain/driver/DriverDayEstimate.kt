package com.anpfuel.domain.driver

import java.time.Duration
import java.time.LocalDate
import java.time.ZonedDateTime

/** The editable shift can outlive both of the usual calendar choices. */
data class EstimateCalendar(private val now: ZonedDateTime) {
    val today: LocalDate = now.toLocalDate()
    val millisUntilTomorrow: Long = Duration.between(now, today.plusDays(1).atStartOfDay(now.zone))
        .toMillis().coerceAtLeast(1)

    fun choices(selected: LocalDate): List<LocalDate> = listOf(today, today.minusDays(1), selected).distinct()
}

/** A private what-if calculation. No inferred income or distance from the ledger. */
data class DayInput(
    val earned: String = "",
    val fuel: String = "",
    val weeklyRent: String = "",
    val days: String = "",
    val kilometres: String = "",
    val costPerKm: String = "",
    val goal: String = "",
) {
    // Neither user values nor the result belong in logs.
    override fun toString() = "DayInput"

    fun estimate(mark: Char): DriverDayEstimate? {
        val income = DriverWorkInput.centavos(earned, mark) ?: return null
        val fuelExpense = DriverWorkInput.centavos(fuel, mark) ?: return null
        val weekly = DriverWorkInput.centavos(weeklyRent, mark) ?: return null
        val count = days.singleOrNull()?.digitToIntOrNull()?.takeIf { it in 1..7 } ?: return null
        val metres = DriverWorkInput.metres(kilometres, mark) ?: return null
        val rate = DriverWorkInput.centavos(costPerKm, mark) ?: return null
        val target = DriverWorkInput.centavos(goal, mark) ?: return null

        val rent = (weekly + count / 2) / count
        val variable = (metres.toBigInteger() * rate.toBigInteger() + 500.toBigInteger()) / 1000.toBigInteger()
        if (variable > DRIVER_MAX_AMOUNT.toBigInteger()) return null
        val costs = fuelExpense + rent + variable.toLong()
        if (costs > DRIVER_MAX_AMOUNT) return null
        val takeHome = income - costs
        // Amounts are bounded by DRIVER_MAX_AMOUNT before multiplying by 100.
        val progress = if (target == 0L) null else (takeHome.coerceIn(0, target) * 100 / target).toInt()
        val minimum = DriverMoney.breakEvenPerKm(costs, metres)
        return DriverDayEstimate(takeHome, rent, variable.toLong(), minimum, progress)
    }

    /** Store normalized decimal strings so changing regions cannot rescale a saved amount. */
    fun encode(day: LocalDate, mark: Char): String? {
        estimate(mark) ?: return null
        fun money(value: String) = DriverWorkInput.centavos(value, mark)!!.toBigDecimal().movePointLeft(2).toPlainString()
        val km = DriverWorkInput.metres(kilometres, mark)!!.toBigDecimal().movePointLeft(3).toPlainString()
        return listOf(day.toString(), money(earned), money(fuel), money(weeklyRent), days, km, money(costPerKm), money(goal))
            .joinToString("|")
    }

    companion object {
        fun decode(saved: String?, day: LocalDate, mark: Char): DayInput? {
            val parts = saved?.replace('.', mark)?.split('|') ?: return null
            if (parts.size != 8 || parts[0] != day.toString()) return null
            return DayInput(parts[1], parts[2], parts[3], parts[4], parts[5], parts[6], parts[7])
                .takeIf { it.estimate(mark) != null }
        }
    }
}

data class DriverDayEstimate(
    val takeHome: Long,
    val dailyRent: Long,
    val distanceCost: Long,
    val minimumPerKm: Long?,
    val progress: Int?,
) {
    override fun toString() = "DriverDayEstimate"
}
