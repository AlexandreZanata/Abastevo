package com.anpfuel.data.local.preferences

import com.anpfuel.application.port.TripPlan
import com.anpfuel.domain.roadcost.RoadCity
import com.anpfuel.domain.roadcost.TollVehicleClass
import com.anpfuel.domain.roadcost.TripEnergy
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Test

class RoadCostPreferenceStoreTest {
    private val saved = mutableMapOf<String, String?>()
    private val store = RoadCostPreferenceStore(read = saved::get, write = saved::set)

    @Test
    fun `the vehicle class is remembered and starts as a car`() {
        assertEquals(TollVehicleClass.CAR, store.tollVehicleClass)

        store.tollVehicleClass = TollVehicleClass.COMMERCIAL_6

        assertEquals(TollVehicleClass.COMMERCIAL_6, store.tollVehicleClass)
    }

    @Test
    fun `the last plan comes back as it was typed`() {
        val plan = TripPlan(
            from = RoadCity("4106902", "Curitiba", "PR"),
            to = RoadCity("3550308", "São Paulo", "SP"),
            roundTrip = true,
            vehicleClass = TollVehicleClass.MOTORCYCLE,
            energy = TripEnergy.ETHANOL,
            cityConsumption = "8,1",
            highwayConsumption = "10,4",
            cityShare = "20",
            price = "4,199",
            margin = "5",
            tank = "50",
            food = "120,00",
            people = "3",
        )

        assertNull(store.tripPlan)
        store.tripPlan = plan
        assertEquals(plan, store.tripPlan)
        store.tripPlan = plan.copy(from = null, to = null)
        assertNull(store.tripPlan?.from)
    }

    @Test
    fun `unknown or broken values fall back`() {
        saved["toll_vehicle_class"] = "SPACESHIP"
        saved["trip_plan"] = "{broken"

        assertEquals(TollVehicleClass.CAR, store.tollVehicleClass)
        assertNull(store.tripPlan)
    }
}
