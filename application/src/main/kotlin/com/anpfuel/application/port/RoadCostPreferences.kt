package com.anpfuel.application.port

import com.anpfuel.domain.roadcost.RoadCity
import com.anpfuel.domain.roadcost.TollVehicleClass
import com.anpfuel.domain.roadcost.TripEnergy

/**
 * The trip calculator as the person left it, in the text they typed. A route
 * planned on the map is never part of it, only the two cities they chose.
 */
data class TripPlan(
    val from: RoadCity? = null,
    val to: RoadCity? = null,
    val roundTrip: Boolean = false,
    val vehicleClass: TollVehicleClass = TollVehicleClass.CAR,
    val energy: TripEnergy = TripEnergy.GASOLINE,
    val cityConsumption: String = "",
    val highwayConsumption: String = "",
    val cityShare: String = "",
    val price: String = "",
    val margin: String = "",
    val tank: String = "",
    val parking: String = "",
    val food: String = "",
    val lodging: String = "",
    val other: String = "",
    val people: String = "",
)

/** Road cost choices kept on this device only. */
interface RoadCostPreferences {
    var tollVehicleClass: TollVehicleClass
    var tripPlan: TripPlan?
}
