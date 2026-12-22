package com.anpfuel.domain.vehicleeconomy

import com.anpfuel.domain.exception.DomainException
import com.anpfuel.domain.valueobject.Propulsion

/** City and highway km/l of one fuel, in tenths. A value nobody published or typed is null. */
data class RoadEfficiency(val cityTenths: Int?, val highwayTenths: Int?) {
    init {
        if (cityTenths == null && highwayTenths == null) throw DomainException("Efficiency needs city or highway")
        listOfNotNull(cityTenths, highwayTenths).forEach {
            if (it !in MIN_TENTHS..MAX_TENTHS) throw DomainException("Efficiency is out of range")
        }
    }

    companion object {
        const val MIN_TENTHS = 5
        const val MAX_TENTHS = 1_500

        fun of(cityTenths: Int?, highwayTenths: Int?): RoadEfficiency? =
            if (cityTenths == null && highwayTenths == null) null else RoadEfficiency(cityTenths, highwayTenths)
    }
}

/** The exact row of the Inmetro table the person picked. */
data class OfficialModel(val id: String, val label: String, val edition: String) {
    init {
        if (id.isBlank() || label.isBlank() || edition.isBlank()) throw DomainException("Official model is incomplete")
    }
}

/**
 * B-BR-ROAD-07: what one registered car uses. [official] is set only while
 * every value the table publishes is still the published one; a typed value
 * makes the consumption the person's own.
 */
data class VehicleConsumption(
    val ethanol: RoadEfficiency? = null,
    val gasoline: RoadEfficiency? = null,
    val diesel: RoadEfficiency? = null,
    val kwhPer100KmTenths: Int? = null,
    val official: OfficialModel? = null,
) {
    init {
        if (ethanol == null && gasoline == null && diesel == null && kwhPer100KmTenths == null) {
            throw DomainException("Consumption needs at least one value")
        }
        if (kwhPer100KmTenths != null && kwhPer100KmTenths !in MIN_KWH_TENTHS..MAX_KWH_TENTHS) {
            throw DomainException("Electric consumption is out of range")
        }
    }

    /** Ethanol and gasoline are both known for the city, or both for the highway. */
    val comparesEthanol: Boolean
        get() = (ethanol?.cityTenths != null && gasoline?.cityTenths != null) ||
            (ethanol?.highwayTenths != null && gasoline?.highwayTenths != null)

    /** Drops the energy a car of this propulsion cannot use; null when nothing is left. */
    fun forPropulsion(propulsion: Propulsion): VehicleConsumption? {
        val burnsFuel = propulsion != Propulsion.BEV
        val plugs = propulsion == Propulsion.BEV || propulsion == Propulsion.PHEV
        val losesFuel = !burnsFuel && (ethanol != null || gasoline != null || diesel != null)
        val losesPower = !plugs && kwhPer100KmTenths != null
        if (!losesFuel && !losesPower) return this
        val kwh = kwhPer100KmTenths.takeIf { plugs }
        if (!burnsFuel && kwh == null) return null
        if (burnsFuel && ethanol == null && gasoline == null && diesel == null) return null
        return if (burnsFuel) {
            VehicleConsumption(ethanol, gasoline, diesel, kwh)
        } else {
            VehicleConsumption(kwhPer100KmTenths = kwh)
        }
    }

    companion object {
        const val MIN_KWH_TENTHS = 10
        const val MAX_KWH_TENTHS = 3_000
    }
}
