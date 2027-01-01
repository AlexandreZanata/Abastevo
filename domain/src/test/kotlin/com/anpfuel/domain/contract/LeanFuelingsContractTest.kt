package com.anpfuel.domain.contract

import com.anpfuel.domain.enterprise.maintenance.EnterpriseMaintenanceCalculator
import com.anpfuel.domain.enterprise.maintenance.PreventivePlanSpec
import com.anpfuel.domain.enterprise.maintenance.WorkOrderLine
import com.anpfuel.domain.enterprise.maintenance.WorkOrderLineKind
import java.time.LocalDate
import org.junit.jupiter.api.Test

/** Maintenance on the phone against FuelingsMaintenance.lean and Emp5Maintenance.lean in contracts/lean/Abastevo/Rules. */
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
                invoicedCents = of["invoiced"] as Long?,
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

    /** BR-MAINT-005: months keep the day or stop at the last one of a shorter month. */
    @Test
    fun theDayOfTheNextService() = LeanContract.replay("emp5/service-interval") { input ->
        val (year, month, day) = (input["base"] as List<*>).map { (it as Long).toInt() }
        val due = EnterpriseMaintenanceCalculator.addIntervalDay(
            base = LocalDate.of(year, month, day),
            months = (input["months"] as Long).toInt(),
            days = (input["days"] as Long).toInt(),
        )
        listOf(due.year.toLong(), due.monthValue.toLong(), due.dayOfMonth.toLong())
    }

    /** BR-MAINT-012. The vehicle is on day 100, 40 000 km after its last service. */
    @Test
    fun theDayThatTheKilometresAnnounce() = LeanContract.replay("emp5/service-day") { input ->
        val odometer = 40_000_000L
        val answer = EnterpriseMaintenanceCalculator.evaluatePlan(
            spec = PreventivePlanSpec(
                distanceIntervalM = odometer + input["left"] as Long,
                distanceLeadM = 1,
                baselineOdometerM = 0,
                baselineDay = day(0),
            ),
            evalDay = day(100),
            currentOdoM = odometer,
            windowStartDay = day(100 - input["days"] as Long),
            windowStartOdoM = odometer - input["used"] as Long,
        )
        answer.projectedDueDay?.let { it.toEpochDay() - day(100).toEpochDay() }
    }

    private val refused = mapOf("refused" to true)

    private fun day(number: Long): LocalDate = LocalDate.of(2026, 1, 1).plusDays(number)

    private fun part(value: Any?): Map<*, *> = value as Map<*, *>? ?: emptyMap<String, Any?>()

    private fun Map<*, *>.long(key: String): Long? = this[key] as Long?
}
