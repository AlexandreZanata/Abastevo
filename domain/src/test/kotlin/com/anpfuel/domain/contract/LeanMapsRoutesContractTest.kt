package com.anpfuel.domain.contract

import com.anpfuel.domain.routing.GuidancePolicy
import com.anpfuel.domain.routing.NativeRouteRequest
import com.anpfuel.domain.routing.NavigationFix
import com.anpfuel.domain.routing.NavigationFixPolicy
import com.anpfuel.domain.routing.RoadAvoidance
import com.anpfuel.domain.routing.RoutePoint
import org.junit.jupiter.api.Test

/** What reaches the native engine and what moves a trip, against contracts/lean/Abastevo/Rules/MapsRoutes.lean. */
class LeanMapsRoutesContractTest {
    @Test
    fun whichPointsMakeARoute() = LeanContract.replay("maps/route-request") {
        val request = NativeRouteRequest(points(it["points"]), avoided(it["avoid"]), it["language"] as String)
        try {
            request.validate()
            true
        } catch (_: IllegalArgumentException) {
            false
        }
    }

    @Test
    fun whichRouteStarts() = LeanContract.replay("maps/route-start") {
        GuidancePolicy.sameRoute(
            NativeRouteRequest(points(it["ready"]), avoided(it["readyAvoid"])),
            NativeRouteRequest(points(it["asked"]), avoided(it["askedAvoid"]), language = "pt"),
        )
    }

    /** The last position lies on the equator and the new one north of it, so the way between them is exact. */
    @Test
    fun whichPositionMovesATrip() = LeanContract.replay("maps/guidance-fix") {
        val north = Math.toDegrees((it["moved"] as Long) / 10.0 / EARTH_RADIUS_METERS)
        NavigationFixPolicy.acceptsGuidance(
            fix(it["fix"], north), it["now"] as Long, it["previous"]?.let { last -> fix(last, 0.0) },
        )
    }

    @Test
    fun whenALostRoadIsGivenUp() = LeanContract.replay("maps/lost-road") {
        GuidancePolicy.isRerouteExpired(it["since"] as Long, it["now"] as Long)
    }

    private fun points(value: Any?) = (value as List<*>).map { it as Map<*, *> }.map {
        RoutePoint(degrees(it["lat"]), degrees(it["lon"]), "x".repeat((it["name"] as Long).toInt()))
    }

    private fun degrees(millionths: Any?): Double = (millionths as Long?)?.let { it / 1_000_000.0 } ?: Double.NaN

    private fun avoided(bits: Any?): Set<RoadAvoidance> =
        RoadAvoidance.entries.filter { (bits as Long).shr(it.ordinal) and 1L == 1L }.toSet()

    private fun fix(value: Any?, latitude: Double) = (value as Map<*, *>).let {
        NavigationFix(
            latitude = latitude, longitude = 0.0, accuracyMeters = (it["accuracy"] as Long) / 10f, timeMillis = 1,
            elapsedRealtimeNanos = it["at"] as Long, speedMetersPerSecond = (it["speed"] as Long) / 10f,
        )
    }

    private companion object {
        /** The radius of GeoDistanceRule. */
        const val EARTH_RADIUS_METERS = 6_371_008.8
    }
}
