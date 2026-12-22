package com.anpfuel.app.ui.map

import com.anpfuel.domain.valueobject.GeoCoordinates
import com.anpfuel.domain.routing.RoadAvoidance
import com.anpfuel.domain.routing.RoutePoint
import com.anpfuel.maps.engine.MapOverlayMarker

/** Local route handoffs. Address matches require user selection. */
sealed interface MapRouteTarget {
    data class Point(val point: RoutePoint) : MapRouteTarget
    data class TripStop(val point: RoutePoint, val avoid: Set<RoadAvoidance>) : MapRouteTarget {
        override fun toString(): String = "TripStop(redacted)"
    }
    data class Address(val query: String) : MapRouteTarget

    companion object {
        /** The query [fromStationQuery] reads back as a [Point]. */
        fun pointQuery(point: GeoCoordinates): String = "${point.latitude},${point.longitude}"

        fun fromStationQuery(query: String, name: String): MapRouteTarget? {
            val value = query.trim()
            if (value.isEmpty()) return null
            val parts = value.split(',', limit = 3)
            val latitude = parts.getOrNull(0)?.trim()?.toDoubleOrNull()
            val longitude = parts.getOrNull(1)?.trim()?.toDoubleOrNull()
            if (parts.size == 2 && latitude != null && longitude != null) {
                return if (latitude in -90.0..90.0 && longitude in -180.0..180.0) {
                    Point(RoutePoint(latitude, longitude, name.take(512)))
                } else {
                    null
                }
            }
            return Address(value.take(256))
        }
    }
}

internal fun RoutePoint.hasValidPosition(): Boolean =
    latitude in -90.0..90.0 && longitude in -180.0..180.0

internal fun MapOverlayMarker.stationRoutePoint(): RoutePoint? {
    if (!canRouteByCoordinates) return null
    return RoutePoint(latitude, longitude, title.take(512)).takeIf { it.hasValidPosition() }
}

/** Only an explicit public map selection may leave the app, never a trip or the driver's location. */
internal fun NativeRouteUi.externalStationUri(browser: Boolean = false): String? {
    if (tripPreview || !stationSelected || checkingEntrance) return null
    val point = destination?.takeIf { it.hasValidPosition() } ?: return null
    val pair = "${point.latitude},${point.longitude}"
    return if (browser) {
        "https://www.google.com/maps/dir/?api=1&destination=$pair&travelmode=driving"
    } else {
        "geo:$pair?q=$pair"
    }
}
