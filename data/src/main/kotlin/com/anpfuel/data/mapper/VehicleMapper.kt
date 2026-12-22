package com.anpfuel.data.mapper

import com.anpfuel.data.local.entity.VehicleEntity
import com.anpfuel.domain.charging.ChargingConnector
import com.anpfuel.domain.exception.DomainException
import com.anpfuel.domain.model.Vehicle
import com.anpfuel.domain.valueobject.BatteryCapacity
import com.anpfuel.domain.valueobject.Cnpj
import com.anpfuel.domain.valueobject.DomainId
import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.valueobject.Propulsion
import com.anpfuel.domain.valueobject.TankCapacity
import com.anpfuel.domain.valueobject.VehiclePriceSource
import com.anpfuel.domain.valueobject.VehiclePriceSourceMode
import com.anpfuel.domain.vehicleeconomy.OfficialModel
import com.anpfuel.domain.vehicleeconomy.RoadEfficiency
import com.anpfuel.domain.vehicleeconomy.VehicleConsumption

object VehicleMapper {

    fun toDomain(entity: VehicleEntity): Vehicle {
        val fuelProduct = entity.fuelProduct?.let { raw ->
            runCatching { FuelProduct.valueOf(raw) }
                .getOrElse { throw DomainException("Unknown FuelProduct stored for vehicle ${entity.id}") }
        }
        val priceSourceMode = runCatching { VehiclePriceSourceMode.valueOf(entity.priceSourceMode) }
            .getOrElse { throw DomainException("Unknown VehiclePriceSourceMode stored for vehicle ${entity.id}") }
        val priceSource = when (priceSourceMode) {
            VehiclePriceSourceMode.CHEAPEST_STATION -> VehiclePriceSource.cheapest()
            VehiclePriceSourceMode.SPECIFIC_STATION -> {
                val cnpjRaw = entity.specificStationCnpj
                    ?: throw DomainException("SPECIFIC_STATION vehicle ${entity.id} is missing CNPJ")
                VehiclePriceSource.specific(Cnpj.parse(cnpjRaw))
            }
        }
        // Unknown stored propulsion or connector fails closed; a missing
        // propulsion on legacy rows means ICE (never backfilled).
        val propulsion = runCatching { Propulsion.valueOf(entity.propulsion) }
            .getOrElse { throw DomainException("Unknown Propulsion stored for vehicle ${entity.id}") }
        val batteryCapacity = entity.batteryWh?.let { raw ->
            runCatching { BatteryCapacity.ofWh(raw) }
                .getOrElse { throw DomainException("Corrupt battery stored for vehicle ${entity.id}") }
        }
        val chargeConnector = entity.chargeConnector?.let { raw ->
            runCatching { ChargingConnector.valueOf(raw) }
                .getOrElse { throw DomainException("Unknown charge connector stored for vehicle ${entity.id}") }
        }

        return Vehicle.restore(
            id = DomainId.from(entity.id),
            displayName = entity.displayName,
            tankCapacity = entity.tankCapacityLiters?.let(TankCapacity::of),
            fuelProduct = fuelProduct,
            priceSource = priceSource,
            priceDropAlertEnabled = entity.priceDropAlertEnabled,
            sortOrder = entity.sortOrder,
            propulsion = propulsion,
            batteryCapacity = batteryCapacity,
            chargeConnector = chargeConnector,
            photoPath = entity.photoPath,
            consumption = consumption(entity)?.forPropulsion(propulsion),
        )
    }

    /** Optional detail: an unreadable value is dropped instead of hiding the vehicle. */
    private fun consumption(entity: VehicleEntity): VehicleConsumption? = runCatching {
        val official = entity.officialModelId?.let { id ->
            OfficialModel(id, entity.officialModelLabel.orEmpty(), entity.officialModelEdition.orEmpty())
        }
        VehicleConsumption(
            ethanol = RoadEfficiency.of(entity.ethanolCityTenths, entity.ethanolHighwayTenths),
            gasoline = RoadEfficiency.of(entity.gasolineCityTenths, entity.gasolineHighwayTenths),
            diesel = RoadEfficiency.of(entity.dieselCityTenths, entity.dieselHighwayTenths),
            kwhPer100KmTenths = entity.kwhPer100KmTenths,
            official = official,
        )
    }.getOrNull()

    fun toEntity(vehicle: Vehicle): VehicleEntity = VehicleEntity(
        id = vehicle.id.value,
        displayName = vehicle.displayName,
        tankCapacityLiters = vehicle.tankCapacity?.liters?.toDouble(),
        fuelProduct = vehicle.fuelProduct?.name,
        priceSourceMode = vehicle.priceSource.mode.name,
        specificStationCnpj = vehicle.priceSource.specificStationCnpj?.digits,
        priceDropAlertEnabled = vehicle.priceDropAlertEnabled,
        sortOrder = vehicle.sortOrder,
        photoPath = vehicle.photoPath,
        propulsion = vehicle.propulsion.name,
        batteryWh = vehicle.batteryCapacity?.wattHours,
        chargeConnector = vehicle.chargeConnector?.name,
        ethanolCityTenths = vehicle.consumption?.ethanol?.cityTenths,
        ethanolHighwayTenths = vehicle.consumption?.ethanol?.highwayTenths,
        gasolineCityTenths = vehicle.consumption?.gasoline?.cityTenths,
        gasolineHighwayTenths = vehicle.consumption?.gasoline?.highwayTenths,
        dieselCityTenths = vehicle.consumption?.diesel?.cityTenths,
        dieselHighwayTenths = vehicle.consumption?.diesel?.highwayTenths,
        kwhPer100KmTenths = vehicle.consumption?.kwhPer100KmTenths,
        officialModelId = vehicle.consumption?.official?.id,
        officialModelLabel = vehicle.consumption?.official?.label,
        officialModelEdition = vehicle.consumption?.official?.edition,
    )
}
