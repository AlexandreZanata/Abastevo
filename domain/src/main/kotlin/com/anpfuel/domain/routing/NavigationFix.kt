package com.anpfuel.domain.routing

import com.anpfuel.domain.rule.GeoDistanceRule
import com.anpfuel.domain.valueobject.GeoCoordinates

/** Ephemeral input: deliberately no generated toString containing GPS. */
class NavigationFix(
    val latitude: Double, val longitude: Double, val accuracyMeters: Float,
    val timeMillis: Long, val elapsedRealtimeNanos: Long,
    val altitudeMeters: Double = 0.0, val speedMetersPerSecond: Float = 0f, val bearingDegrees: Float = 0f,
    val hasBearing: Boolean = bearingDegrees != 0f,
) {
    /** The matcher reserves zero for unavailable course. Keep raw sensor values for the SDK. */
    val matchingCourseDegrees: Double
        get() = when {
            !hasBearing -> 0.0
            bearingDegrees == 0f -> 360.0
            else -> bearingDegrees.toDouble()
        }
}

object NavigationFixPolicy {
    private const val MAX_SPEED_MPS = 90.0
    const val MAX_AGE_NANOS = 15_000_000_000L
    fun accepts(fix: NavigationFix, nowNanos: Long): Boolean =
        fix.latitude.isFinite() && fix.longitude.isFinite() && fix.latitude in -90.0..90.0 && fix.longitude in -180.0..180.0 &&
            fix.accuracyMeters.isFinite() && fix.accuracyMeters > 0f && fix.accuracyMeters <= 50f &&
            fix.timeMillis > 0 && fix.elapsedRealtimeNanos > 0 && nowNanos >= fix.elapsedRealtimeNanos &&
            nowNanos - fix.elapsedRealtimeNanos <= MAX_AGE_NANOS && fix.altitudeMeters.isFinite() &&
            fix.speedMetersPerSecond.isFinite() && fix.speedMetersPerSecond >= 0 &&
            fix.bearingDegrees.isFinite() && fix.bearingDegrees in 0f..360f

    /** Session guard independent of the optional, replaceable C++ matcher. */
    fun acceptsGuidance(fix: NavigationFix, nowNanos: Long, previous: NavigationFix?): Boolean {
        if (!accepts(fix, nowNanos) || fix.speedMetersPerSecond > MAX_SPEED_MPS) return false
        if (previous == null) return true
        if (fix.elapsedRealtimeNanos <= previous.elapsedRealtimeNanos ||
            !accepts(previous, previous.elapsedRealtimeNanos)) return false
        val elapsedSeconds = (fix.elapsedRealtimeNanos - previous.elapsedRealtimeNanos) / 1_000_000_000.0
        val limit = MAX_SPEED_MPS * elapsedSeconds + previous.accuracyMeters + fix.accuracyMeters + 5.0
        return GeoDistanceRule.distanceMeters(
            GeoCoordinates.of(previous.latitude, previous.longitude),
            GeoCoordinates.of(fix.latitude, fix.longitude),
        ) <= limit
    }
}
data class NavigationProgress(
    val remainingMeters: Double, val seconds: Int, val turnMeters: Double,
    val completionPercent: Double, val direction: String, val nextStreet: String,
    val nativeState: String, val notifications: List<String>,
)
