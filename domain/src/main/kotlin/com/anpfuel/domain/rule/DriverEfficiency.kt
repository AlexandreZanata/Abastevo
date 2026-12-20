package com.anpfuel.domain.rule

import java.math.BigDecimal
import java.time.LocalDate

/** Compare the two costs per km without rounding the break-even point. */
class DriverEfficiency private constructor(val ethanol: BigDecimal, val gasoline: BigDecimal) {
    fun ethanolWins(ethanolPrice: BigDecimal, gasolinePrice: BigDecimal) =
        ethanolPrice.signum() > 0 && gasolinePrice.signum() > 0 && ethanolPrice * gasoline < gasolinePrice * ethanol

    companion object {
        private fun read(value: String) = value.takeIf { it.matches(Regex("[0-9]{1,3}([.,][0-9]{1,3})?")) }
            ?.replace(',', '.')?.toBigDecimal()?.takeIf { it.signum() > 0 }

        fun parse(ethanol: String, gasoline: String): DriverEfficiency? {
            return DriverEfficiency(read(ethanol) ?: return null, read(gasoline) ?: return null)
        }

        fun eligible(today: LocalDate, end: LocalDate, last: String?) =
            !end.isAfter(today) && end.isAfter(today.minusDays(7)) && (last == null || last < end.toString())
    }
}
