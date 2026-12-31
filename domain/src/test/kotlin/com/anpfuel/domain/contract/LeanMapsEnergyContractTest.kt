package com.anpfuel.domain.contract

import com.anpfuel.domain.charging.ChargingConnector
import com.anpfuel.domain.charging.ChargingCurrent
import com.anpfuel.domain.ev.BatteryInput
import com.anpfuel.domain.ev.CalibrationSession
import com.anpfuel.domain.ev.ConsumptionInput
import com.anpfuel.domain.ev.EnergyEstimate
import com.anpfuel.domain.ev.EvAccess
import com.anpfuel.domain.ev.EvChargingCandidate
import com.anpfuel.domain.ev.EvChargingPlanRules
import com.anpfuel.domain.ev.EvEnergyModel
import com.anpfuel.domain.ev.EvFailure
import com.anpfuel.domain.ev.EvFailureScope
import com.anpfuel.domain.ev.EvHours
import com.anpfuel.domain.ev.EvProvenance
import com.anpfuel.domain.ev.EvTariff
import com.anpfuel.domain.ev.EvTripInput
import com.anpfuel.domain.map.saved.GeoPoint
import com.anpfuel.domain.routing.RoutePoint
import java.time.Instant
import org.junit.jupiter.api.Test

/** Electric trips against contracts/lean/Abastevo/Rules/MapsEnergy.lean and MapsPlanner.lean. */
class LeanMapsEnergyContractTest {
    @Test
    fun theUsableEnergy() = LeanContract.replay("maps/ev-usable") { answer(EvEnergyModel.usableEnergyWh(battery(it))) }

    @Test
    fun theEnergyOfARoad() = LeanContract.replay("maps/ev-segment") {
        answer(EvEnergyModel.segmentEnergyWh(it.long("distance"), consumption(it)))
    }

    @Test
    fun theReachOfTheBattery() = LeanContract.replay("maps/ev-reach") {
        answer(EvEnergyModel.reachableDistanceMetres(battery(it), consumption(it)))
    }

    @Test
    fun theChargeAtTheEndOfARoad() = LeanContract.replay("maps/ev-arrival") {
        answer(EvEnergyModel.arrivalSocBp(it.long("capacity"), it.long("soc"), it.long("distance"), consumption(it)))
    }

    @Test
    fun theShortestTimeOfACharge() = LeanContract.replay("maps/ev-charge-time") {
        answer(EvEnergyModel.minimumChargeSeconds(it.long("energy"), it.long("power")))
    }

    @Test
    fun theCalibrationOfTheConsumption() = LeanContract.replay("maps/ev-calibration") { input ->
        val sessions = (input["sessions"] as List<*>).map {
            CalibrationSession(part(it).long("energy")!!, part(it).long("distance")!!)
        }
        answer(EvEnergyModel.calibrateConsumptionMilli(sessions))
    }

    @Test
    fun whenAChargerIsOpen() = LeanContract.replay("maps/charger-hours") {
        hours(it["hours"]).statusAt(minute(it["minute"])).name
    }

    @Test
    fun whatIsSaidAboutACharger() = LeanContract.replay("maps/charger-eligibility") {
        EvChargingPlanRules.eligibility(charger(part(it["charger"])), trip(), minute(it["minute"])).map(Enum<*>::name)
    }

    @Test
    fun whatAFailureExcludes() = LeanContract.replay("maps/charger-excluded") { input ->
        val failures = (input["failures"] as List<*>).map(::part).map {
            val scope = EvFailureScope.valueOf(it["scope"] as String)
            EvFailure(scope, "${it["site"]}", "${it["equipment"]}", "${it["connector"]}")
        }
        EvChargingPlanRules.excluded(charger(part(input["charger"])), failures, input["alternative"] as Boolean)
    }

    @Test
    fun oneChargerForEachSite() = LeanContract.replay("maps/charger-per-site") { input ->
        val chargers = (input["chargers"] as List<*>).map { charger(part(it)) }
        EvChargingPlanRules.bestPerSite(chargers).map { it.candidateId.toLong() }
    }

    @Test
    fun theEnergyOfAStop() = LeanContract.replay("maps/charge-to-target") {
        val battery = BatteryInput(it.long("capacity"), 0, 0, it.long("portion"))
        answer(EvChargingPlanRules.energyToTargetWh(battery, it.long("current")!!, it.long("target")!!))
    }

    @Test
    fun theCostOfAStop() = LeanContract.replay("maps/charge-cost") {
        answer(EvChargingPlanRules.chargeCostMilliBrl(it.long("energy")!!, tariff(it.long("tariff"))))
    }

    @Test
    fun theChargeAfterAFailure() = LeanContract.replay("maps/charge-after-failure") {
        val battery = BatteryInput(it.long("capacity"), 0, 0, it.long("portion"))
        val usual = ConsumptionInput(150_000, 100)
        answer(EvChargingPlanRules.failureReachability(battery, it.long("left")!!, usual, it.long("detour")!!))
    }

    @Test
    fun whatCountsAsReached() = LeanContract.replay("maps/charge-reachable") {
        EvChargingPlanRules.isReachable(it.long("arrival"), it.long("reserve"))
    }

    @Test
    fun whatAPlanRefuses() = LeanContract.replay("maps/plan-input") {
        val input = trip().copy(
            origin = if (it["points"] == true) origin else destination,
            battery = battery(it),
            initialSocBp = it.long("startSoc"),
            consumption = consumption(it),
            vehicleConnector = if (it["connector"] == true) ChargingConnector.CCS2 else null,
            chargeTargetSocBp = it.long("target")!!,
            maxStops = it.int("stops"),
            corridorRadiusMeters = it.int("radius"),
            maxCandidates = it.int("candidates"),
            maxRouteCalls = it.int("calls"),
            maxCandidateProbes = it.int("probes"),
            maxAlternativeChecks = it.int("checks"),
        )
        EvChargingPlanRules.validate(input).map { issue -> issue.code.name }
    }

    private val origin = RoutePoint(-25.0, -49.0, "A")
    private val destination = RoutePoint(-26.0, -49.0, "B")

    private fun trip() = EvTripInput(
        origin = origin, destination = destination, departureAt = null,
        battery = BatteryInput(60_000, 8_000, 2_000), consumption = ConsumptionInput(150_000, 0),
        vehicleConnector = ChargingConnector.CCS2, chargeTargetSocBp = 8_000,
    )

    private fun charger(it: Map<String, Any?>) = EvChargingCandidate(
        candidateId = "${it["id"]}", siteId = "${it["site"]}", siteName = "Charger", equipmentId = "${it["equipment"]}",
        connectorId = "${it["connector"]}",
        connector = if (it["fits"] == true) ChargingConnector.CCS2 else ChargingConnector.TYPE2,
        current = if (it["direct"] == true) ChargingCurrent.DC else ChargingCurrent.AC,
        powerW = it.long("power"), access = EvAccess.valueOf(it["access"] as String), hours = hours(it["hours"]),
        tariff = tariff(it.long("tariff")), provenance = EvProvenance.STATIC_REFERENCE, sourceRevision = "1",
        observedAt = if (it["dated"] == true) Instant.EPOCH else null, point = GeoPoint(-25_000_000, -49_000_000),
    )

    private fun hours(value: Any?): EvHours = when (value) {
        "UNKNOWN" -> EvHours.Unknown
        "CLOSED" -> EvHours.Closed
        else -> part(value).let { EvHours.Daily(it.int("opens"), it.int("closes"), it["zone"] as String) }
    }

    private fun tariff(amount: Long?): EvTariff =
        if (amount == null) EvTariff.Unknown else EvTariff.Known(amount, "STANDARD", "synthetic", Instant.EPOCH)

    /** A minute of one UTC day. 1 July 2026 has no daylight saving in Brazil. */
    private fun minute(value: Any?): Instant? =
        (value as Long?)?.let { Instant.parse("2026-07-01T00:00:00Z").plusSeconds(it * 60) }

    private fun battery(it: Map<String, Any?>) =
        BatteryInput(it.long("capacity"), it.long("soc"), it.long("reserve"), it.long("portion"))

    private fun consumption(it: Map<String, Any?>) = ConsumptionInput(it.long("milli"), it.long("margin"))

    private fun answer(estimate: EnergyEstimate<Long>): Map<String, Any> = when (estimate) {
        is EnergyEstimate.Known -> mapOf("known" to estimate.value)
        is EnergyEstimate.Unknown -> mapOf("unknown" to estimate.reason)
    }

    @Suppress("UNCHECKED_CAST")
    private fun part(value: Any?) = value as Map<String, Any?>
    private fun Map<String, Any?>.long(name: String) = this[name] as Long?
    private fun Map<String, Any?>.int(name: String) = (this[name] as Long).toInt()
}
