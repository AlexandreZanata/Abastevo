package com.anpfuel.domain.rule

import com.anpfuel.domain.model.AveragePrice
import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.valueobject.PriceAmount
import com.anpfuel.domain.vehicleeconomy.ParityPrices
import java.math.BigDecimal
import java.math.RoundingMode

/** What a reference tank costs less at the lowest surveyed price than at the city average. */
data class CitySaving(
    val fuelProduct: FuelProduct,
    val lowest: PriceAmount,
    val average: PriceAmount,
    val litres: Int,
    val amount: PriceAmount,
)

enum class EthanolParityPosition { BELOW, EVEN, ABOVE }

/** Average ethanol price over average regular gasoline price, in tenths of a percent. */
data class EthanolParity(val ratioTenths: Int, val position: EthanolParityPosition)

/**
 * B-BR-HOME-SAVINGS-01 — turns one city's weekly statistics into a difference
 * in reais and an ethanol to gasoline ratio. Both need the sample size the
 * public site requires (B-BR-SEO-12); a thinner sample shows nothing.
 */
object CitySavingsRule {
    const val REFERENCE_LITRES = 50
    const val MINIMUM_STATIONS = 5
    private const val PARITY_REFERENCE_TENTHS = 700

    private val leadingFuels = listOf(
        FuelProduct.GASOLINE_REGULAR,
        FuelProduct.ETHANOL,
        FuelProduct.DIESEL_S10,
        FuelProduct.DIESEL_S500,
    )

    fun saving(prices: List<AveragePrice>): CitySaving? =
        leadingFuels.firstNotNullOfOrNull { fuel -> prices.find { it.isForProduct(fuel) }?.let(::savingFor) }

    /** The two averages any ethanol comparison starts from, with the same minimum sample. */
    fun parityPrices(prices: List<AveragePrice>): ParityPrices? {
        val ethanol = sampledAverage(prices, FuelProduct.ETHANOL) ?: return null
        val gasoline = sampledAverage(prices, FuelProduct.GASOLINE_REGULAR) ?: return null
        return ParityPrices(ethanol, gasoline)
    }

    /** General 70% reference; a car with its own numbers uses `OwnCarParityRule` (B-BR-ROAD-07). */
    fun ethanolParity(prices: List<AveragePrice>): EthanolParity? {
        val (ethanol, gasoline) = parityPrices(prices) ?: return null
        val tenths = ethanol.multiply(BigDecimal(1000)).divide(gasoline, 0, RoundingMode.HALF_UP).toInt()
        val position = when {
            tenths < PARITY_REFERENCE_TENTHS -> EthanolParityPosition.BELOW
            tenths > PARITY_REFERENCE_TENTHS -> EthanolParityPosition.ABOVE
            else -> EthanolParityPosition.EVEN
        }
        return EthanolParity(tenths, position)
    }

    private fun savingFor(price: AveragePrice): CitySaving? {
        if (!price.hasMinimumSample()) return null
        val lowest = price.minimum?.takeIf { it.value.signum() > 0 } ?: return null
        val average = price.average ?: return null
        val perLitre = average.value - lowest.value
        if (perLitre.signum() <= 0) return null
        return CitySaving(
            fuelProduct = price.fuelProduct,
            lowest = lowest,
            average = average,
            litres = REFERENCE_LITRES,
            amount = PriceAmount.of(perLitre.multiply(BigDecimal(REFERENCE_LITRES))),
        )
    }

    private fun sampledAverage(prices: List<AveragePrice>, fuel: FuelProduct): BigDecimal? =
        prices.find { it.isForProduct(fuel) }
            ?.takeIf { it.hasMinimumSample() }
            ?.average?.value
            ?.takeIf { it.signum() > 0 }

    private fun AveragePrice.hasMinimumSample(): Boolean = (stationCount ?: 0) >= MINIMUM_STATIONS
}
