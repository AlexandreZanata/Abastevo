package com.anpfuel.domain.contract

import com.anpfuel.domain.enterprise.route.DrivingModePolicy
import com.anpfuel.domain.enterprise.route.DrivingQuickAction
import com.anpfuel.domain.enterprise.route.LocationConsumer
import com.anpfuel.domain.enterprise.route.LocationLeaseCoordinator
import org.junit.jupiter.api.Test

/** What the phone does while it guides, against contracts/lean/Abastevo/Rules/Emp5Route.lean. */
class LeanEmp5RouteContractTest {
    /** B-BR-EMP-568: the recording and the guidance share one subscription to the location of the phone. */
    @Test
    fun oneSubscriptionToTheLocation() = LeanContract.replay("emp5/location-lease") { input ->
        val coordinator = LocationLeaseCoordinator()
        var starts = 0L
        var stops = 0L
        for (step in input["steps"] as List<*>) {
            val (kind, consumer) = (step as List<*>).map { it as String }
            val change = if (kind == "ACQUIRE") coordinator.acquire(LocationConsumer.valueOf(consumer))
                else coordinator.release(LocationConsumer.valueOf(consumer))
            if (change.startHardwareSubscription) starts++
            if (change.stopHardwareSubscription) stops++
        }
        check(starts == coordinator.hardwareStartCount.toLong())
        mapOf("active" to coordinator.activeConsumers.map { it.name }, "starts" to starts, "stops" to stops)
    }

    /** B-BR-EMP-568: from 1.5 m/s on the phone offers only quick actions. */
    @Test
    fun whatIsOfferedWhileDriving() = LeanContract.replay("emp5/driving") { input ->
        val speed = (input["speed"] as Long?)?.toInt()
        val asked = (input["asked"] as List<*>).map { DrivingQuickAction.entries[(it as Long).toInt()] }
        mapOf("driving" to DrivingModePolicy.isDriving(speed),
            "quick" to DrivingModePolicy.quickActionsFor(speed, asked).map { it.ordinal.toLong() })
    }
}
