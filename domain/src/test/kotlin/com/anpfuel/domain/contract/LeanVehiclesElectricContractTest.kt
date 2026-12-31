package com.anpfuel.domain.contract

import com.anpfuel.domain.charging.ChargingCompatibility
import com.anpfuel.domain.charging.ChargingConnectionGroup
import com.anpfuel.domain.charging.ChargingConnector
import com.anpfuel.domain.charging.ChargingPlace
import com.anpfuel.domain.charging.wireAccess
import com.anpfuel.domain.charging.wireConnector
import com.anpfuel.domain.charging.wireCurrent
import com.anpfuel.domain.exception.DomainException
import com.anpfuel.domain.model.Vehicle
import com.anpfuel.domain.premium.ChargeDraft
import com.anpfuel.domain.premium.ExpenseCategory
import com.anpfuel.domain.premium.ExpenseDraft
import com.anpfuel.domain.premium.LedgerFill
import com.anpfuel.domain.premium.LegacyOdometerReview
import com.anpfuel.domain.premium.OdometerReviewChoice
import com.anpfuel.domain.premium.PremiumFuel
import com.anpfuel.domain.premium.PremiumValidationException
import com.anpfuel.domain.premium.RefuelDraft
import com.anpfuel.domain.valueobject.BatteryCapacity
import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.valueobject.Propulsion
import com.anpfuel.domain.valueobject.TankCapacity
import com.anpfuel.domain.valueobject.VehiclePriceSource
import java.time.Instant
import org.junit.jupiter.api.Test

/** Electric cars, chargers and old odometers against Rules/VehiclesElectric.lean. */
class LeanVehiclesElectricContractTest {
    @Test
    fun whatACarOfEachKindCarries() = LeanContract.replay("vehicles/energy-parts") { input ->
        try {
            Vehicle.create(
                displayName = "Car",
                tankCapacity = if (input["tank"] == true) TankCapacity.of(50.0) else null,
                fuelProduct = if (input["fuel"] == true) FuelProduct.GASOLINE_REGULAR else null,
                priceSource = VehiclePriceSource.cheapest(),
                propulsion = Propulsion.valueOf(input["kind"] as String),
                batteryCapacity = if (input["battery"] == true) BatteryCapacity.ofWh(38_000) else null,
                chargeConnector = if (input["plug"] == true) ChargingConnector.CCS2 else null,
            )
            true
        } catch (_: DomainException) {
            false
        }
    }

    @Test
    fun thePlugOfTheCarAndOfTheCharger() = LeanContract.replay("vehicles/charger-plug") { input ->
        val groups = (input["groups"] as List<*>).mapIndexed { index, plug -> group(index, plug as String, "DC", null) }
        ChargingCompatibility.assess((input["car"] as String?)?.let(::wireConnector), groups).name
    }

    @Test
    fun theFilterOfTheChargers() = LeanContract.replay("vehicles/charger-filter") { input ->
        val groups = (input["groups"] as List<*>).mapIndexed { index, row ->
            row as Map<*, *>
            group(index, row["plug"] as String, row["current"] as String, row["watts"] as Long?)
        }
        ChargingCompatibility.matches(
            place = ChargingPlace(
                id = "$ID$TAIL", entityKey = KEY, externalId = "1", name = "Charger", country = "BR",
                latitude = null, longitude = null, publicAccess = wireAccess(input["word"] as String),
                reportedPoints = groups.size.toLong(), groups = groups,
            ),
            connector = (input["plug"] as String?)?.let(::wireConnector),
            current = (input["current"] as String?)?.let(::wireCurrent),
            access = (input["access"] as String?)?.let(::wireAccess),
            minPowerW = input["watts"] as Long?,
        )
    }

    @Test
    fun theReviewOfAnOldOdometer() = LeanContract.replay("vehicles/odometer-review") { input ->
        val metres = input["value"] as Long?
        val id = "$ID$TAIL"
        val draft = when (input["record"]) {
            "refuel" -> RefuelDraft(id, id, DAY, "UTC", PremiumFuel.ETHANOL, 40_000, 26_000, null, metres,
                LedgerFill.FULL, null, null)
            "expense" -> ExpenseDraft(id, id, DAY, "UTC", 26_000, ExpenseCategory.entries.first(), metres, null)
            else -> ChargeDraft(id, id, DAY, "UTC", 1_000, 200, null, null, metres, null, null, null, null)
        }
        try {
            LegacyOdometerReview.preview(draft, OdometerReviewChoice.valueOf(input["choice"] as String))
                .let { mapOf("original" to it.originalValue, "metres" to it.correctedMetres) }
        } catch (_: PremiumValidationException) {
            null
        }
    }

    private fun group(index: Int, plug: String, current: String, watts: Long?) = ChargingConnectionGroup(
        id = ID + "$index".padStart(12, '0'), entityKey = KEY, externalId = "$index", connector = wireConnector(plug),
        rawConnectorCode = plug.ifEmpty { "none" }, current = wireCurrent(current), powerW = watts,
        reportedQuantity = 1,
    )

    private companion object {
        const val ID = "00000000-0000-4000-8000-"
        const val TAIL = "000000000001"
        val KEY = "a".repeat(64)
        val DAY: Instant = Instant.parse("2026-12-31T12:00:00Z")
    }
}
