package com.anpfuel.domain.contract

import com.anpfuel.domain.charging.RationalValue
import com.anpfuel.domain.charging.Tariff
import com.anpfuel.domain.charging.TariffCalculator
import com.anpfuel.domain.charging.TariffComponent
import com.anpfuel.domain.charging.TariffScenario
import com.anpfuel.domain.charging.TariffValidationException
import com.anpfuel.domain.premium.PremiumConsumption
import com.anpfuel.domain.premium.PremiumFill
import com.anpfuel.domain.premium.PremiumFuel
import com.anpfuel.domain.premium.PremiumInterval
import com.anpfuel.domain.premium.PremiumUnit
import java.time.Instant
import org.junit.jupiter.api.Test

/**
 * The phone has its own copies of the tariff and of the consumption between full tanks. The cases of
 * Rules/VehiclesCharging.lean and Rules/VehiclesConsumption.lean keep them equal to the server.
 */
class LeanVehiclesChargeContractTest {
    @Test
    fun theTotalOfATariff() = LeanContract.replay("vehicles/charge-tariff") { input ->
        try {
            val answer = TariffCalculator.calculate(
                tariff(input["tariff"] as Map<*, *>),
                scenario(input["scenario"] as Map<*, *>),
            )
            mapOf(
                "state" to answer.state, "reason" to answer.reason.orEmpty(),
                "cents" to answer.value?.also { check(it.denominator == "1") }?.numerator?.toLong(),
            )
        } catch (refused: TariffValidationException) {
            mapOf("state" to "REFUSED", "reason" to refused.code, "cents" to null)
        }
    }

    @Test
    fun partialFillsBetweenTwoFullTanks() = LeanContract.replay("vehicles/partial-fills") { input ->
        val answer = PremiumConsumption.compute(
            PremiumInterval(
                startingFillExcluded = fill(input["first"] as Map<*, *>),
                fills = (input["fills"] as List<*>).map { fill(it as Map<*, *>) },
                distanceMetres = input["distance"] as Long, hasGap = input["gap"] as Boolean,
                crossesSegment = input["reset"] as Boolean, odometerMissing = input["missing"] as Boolean,
            ),
        )
        listOf(answer.unknown, answer.kmPerUnit, answer.centavosPerKm)
    }

    private fun fill(row: Map<*, *>) = PremiumFill(
        quantityMilli = row["milli"] as Long, totalCentavos = row["cost"] as Long, full = row["full"] as Boolean,
        fuel = PremiumFuel.parse(row["fuel"] as String), unit = PremiumUnit.parse(row["unit"] as String),
    )

    private fun tariff(row: Map<*, *>) = Tariff(
        version = 1, id = ID, revision = "1", targetKind = "LOCATION", targetId = ID,
        currency = row["currency"] as String, condition = row["condition"] as String,
        qualifierId = row["qualifier"] as String?, timezone = "America/Sao_Paulo",
        validFrom = moment(row["start"] as Long), validUntil = (row["until"] as Long?)?.let(::moment),
        taxBasis = row["tax"] as String, mandatoryComponentsComplete = row["complete"] as Boolean,
        components = (row["components"] as List<*>).map { component ->
            component as Map<*, *>
            TariffComponent(
                dimension = component["dimension"] as String,
                rateCentavos = RationalValue(component["num"].toString(), component["den"].toString()),
                billingStep = component["step"] as Long, graceSeconds = component["grace"] as Long,
            )
        },
        minimumCentavos = row["minimum"] as Long?, maximumCentavos = row["maximum"] as Long?,
        billingRounding = if (row["final_rounding"] == true) "FINAL_HALF_UP_CENTAVO" else "SOURCE_SPECIFIC_UNSUPPORTED",
        provenance = "USER_ESTIMATE",
    )

    private fun scenario(row: Map<*, *>) = TariffScenario(
        condition = row["condition"] as String, qualifierId = row["qualifier"] as String?,
        windowStart = moment(row["start"] as Long), windowEnd = moment(row["end"] as Long),
        energyWh = row["energy"] as Long?, chargingSeconds = row["charging"] as Long?,
        idleSeconds = row["idle"] as Long?, sessionCount = row["session"] as Long?,
        parkingSeconds = row["parking"] as Long?,
    )

    private fun moment(second: Long): Instant = Instant.ofEpochSecond(1_800_000_000L + second)

    private companion object {
        const val ID = "11111111-1111-4111-8111-111111111111"
    }
}
