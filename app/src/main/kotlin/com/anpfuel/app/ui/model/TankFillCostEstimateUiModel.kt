package com.anpfuel.app.ui.model

import com.anpfuel.domain.model.TankFillCostUnitPriceSource
import com.anpfuel.domain.valueobject.DomainId
import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.vehicleeconomy.VehicleConsumption

data class TankFillCostEstimateUiModel(
    val vehicleId: DomainId,
    val displayName: String,
    val tankCapacityLiters: Int,
    val tankCapacityLitersLabel: String,
    val fuelProduct: FuelProduct,
    val totalCostFormatted: String?,
    val stationDisplayName: String?,
    val stationNavigationQuery: String?,
    val unitPriceSource: TankFillCostUnitPriceSource?,
    val photoPath: String? = null,
    val consumption: VehicleConsumption? = null,
    val stationCnpj: String? = null,
)
