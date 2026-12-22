package com.anpfuel.app.ui.roadcost

import com.anpfuel.application.port.TripPlan
import com.anpfuel.domain.roadcost.RoadCity
import com.anpfuel.domain.roadcost.TripConsumption
import com.anpfuel.domain.roadcost.TripCostInput
import com.anpfuel.domain.roadcost.TripEnergy
import com.anpfuel.domain.roadcost.TripExtras
import com.anpfuel.domain.valueobject.FuelProduct
import java.math.BigDecimal
import java.math.RoundingMode
import java.text.Normalizer
import java.util.Locale

enum class TripField {
    CITY_CONSUMPTION, HIGHWAY_CONSUMPTION, CITY_SHARE, PRICE, MARGIN, TANK, PARKING, FOOD, LODGING, OTHER, PEOPLE,
}

/** What the person typed, as numbers the domain accepts. */
internal data class TripPlanValues(
    val consumption: TripConsumption,
    val priceMilli: Long,
    val citySharePercent: Int,
    val marginPercent: Int,
    val tankMilliUnits: Long?,
    val extras: TripExtras,
    val people: Int,
)

internal sealed interface TripPlanReading {
    data class Valid(val values: TripPlanValues) : TripPlanReading
    data class Invalid(val fields: Set<TripField>) : TripPlanReading
}

/** Empty optional fields mean "nothing to add"; a value that cannot be read is pointed out, never replaced. */
internal fun TripPlan.read(): TripPlanReading {
    val invalid = mutableSetOf<TripField>()
    fun number(field: TripField, text: String, decimals: Int, scale: Int, range: LongRange, blank: Long?): Long? {
        if (text.isBlank()) {
            if (blank == null) invalid += field
            return blank
        }
        val value = parseDecimal(text, decimals)?.movePointRight(scale)?.setScale(0, RoundingMode.HALF_UP)
            ?.takeIf { it.signum() >= 0 && it <= BigDecimal(range.last) }?.toLong()
        if (value == null || value !in range) {
            invalid += field
            return null
        }
        return value
    }
    fun money(field: TripField, text: String) = number(field, text, 2, 2, 0..TripExtras.MAX_CENTAVOS, 0) ?: 0

    val share = number(TripField.CITY_SHARE, cityShare, 0, 0, 0L..100L, 0)
    val tenths = 1L..TripConsumption.MAX_TENTHS
    // A trip driven only on one kind of road does not need the other consumption.
    val city = if (cityConsumption.isBlank() && share == 0L) null
        else number(TripField.CITY_CONSUMPTION, cityConsumption, 2, 1, tenths, null)
    val highway = if (highwayConsumption.isBlank() && share == 100L) null
        else number(TripField.HIGHWAY_CONSUMPTION, highwayConsumption, 2, 1, tenths, null)
    val price = number(TripField.PRICE, price, 3, 3, 1..TripCostInput.MAX_PRICE_MILLI, null)
    val margin = number(TripField.MARGIN, margin, 0, 0, 0L..TripCostInput.MAX_MARGIN_PERCENT, 0)
    val tankUnits = if (tank.isBlank()) null else number(TripField.TANK, tank, 3, 3, 1_000L..MAX_TANK_MILLI, null)
    val people = number(TripField.PEOPLE, people, 0, 0, 1L..TripCostInput.MAX_PEOPLE, 1)
    val costs = listOf(
        money(TripField.PARKING, parking), money(TripField.FOOD, food),
        money(TripField.LODGING, lodging), money(TripField.OTHER, other),
    )
    val anyConsumption = highway ?: city
    if (invalid.isNotEmpty() || price == null || anyConsumption == null) return TripPlanReading.Invalid(invalid)
    return TripPlanReading.Valid(
        TripPlanValues(
            consumption = TripConsumption(energy, (city ?: anyConsumption).toInt(), anyConsumption.toInt()),
            priceMilli = price,
            citySharePercent = (share ?: 0).toInt(),
            marginPercent = (margin ?: 0).toInt(),
            tankMilliUnits = tankUnits,
            extras = TripExtras(costs[0], costs[1], costs[2], costs[3]),
            people = (people ?: 1).toInt(),
        ),
    )
}

private const val MAX_TANK_MILLI = 2_000_000L

/** Reads "1.234,56", "1234.56" and "12,4"; more decimals than the field has are refused. */
internal fun parseDecimal(text: String, maxDecimals: Int): BigDecimal? {
    val clean = text.trim()
    if (clean.isEmpty() || clean.length > 16 || clean.any { !it.isDigit() && it != ',' && it != '.' }) return null
    val decimalAt = maxOf(clean.lastIndexOf(','), clean.lastIndexOf('.'))
    val grouped = clean.contains(',') && clean.contains('.')
    val whole = if (decimalAt < 0) clean else clean.substring(0, decimalAt)
    val fraction = if (decimalAt < 0) "" else clean.substring(decimalAt + 1)
    val digits = if (grouped) whole.replace(".", "").replace(",", "") else whole
    if (digits.isEmpty() || digits.any { !it.isDigit() } || fraction.length > maxDecimals) return null
    if (decimalAt >= 0 && fraction.isEmpty()) return null
    return BigDecimal(if (fraction.isEmpty()) digits else "$digits.$fraction")
}

/** The energy a vehicle fuel stands for, or null when a trip is not driven on it. */
internal fun tripEnergyOf(product: FuelProduct): TripEnergy? = when (product) {
    FuelProduct.ETHANOL -> TripEnergy.ETHANOL
    FuelProduct.GASOLINE_REGULAR, FuelProduct.GASOLINE_PREMIUM, FuelProduct.GASOLINE_PREMIUM_GRADE -> TripEnergy.GASOLINE
    FuelProduct.DIESEL_S500, FuelProduct.DIESEL_S10 -> TripEnergy.DIESEL
    FuelProduct.CNG -> TripEnergy.CNG
    FuelProduct.LPG_P13 -> null
}

/** Finds cities by the start of the name first, ignoring accents and case. */
internal class CitySearch(cities: List<RoadCity>) {
    private val rows = cities.map { it to plain(it.name) }

    fun find(query: String, limit: Int = 50): List<RoadCity> {
        val wanted = plain(query)
        if (wanted.isEmpty()) return rows.take(limit).map { it.first }
        val matches = rows.filter { (_, name) -> name.contains(wanted) }
        return matches.sortedByDescending { (_, name) -> name.startsWith(wanted) }.take(limit).map { it.first }
    }

    private fun plain(text: String): String =
        Normalizer.normalize(text.trim(), Normalizer.Form.NFD).replace(MARKS, "").lowercase(Locale.ROOT)

    private companion object {
        val MARKS = Regex("\\p{M}+")
    }
}
