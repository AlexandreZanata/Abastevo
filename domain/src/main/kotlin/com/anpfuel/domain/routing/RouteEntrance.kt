package com.anpfuel.domain.routing

import com.anpfuel.domain.map.MapAssertion
import com.anpfuel.domain.map.MapDisplayPoint
import com.anpfuel.domain.map.MapLocationQuality
import com.anpfuel.domain.map.MapService
import kotlin.math.abs

// A small public station viewport. Never accept an entrance outside the queried area.
const val STATION_VIEWPORT_MARGIN_DEGREES = 0.005

/** B-BR-MAP-ROUTE-01. The station pin is the fallback unless one reviewed entrance agrees with its UUID. */
fun RoutePoint.reviewedEntrance(stationId: String, assertions: List<MapAssertion>): RoutePoint? {
    val entrances = assertions.mapNotNull { assertion ->
        if (assertion.identities.stationId != stationId || MapService.FUEL !in assertion.services) return@mapNotNull null
        val location = assertion.location
        if (location.quality != MapLocationQuality.REVIEWED) return@mapNotNull null
        val displayEntrance = location.displayPoint == MapDisplayPoint.ENTRANCE
        if (!location.entranceKnown && !displayEntrance) return@mapNotNull null
        val latitude = (location.entranceLatitudeDeg ?: location.latitudeDeg)?.toDoubleOrNull() ?: return@mapNotNull null
        val longitude = (location.entranceLongitudeDeg ?: location.longitudeDeg)?.toDoubleOrNull() ?: return@mapNotNull null
        RoutePoint(latitude, longitude, label, approximateEntrance = false)
    }
    return entrances.distinct().singleOrNull()?.takeIf {
        abs(it.latitude - latitude) <= STATION_VIEWPORT_MARGIN_DEGREES &&
            abs(it.longitude - longitude) <= STATION_VIEWPORT_MARGIN_DEGREES
    }
}
