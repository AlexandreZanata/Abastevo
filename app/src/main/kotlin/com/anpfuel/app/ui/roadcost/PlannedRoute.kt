package com.anpfuel.app.ui.roadcost

import com.anpfuel.application.usecase.roadcost.RouteTolls
import javax.inject.Inject
import javax.inject.Singleton

/** The route drawn on the map, reduced to what the trip calculator needs. */
data class PlannedRoute(
    val from: String,
    val to: String,
    val distanceMeters: Long,
    val tolls: RouteTolls,
)

/** Hands the route from the map to the calculator in memory only; it is never saved or sent. */
@Singleton
class PlannedRouteHolder @Inject constructor() {
    @Volatile
    var route: PlannedRoute? = null
}
