package com.anpfuel.app.ui.map

import androidx.compose.runtime.Composable
import androidx.compose.runtime.MutableState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewmodel.compose.viewModel
import com.anpfuel.domain.valueobject.GeoCoordinates
import com.anpfuel.domain.routing.RoadAvoidance
import com.anpfuel.domain.routing.RoutePoint
import com.anpfuel.maps.engine.MapOverlayMarker
import kotlin.reflect.KMutableProperty0

/** Local route handoffs. Address matches require user selection. */
sealed interface MapRouteTarget {
    data class Point(val point: RoutePoint) : MapRouteTarget
    data class TripStop(
        val point: RoutePoint,
        val avoid: Set<RoadAvoidance>,
        val leg: PrivateRouteLeg? = null,
    ) : MapRouteTarget {
        override fun toString(): String = "TripStop(redacted)"
    }
    data class Address(val query: String, val publicStation: Boolean = false) : MapRouteTarget

    companion object {
        /** The map receives only narrowly scoped actions, never a trip, a queue or an account. */
        fun guidedStop(
            point: RoutePoint,
            avoid: Set<RoadAvoidance>,
            isActive: () -> Boolean,
            checkGrant: suspend () -> Boolean,
            arrived: suspend () -> Boolean,
            stop: suspend () -> Boolean,
            estimate: suspend (java.time.Instant, Long, Int) -> Boolean,
        ): TripStop {
            val permit = object : com.anpfuel.application.usecase.map.PrivateGuidancePermit {
                override fun current() = isActive()
                override suspend fun verify() = checkGrant()
                override suspend fun confirmArrival() = arrived()
                override suspend fun quickStop() = stop()
                override suspend fun recalculated(at: java.time.Instant, metres: Long, seconds: Int) =
                    estimate(at, metres, seconds)
            }
            return TripStop(point, avoid, PrivateRouteLeg(permit, point, avoid))
        }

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
            return Address(value.take(256), publicStation = true)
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

/** A company address or a trip stop. It never reaches a saved state. */
internal val MapRouteTarget.isPrivate: Boolean
    get() = when (this) {
        is MapRouteTarget.Point -> false
        is MapRouteTarget.TripStop -> true
        is MapRouteTarget.Address -> !publicStation
    }

/**
 * B-BR-MAP22-PRIVATE. One handoff kept in two places: a public one in [saved], a private one only in
 * [memory], a property of a view model. Both survive a rotation; process death drops the private one.
 */
internal class RouteTargetState(
    private val memory: KMutableProperty0<MapRouteTarget?>,
    private val saved: MutableState<MapRouteTarget?>,
) : MutableState<MapRouteTarget?> {
    override var value: MapRouteTarget?
        get() = memory.get() ?: saved.value
        set(target) {
            memory.set(target?.takeIf { it.isPrivate })
            saved.value = target?.takeUnless { it.isPrivate }
        }

    override fun component1() = value
    override fun component2(): (MapRouteTarget?) -> Unit = { value = it }
}

/** Memory of a private handoff while the map is still starting. */
internal class PendingPrivateRoute : ViewModel() {
    var target by mutableStateOf<MapRouteTarget?>(null)
}

@Composable
internal fun rememberPendingRouteTarget(): MutableState<MapRouteTarget?> {
    val memory = viewModel<PendingPrivateRoute>()
    val saved = rememberSaveable(stateSaver = pendingStationSaver) { mutableStateOf<MapRouteTarget?>(null) }
    return remember(memory, saved) { RouteTargetState(memory::target, saved) }
}

// Only public station handoffs reach the saved state. A company stop or query
// stays out of it even if the user is waiting for the map to finish starting.
internal val pendingStationSaver = androidx.compose.runtime.saveable.Saver<MapRouteTarget?, List<String>>(
    save = { target ->
        when (target) {
            is MapRouteTarget.Point -> with(target.point) { listOf("point", "$latitude,$longitude", label) }
            is MapRouteTarget.Address -> if (target.publicStation) listOf("address", target.query) else null
            else -> null
        }
    },
    restore = { values ->
        when {
            values.size == 3 && values[0] == "point" ->
                MapRouteTarget.fromStationQuery(values[1], values[2]) as? MapRouteTarget.Point
            values.size == 2 && values[0] == "address" ->
                MapRouteTarget.fromStationQuery(values[1], "") as? MapRouteTarget.Address
            else -> null
        }
    },
)
