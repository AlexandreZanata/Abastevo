package com.anpfuel.application.usecase.roadcost

import com.anpfuel.application.port.EstimatedEfficiencyStore
import com.anpfuel.application.usecase.vehicle.GetTankFillCostEstimatesUseCase
import com.anpfuel.application.usecase.vehicle.ListVehiclesUseCase
import com.anpfuel.domain.exception.DomainException
import com.anpfuel.domain.premium.EstimatedEfficiency
import com.anpfuel.domain.premium.PremiumValidationException
import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.valueobject.PriceAmount
import com.anpfuel.domain.valueobject.SurveyWeek
import java.math.BigDecimal
import java.math.RoundingMode

/** Fuel for a route with every fact it came from. */
data class RouteFuelEstimate(
    val vehicleName: String,
    val fuelProduct: FuelProduct,
    val kmPerLitre: String,
    val unitPrice: PriceAmount,
    val municipality: String,
    val surveyWeek: SurveyWeek,
    val centavos: Long,
)

/**
 * Fuel cost of a route, only when both facts exist: a consumption the person
 * saved for a vehicle and an ANP price in their city. Otherwise null; nothing
 * is assumed.
 */
class EstimateRouteFuelUseCase(
    private val listVehicles: ListVehiclesUseCase,
    private val efficiency: EstimatedEfficiencyStore,
    private val fillCosts: GetTankFillCostEstimatesUseCase,
) {
    suspend operator fun invoke(distanceMeters: Double): RouteFuelEstimate? {
        if (!distanceMeters.isFinite() || distanceMeters <= 0) return null
        val (vehicle, kmPerLitre) = listVehicles().firstNotNullOfOrNull { vehicle ->
            saved(vehicle.id.value)?.takeIf { vehicle.fuelProduct != null }?.let { vehicle to it }
        } ?: return null
        val result = try {
            fillCosts(listOf(vehicle))
        } catch (_: DomainException) {
            // No city chosen or no price table yet: the fuel stays unknown.
            return null
        }
        val estimate = result.items.firstOrNull()?.estimate ?: return null
        val centavos = BigDecimal.valueOf(distanceMeters)
            .multiply(estimate.unitPrice.value)
            .divide(kmPerLitre.kmPerLitre.multiply(BigDecimal.TEN), 0, RoundingMode.HALF_UP)
            .toLong()
        return RouteFuelEstimate(
            vehicleName = vehicle.displayName,
            fuelProduct = estimate.fuelProduct,
            kmPerLitre = kmPerLitre.toPlainString(),
            unitPrice = estimate.unitPrice,
            municipality = result.municipality,
            surveyWeek = result.surveyWeek,
            centavos = centavos,
        )
    }

    private fun saved(vehicleId: String): EstimatedEfficiency? = try {
        efficiency.get(vehicleId)?.let(EstimatedEfficiency::of)
    } catch (_: PremiumValidationException) {
        null
    }
}
