package com.anpfuel.domain.driver

import java.math.BigDecimal
import java.math.RoundingMode

/** Typed money and km of the driver's work page (B-BR-DRV-02). [decimalMark] is the sign of the region. */
object DriverWorkInput {
    const val MAXIMUM_METRES = 10_000_000_000L

    private const val MAXIMUM_LENGTH = 32

    fun centavos(text: String, decimalMark: Char): Long? = scaled(text, decimalMark, 2, DRIVER_MAX_AMOUNT)

    fun metres(text: String, decimalMark: Char): Long? = scaled(text, decimalMark, 3, MAXIMUM_METRES)

    private fun scaled(text: String, decimalMark: Char, decimals: Int, maximum: Long): Long? {
        val clean = text.filterNot { it.isWhitespace() }
        if (clean.length > MAXIMUM_LENGTH || clean.none { it in '0'..'9' }) return null
        if (clean.any { it !in '0'..'9' && it != ',' && it != '.' }) return null
        val last = clean.indexOfLast { it == ',' || it == '.' }
        val decimalAt = when {
            last < 0 -> clean.length
            clean[last] == decimalMark || (',' in clean && '.' in clean) -> last
            isGrouped(clean, clean[last]) -> clean.length
            else -> last
        }
        val whole = clean.take(decimalAt)
        val fraction = clean.drop(decimalAt + 1)
        if (fraction.length > decimals) return null
        val grouping = if (clean.getOrNull(decimalAt) == ',') '.' else ','
        val plain = when {
            whole.all { it in '0'..'9' } -> whole
            decimalAt == clean.length || isGrouped(whole, grouping) -> whole.filter { it in '0'..'9' }
            else -> return null
        }
        val value = BigDecimal("${plain.ifEmpty { "0" }}.${fraction.ifEmpty { "0" }}").movePointRight(decimals)
        return if (value > BigDecimal.valueOf(maximum)) null else value.longValueExact()
    }

    private fun isGrouped(text: String, mark: Char): Boolean {
        val groups = text.split(mark)
        val first = groups.first()
        return groups.size > 1 && first.length in 1..3 && first[0] != '0' &&
            groups.all { group -> group.all { it in '0'..'9' } } && groups.drop(1).all { it.length == 3 }
    }
}

/** Earnings per km of one day (B-BR-DRV-15): net earnings and distance belong to the same day. */
object DriverDayEarnings {
    fun centavosPerKm(netCentavos: Long?, metres: Long?): Long? {
        if (netCentavos == null || metres == null || metres <= 0) return null
        return BigDecimal.valueOf(netCentavos).movePointRight(3)
            .divide(BigDecimal.valueOf(metres), 0, RoundingMode.HALF_UP).longValueExact()
    }
}
