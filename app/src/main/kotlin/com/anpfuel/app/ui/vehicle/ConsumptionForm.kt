package com.anpfuel.app.ui.vehicle

import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.valueobject.Propulsion
import com.anpfuel.domain.vehicleeconomy.FuelEconomyModel
import com.anpfuel.domain.vehicleeconomy.OfficialModel
import com.anpfuel.domain.vehicleeconomy.RoadEfficiency
import com.anpfuel.domain.vehicleeconomy.VehicleConsumption
import java.math.BigDecimal
import java.text.NumberFormat
import java.util.Locale

enum class ConsumptionField(val tenths: IntRange) {
    ETHANOL_CITY(ConsumptionFields.KM_PER_LITRE),
    ETHANOL_HIGHWAY(ConsumptionFields.KM_PER_LITRE),
    GASOLINE_CITY(ConsumptionFields.KM_PER_LITRE),
    GASOLINE_HIGHWAY(ConsumptionFields.KM_PER_LITRE),
    DIESEL_CITY(ConsumptionFields.KM_PER_LITRE),
    DIESEL_HIGHWAY(ConsumptionFields.KM_PER_LITRE),
    KWH(VehicleConsumption.MIN_KWH_TENTHS..VehicleConsumption.MAX_KWH_TENTHS),
}

object ConsumptionFields {
    internal val KM_PER_LITRE = RoadEfficiency.MIN_TENTHS..RoadEfficiency.MAX_TENTHS

    /** Only what the registered car can use is asked. */
    fun of(propulsion: Propulsion, fuel: FuelProduct): List<ConsumptionField> {
        if (propulsion == Propulsion.BEV) return listOf(ConsumptionField.KWH)
        val fuels = if (fuel == FuelProduct.DIESEL_S10 || fuel == FuelProduct.DIESEL_S500) {
            listOf(ConsumptionField.DIESEL_CITY, ConsumptionField.DIESEL_HIGHWAY)
        } else {
            listOf(
                ConsumptionField.ETHANOL_CITY, ConsumptionField.ETHANOL_HIGHWAY,
                ConsumptionField.GASOLINE_CITY, ConsumptionField.GASOLINE_HIGHWAY,
            )
        }
        return if (propulsion == Propulsion.PHEV) fuels + ConsumptionField.KWH else fuels
    }
}

/** Text of each consumption field (B-BR-ROAD-07) and the Inmetro version it came from, until a value is retyped. */
data class ConsumptionFormState(
    val inputs: Map<ConsumptionField, String> = emptyMap(),
    val official: OfficialModel? = null,
) {
    val isEmpty: Boolean get() = inputs.isEmpty()

    fun typed(field: ConsumptionField, text: String): ConsumptionFormState {
        // The table has no kWh for a plug-in hybrid, so typing it keeps the published km/l official.
        val keepsOfficial = field == ConsumptionField.KWH && inputs.keys.any { it != ConsumptionField.KWH }
        return ConsumptionFormState(
            inputs = if (text.isBlank()) inputs - field else inputs + (field to text),
            official = official.takeIf { keepsOfficial },
        )
    }

    /** Drops the values a new propulsion or fuel no longer uses. */
    fun only(fields: List<ConsumptionField>): ConsumptionFormState {
        val kept = inputs.filterKeys { it in fields }
        return if (kept.size == inputs.size) this else ConsumptionFormState(kept)
    }

    fun invalid(): Set<ConsumptionField> = inputs.filter { (field, text) -> parse(field, text) == null }.keys

    /** Null when nothing was filled. Call it only without [invalid] fields. */
    fun toConsumption(): VehicleConsumption? {
        if (inputs.isEmpty()) return null
        fun value(field: ConsumptionField) = inputs[field]?.let { parse(field, it) }
        return VehicleConsumption(
            ethanol = RoadEfficiency.of(value(ConsumptionField.ETHANOL_CITY), value(ConsumptionField.ETHANOL_HIGHWAY)),
            gasoline = RoadEfficiency.of(value(ConsumptionField.GASOLINE_CITY), value(ConsumptionField.GASOLINE_HIGHWAY)),
            diesel = RoadEfficiency.of(value(ConsumptionField.DIESEL_CITY), value(ConsumptionField.DIESEL_HIGHWAY)),
            kwhPer100KmTenths = value(ConsumptionField.KWH),
            official = official,
        )
    }

    /** Every published value of the exact version replaces what was typed; a plug-in hybrid keeps its typed kWh. */
    fun picked(model: FuelEconomyModel, edition: String, fields: List<ConsumptionField>, locale: Locale): ConsumptionFormState {
        val published = from(model.consumption(edition), locale).only(fields)
        val typedKwh = inputs[ConsumptionField.KWH]
            ?.takeIf { ConsumptionField.KWH in fields && ConsumptionField.KWH !in published.inputs }
            ?: return published
        return published.copy(inputs = published.inputs + (ConsumptionField.KWH to typedKwh))
    }

    companion object {
        private val NUMBER = Regex("[0-9]{1,3}(?:[.,][0-9])?")

        fun from(consumption: VehicleConsumption?, locale: Locale): ConsumptionFormState {
            consumption ?: return ConsumptionFormState()
            val values = listOf(
                ConsumptionField.ETHANOL_CITY to consumption.ethanol?.cityTenths,
                ConsumptionField.ETHANOL_HIGHWAY to consumption.ethanol?.highwayTenths,
                ConsumptionField.GASOLINE_CITY to consumption.gasoline?.cityTenths,
                ConsumptionField.GASOLINE_HIGHWAY to consumption.gasoline?.highwayTenths,
                ConsumptionField.DIESEL_CITY to consumption.diesel?.cityTenths,
                ConsumptionField.DIESEL_HIGHWAY to consumption.diesel?.highwayTenths,
                ConsumptionField.KWH to consumption.kwhPer100KmTenths,
            )
            return ConsumptionFormState(
                inputs = values.mapNotNull { (field, tenths) -> tenths?.let { field to formatTenths(it, locale) } }.toMap(),
                official = consumption.official,
            )
        }

        private fun parse(field: ConsumptionField, text: String): Int? = text.trim().takeIf(NUMBER::matches)
            ?.replace(',', '.')?.toBigDecimal()?.movePointRight(1)?.intValueExact()?.takeIf { it in field.tenths }
    }
}

/** Search for the exact Inmetro version; null in the screen state while closed. */
data class ModelSearchState(
    val loading: Boolean = true,
    val query: String = "",
    /** Null while no table is on the device. */
    val edition: String? = null,
    val sourceUrl: String? = null,
    val results: List<FuelEconomyModel> = emptyList(),
    val matches: Int = 0,
) {
    companion object {
        const val MAX_SHOWN = 40
    }
}

/** What the consumption section can ask; no-ops keep previews and tests short. */
class ConsumptionActions(
    val onTyped: (ConsumptionField, String) -> Unit = { _, _ -> },
    val onClear: () -> Unit = {},
    val onOpenSearch: () -> Unit = {},
    val onCloseSearch: () -> Unit = {},
    val onQueryChanged: (String) -> Unit = {},
    val onPick: (FuelEconomyModel) -> Unit = {},
)

internal fun formatTenths(tenths: Int, locale: Locale): String = NumberFormat.getNumberInstance(locale).apply {
    minimumFractionDigits = 1
    maximumFractionDigits = 1
    isGroupingUsed = false
}.format(BigDecimal.valueOf(tenths.toLong(), 1))
