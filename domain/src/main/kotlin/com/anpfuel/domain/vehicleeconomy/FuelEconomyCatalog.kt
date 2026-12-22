package com.anpfuel.domain.vehicleeconomy

import com.anpfuel.domain.rule.MunicipalitySearchTextNormalizer
import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.valueobject.Propulsion
import java.math.BigDecimal
import java.math.RoundingMode

enum class ModelPropulsion { COMBUSTION, HYBRID, PLUGIN_HYBRID, ELECTRIC }

enum class ModelFuel { FLEX, GASOLINE, ETHANOL, DIESEL, ELECTRIC }

/**
 * One version of the Inmetro table. Consumption is in tenths of km/l and
 * diesel uses the gasoline columns, as published; [mjKm] is hundredths of MJ/km.
 */
data class FuelEconomyModel(
    val id: String,
    val category: String,
    val brand: String,
    val model: String,
    val version: String,
    val engine: String,
    val transmission: String,
    val propulsion: ModelPropulsion,
    val fuel: ModelFuel,
    val ethanolCity: Int?,
    val ethanolHighway: Int?,
    val gasolineCity: Int?,
    val gasolineHighway: Int?,
    val mjKm: Int?,
    val rangeKm: Int?,
) {
    /** Inmetro leaves some versions blank or as a dash; the engine then tells the car apart. */
    val namedByEngine: Boolean get() = version.none(Char::isLetterOrDigit)

    val name: String
        get() = listOf(brand, model, if (namedByEngine) engine else version)
            .filter { it.any(Char::isLetterOrDigit) }.joinToString(" ")

    /** Null when the table publishes no usable value for this version. */
    fun consumption(edition: String): VehicleConsumption? {
        val official = OfficialModel(id, name, edition)
        if (propulsion == ModelPropulsion.ELECTRIC) {
            return kwhPer100KmTenths()?.let { VehicleConsumption(kwhPer100KmTenths = it, official = official) }
        }
        val ethanol = RoadEfficiency.of(ethanolCity, ethanolHighway)
        val petrol = RoadEfficiency.of(gasolineCity, gasolineHighway)
        if (ethanol == null && petrol == null) return null
        // A plug-in hybrid's MJ/km mixes fuel and battery, so its kWh stays for the person to type.
        return if (fuel == ModelFuel.DIESEL) {
            petrol?.let { VehicleConsumption(diesel = it, official = official) }
        } else {
            VehicleConsumption(ethanol = ethanol, gasoline = petrol, official = official)
        }
    }

    /** 1 kWh is 3.6 MJ: hundredths of MJ/km x 10 / 36 x 10 gives tenths of kWh per 100 km. */
    private fun kwhPer100KmTenths(): Int? = mjKm?.let {
        BigDecimal(it).multiply(BigDecimal(100)).divide(BigDecimal(36), 0, RoundingMode.HALF_UP).toInt()
    }
}

data class FuelEconomyCatalog(val edition: String, val sourceUrl: String?, val vehicles: List<FuelEconomyModel>)

/**
 * Finds the exact version by its words. Nothing similar is ever suggested: a
 * version appears only when every typed word starts one of its words, and only
 * when the registered car's propulsion and fuel allow it.
 */
class FuelEconomySearch(private val catalog: FuelEconomyCatalog) {

    private class Row(val model: FuelEconomyModel, val words: List<String>, val order: String)

    private val rows: List<Row> = catalog.vehicles
        .filter { it.consumption(catalog.edition) != null }
        .map { model ->
            val text = listOf(model.name, model.engine, model.transmission).joinToString(" ")
            Row(model, words(text), MunicipalitySearchTextNormalizer.normalize("${model.name} ${model.engine} ${model.transmission}"))
        }
        .sortedWith(compareBy<Row> { it.order }.thenBy { it.model.id })

    fun find(query: String, propulsion: Propulsion, fuel: FuelProduct?): List<FuelEconomyModel> {
        val typed = words(query)
        if (typed.sumOf { it.length } < MIN_QUERY_LENGTH) return emptyList()
        return rows
            .filter { row -> fits(row.model, propulsion, fuel) && typed.all { word -> row.words.any { it.startsWith(word) } } }
            .map { it.model }
    }

    private fun fits(model: FuelEconomyModel, propulsion: Propulsion, fuel: FuelProduct?): Boolean {
        val sameKind = when (propulsion) {
            Propulsion.BEV -> model.propulsion == ModelPropulsion.ELECTRIC
            Propulsion.PHEV -> model.propulsion == ModelPropulsion.PLUGIN_HYBRID
            // The table lists some mild hybrids as combustion.
            Propulsion.ICE, Propulsion.HEV, Propulsion.MHEV ->
                model.propulsion == ModelPropulsion.COMBUSTION || model.propulsion == ModelPropulsion.HYBRID
        }
        if (!sameKind || propulsion == Propulsion.BEV) return sameKind
        return (model.fuel == ModelFuel.DIESEL) == (fuel == FuelProduct.DIESEL_S10 || fuel == FuelProduct.DIESEL_S500)
    }

    private companion object {
        const val MIN_QUERY_LENGTH = 2
        val SEPARATORS = Regex("[^A-Z0-9.]+")

        fun words(text: String): List<String> =
            MunicipalitySearchTextNormalizer.normalize(text).split(SEPARATORS).filter { it.isNotBlank() }
    }
}
