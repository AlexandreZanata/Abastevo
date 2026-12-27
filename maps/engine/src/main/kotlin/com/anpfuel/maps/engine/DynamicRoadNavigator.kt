package com.anpfuel.maps.engine

import androidx.annotation.Keep
import com.anpfuel.domain.routing.NativeRoutePreview
import com.anpfuel.domain.routing.NavigationFix
import com.anpfuel.domain.routing.NavigationFixPolicy
import kotlin.math.abs

/** Ephemeral display output. Do not put positions into generated toString methods. */
class RoadGuidance internal constructor(values: DoubleArray) {
    val latitude = values[0]
    val longitude = values[1]
    val bearingDegrees = values[2]
    val speedMetersPerSecond = values[3]
    val remainingMeters = values[4]
    val traveledMeters = values[5]
    val completionPercent = values[6]
    val lateralMeters = values[7]
    val lookAheadMeters = values[8]
    val cameraLatitude = values[9]
    val cameraLongitude = values[10]
    val zoom = values[11].toInt()
    val segmentIndex = values[12].toInt()
    val offRoute = values[13] != 0.0
    val snapped = values[14] != 0.0
}

/** LocationState accepts only positive bearings. Zero means no course on that bridge. */
internal fun NavigationFix.sdkCourse(match: RoadGuidance?, needsGeometry: Boolean): Float {
    val measured = matchingCourseDegrees.toFloat()
    if (needsGeometry || match == null || !match.bearingDegrees.isFinite()) return measured
    val heading = match.bearingDegrees.toFloat()
    if (match.snapped && !match.offRoute) return if (heading == 0f) 360f else heading
    return if (speedMetersPerSecond < 1f && heading > 0f) heading else measured
}

/**
 * A car below 1 m/s cannot prove by its progress that it follows the road.
 * Within the SDK's own matching limit the current instruction still applies.
 * Either the reported or the smoothed speed may say that it is at rest.
 */
internal fun NavigationFix.isStoppedBeside(match: RoadGuidance?): Boolean = match != null &&
    minOf(speedMetersPerSecond.toDouble(), match.speedMetersPerSecond) < 1.0 &&
    match.lateralMeters <= maxOf(SDK_MATCHING_METERS, accuracyMeters.toDouble())

private const val SDK_MATCHING_METERS = 30.0

/**
 * The SDK describes another place of this road. Both lengths come from distances rounded by up to 5%.
 * A relocated car that is not matched yet still has its old place here, so there is nothing to compare.
 */
internal fun RoadGuidance.isElsewhere(nativeRemainingMeters: Double, relocated: Boolean): Boolean =
    (snapped || !relocated) && abs(remainingMeters - nativeRemainingMeters) > 100 + 0.1 * maxOf(remainingMeters, nativeRemainingMeters)

/** One active car preview per owner. Rebind on rebuild and close on teardown. */
class DynamicRoadNavigator : AutoCloseable {
    // Every native call, including disposal, runs under this instance's monitor.
    private var handle = 0L
    private var closed = false
    private val output = DoubleArray(15)

    @get:Synchronized
    val isBound: Boolean get() = handle != 0L

    @Synchronized
    fun bind(preview: NativeRoutePreview): Boolean {
        clear()
        val path = preview.geometry
        if (closed || path.size !in 2..MAX_POINTS || !NavigationJni.available) return false
        val coordinates = DoubleArray(path.size * 2)
        path.forEachIndexed { i, point ->
            coordinates[2 * i] = point.latitude
            coordinates[2 * i + 1] = point.longitude
        }
        handle = NavigationJni.create(coordinates, preview.distanceMeters)
        return isBound
    }

    /** Set [relocated] only for a displaced fix that the session accepted after repeated agreement. */
    @Synchronized
    fun update(fix: NavigationFix, nowNanos: Long, relocated: Boolean = false): RoadGuidance? {
        if (!isBound || !NavigationFixPolicy.accepts(fix, nowNanos)) return null
        val accepted = NavigationJni.advance(
            handle, fix.latitude, fix.longitude, fix.accuracyMeters.toDouble(),
            fix.speedMetersPerSecond.toDouble(), fix.matchingCourseDegrees,
            fix.elapsedRealtimeNanos, nowNanos, relocated, output,
        )
        return if (accepted) RoadGuidance(output) else null
    }

    @Synchronized
    fun clear() {
        if (handle != 0L) NavigationJni.destroy(handle)
        handle = 0L
        output.fill(0.0)
    }

    @Synchronized
    override fun close() {
        clear()
        closed = true
    }

    private companion object {
        const val MAX_POINTS = 100_000
    }
}

/** The caller assigns IDs to explicit stops, never to incidental street crossings. */
class DirectedRoadLeg(val from: Int, val to: Int, val route: NativeRoutePreview)

object DirectedRoadRouter {
    /** Return ordered leg indices. Rebuild the chosen stops with CoMaps before starting guidance. */
    fun fastest(nodeCount: Int, from: Int, to: Int, legs: List<DirectedRoadLeg>): IntArray? {
        if (nodeCount !in 2..4096 || legs.size !in 1..32_768 || !NavigationJni.available) return null
        val entries = IntArray(legs.size * 3)
        val lengths = DoubleArray(legs.size)
        legs.forEachIndexed { i, leg ->
            if (leg.route.geometry.size < 2) return null
            entries[3 * i] = leg.from
            entries[3 * i + 1] = leg.to
            entries[3 * i + 2] = leg.route.seconds
            lengths[i] = leg.route.distanceMeters
        }
        return NavigationJni.fastest(nodeCount, from, to, entries, lengths)
    }
}

@Keep
private object NavigationJni {
    val available = try {
        System.loadLibrary("abastevo_navigation")
        true
    } catch (_: UnsatisfiedLinkError) {
        false
    }

    external fun create(coordinates: DoubleArray, meters: Double): Long
    external fun destroy(handle: Long)
    external fun advance(
        handle: Long, lat: Double, lon: Double, accuracy: Double, speed: Double, bearing: Double,
        timestamp: Long, now: Long, relocated: Boolean, output: DoubleArray,
    ): Boolean

    external fun fastest(
        count: Int, from: Int, to: Int, entries: IntArray, lengths: DoubleArray,
    ): IntArray?
}
