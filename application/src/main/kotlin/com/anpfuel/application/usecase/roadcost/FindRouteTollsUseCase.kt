package com.anpfuel.application.usecase.roadcost

import com.anpfuel.domain.roadcost.RoadCostRepository
import com.anpfuel.domain.roadcost.Toll
import com.anpfuel.domain.roadcost.TollCatalog
import com.anpfuel.domain.roadcost.TollRouteMatcher
import com.anpfuel.domain.routing.RoutePoint
import java.time.LocalDate
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

/** Tolls of a route in travel order; [returning] is the same road driven back. */
data class RouteTolls(
    val outbound: List<Toll>,
    val returning: List<Toll>,
    val generatedOn: LocalDate?,
    val attribution: String?,
    /** False when the device has no catalog, which is not a route without tolls. */
    val catalogAvailable: Boolean,
)

/** B-BR-ROAD-03: matches on the device; the route is never sent anywhere. */
class FindRouteTollsUseCase(private val repository: RoadCostRepository) {

    private class Index(val catalog: TollCatalog) {
        val matcher = TollRouteMatcher(catalog.tolls)
    }

    @Volatile
    private var index: Index? = null

    suspend operator fun invoke(route: List<RoutePoint>): RouteTolls {
        val catalog = repository.tolls()
        return withContext(Dispatchers.Default) {
            val current = index?.takeIf { it.catalog === catalog } ?: Index(catalog).also { index = it }
            RouteTolls(
                outbound = current.matcher.match(route).map { it.toll },
                returning = current.matcher.match(route.reversed()).map { it.toll },
                generatedOn = catalog.generatedOn,
                attribution = catalog.attribution,
                catalogAvailable = catalog.tolls.isNotEmpty(),
            )
        }
    }
}
