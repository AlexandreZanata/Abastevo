package com.anpfuel.domain.vehicleeconomy

import java.math.BigDecimal
import java.math.RoundingMode

/** Average pump prices of the two flex fuels in the same city and week. */
data class ParityPrices(val ethanol: BigDecimal, val gasoline: BigDecimal)

enum class OwnCarVerdict { ETHANOL, EVEN, GASOLINE }

/** Ethanol km/l over gasoline km/l on one kind of road, in tenths of a percent. */
data class OwnCarLeg(val thresholdTenths: Int, val verdict: OwnCarVerdict)

data class OwnCarParity(val ratioTenths: Int, val city: OwnCarLeg?, val highway: OwnCarLeg?) {
    /** Null when the city and the highway point to different fuels. */
    val verdict: OwnCarVerdict?
        get() = listOfNotNull(city?.verdict, highway?.verdict).distinct().singleOrNull()
}

/**
 * B-BR-ROAD-07: with both consumptions of the car known, ethanol pays off when
 * its price over the gasoline price is below its km/l over the gasoline km/l.
 * Null means the 70% general reference still applies.
 */
object OwnCarParityRule {

    fun evaluate(prices: ParityPrices, consumption: VehicleConsumption?): OwnCarParity? {
        val ethanol = consumption?.ethanol ?: return null
        val gasoline = consumption.gasoline ?: return null
        if (prices.ethanol.signum() <= 0 || prices.gasoline.signum() <= 0) return null
        val ratio = tenths(prices.ethanol, prices.gasoline)
        val city = leg(ratio, ethanol.cityTenths, gasoline.cityTenths)
        val highway = leg(ratio, ethanol.highwayTenths, gasoline.highwayTenths)
        if (city == null && highway == null) return null
        return OwnCarParity(ratio, city, highway)
    }

    private fun leg(ratio: Int, ethanol: Int?, gasoline: Int?): OwnCarLeg? {
        if (ethanol == null || gasoline == null) return null
        val threshold = tenths(BigDecimal(ethanol), BigDecimal(gasoline))
        // Compare what the screen shows, so equal percentages never carry a winner.
        val verdict = when {
            ratio < threshold -> OwnCarVerdict.ETHANOL
            ratio > threshold -> OwnCarVerdict.GASOLINE
            else -> OwnCarVerdict.EVEN
        }
        return OwnCarLeg(threshold, verdict)
    }

    private fun tenths(part: BigDecimal, whole: BigDecimal): Int =
        part.multiply(BigDecimal(1000)).divide(whole, 0, RoundingMode.HALF_UP).toInt()
}
