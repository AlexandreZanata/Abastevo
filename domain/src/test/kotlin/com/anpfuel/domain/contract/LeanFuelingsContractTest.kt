package com.anpfuel.domain.contract

import com.anpfuel.domain.enterprise.maintenance.EnterpriseMaintenanceCalculator
import com.anpfuel.domain.enterprise.maintenance.PreventivePlanSpec
import com.anpfuel.domain.enterprise.maintenance.WorkOrderLine
import com.anpfuel.domain.enterprise.maintenance.WorkOrderLineKind
import java.time.LocalDate
import org.junit.jupiter.api.Test

/** Maintenance on the phone against contracts/lean/Abastevo/Rules/FuelingsMaintenance.lean. */
class LeanFuelingsContractTest {
    @Test
    fun whenAPlanIsDue() = LeanContract.replay("fuelings/plan-due") { input ->
        val distance = part(input["distance"])
        val hours = part(input["hours"])
        val time = part(input["time"])
        val spec = PreventivePlanSpec(
            distanceIntervalM = distance.long("interval"),
            distanceLeadM = distance.long("lead"),
            baselineOdometerM = distance.long("baseline"),
            hourIntervalS = hours.long("interval"),
            hourLeadS = hours.long("lead"),
            baselineHourS = hours.long("baseline"),
            timeIntervalDays = time.long("interval")?.toInt(),
            timeLeadDays = time.long("lead")?.toInt(),
            baselineDay = day(input["baselineDay"] as Long),
        )
        // The calculator refuses an impossible plan with an exception.
        if (!spec.validate()) return@replay refused
        val answer = EnterpriseMaintenanceCalculator.evaluatePlan(
            spec = spec,
            evalDay = day(input["today"] as Long),
            currentOdoM = distance.long("current"),
            currentHourS = hours.long("current"),
        )
        mapOf(
            "state" to answer.state.name,
            "trigger" to answer.decidingTrigger.name,
            "left" to buildMap<String, Any> {
                answer.remainingM?.let { put("DISTANCE", it) }
                answer.remainingS?.let { put("HOURS", it) }
                answer.daysToDue?.let { put("TIME", it.toLong()) }
            },
        )
    }

    @Test
    fun theTotalOfAWorkOrder() = LeanContract.replay("fuelings/work-order-total") { input ->
        val lines = (input["lines"] as List<*>).map { line ->
            val of = part(line)
            WorkOrderLine(
                kind = WorkOrderLineKind.valueOf(of["kind"] as String),
                quantityMilli = of["quantity"] as Long,
                unitPriceMilli = of["price"] as Long,
            )
        }
        try {
            val answer = EnterpriseMaintenanceCalculator.evaluateWorkOrder(
                lines = lines,
                approvedCents = input["approved"] as Long,
                tolerancePct = (input["tolerance"] as Long).toInt(),
                discountCents = input["discount"] as Long,
                paidCents = input["paid"] as Long,
            )
            mapOf(
                "parts" to answer.partsCentavos,
                "service" to answer.serviceCentavos,
                "ceiling" to answer.overrunCeiling,
                "mismatch" to answer.arithmeticMismatch,
                "overrun" to answer.overrunExceeded,
            )
        } catch (_: IllegalArgumentException) {
            refused
        }
    }

    private val refused = mapOf("refused" to true)

    private fun day(number: Long): LocalDate = LocalDate.of(2026, 1, 1).plusDays(number)

    private fun part(value: Any?): Map<*, *> = value as Map<*, *>? ?: emptyMap<String, Any?>()

    private fun Map<*, *>.long(key: String): Long? = this[key] as Long?
}
