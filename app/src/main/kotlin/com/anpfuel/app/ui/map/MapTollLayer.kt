package com.anpfuel.app.ui.map

import com.anpfuel.domain.roadcost.RoadOperator
import com.anpfuel.domain.roadcost.Toll
import com.anpfuel.domain.roadcost.TollKind
import com.anpfuel.maps.engine.MapOverlayMarker
import com.anpfuel.maps.engine.MapTollKind
import com.anpfuel.maps.engine.tollMarker
import java.util.UUID
import kotlin.math.cos
import kotlin.math.hypot

/** The toll whose panel is open. [operator] arrives after the toll and may be unknown. */
data class MapTollSelection(
    val toll: Toll,
    val operator: RoadOperator? = null,
    val attribution: String? = null,
    val freeFlowDueDays: Int? = null,
)

/** Below this zoom a state is on screen and the pins would only hide the roads. */
internal const val TOLLS_MIN_ZOOM = 9

/** The engine's own opening zoom, used while it reports no camera yet. */
internal const val TOLLS_FALLBACK_ZOOM = 13

/** Pins the engine draws at once around the camera. */
internal const val MAX_TOLLS_IN_VIEW = 150

/** Half the diagonal of a phone screen at zoom 0, in metres; it halves with every zoom step. */
private const val VIEW_RADIUS_AT_ZOOM_ZERO = 74_000_000.0
private const val METERS_PER_DEGREE = 111_195.0

/** The nearest tolls the camera can show, or none while the map is too far out (B-BR-MAP-TOLL-01). */
internal fun tollsInView(tolls: List<Toll>, latitude: Double, longitude: Double, zoom: Int): List<Toll> {
    if (zoom < TOLLS_MIN_ZOOM) return emptyList()
    val radius = VIEW_RADIUS_AT_ZOOM_ZERO / (1L shl zoom.coerceAtMost(20))
    val lonScale = METERS_PER_DEGREE * cos(Math.toRadians(latitude))
    return tolls
        .map { it to hypot((it.longitude - longitude) * lonScale, (it.latitude - latitude) * METERS_PER_DEGREE) }
        .filter { (_, distance) -> distance <= radius }
        .sortedBy { (_, distance) -> distance }
        .take(MAX_TOLLS_IN_VIEW)
        .map { (toll, _) -> toll }
}

/** Overlay identity: the engine accepts only canonical UUIDs, and a toll id is not one. */
internal val Toll.markerUuid: String
    get() = UUID.nameUUIDFromBytes("toll:$id".toByteArray()).toString()

internal fun Toll.toMarker(): MapOverlayMarker = tollMarker(
    uuid = markerUuid,
    latitude = latitude,
    longitude = longitude,
    title = name.ifBlank { road.orEmpty() },
    kind = if (kind == TollKind.FREE_FLOW) MapTollKind.FREE_FLOW else MapTollKind.PLAZA,
)
