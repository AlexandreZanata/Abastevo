package com.anpfuel.application.usecase.roadcost

import com.anpfuel.application.port.EstimatedEfficiencyStore
import com.anpfuel.application.usecase.vehicle.GetTankFillCostEstimatesUseCase
import com.anpfuel.application.usecase.vehicle.ListVehiclesUseCase
import com.anpfuel.domain.exception.DomainException
import com.anpfuel.domain.model.Vehicle
import com.anpfuel.domain.premium.EstimatedEfficiency
import com.anpfuel.domain.premium.PremiumValidationException
import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.valueobject.PriceAmount
import com.anpfuel.domain.valueobject.SurveyWeek
import java.math.BigDecimal
import java.math.RoundingMode

/** Where the consumption came from: the person's own measure, or the car's city or highway value. */
enum class RouteFuelBasis { MEASURED, CITY, HIGHWAY }

/** Fuel for a route with every fact it came from. */
data class RouteFuelEstimate(
    val vehicleName: String,
    val fuelProduct: FuelProduct,
    /** The value used for this route. */
    val kmPerLitre: String,
    val unitPrice: PriceAmount,
    val municipality: String,
    val surveyWeek: SurveyWeek,
    val centavos: Long,
    val basis: RouteFuelBasis = RouteFuelBasis.MEASURED,
    /** What the calculator starts from; a measured value is the same on both. */
    val cityKmPerLitre: String = kmPerLitre,
    val highwayKmPerLitre: String = kmPerLitre,
)

/**
 * Fuel cost of a route (B-BR-ROAD-05), only when both facts exist: a vehicle's
 * consumption and an ANP price in the person's city. Otherwise null; nothing is
 * assumed. A measured consumption wins over the Inmetro or typed values.
 */
class EstimateRouteFuelUseCase(
    private val listVehicles: ListVehiclesUseCase,
    private val efficiency: EstimatedEfficiencyStore,
    private val fillCosts: GetTankFillCostEstimatesUseCase,
) {
    suspend operator fun invoke(distanceMeters: Double): RouteFuelEstimate? {
        if (!distanceMeters.isFinite() || distanceMeters <= 0) return null
        val (vehicle, consumption) = listVehicles().firstNotNullOfOrNull { vehicle ->
            consumptionOf(vehicle)?.let { vehicle to it }
        } ?: return null
        val (kmPerLitre, basis) = consumption.on(distanceMeters)
        val result = try {
            fillCosts(listOf(vehicle))
        } catch (_: DomainException) {
            // No city chosen or no price table yet: the fuel stays unknown.
            return null
        }
        val estimate = result.items.firstOrNull()?.estimate ?: return null
        val centavos = BigDecimal.valueOf(distanceMeters)
            .multiply(estimate.unitPrice.value)
            .divide(kmPerLitre.multiply(BigDecimal.TEN), 0, RoundingMode.HALF_UP)
            .toLong()
        return RouteFuelEstimate(
            vehicleName = vehicle.displayName,
            fuelProduct = estimate.fuelProduct,
            kmPerLitre = text(kmPerLitre),
            unitPrice = estimate.unitPrice,
            municipality = result.municipality,
            surveyWeek = result.surveyWeek,
            centavos = centavos,
            basis = basis,
            cityKmPerLitre = text(consumption.city),
            highwayKmPerLitre = text(consumption.highway),
        )
    }

    private class Consumption(
        val city: BigDecimal,
        val highway: BigDecimal,
        private val cityBasis: RouteFuelBasis,
        private val highwayBasis: RouteFuelBasis,
    ) {
        fun on(distanceMeters: Double): Pair<BigDecimal, RouteFuelBasis> =
            if (distanceMeters <= CITY_ROUTE_METERS) city to cityBasis else highway to highwayBasis
    }

    private fun consumptionOf(vehicle: Vehicle): Consumption? {
        val fuel = vehicle.fuelProduct ?: return null
        saved(vehicle.id.value)?.let {
            return Consumption(it.kmPerLitre, it.kmPerLitre, RouteFuelBasis.MEASURED, RouteFuelBasis.MEASURED)
        }
        val own = vehicle.consumption
        val table = when (fuel) {
            FuelProduct.ETHANOL -> own?.ethanol
            FuelProduct.GASOLINE_REGULAR, FuelProduct.GASOLINE_PREMIUM, FuelProduct.GASOLINE_PREMIUM_GRADE -> own?.gasoline
            FuelProduct.DIESEL_S10, FuelProduct.DIESEL_S500 -> own?.diesel
            FuelProduct.CNG, FuelProduct.LPG_P13 -> null
        } ?: return null
        val city = table.cityTenths?.let { BigDecimal.valueOf(it.toLong(), 1) }
        val highway = table.highwayTenths?.let { BigDecimal.valueOf(it.toLong(), 1) }
        return Consumption(
            city = city ?: highway ?: return null,
            highway = highway ?: city ?: return null,
            cityBasis = if (city != null) RouteFuelBasis.CITY else RouteFuelBasis.HIGHWAY,
            highwayBasis = if (highway != null) RouteFuelBasis.HIGHWAY else RouteFuelBasis.CITY,
        )
    }

    /** As a person writes it: a measured 12.50 is 12.5. */
    private fun text(value: BigDecimal): String = value.stripTrailingZeros().toPlainString()

    private fun saved(vehicleId: String): EstimatedEfficiency? = try {
        efficiency.get(vehicleId)?.let(EstimatedEfficiency::of)
    } catch (_: PremiumValidationException) {
        null
    }

    private companion object {
        /** Up to here a route counts as city driving. */
        const val CITY_ROUTE_METERS = 30_000.0
    }
}
