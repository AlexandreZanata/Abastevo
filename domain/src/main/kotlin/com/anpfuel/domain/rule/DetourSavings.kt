package com.anpfuel.domain.rule

import java.math.BigDecimal
import java.math.RoundingMode

/** All amounts are cents. A negative net is extra spending, never a saving. */
data class DetourResult(val gross: Long, val fuel: Long, val net: Long)

object DetourSavings {
    private val decimal = Regex("[0-9]{1,6}([.,][0-9]{1,3})?")

    private fun number(text: String, allowZero: Boolean = false): BigDecimal? =
        text.takeIf(decimal::matches)?.replace(',', '.')?.toBigDecimal()
            ?.takeIf { allowZero || it.signum() > 0 }

    fun validDistance(text: String): Boolean = number(text, allowZero = true) != null

    private fun BigDecimal.cents(): Long =
        movePointRight(2).setScale(0, RoundingMode.HALF_UP).longValueExact()

    fun compare(near: String, other: String, litres: String, kmPerLitre: String, extraKm: String): DetourResult? {
        val reference = number(near) ?: return null
        val candidate = number(other) ?: return null
        val quantity = number(litres) ?: return null
        val efficiency = number(kmPerLitre) ?: return null
        val extra = number(extraKm, allowZero = true) ?: return null
        val gross = (reference * quantity).cents() - (candidate * quantity).cents()
        val fuel = (candidate * extra).divide(efficiency, 2, RoundingMode.HALF_UP).cents()
        return DetourResult(gross, fuel, gross - fuel)
    }
}
